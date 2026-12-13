//go:build !darwin && !linux

package sandbox

import (
	"context"
	"errors"
	"os/exec"
)

const failureMarker = "obvizard-sandbox:"

// ErrUnavailable reports that this system has no supported sandbox.
var ErrUnavailable = errors.New("Obvizard has no read-only sandbox on this system. Claude Code requires read-only execution.")

func command(ctx context.Context, binary string, args []string) *exec.Cmd {
	return exec.CommandContext(ctx, binary, args...)
}

func check() error { return ErrUnavailable }

func runIfRequested() {}
