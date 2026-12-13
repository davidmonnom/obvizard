package sandbox

import (
	"context"
	"errors"
	"os/exec"
)

const executable = "/usr/bin/sandbox-exec"

// The policy applies to the program and every process it starts.
const profile = `(version 1)
(allow default)
(deny file-write*)
(deny appleevent-send)
(deny lsopen)
(deny job-creation)
`

// sandbox-exec starts its own error messages with its name.
const failureMarker = "sandbox-exec:"

// ErrUnavailable reports that the macOS sandbox can't be used.
var ErrUnavailable = errors.New("The macOS sandbox is unavailable. Claude Code requires read-only execution.")

func command(ctx context.Context, binary string, args []string) *exec.Cmd {
	return exec.CommandContext(ctx, executable, append([]string{"-p", profile, binary}, args...)...)
}

func check() error {
	if _, err := exec.LookPath(executable); err != nil {
		return ErrUnavailable
	}
	return nil
}

func runIfRequested() {}
