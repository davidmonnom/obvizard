package claude

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"obvizard/internal/agent"
	"obvizard/internal/sandbox"
)

// readOnlyTools are the only tools Claude Code gets, here and in a terminal.
const readOnlyTools = "Read,Glob,Grep"

// restrictedArguments run Claude Code without input from the user's settings,
// MCP servers, hooks or commands, and with the read-only tools only.
func restrictedArguments() []string {
	return []string{
		"-p", "--restricted", "--safe-mode", "--permission-mode", "dontAsk",
		"--tools", readOnlyTools, "--disallowedTools", "mcp__*",
		"--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`,
		"--settings", `{"disableAllHooks":true,"disableClaudeAiConnectors":true}`,
		"--no-chrome", "--disable-slash-commands",
		"--output-format", "stream-json", "--verbose",
	}
}

// conversation says how a run keeps its conversation: the arguments to pass
// and the only folder it may write, its transcript folder.
type conversation struct {
	session   string
	folder    string
	arguments []string
}

// writable is what the sandbox lets the run write.
func (c conversation) writable() []string {
	if c.folder == "" {
		return nil
	}
	return []string{c.folder}
}

// ephemeral keeps nothing.
func ephemeral() conversation {
	return conversation{arguments: []string{"--no-session-persistence"}}
}

// startConversation keeps a new conversation, under an ID chosen here so it
// is known even if the run fails.
func startConversation(dir string) (conversation, error) {
	folder, err := prepareTranscriptFolder(dir)
	if err != nil {
		return conversation{}, err
	}
	session := newSession()
	return conversation{session: session, folder: folder, arguments: []string{"--session-id", session}}, nil
}

// resumeConversation continues session, if Claude Code still has it.
func resumeConversation(dir, session string) (conversation, error) {
	if !validSession(session) {
		return conversation{}, agent.ErrSessionNotFound
	}
	folder, err := prepareTranscriptFolder(dir)
	if err != nil {
		return conversation{}, err
	}
	if !hasTranscript(folder, session) {
		return conversation{}, agent.ErrSessionNotFound
	}
	return conversation{session: session, folder: folder, arguments: []string{"--resume", session}}, nil
}

// saved returns the session if Claude Code really kept it, or "".
func (c conversation) saved(reported string) string {
	if c.folder == "" {
		return ""
	}
	session := c.session
	if validSession(reported) {
		session = reported
	}
	if !hasTranscript(c.folder, session) {
		return ""
	}
	return session
}

// Run executes Claude Code read-only and returns its structured output.
func (c Claude) Run(ctx context.Context, task agent.Task, observer agent.Observer) (agent.Result, error) {
	kept := ephemeral()
	if task.Persist {
		var err error
		if kept, err = startConversation(task.Dir); err != nil {
			return agent.Result{}, err
		}
	}
	args := append(restrictedArguments(),
		"--json-schema", string(task.Schema), "--effort", task.Effort, "--max-turns", strconv.Itoa(task.MaxTurns),
		"--append-system-prompt-file", task.PromptPath,
	)
	result, err := c.stream(ctx, task.Dir, kept.writable(), append(args, kept.arguments...), task.Input, observer)
	if err != nil {
		return agent.Result{}, err
	}
	if len(result.Structured) == 0 || string(result.Structured) == "null" {
		return agent.Result{}, errors.New("Claude Code did not return a structured report.")
	}
	// A review that can't be continued is still a review: its conversation
	// will be started again from the report.
	return agent.Result{Output: result.Structured, Session: kept.saved(result.SessionID)}, nil
}

// Chat answers a message, continuing task.Session or starting a new
// conversation. The answer streams to observer as it is written.
func (c Claude) Chat(ctx context.Context, task agent.ChatTask, observer agent.ChatObserver) (agent.ChatResult, error) {
	var kept conversation
	var err error
	if task.Session != "" {
		kept, err = resumeConversation(task.Dir, task.Session)
	} else {
		kept, err = startConversation(task.Dir)
	}
	if err != nil {
		return agent.ChatResult{}, err
	}
	args := append(restrictedArguments(),
		"--include-partial-messages", "--effort", task.Effort, "--max-turns", strconv.Itoa(task.MaxTurns),
		"--append-system-prompt-file", task.PromptPath,
	)
	result, err := c.stream(ctx, task.Dir, kept.writable(), append(args, kept.arguments...), task.Message, observer)
	if err != nil {
		return agent.ChatResult{}, err
	}
	answer := strings.TrimSpace(result.Answer)
	if answer == "" {
		answer = strings.TrimSpace(result.Result)
	}
	if answer == "" {
		return agent.ChatResult{}, errors.New("Claude Code did not answer.")
	}
	return agent.ChatResult{Session: kept.saved(result.SessionID), Text: answer}, nil
}

// ResumeCommand continues a conversation in a terminal, with the same
// read-only tools and effort.
func (c Claude) ResumeCommand(session, effort string) []string {
	return []string{c.binary, "--resume", session, "--tools", readOnlyTools, "--effort", effort}
}

// stream runs Claude Code with input on stdin and reads its stream-json output.
func (c Claude) stream(ctx context.Context, dir string, writable, args []string, input string, observer agent.Observer) (streamResult, error) {
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := c.command(streamCtx, writable, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return streamResult{}, err
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, ErrSandbox) {
			return streamResult{}, ErrSandbox
		}
		return streamResult{}, fmt.Errorf("Could not start Claude Code: %w", err)
	}
	result, streamErr := readStream(stdout, dir, observer)
	if streamErr != nil {
		cancel()
	}
	if waitErr := cmd.Wait(); waitErr != nil || streamErr != nil || result.IsError {
		output := result.Result + "\n" + strings.Join(result.Errors, "\n") + "\n" + stderr.String()
		if strings.Contains(output, "No conversation found") {
			return result, agent.ErrSessionNotFound
		}
		return result, explainFailure(output)
	}
	return result, nil
}

func explainFailure(output string) error {
	detail := strings.ToLower(output)
	switch {
	case sandbox.Failed(detail):
		return ErrSandbox
	case strings.Contains(detail, "login") || strings.Contains(detail, "authenticated"):
		return errors.New("Claude Code is signed out. Run claude auth login in a terminal.")
	case strings.Contains(detail, "rate limit") || strings.Contains(detail, "usage limit") || strings.Contains(detail, "hit your limit"):
		return errors.New("Claude Code usage limit reached.")
	case strings.Contains(detail, "unknown option"):
		return errors.New("Unsupported Claude Code version. Update the CLI.")
	case strings.Contains(detail, "max turns") || strings.Contains(detail, "max_turns"):
		return errors.New("Claude Code stopped before finishing. Ask a narrower question.")
	default:
		return errors.New("Claude Code did not complete the analysis.")
	}
}

// streamEvent is one line of Claude Code's stream-json output.
type streamEvent struct {
	Type       string          `json:"type"`
	Subtype    string          `json:"subtype"`
	IsError    bool            `json:"is_error"`
	Result     string          `json:"result"`
	Errors     []string        `json:"errors"`
	SessionID  string          `json:"session_id"`
	RateLimit  *rateLimit      `json:"rate_limit_info"`
	Structured json.RawMessage `json:"structured_output"`
	Message    struct {
		Content []struct {
			Type  string `json:"type"`
			Name  string `json:"name"`
			Text  string `json:"text"`
			Input struct {
				File    string `json:"file_path"`
				Path    string `json:"path"`
				Pattern string `json:"pattern"`
			} `json:"input"`
		} `json:"content"`
	} `json:"message"`
	// Event is a piece of a message being written, with --include-partial-messages.
	Event *struct {
		Type  string `json:"type"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
	} `json:"event"`
}

// streamResult is the result event, with the text the assistant wrote.
type streamResult struct {
	streamEvent
	// Answer is every text block of the assistant, separated by a blank line.
	Answer string
}

// textStream sends the answer to a chat observer as it is written, with a
// blank line between blocks, so it reads as the final answer will.
type textStream struct {
	observer  agent.ChatObserver
	started   bool
	nextBlock bool
}

func (t *textStream) block() { t.nextBlock = true }

func (t *textStream) write(delta string) {
	if t.observer == nil || delta == "" {
		return
	}
	if t.started && t.nextBlock {
		t.observer.Text("\n\n")
	}
	t.started, t.nextBlock = true, false
	t.observer.Text(delta)
}

func readStream(stdout io.Reader, dir string, observer agent.Observer) (streamResult, error) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 32<<10), 8<<20)
	var result streamResult
	var answer []string
	text := &textStream{}
	text.observer, _ = observer.(agent.ChatObserver)
	for scanner.Scan() {
		var event streamEvent
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			continue
		}
		switch event.Type {
		case "result":
			result.streamEvent = event
		case "rate_limit_event":
			if event.RateLimit != nil {
				if usage := event.RateLimit.usage(); usage.FiveHour != nil || usage.SevenDay != nil {
					observer.Usage(usage)
				}
			}
		case "system":
			switch event.Subtype {
			case "init":
				observer.Activity("Claude Code session started · inspecting sources")
			case "api_retry":
				observer.Activity("Claude Code is retrying its connection")
			}
		case "stream_event":
			if event.Event == nil {
				continue
			}
			switch event.Event.Type {
			case "content_block_start", "message_start":
				text.block()
			case "content_block_delta":
				if event.Event.Delta.Type == "text_delta" {
					text.write(event.Event.Delta.Text)
				}
			}
		case "assistant":
			for _, block := range event.Message.Content {
				switch block.Type {
				case "text":
					if strings.TrimSpace(block.Text) != "" {
						answer = append(answer, strings.TrimSpace(block.Text))
					}
				case "tool_use":
					if message := describeTool(block.Name, block.Input.File, block.Input.Path, block.Input.Pattern, dir); message != "" {
						observer.Activity(message)
					}
				}
			}
		}
	}
	result.Answer = strings.Join(answer, "\n\n")
	if err := scanner.Err(); err != nil {
		return result, err
	}
	if result.Type == "" {
		return result, errors.New("Missing Claude Code result.")
	}
	return result, nil
}

// describeTool turns a tool call into an activity line: "Read · path" or
// "Search sources · pattern in path". The frontend parses this format.
func describeTool(name, file, path, pattern, dir string) string {
	var action, target string
	switch name {
	case "Read":
		action, target = "Read", file
	case "Glob", "Grep":
		action, target = "Search sources", path
	default:
		return ""
	}
	display := agent.RelativePath(dir, target)
	if pattern := agent.ShortLine(pattern); name != "Read" && pattern != "" {
		action += " · " + pattern
		if display != "" {
			action += " in " + display
		}
	} else if display != "" {
		action += " · " + display
	}
	return action
}
