package agent

import (
	"path/filepath"
	"slices"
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

// ToolActivity describes a call to one of Obvizard's tools in the format the
// frontend reads: "Read · repository/path (tool)" for a tool about a file,
// "Search sources · tool argument" otherwise.
func ToolActivity(tool string, input map[string]any) string {
	text := func(name string) string {
		s, _ := input[name].(string)
		return ShortLine(s)
	}
	if file := text("path"); file != "" && tool != "history" && tool != "search" {
		if repository := text("repository"); repository != "" {
			file = repository + "/" + file
		}
		return "Read · " + file + " (" + tool + ")"
	}
	if pattern := text("pattern"); pattern != "" {
		return "Search sources · " + tool + " " + pattern
	}
	// Otherwise the first argument in name order that says what is sought.
	names := make([]string, 0, len(input))
	for name := range input {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if value := text(name); value != "" && name != "repository" && name != "revision" {
			return "Search sources · " + tool + " " + value
		}
	}
	return "Search sources · " + tool
}
