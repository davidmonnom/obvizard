package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"obvizard/internal/agent"
	"obvizard/internal/bounded"
)

const outputLimit = 4 << 20

// disabledFeatures act outside the read-only sandbox or load outside code.
// Unknown names are ignored by Codex, so the list is safe across versions.
var disabledFeatures = []string{
	"apps", "browser_use", "browser_use_external", "browser_use_full_cdp_access", "computer_use",
	"hooks", "image_generation", "in_app_browser", "multi_agent", "plugins", "remote_plugin",
	"plugin_sharing", "skill_mcp_dependency_install", "tool_suggest", "workspace_dependencies",
	"worktrees", "goals", "realtime_conversation",
}

// readOnlyRules are added before the task: Codex reads files through the
// shell, where Claude Code has dedicated read tools.
const readOnlyRules = `You are running in a read-only sandbox without network access.
Inspect files only with read-only commands such as rg, grep, find, ls, cat, head, tail and sed -n,
and read Git history with git log, git show, git diff, git blame and git grep.
Never run project code, tests, scripts, package managers or build tools.

`

// toolRules tell Codex how to run Obvizard's tools from its shell: Codex
// can't use the MCP server in a non-interactive run.
func toolRules(tools *agent.Tools) string {
	if tools == nil || len(tools.Call) == 0 {
		return ""
	}
	quoted := make([]string, len(tools.Call))
	for i, word := range tools.Call {
		quoted[i] = shellQuote(word)
	}
	return "Obvizard's read-only tools answer common questions about the pull requests without reading whole diffs. Run one with\n" +
		strings.Join(quoted, " ") + " <tool> '<arguments as a JSON object>'\n" +
		"The tools:\n" + tools.Catalog + "\n"
}

// shellQuote quotes a word for a POSIX shell.
func shellQuote(word string) string {
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// sharedArguments run codex exec read-only in dir. They come before the
// resume subcommand, which takes only some of them after it.
func sharedArguments(dir, effort string, persist bool) []string {
	args := []string{
		"exec", "--json", "--ignore-user-config", "--ignore-rules", "--skip-git-repo-check",
		"--sandbox", "read-only", "--cd", dir, "--color", "never",
		"-c", `approval_policy="never"`,
		"-c", fmt.Sprintf("model_reasoning_effort=%q", effort),
		"-c", `web_search="disabled"`,
		"-c", "project_doc_max_bytes=0",
	}
	if !persist {
		args = append(args, "--ephemeral")
	}
	for _, feature := range disabledFeatures {
		args = append(args, "-c", "features."+feature+"=false")
	}
	return args
}

func arguments(task agent.Task, schemaPath, outputPath string) []string {
	args := append(sharedArguments(task.Dir, task.Effort, task.Persist),
		"--output-schema", schemaPath, "--output-last-message", outputPath)
	// The prompt is read from stdin.
	return append(args, "-")
}

// chatArguments continue task.Session, or start a kept conversation.
func chatArguments(task agent.ChatTask) []string {
	args := sharedArguments(task.Dir, task.Effort, true)
	if task.Session != "" {
		args = append(args, "resume", task.Session)
	}
	return append(args, "-")
}

// chatReminder comes before each message of a continued conversation: the
// review asked for JSON, the conversation doesn't.
const chatReminder = `The review is finished. Answer the message below in Markdown prose, not JSON, and keep to the read-only rules.

`

// Run executes Codex read-only and returns its structured answer.
func (c Codex) Run(ctx context.Context, task agent.Task, observer agent.Observer) (agent.Result, error) {
	rules, err := os.ReadFile(task.PromptPath)
	if err != nil {
		return agent.Result{}, fmt.Errorf("Could not read the review instructions: %w", err)
	}
	// The schema and the answer stay outside the folder Codex reads.
	scratch, err := os.MkdirTemp("", "obvizard-codex-")
	if err != nil {
		return agent.Result{}, err
	}
	defer os.RemoveAll(scratch)
	schemaPath := filepath.Join(scratch, "schema.json")
	outputPath := filepath.Join(scratch, "answer.json")
	if err := os.WriteFile(schemaPath, task.Schema, 0o600); err != nil {
		return agent.Result{}, err
	}

	result, err := c.stream(ctx, task.Dir, arguments(task, schemaPath, outputPath), readOnlyRules+toolRules(task.Tools)+string(rules)+"\n\n"+task.Input, observer)
	if err != nil {
		return agent.Result{}, err
	}
	answer := []byte(result.lastMessage)
	if file, err := os.Open(outputPath); err == nil {
		if saved, err := bounded.ReadAll(file, outputLimit); err == nil && len(bytes.TrimSpace(saved)) > 0 {
			answer = saved
		}
		file.Close()
	}
	answer = bytes.TrimSpace(answer)
	if !json.Valid(answer) || string(answer) == "null" {
		return agent.Result{}, errors.New("Codex did not return a structured report.")
	}
	session := ""
	if task.Persist {
		session = result.thread
	}
	return agent.Result{Output: answer, Text: review(result), Session: session, Consumption: result.consumption}, nil
}

// review is the review as Codex wrote it once it had read the code or, when
// it wrote nothing then, whatever it wrote.
func review(result streamResult) string {
	if text := prose(result.final); text != "" {
		return text
	}
	return prose(result.messages)
}

// prose is what Codex wrote in its own words during a run: its messages,
// without the structured answer, which it also sends as its last message.
func prose(messages []string) string {
	if last := len(messages) - 1; last >= 0 && json.Valid([]byte(messages[last])) {
		messages = messages[:last]
	}
	return strings.Join(messages, "\n\n")
}

// Chat answers a message, continuing task.Session or starting a kept
// conversation with the rules in task.PromptPath.
func (c Codex) Chat(ctx context.Context, task agent.ChatTask, observer agent.ChatObserver) (agent.ChatResult, error) {
	input := readOnlyRules + chatReminder + task.Message
	if task.Session == "" {
		rules, err := os.ReadFile(task.PromptPath)
		if err != nil {
			return agent.ChatResult{}, fmt.Errorf("Could not read the conversation rules: %w", err)
		}
		input = readOnlyRules + toolRules(task.Tools) + string(rules) + "\n\n" + task.Message
	}
	result, err := c.stream(ctx, task.Dir, chatArguments(task), input, observer)
	if err != nil {
		return agent.ChatResult{}, err
	}
	answer := strings.TrimSpace(strings.Join(result.messages, "\n\n"))
	if answer == "" {
		return agent.ChatResult{}, errors.New("Codex did not answer.")
	}
	session := result.thread
	if session == "" {
		session = task.Session
	}
	return agent.ChatResult{Session: session, Text: answer, Consumption: result.consumption}, nil
}

// ResumeCommand continues a conversation in a terminal, in Codex's read-only
// sandbox, at the same effort.
func (c Codex) ResumeCommand(session, effort string) []string {
	return []string{c.path, "resume", session, "--sandbox", "read-only", "-c", fmt.Sprintf("model_reasoning_effort=%q", effort)}
}

// stream runs codex exec with input on stdin and reads its JSON events.
func (c Codex) stream(ctx context.Context, dir string, args []string, input string, observer agent.Observer) (streamResult, error) {
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	started := time.Now()
	cmd := c.command(streamCtx, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return streamResult{}, err
	}
	if err := cmd.Start(); err != nil {
		return streamResult{}, fmt.Errorf("Could not start Codex: %w", err)
	}
	result, streamErr := readStream(stdout, dir, observer)
	if streamErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	result.consumption.DurationMS = time.Since(started).Milliseconds()
	if waitErr != nil || streamErr != nil || !result.completed {
		output := result.failure + "\n" + stderr.String()
		if sessionMissing(output) {
			return result, agent.ErrSessionNotFound
		}
		return result, explainFailure(output)
	}
	return result, nil
}

// sessionMissing reports that Codex couldn't find the conversation to resume.
func sessionMissing(output string) bool {
	detail := strings.ToLower(output)
	if !strings.Contains(detail, "not found") && !strings.Contains(detail, "no saved") && !strings.Contains(detail, "no rollout") {
		return false
	}
	return strings.Contains(detail, "session") || strings.Contains(detail, "thread") || strings.Contains(detail, "rollout") ||
		strings.Contains(detail, "conversation")
}

func explainFailure(output string) error {
	detail := strings.ToLower(output)
	switch {
	case strings.Contains(detail, "unexpected argument") || strings.Contains(detail, "unrecognized"):
		return errors.New("Unsupported Codex version. Update Codex.")
	case strings.Contains(detail, "usage limit") || strings.Contains(detail, "rate limit") || strings.Contains(detail, "429"):
		return errors.New("Codex usage limit reached.")
	case strings.Contains(detail, "login") || strings.Contains(detail, "unauthorized") || strings.Contains(detail, "401"):
		return errors.New("Codex is signed out. Run codex login in a terminal.")
	default:
		return errors.New("Codex did not complete the analysis.")
	}
}

// streamEvent is one line of codex exec --json.
type streamEvent struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Message  string `json:"message"`
	Error    *struct {
		Message string `json:"message"`
	} `json:"error"`
	Item *struct {
		Type    string `json:"type"`
		Command string `json:"command"`
		Text    string `json:"text"`
	} `json:"item"`
	// Usage counts the tokens of a turn, on turn.completed.
	Usage *struct {
		InputTokens       int64 `json:"input_tokens"`
		CachedInputTokens int64 `json:"cached_input_tokens"`
		OutputTokens      int64 `json:"output_tokens"`
	} `json:"usage"`
}

type streamResult struct {
	completed   bool
	thread      string
	lastMessage string
	// messages are every message of the assistant, for a conversation.
	messages []string
	// final are the messages since Codex last ran a command: its
	// conclusion, without the notes it made while reading.
	final   []string
	failure string
	// consumption adds up the turns, and the commands Codex ran.
	consumption agent.Consumption
}

func readStream(stdout io.Reader, dir string, observer agent.Observer) (streamResult, error) {
	reader := bufio.NewReaderSize(stdout, 64<<10)
	var result streamResult
	for {
		line, err := reader.ReadBytes('\n')
		var event streamEvent
		if len(bytes.TrimSpace(line)) > 0 && json.Unmarshal(line, &event) == nil {
			handle(event, dir, observer, &result)
		}
		if errors.Is(err, io.EOF) {
			return result, nil
		}
		if err != nil {
			return result, err
		}
	}
}

func handle(event streamEvent, dir string, observer agent.Observer, result *streamResult) {
	switch event.Type {
	case "thread.started":
		result.thread = event.ThreadID
		observer.Activity("Codex session started · inspecting sources")
	case "item.started":
		if event.Item != nil && event.Item.Type == "command_execution" {
			result.consumption.ToolCalls++
			result.final = nil
			if strings.Contains(event.Item.Command, "--obvizard-tools") {
				result.consumption.ObvizardToolCalls++
			}
			observer.Activity(describeCommand(event.Item.Command, dir))
		}
	case "item.completed":
		if event.Item != nil && event.Item.Type == "agent_message" {
			result.lastMessage = event.Item.Text
			if text := strings.TrimSpace(event.Item.Text); text != "" {
				if chat, ok := observer.(agent.ChatObserver); ok {
					if len(result.messages) > 0 {
						chat.Text("\n\n")
					}
					chat.Text(text)
				}
				result.messages = append(result.messages, text)
				result.final = append(result.final, text)
			}
		}
	case "turn.completed":
		result.completed = true
		// Codex counts cached tokens among the input tokens already.
		if u := event.Usage; u != nil {
			result.consumption.InputTokens += u.InputTokens
			result.consumption.CachedInputTokens += u.CachedInputTokens
			result.consumption.OutputTokens += u.OutputTokens
		}
	case "turn.failed":
		if event.Error != nil {
			result.failure += event.Error.Message + "\n"
		}
	case "error":
		result.failure += event.Message + "\n"
	}
}
