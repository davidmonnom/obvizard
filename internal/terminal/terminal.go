// Package terminal opens a command in the person's own terminal, for an
// assistant conversation they continue there.
package terminal

import (
	"context"
	"errors"
	"strings"
)

// ErrUnavailable reports that no terminal could be opened: the person can
// still run the command themselves.
var ErrUnavailable = errors.New("Obvizard couldn't open a terminal on this computer.")

// Line is the shell command that runs argv in dir.
func Line(dir string, argv []string) string {
	words := make([]string, len(argv))
	for i, word := range argv {
		words[i] = Quote(word)
	}
	return "cd " + Quote(dir) + " && " + strings.Join(words, " ")
}

// Quote makes s a single word for a POSIX shell, whatever it contains.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Open runs argv in dir, in a new terminal window. It returns once the
// terminal has started, and ErrUnavailable when none could.
func Open(ctx context.Context, dir string, argv []string) error {
	if len(argv) == 0 {
		return errors.New("terminal: nothing to run")
	}
	return open(ctx, Line(dir, argv))
}
