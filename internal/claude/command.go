// Package claude runs the Claude Code CLI read-only.
//
// Every process starts inside the read-only sandbox (internal/sandbox), which
// denies all file writes, gets a minimal environment without GitHub or
// Anthropic credentials, and may only use the Read, Glob and Grep tools. A
// conversation that is kept may only write its own transcript folder.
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
	"obvizard/internal/sandbox"
	"obvizard/internal/userpath"
)

// ErrSandbox reports that the read-only sandbox can't be used.
var ErrSandbox = sandbox.ErrUnavailable

// Command builds a Claude Code process with the given arguments. The process
// may change what is inside the writable folders, and nothing else.
type Command func(ctx context.Context, writable []string, args ...string) *exec.Cmd

// Sandboxed returns a Command that runs binary inside the read-only sandbox.
// The sandbox applies to Claude Code and every process it starts: the caller
// prepares inputs outside it and reads results from stdout.
func Sandboxed(binary string) Command {
	return func(ctx context.Context, writable []string, args ...string) *exec.Cmd {
		cmd := sandbox.CommandWritable(ctx, writable, binary, args...)
		cmd.Env = Environment()
		return cmd
	}
}

// Environment is the minimal environment given to Claude Code, without tokens.
// CLAUDE.md files and auto memory stay out even when safe mode is off.
func Environment() []string {
	return append(agent.Environment("CLAUDE_CONFIG_DIR"), "DISABLE_AUTOUPDATER=1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
		"CLAUDE_CODE_DISABLE_CLAUDE_MDS=1", "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1")
}

// Resolve finds the Claude Code executable: the given path, or claude on PATH,
// or the installer's default location.
func Resolve(path string) (string, error) {
	if err := sandbox.Check(); err != nil {
		return "", err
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
	output, err := claude(ctx, nil, "--version").CombinedOutput()
	if errors.Is(err, ErrSandbox) || (err != nil && sandbox.Failed(string(output))) {
		return "", ErrSandbox
	}
	if err != nil || !strings.Contains(string(output), "Claude Code") {
		return "", errors.New("Claude Code wasn't found on this computer, or didn't respond.")
	}
	return strings.TrimSpace(string(output)), nil
}

// Claude is Claude Code as an assistant.
type Claude struct {
	binary  string
	command Command
}

// New runs the Claude Code executable at binary through command, usually
// Sandboxed(binary).
func New(binary string, command Command) Claude { return Claude{binary: binary, command: command} }

// Name implements agent.Agent.
func (Claude) Name() string { return "Claude Code" }

// CheckLogin fails when Claude Code has no signed-in session.
func (c Claude) CheckLogin(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if output, err := c.command(ctx, nil, "auth", "status").CombinedOutput(); err != nil {
		if errors.Is(err, ErrSandbox) || sandbox.Failed(string(output)) {
			return ErrSandbox
		}
		return errors.New("Claude Code session is unavailable. Run claude auth login in a terminal.")
	}
	return nil
}
