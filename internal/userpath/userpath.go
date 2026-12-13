// Package userpath handles paths typed by the user.
package userpath

import (
	"os"
	"path/filepath"
	"strings"
)

// Expand trims a path and replaces a leading "~/" with the home directory.
func Expand(path string) string {
	path = strings.TrimSpace(path)
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return path
}
