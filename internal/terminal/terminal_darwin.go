package terminal

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
)

// open writes the command into a .command file and opens it: macOS runs such
// a file in Terminal, or in the terminal the person chose for it, without
// asking Obvizard for permission to control another app. The file removes
// itself when it starts.
func open(ctx context.Context, line string) error {
	file, err := os.CreateTemp("", "obvizard-*.command")
	if err != nil {
		return err
	}
	script := fmt.Sprintf("#!/bin/sh\nrm -f %s\n%s\n", Quote(file.Name()), line)
	_, writeErr := file.WriteString(script)
	if err := errors.Join(writeErr, file.Close(), os.Chmod(file.Name(), 0o700)); err != nil {
		discard(file.Name())
		return err
	}
	if err := exec.CommandContext(ctx, "/usr/bin/open", file.Name()).Run(); err != nil {
		discard(file.Name())
		return ErrUnavailable
	}
	return nil
}

// discard removes a command file no terminal will run and remove itself.
func discard(path string) {
	if err := os.Remove(path); err != nil {
		slog.Warn("could not remove an unused terminal command file", "file", path, "error", err)
	}
}
