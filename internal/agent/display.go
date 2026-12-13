package agent

import (
	"path/filepath"
	"strings"
)

// RelativePath shows a path the assistant used relative to the analysis
// folder, or "" for a path outside it or unfit for display.
func RelativePath(dir, candidate string) string {
	if candidate == "" {
		return ""
	}
	path := filepath.Clean(candidate)
	if filepath.IsAbs(path) {
		var err error
		if path, err = filepath.Rel(dir, path); err != nil {
			return ""
		}
	}
	if path == "." || !filepath.IsLocal(path) || strings.ContainsAny(path, "\r\n\t") || len(path) > 320 {
		return ""
	}
	return filepath.ToSlash(path)
}

// ShortLine keeps text, such as a search pattern, short and on one line.
func ShortLine(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if runes := []rune(text); len(runes) > 120 {
		text = string(runes[:119]) + "…"
	}
	return text
}
