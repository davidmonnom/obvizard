package terminal

import (
	"context"
	"os"
	"os/exec"
	"strings"
)

// emulator is a terminal and how it takes a command to run.
type emulator struct {
	program string
	flags   []string
}

// emulators are tried in order, after the one $TERMINAL names.
var emulators = []emulator{
	{"gnome-terminal", []string{"--"}},
	{"konsole", []string{"-e"}},
	{"xfce4-terminal", []string{"-x"}},
	{"kitty", nil},
	{"alacritty", []string{"-e"}},
	{"wezterm", []string{"start", "--"}},
	{"x-terminal-emulator", []string{"-e"}},
	{"xterm", []string{"-e"}},
}

// open starts the first terminal found. The window keeps a shell open once
// the command ends, as a terminal opened by hand would.
func open(_ context.Context, line string) error {
	script := []string{"/bin/sh", "-c", line + `; exec "${SHELL:-/bin/sh}"`}
	candidates := emulators
	if chosen := strings.TrimSpace(os.Getenv("TERMINAL")); chosen != "" {
		candidates = append([]emulator{{chosen, []string{"-e"}}}, emulators...)
	}
	for _, candidate := range candidates {
		path, err := exec.LookPath(candidate.program)
		if err != nil {
			continue
		}
		// The terminal outlives the request that opened it.
		cmd := exec.Command(path, append(append([]string{}, candidate.flags...), script...)...)
		if cmd.Start() != nil {
			continue
		}
		go cmd.Wait()
		return nil
	}
	return ErrUnavailable
}
