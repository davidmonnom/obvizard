// Package agent describes the coding assistants Obvizard can ask to read
// a pull request: Claude Code and Codex.
//
// An assistant only reads the analysis folder. Each implementation is
// responsible for running its CLI so that nothing it does can change files,
// reach the network from a command, or see the user's tokens.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
)

// Kind names an assistant in settings.
type Kind string

const (
	KindClaude Kind = "claude"
	KindCodex  Kind = "codex"
)

// ValidEffort reports whether s is an effort the assistants accept: low,
// medium or high.
func ValidEffort(s string) bool {
	return s == "low" || s == "medium" || s == "high"
}

// Task is one non-interactive run.
type Task struct {
	// Dir is the analysis folder the assistant reads from.
	Dir string
	// PromptPath is a file with the rules and the user's guidelines.
	PromptPath string
	// Schema is the JSON schema the final answer must follow.
	Schema []byte
	// Effort is low, medium or high (ValidEffort).
	Effort string
	// MaxTurns bounds the run, for assistants that support it.
	MaxTurns int
	// Input is the request itself.
	Input string
	// Persist keeps the conversation, so it can be continued with Chat.
	// Otherwise nothing of it is saved.
	Persist bool
	// Tools are read-only tools Obvizard serves about the check, or nil.
	Tools *Tools
}

// Tools are read-only tools Obvizard serves about a check: Claude Code
// starts Server and speaks MCP to it, Codex runs Call from its shell.
type Tools struct {
	// Name names the server: its tools are mcp__<Name>__<tool> in Claude Code.
	Name string
	// Server starts the MCP server, on stdin and stdout.
	Server []string
	// Call runs one tool when followed by its name and its arguments as a
	// JSON object, and prints the answer.
	Call []string
	// Names are the tools offered, and Catalog describes each with its arguments.
	Names   []string
	Catalog string
}

// Result is the answer of a run.
type Result struct {
	// Output is the JSON answer.
	Output json.RawMessage
	// Text is what the assistant wrote in its own words while it worked,
	// every message in order with a blank line between them. It is "" when
	// the assistant wrote nothing besides Output.
	Text string
	// Session names the saved conversation, or is "" when none was saved.
	Session string
	// Consumption is what the run used.
	Consumption Consumption
}

// Consumption is what one run of an assistant used, as it reported it. A
// figure the assistant doesn't report stays zero.
type Consumption struct {
	// InputTokens counts every token read, those read from the prompt cache
	// and those written to it included.
	InputTokens int64 `json:"inputTokens"`
	// CachedInputTokens are the input tokens read from the prompt cache, and
	// CacheWriteTokens those written to it, which Claude Code reports apart.
	CachedInputTokens int64 `json:"cachedInputTokens,omitempty"`
	CacheWriteTokens  int64 `json:"cacheWriteTokens,omitempty"`
	OutputTokens      int64 `json:"outputTokens"`
	// Turns are the requests to the model, as Claude Code counts them.
	Turns int `json:"turns,omitempty"`
	// DurationMS is how long the run took, in milliseconds.
	DurationMS int64 `json:"durationMs"`
	// ToolCalls counts every tool call, and ObvizardToolCalls those to
	// Obvizard's own tools.
	ToolCalls         int `json:"toolCalls,omitempty"`
	ObvizardToolCalls int `json:"obvizardToolCalls,omitempty"`
	// CostUSD is Claude Code's own estimate, at list prices, which a
	// subscription doesn't charge: zero when unknown.
	CostUSD float64 `json:"costUsd,omitempty"`
}

// Plus adds two runs together.
func (c Consumption) Plus(o Consumption) Consumption {
	return Consumption{
		InputTokens: c.InputTokens + o.InputTokens, CachedInputTokens: c.CachedInputTokens + o.CachedInputTokens,
		CacheWriteTokens: c.CacheWriteTokens + o.CacheWriteTokens, OutputTokens: c.OutputTokens + o.OutputTokens,
		Turns: c.Turns + o.Turns, DurationMS: c.DurationMS + o.DurationMS,
		ToolCalls: c.ToolCalls + o.ToolCalls, ObvizardToolCalls: c.ObvizardToolCalls + o.ObvizardToolCalls,
		CostUSD: c.CostUSD + o.CostUSD,
	}
}

// ChatTask is one message sent in a conversation about a check.
type ChatTask struct {
	// Dir is the analysis folder of the check, at the same path as when the
	// conversation started.
	Dir string
	// PromptPath is a file with the rules for the conversation.
	PromptPath string
	// Session is the conversation to continue, or "" to start a new one.
	Session string
	// Message is what the user wrote, or for a new conversation, the context
	// it needs followed by that.
	Message  string
	Effort   string
	MaxTurns int
	// Tools are read-only tools Obvizard serves about the check, or nil.
	Tools *Tools
}

// ChatResult is the assistant's answer to a message.
type ChatResult struct {
	// Session is the conversation the answer belongs to, to continue next time.
	Session string
	// Text is the whole answer, in Markdown.
	Text string
	// Consumption is what the answer used. Claude Code's cost estimate is
	// left out when the conversation was continued: it counts the whole
	// conversation then.
	Consumption Consumption
}

// ErrSessionNotFound reports that a saved conversation can't be continued,
// because the assistant no longer has it. A new conversation can replace it.
var ErrSessionNotFound = errors.New("The assistant no longer has this conversation.")

// Observer receives what the assistant does while it runs.
type Observer interface {
	// Activity reports a step, such as "Read · path" or "Search sources · pattern".
	Activity(message string)
	// Usage reports how much of the plan's rate limits is used.
	Usage(Usage)
}

// ChatObserver also receives the answer while it is written.
type ChatObserver interface {
	Observer
	// Text adds to the answer.
	Text(delta string)
}

// Agent is a coding assistant.
type Agent interface {
	// Name is how the user knows it, such as "Claude Code".
	Name() string
	// CheckLogin fails when the assistant has no signed-in session.
	CheckLogin(ctx context.Context) error
	// Run performs a task and returns its JSON answer.
	Run(ctx context.Context, task Task, observer Observer) (Result, error)
	// Chat answers a message in a conversation, still read-only. It returns
	// ErrSessionNotFound when task.Session can't be continued.
	Chat(ctx context.Context, task ChatTask, observer ChatObserver) (ChatResult, error)
	// ResumeCommand is the command that continues a conversation in a
	// terminal, at the given effort, started from the analysis folder.
	ResumeCommand(session, effort string) []string
}

// Usage is how much of a plan's rate limits has been used.
type Usage struct {
	FiveHour *UsageWindow `json:"fiveHour,omitempty"`
	SevenDay *UsageWindow `json:"sevenDay,omitempty"`
}

// UsageWindow is one rate-limit window. ResetsAt is in Unix seconds.
type UsageWindow struct {
	Percent  *float64 `json:"percent,omitempty"`
	ResetsAt int64    `json:"resetsAt,omitempty"`
	Status   string   `json:"status,omitempty"`
}

// gitEnvironment lets an assistant read the history of a worktree with Git
// in its read-only sandbox: commands such as git status don't try to refresh
// the index, and the user's Git configuration, with its pager, aliases or
// credential helpers, is left out.
var gitEnvironment = []string{
	"GIT_OPTIONAL_LOCKS=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
	"GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat",
}

// Environment is the minimal environment given to an assistant, plus the
// extra variables it names. Tokens such as GH_TOKEN, GITHUB_TOKEN,
// ANTHROPIC_API_KEY and OPENAI_API_KEY are deliberately left out: the
// assistants use the session the user signed in with.
func Environment(extra ...string) []string {
	env := append([]string(nil), gitEnvironment...)
	for _, name := range append([]string{
		"HOME", "PATH", "USER", "LOGNAME", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS",
	}, extra...) {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}
