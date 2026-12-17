package claude

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"obvizard/internal/agent"
	"obvizard/internal/sandbox"
)

// readOnlyTools are the only tools Claude Code gets, here and in a terminal.
const readOnlyTools = "Read,Glob,Grep"

// ReadOnlyTools names the tools of its own Claude Code gets.
func ReadOnlyTools() []string { return strings.Split(readOnlyTools, ",") }

// restrictedArguments run Claude Code without input from the user's settings,
// MCP servers, hooks or commands, and with the read-only tools only, plus
// Obvizard's own tools when there are some.
//
// Safe mode also leaves out the MCP servers given on the command line, so a
// run with Obvizard's tools does without it. What safe mode would turn off
// stays off: --restricted reads only managed settings and --settings, hooks
// are disabled there, --tools keeps the Skill and Agent tools out,
// --disable-slash-commands the commands, and Environment CLAUDE.md files and
// auto memory.
func restrictedArguments(tools *agent.Tools) []string {
	args := []string{
		"-p", "--restricted", "--permission-mode", "dontAsk", "--tools", readOnlyTools, "--strict-mcp-config",
	}
	if config, ok := mcpConfig(tools); ok {
		// dontAsk denies what isn't allowed: the tools of this one server are.
		args = append(args, "--mcp-config", config, "--allowedTools", "mcp__"+tools.Name+"__*")
	} else {
		args = append(args, "--safe-mode", "--disallowedTools", "mcp__*", "--mcp-config", `{"mcpServers":{}}`)
	}
	return append(args,
		"--settings", `{"disableAllHooks":true,"disableClaudeAiConnectors":true}`,
		"--no-chrome", "--disable-slash-commands",
		"--output-format", "stream-json", "--verbose",
	)
}

// mcpConfig is the --mcp-config value that starts Obvizard's tool server. The
// server runs inside the sandbox, as a process Claude Code starts.
func mcpConfig(tools *agent.Tools) (string, bool) {
	if tools == nil || len(tools.Server) == 0 || !validServerName(tools.Name) {
		return "", false
	}
	server := map[string]any{"type": "stdio", "command": tools.Server[0], "args": tools.Server[1:]}
	config, err := json.Marshal(map[string]any{"mcpServers": map[string]any{tools.Name: server}})
	if err != nil {
		return "", false
	}
	return string(config), true
}

// validServerName keeps the name usable in a permission rule as is.
func validServerName(name string) bool {
	return name != "" && !strings.Contains(name, "__") && strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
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
	args := append(restrictedArguments(task.Tools),
		"--json-schema", string(task.Schema), "--effort", task.Effort, "--max-turns", strconv.Itoa(task.MaxTurns),
		"--append-system-prompt-file", task.PromptPath,
	)
	result, err := c.stream(ctx, task.Dir, kept.writable(), append(args, kept.arguments...), task.Input, observer)
	if errors.Is(err, errStepLimit) {
		return agent.Result{}, fmt.Errorf("Claude Code used the %d steps a check allows before it finished: there is too much to read at once."+
			" Check the pull requests one at a time, or choose a lighter level.", task.MaxTurns)
	}
	if err != nil {
		return agent.Result{}, err
	}
	if len(result.Structured) == 0 || string(result.Structured) == "null" {
		return agent.Result{}, errors.New("Claude Code did not return a structured report.")
	}
	// A review that can't be continued is still a review: its conversation
	// will be started again from the report.
	// A review starts its conversation, so the cost estimate is its own.
	// The review as the assistant wrote it once it had read the code or,
	// when it wrote nothing then, whatever it wrote.
	text := strings.TrimSpace(result.Final)
	if text == "" {
		text = strings.TrimSpace(result.Answer)
	}
	if text == "" {
		text = strings.TrimSpace(result.Result)
	}
	return agent.Result{Output: result.Structured, Text: text, Session: kept.saved(result.SessionID), Consumption: result.consumption(true)}, nil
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
	args := append(restrictedArguments(task.Tools),
		"--include-partial-messages", "--effort", task.Effort, "--max-turns", strconv.Itoa(task.MaxTurns),
		"--append-system-prompt-file", task.PromptPath,
	)
	result, err := c.stream(ctx, task.Dir, kept.writable(), append(args, kept.arguments...), task.Message, observer)
	if errors.Is(err, errStepLimit) {
		return agent.ChatResult{}, errors.New("Claude Code stopped before finishing. Ask a narrower question.")
	}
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
	// A continued conversation reports the cost of all of it: it is left out.
	return agent.ChatResult{Session: kept.saved(result.SessionID), Text: answer, Consumption: result.consumption(task.Session == "")}, nil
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
	started := time.Now()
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
	waitErr := cmd.Wait()
	result.duration = time.Since(started)
	if waitErr != nil || streamErr != nil || result.IsError {
		output := result.Result + "\n" + strings.Join(result.Errors, "\n") + "\n" + stderr.String()
		if strings.Contains(output, "No conversation found") {
			return result, agent.ErrSessionNotFound
		}
		// The message for the person is short: what Claude Code itself
		// reported goes to the technical log, so a failure is never mute.
		if detail := failureDetail(result, stderr.String(), waitErr, streamErr); detail != "" && ctx.Err() == nil {
			observer.Activity(detail)
		}
		return result, explainFailure(result.Subtype, output)
	}
	return result, nil
}

// errStepLimit says the run used every turn it was allowed.
var errStepLimit = errors.New("Claude Code stopped before finishing.")

// The subtypes of a result that is not a success. A failed result has no
// text: the subtype and its errors are all that says why.
const (
	subtypeMaxTurns         = "error_max_turns"
	subtypeStructuredOutput = "error_max_structured_output_retries"
)

// detailLimit bounds what a failure adds to the technical log, in characters.
const detailLimit = 400

// failureDetail is what Claude Code reported when it stopped, on one line:
// the kind of failure, how far it got and its own error message. These are
// the program's diagnostics, never what the assistant wrote about the code.
func failureDetail(result streamResult, stderr string, waitErr, streamErr error) string {
	parts := []string{"Claude Code stopped"}
	if result.Subtype != "" && result.Subtype != "success" {
		parts = append(parts, result.Subtype)
	}
	if result.NumTurns > 0 {
		parts = append(parts, fmt.Sprintf("after %d turns", result.NumTurns))
	}
	reported := append(slices.Clone(result.Errors), result.Result, lastLine(stderr))
	if streamErr != nil {
		reported = append(reported, "unreadable output: "+streamErr.Error())
	}
	if waitErr != nil {
		reported = append(reported, waitErr.Error())
	}
	for _, text := range reported {
		if text = strings.Join(strings.Fields(text), " "); text != "" {
			if cut := []rune(text); len(cut) > detailLimit {
				text = string(cut[:detailLimit]) + "…"
			}
			parts = append(parts, text)
			break
		}
	}
	if len(parts) == 1 {
		return ""
	}
	return strings.Join(parts, " · ")
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return lines[len(lines)-1]
}

func explainFailure(subtype, output string) error {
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
	case subtype == subtypeMaxTurns || strings.Contains(detail, "max turns") || strings.Contains(detail, "max_turns"):
		return errStepLimit
	case strings.Contains(detail, "prompt is too long") || strings.Contains(detail, "context length") || strings.Contains(detail, "context window"):
		return errors.New("There is too much to read at once for Claude Code. Check the pull requests one at a time, or choose a lighter level.")
	case subtype == subtypeStructuredOutput:
		return errors.New("Claude Code read the code but could not write its report in the expected form. Try again.")
	case strings.Contains(detail, "overloaded") || strings.Contains(detail, "api error"):
		return errors.New("Claude Code could not reach its provider. Try again in a moment. The technical log says what it reported.")
	default:
		return errors.New("Claude Code did not complete the analysis. The technical log says what it reported.")
	}
}

// streamEvent is one line of Claude Code's stream-json output.
type streamEvent struct {
	Type      string     `json:"type"`
	Subtype   string     `json:"subtype"`
	IsError   bool       `json:"is_error"`
	Result    string     `json:"result"`
	Errors    []string   `json:"errors"`
	SessionID string     `json:"session_id"`
	RateLimit *rateLimit `json:"rate_limit_info"`
	// Usage, TotalCostUSD and NumTurns sum up the run, on the result.
	Usage        *resultUsage    `json:"usage"`
	TotalCostUSD float64         `json:"total_cost_usd"`
	NumTurns     int             `json:"num_turns"`
	Structured   json.RawMessage `json:"structured_output"`
	Message      struct {
		Content []struct {
			Type  string         `json:"type"`
			Name  string         `json:"name"`
			Text  string         `json:"text"`
			Input map[string]any `json:"input"`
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
	// Final is what the assistant wrote after it last read or searched the
	// code: its conclusion, without the notes it made while reading.
	Final string
	// toolCalls counts the tools Claude called, and obvizardCalls those of
	// Obvizard's server; duration is how long the run took.
	toolCalls, obvizardCalls int
	duration                 time.Duration
}

// resultUsage is the token count of a run, on its result event.
type resultUsage struct {
	InputTokens              int64 `json:"input_tokens"`
	CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
	OutputTokens             int64 `json:"output_tokens"`
}

// consumption is what the run used. Claude Code reports input tokens apart
// from those read from or written to the cache: they are added together.
func (r streamResult) consumption(withCost bool) agent.Consumption {
	c := agent.Consumption{
		Turns: r.NumTurns, DurationMS: r.duration.Milliseconds(),
		ToolCalls: r.toolCalls, ObvizardToolCalls: r.obvizardCalls,
	}
	if u := r.Usage; u != nil {
		c.InputTokens = u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens
		c.CachedInputTokens, c.CacheWriteTokens, c.OutputTokens = u.CacheReadInputTokens, u.CacheCreationInputTokens, u.OutputTokens
	}
	if withCost {
		c.CostUSD = r.TotalCostUSD
	}
	return c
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
	var answer, final []string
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
						final = append(final, strings.TrimSpace(block.Text))
					}
				case "tool_use":
					// What came before a look at the code was a note on the way.
					if readsCode(block.Name) {
						final = nil
					}
					result.toolCalls++
					if strings.HasPrefix(block.Name, "mcp__") {
						result.obvizardCalls++
					}
					if message := describeTool(block.Name, block.Input, dir); message != "" {
						observer.Activity(message)
					}
				}
			}
		}
	}
	result.Answer = strings.Join(answer, "\n\n")
	result.Final = strings.Join(final, "\n\n")
	if err := scanner.Err(); err != nil {
		return result, err
	}
	if result.Type == "" {
		return result, errors.New("Missing Claude Code result.")
	}
	return result, nil
}

// readsCode reports the tools the assistant reads and searches the code
// with: its own read-only ones and Obvizard's. The tool it returns its
// structured output with isn't one.
func readsCode(tool string) bool {
	return strings.HasPrefix(tool, "mcp__") || strings.Contains(","+readOnlyTools+",", ","+tool+",")
}

// describeTool turns a tool call into an activity line: "Read · path" or
// "Search sources · pattern in path". The frontend parses this format.
func describeTool(name string, input map[string]any, dir string) string {
	text := func(key string) string {
		s, _ := input[key].(string)
		return s
	}
	file, path, pattern := text("file_path"), text("path"), text("pattern")
	if _, tool, ok := strings.Cut(name, "__"); ok && strings.HasPrefix(name, "mcp__") {
		// mcp__<server>__<tool>: only Obvizard's server is ever connected.
		if _, tool, ok = strings.Cut(tool, "__"); ok {
			return agent.ToolActivity(tool, input)
		}
	}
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
