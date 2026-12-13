// Package sandbox starts a program that can read every file but write none,
// for an assistant that must not change anything on the computer.
//
// On macOS the program runs under sandbox-exec. On Linux, Obvizard starts
// itself as a small helper that restricts itself with Landlock, then replaces
// itself with the program: the restriction stays with it and every process it
// starts. Without these, assistants that rely on it are refused.
package sandbox

import (
	"context"
	"os/exec"
	"strings"
)

// Command builds the process that runs binary with args inside the sandbox.
func Command(ctx context.Context, binary string, args ...string) *exec.Cmd {
	return command(ctx, binary, args)
}

// Check reports whether this computer can run the sandbox.
func Check() error { return check() }

// Failed reports whether output says the sandbox itself couldn't start.
func Failed(output string) bool { return strings.Contains(strings.ToLower(output), failureMarker) }

// RunIfRequested turns the process into the sandbox helper when it was started
// as one, and never returns then. main calls it before anything else.
func RunIfRequested() { runIfRequested() }
