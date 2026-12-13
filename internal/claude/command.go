// Package claude runs the Claude Code CLI read-only.
//
// Every process starts inside the macOS sandbox with a profile that denies
// all file writes, gets a minimal environment without GitHub or Anthropic
// credentials, and may only use the Read, Glob and Grep tools.
package claude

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

const sandboxExecutable = "/usr/bin/sandbox-exec"

// The policy applies to Claude Code and every process it starts. The caller
// prepares inputs outside the sandbox and reads results from stdout.
const sandboxProfile = `(version 1)
(allow default)
(deny file-write*)
(deny appleevent-send)
(deny lsopen)
(deny job-creation)
`

// ErrSandbox reports that the macOS sandbox can't be used.
var ErrSandbox = errors.New("The macOS sandbox is unavailable. Claude Code requires read-only execution.")

// Command builds a Claude Code process with the given arguments.
type Command func(ctx context.Context, args ...string) *exec.Cmd

// Sandboxed returns a Command that runs binary inside the read-only sandbox.
func Sandboxed(binary string) Command {
	return func(ctx context.Context, args ...string) *exec.Cmd {
		arguments := append([]string{"-p", sandboxProfile, binary}, args...)
		cmd := exec.CommandContext(ctx, sandboxExecutable, arguments...)
		cmd.Env = Environment()
		return cmd
	}
}

// Environment is the minimal environment given to Claude Code, without tokens.
func Environment() []string {
	return append(agent.Environment("CLAUDE_CONFIG_DIR"), "DISABLE_AUTOUPDATER=1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1")
}

// Resolve finds the Claude Code executable: the given path, or claude on PATH,
// or the installer's default location.
func Resolve(path string) (string, error) {
	if _, err := exec.LookPath(sandboxExecutable); err != nil {
		return "", ErrSandbox
	}
	path = userpath.Expand(path)
	if path == "" {
		path = defaultExecutable()
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("Enter the absolute path to the Claude Code executable.")
	}
	if _, err := exec.LookPath(path); err != nil {
		return "", errors.New("The Claude Code executable was not found or cannot be run.")
	}
	return path, nil
}

func defaultExecutable() string {
	if path, err := exec.LookPath("claude"); err == nil {
		return path
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".local", "bin", "claude")
	}
	return ""
}

// Version returns the version line of Claude Code.
func Version(ctx context.Context, claude Command) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := claude(ctx, "--version").CombinedOutput()
	if err != nil && strings.Contains(string(output), "sandbox-exec:") {
		return "", ErrSandbox
	}
	if err != nil || !strings.Contains(string(output), "Claude Code") {
		return "", errors.New("Claude Code wasn't found on this Mac, or didn't respond.")
	}
	return strings.TrimSpace(string(output)), nil
}

// Claude is Claude Code as an assistant.
type Claude struct {
	command Command
}

// New runs Claude Code through command, usually Sandboxed.
func New(command Command) Claude { return Claude{command: command} }

// Name implements agent.Agent.
func (Claude) Name() string { return "Claude Code" }

// CheckLogin fails when Claude Code has no signed-in session.
func (c Claude) CheckLogin(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if output, err := c.command(ctx, "auth", "status").CombinedOutput(); err != nil {
		if strings.Contains(string(output), "sandbox-exec:") {
			return ErrSandbox
		}
		return errors.New("Claude Code session is unavailable. Run claude auth login in Terminal.")
	}
	return nil
}
