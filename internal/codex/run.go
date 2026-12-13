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
Inspect files only with read-only commands such as rg, grep, find, ls, cat, head, tail and sed -n.
Never run project code, tests, scripts, package managers or build tools.

`

func arguments(task agent.Task, schemaPath, outputPath string) []string {
	args := []string{
		"exec", "--json", "--ephemeral", "--ignore-user-config", "--ignore-rules", "--skip-git-repo-check",
		"--sandbox", "read-only", "--cd", task.Dir, "--color", "never",
		"--output-schema", schemaPath, "--output-last-message", outputPath,
		"-c", `approval_policy="never"`,
		"-c", fmt.Sprintf("model_reasoning_effort=%q", task.Effort),
		"-c", `web_search="disabled"`,
		"-c", "project_doc_max_bytes=0",
	}
	for _, feature := range disabledFeatures {
		args = append(args, "-c", "features."+feature+"=false")
	}
	// The prompt is read from stdin.
	return append(args, "-")
}

// Run executes Codex read-only and returns its structured answer.
func (c Codex) Run(ctx context.Context, task agent.Task, observer agent.Observer) (json.RawMessage, error) {
	rules, err := os.ReadFile(task.PromptPath)
	if err != nil {
		return nil, fmt.Errorf("Could not read the review instructions: %w", err)
	}
	// The schema and the answer stay outside the folder Codex reads.
	scratch, err := os.MkdirTemp("", "obvizard-codex-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	schemaPath := filepath.Join(scratch, "schema.json")
	outputPath := filepath.Join(scratch, "answer.json")
	if err := os.WriteFile(schemaPath, task.Schema, 0o600); err != nil {
		return nil, err
	}

	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := c.command(streamCtx, arguments(task, schemaPath, outputPath)...)
	cmd.Dir = task.Dir
	cmd.Stdin = strings.NewReader(readOnlyRules + string(rules) + "\n\n" + task.Input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("Could not start Codex: %w", err)
	}
	result, streamErr := readStream(stdout, task.Dir, observer)
	if streamErr != nil {
		cancel()
	}
	if waitErr := cmd.Wait(); waitErr != nil || streamErr != nil || !result.completed {
		return nil, explainFailure(result.failure + "\n" + stderr.String())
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
		return nil, errors.New("Codex did not return a structured report.")
	}
	return answer, nil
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
	Type    string `json:"type"`
	Message string `json:"message"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"`
	Item *struct {
		Type    string `json:"type"`
		Command string `json:"command"`
		Text    string `json:"text"`
	} `json:"item"`
}

type streamResult struct {
	completed   bool
	lastMessage string
	failure     string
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
		observer.Activity("Codex session started · inspecting sources")
	case "item.started":
		if event.Item != nil && event.Item.Type == "command_execution" {
			observer.Activity(describeCommand(event.Item.Command, dir))
		}
	case "item.completed":
		if event.Item != nil && event.Item.Type == "agent_message" {
			result.lastMessage = event.Item.Text
		}
	case "turn.completed":
		result.completed = true
	case "turn.failed":
		if event.Error != nil {
			result.failure += event.Error.Message + "\n"
		}
	case "error":
		result.failure += event.Message + "\n"
	}
}
