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
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"
)

// Command builds the process that runs binary with args inside the sandbox.
func Command(ctx context.Context, binary string, args ...string) *exec.Cmd {
	return command(ctx, nil, binary, args)
}

// CommandWritable is Command, except that the program may also change what is
// inside the given folders, which must exist. Everything else stays read-only.
// It lets an assistant save its own conversation, and nothing more: the
// folders must belong to that purpose alone.
func CommandWritable(ctx context.Context, writable []string, binary string, args ...string) *exec.Cmd {
	folders, err := writableFolders(writable)
	if err != nil {
		return &exec.Cmd{Err: err}
	}
	return command(ctx, folders, binary, args)
}

// writableFolders resolves each folder to its real path, as the sandbox
// compares real paths, and refuses anything that isn't an existing folder.
func writableFolders(writable []string) ([]string, error) {
	folders := make([]string, 0, len(writable))
	for _, folder := range writable {
		if strings.ContainsFunc(folder, unicode.IsControl) {
			return nil, fmt.Errorf("sandbox: writable folder %q has a control character", folder)
		}
		if !filepath.IsAbs(folder) {
			return nil, fmt.Errorf("sandbox: writable folder %q is not absolute", folder)
		}
		real, err := filepath.EvalSymlinks(folder)
		if err != nil {
			return nil, fmt.Errorf("sandbox: writable folder: %w", err)
		}
		info, err := os.Stat(real)
		if err != nil || !info.IsDir() {
			return nil, fmt.Errorf("sandbox: writable folder %q is not a folder", folder)
		}
		if real == string(filepath.Separator) {
			return nil, errors.New("sandbox: the whole disk can't be writable")
		}
		folders = append(folders, real)
	}
	return folders, nil
}

// Check reports whether this computer can run the sandbox.
func Check() error { return check() }

// Failed reports whether output says the sandbox itself couldn't start.
func Failed(output string) bool { return strings.Contains(strings.ToLower(output), failureMarker) }

// RunIfRequested turns the process into the sandbox helper when it was started
// as one, and never returns then. main calls it before anything else.
func RunIfRequested() { runIfRequested() }
