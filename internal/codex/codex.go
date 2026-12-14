// Package codex runs the OpenAI Codex CLI read-only.
//
// Codex reads files by running shell commands. Every command runs in Codex's
// own sandbox (Seatbelt on macOS, its Linux sandbox elsewhere) in read-only
// mode, which also blocks the network. The run ignores the user's Codex configuration (plugins, MCP servers, notify
// hooks), project rules and AGENTS.md files, turns off the tools that act
// outside the sandbox, and gets a minimal environment without GitHub or
// OpenAI tokens. Codex keeps the session of a review, so it can be continued.
package codex

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"obvizard/internal/agent"
	"obvizard/internal/userpath"
)

// Codex is the Codex CLI as an assistant.
type Codex struct {
	path string
}

// New runs the Codex executable at path.
func New(path string) Codex { return Codex{path: path} }

// Name implements agent.Agent.
func (Codex) Name() string { return "Codex" }

func (c Codex) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.path, args...)
	cmd.Env = Environment()
	return cmd
}

// Environment is the minimal environment given to Codex, without tokens.
func Environment() []string {
	return agent.Environment("CODEX_HOME")
}

// Resolve finds the Codex executable: the given path, codex on PATH, or a
// usual install location, including the copy bundled with the ChatGPT app.
func Resolve(path string) (string, error) {
	path = userpath.Expand(path)
	if path == "" {
		path = defaultExecutable()
	}
	if path == "" {
		return "", errors.New("Codex wasn't found on this computer. Install it, or enter the path to the codex program.")
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("Enter the absolute path to the Codex executable.")
	}
	if _, err := exec.LookPath(path); err != nil {
		return "", errors.New("The Codex executable was not found or cannot be run.")
	}
	return path, nil
}

func defaultExecutable() string {
	if path, err := exec.LookPath("codex"); err == nil {
		return path
	}
	candidates := []string{
		"/opt/homebrew/bin/codex",
		"/usr/local/bin/codex",
		"/usr/bin/codex",
		"/home/linuxbrew/.linuxbrew/bin/codex",
		"/Applications/ChatGPT.app/Contents/Resources/codex-cli/bin/codex",
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".local", "bin", "codex"))
	}
	for _, candidate := range candidates {
		if _, err := exec.LookPath(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

// Version returns the version line of Codex.
func Version(ctx context.Context, c Codex) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := c.command(ctx, "--version").CombinedOutput()
	if err != nil || !strings.Contains(strings.ToLower(string(output)), "codex") {
		return "", errors.New("Codex wasn't found on this computer, or didn't respond.")
	}
	return strings.TrimSpace(string(output)), nil
}

// CheckLogin fails when Codex has no signed-in session.
func (c Codex) CheckLogin(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := c.command(ctx, "login", "status").Run(); err != nil {
		return errors.New("Codex session is unavailable. Run codex login in a terminal.")
	}
	return nil
}
