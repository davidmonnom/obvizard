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
	"os"
)

// Kind names an assistant in settings.
type Kind string

const (
	KindClaude Kind = "claude"
	KindCodex  Kind = "codex"
)

// Task is one non-interactive run.
type Task struct {
	// Dir is the analysis folder the assistant reads from.
	Dir string
	// PromptPath is a file with the rules and the user's guidelines.
	PromptPath string
	// Schema is the JSON schema the final answer must follow.
	Schema []byte
	// Effort is low, medium or high.
	Effort string
	// MaxTurns bounds the run, for assistants that support it.
	MaxTurns int
	// Input is the request itself.
	Input string
}

// Observer receives what the assistant does while it runs.
type Observer interface {
	// Activity reports a step, such as "Read · path" or "Search sources · pattern".
	Activity(message string)
	// Usage reports how much of the plan's rate limits is used.
	Usage(Usage)
}

// Agent is a coding assistant.
type Agent interface {
	// Name is how the user knows it, such as "Claude Code".
	Name() string
	// CheckLogin fails when the assistant has no signed-in session.
	CheckLogin(ctx context.Context) error
	// Run performs a task and returns its JSON answer.
	Run(ctx context.Context, task Task, observer Observer) (json.RawMessage, error)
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

// Environment is the minimal environment given to an assistant, plus the
// extra variables it names. Tokens such as GH_TOKEN, GITHUB_TOKEN,
// ANTHROPIC_API_KEY and OPENAI_API_KEY are deliberately left out: the
// assistants use the session the user signed in with.
func Environment(extra ...string) []string {
	var env []string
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
