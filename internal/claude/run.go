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

// Run executes Claude Code read-only and returns its structured output.
func (c Claude) Run(ctx context.Context, task agent.Task, observer agent.Observer) (json.RawMessage, error) {
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := c.command(streamCtx,
		"-p", "--restricted", "--safe-mode", "--permission-mode", "dontAsk",
		"--tools", "Read,Glob,Grep", "--disallowedTools", "mcp__*",
		"--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`,
		"--settings", `{"disableAllHooks":true,"disableClaudeAiConnectors":true}`,
		"--no-chrome", "--disable-slash-commands", "--no-session-persistence",
		"--output-format", "stream-json", "--verbose",
		"--json-schema", string(task.Schema), "--effort", task.Effort, "--max-turns", strconv.Itoa(task.MaxTurns),
		"--append-system-prompt-file", task.PromptPath,
	)
	cmd.Dir = task.Dir
	cmd.Stdin = strings.NewReader(task.Input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, ErrSandbox) {
			return nil, ErrSandbox
		}
		return nil, fmt.Errorf("Could not start Claude Code: %w", err)
	}
	result, streamErr := readStream(stdout, task.Dir, observer)
	if streamErr != nil {
		cancel()
	}
	if waitErr := cmd.Wait(); waitErr != nil || streamErr != nil || result.IsError {
		return nil, explainFailure(result.Result + "\n" + stderr.String())
	}
	if len(result.Structured) == 0 || string(result.Structured) == "null" {
		return nil, errors.New("Claude Code did not return a structured report.")
	}
	return result.Structured, nil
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
	RateLimit  *rateLimit      `json:"rate_limit_info"`
	Structured json.RawMessage `json:"structured_output"`
	Message    struct {
		Content []struct {
			Type  string `json:"type"`
			Name  string `json:"name"`
			Input struct {
				File    string `json:"file_path"`
				Path    string `json:"path"`
				Pattern string `json:"pattern"`
			} `json:"input"`
		} `json:"content"`
	} `json:"message"`
}

func readStream(stdout io.Reader, dir string, observer agent.Observer) (streamEvent, error) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 32<<10), 8<<20)
	var result streamEvent
	for scanner.Scan() {
		var event streamEvent
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			continue
		}
		switch event.Type {
		case "result":
			result = event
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
		case "assistant":
			for _, tool := range event.Message.Content {
				if tool.Type != "tool_use" {
					continue
				}
				if message := describeTool(tool.Name, tool.Input.File, tool.Input.Path, tool.Input.Pattern, dir); message != "" {
					observer.Activity(message)
				}
			}
		}
	}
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
