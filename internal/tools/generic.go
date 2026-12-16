package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	maxFileLines   = 400
	maxBlameLines  = 200
	maxSearchLines = 100
	maxHistory     = 50
	maxContext     = 50
)

// Generic are the tools every check offers.
func Generic() []Tool {
	return []Tool{
		changedFilesTool, fileDiffTool, baseFileTool, searchTool, blameTool, historyTool,
		definitionTool, referencesTool, relatedTestsTool,
	}
}

var pathParameter = Parameter{Name: "path", Type: "string", Description: "File path relative to the repository.", Required: true}

var changedFilesTool = Tool{
	Name: "changed_files",
	Description: "Lists the files the pull request changes, with their status and the number of lines added and removed. " +
		"Start here instead of reading the whole diff.",
	Run: func(ctx context.Context, w *Workspace, args Arguments) (string, error) {
		s, err := w.Source(args.String("repository"))
		if err != nil {
			return "", err
		}
		files, err := w.pullDiff(s)
		if err != nil {
			return "", err
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%d files changed in %s:\n", len(files)+len(s.Skipped), s.Folder)
		for _, f := range files {
			name := f.path
			if f.status == "renamed" && f.oldPath != f.path {
				name = f.oldPath + " -> " + f.path
			}
			fmt.Fprintf(&b, "%-8s +%d -%d\t%s\n", f.status, f.added, f.removed, name)
		}
		if len(s.Skipped) > 0 {
			fmt.Fprintf(&b, "\nLeft out as noise, such as translations or vendored libraries (%d):\n", len(s.Skipped))
			for i, file := range s.Skipped {
				if i == 30 {
					fmt.Fprintf(&b, "and %d more\n", len(s.Skipped)-i)
					break
				}
				b.WriteString(file + "\n")
			}
		}
		return b.String(), nil
	},
}

var fileDiffTool = Tool{
	Name: "file_diff",
	Description: "Returns the diff of one file of the pull request. With history, context sets the unchanged lines shown " +
		"around each change (3 by default, at most 50).",
	Parameters: []Parameter{pathParameter, {Name: "context", Type: "integer", Description: "Unchanged lines around each change."}},
	Run: func(ctx context.Context, w *Workspace, args Arguments) (string, error) {
		s, err := w.Source(args.String("repository"))
		if err != nil {
			return "", err
		}
		file, err := cleanPath(args.String("path"))
		if err != nil {
			return "", err
		}
		lines := min(max(args.Int("context", 3), 0), maxContext)
		if w.HasHistory(s) && s.BaseSHA != "" {
			base, err := w.Base(ctx, s)
			if err != nil {
				return "", err
			}
			out, err := w.git(ctx, s, "diff", "--no-color", "--no-ext-diff", "--no-textconv", "-M", "-U"+strconv.Itoa(lines), base, s.SHA, "--", file)
			if err != nil {
				return "", err
			}
			if len(out) == 0 {
				return "", fmt.Errorf("The pull request doesn't change %s.", file)
			}
			return string(out), nil
		}
		files, err := w.pullDiff(s)
		if err != nil {
			return "", err
		}
		for _, f := range files {
			if f.path == file || f.oldPath == file {
				return f.text, nil
			}
		}
		if slices.Contains(s.Skipped, file) {
			return "", fmt.Errorf("Obvizard left %s out of the diff as noise, and this repository has no history to show it.", file)
		}
		return "", fmt.Errorf("The pull request doesn't change %s.", file)
	},
}

var lineParameters = []Parameter{
	pathParameter,
	{Name: "start", Type: "integer", Description: "First line, from 1."},
	{Name: "end", Type: "integer", Description: "Last line, included."},
}

// lineRange reads start and end, keeping at most most lines.
func lineRange(args Arguments, total, most int) (int, int, error) {
	start := max(args.Int("start", 1), 1)
	end := args.Int("end", start+most-1)
	end = min(end, total, start+most-1)
	if total == 0 {
		return 1, 0, nil
	}
	if start > total {
		return 0, 0, fmt.Errorf("The file has %d lines.", total)
	}
	return start, end, nil
}

var baseFileTool = Tool{
	Name: "base_file",
	Description: "Returns a file as it was before the pull request, at the commit its changes start from, with line numbers. " +
		"Use it to compare the old code with the new one. At most 400 lines per call.",
	Parameters: lineParameters,
	Run: func(ctx context.Context, w *Workspace, args Arguments) (string, error) {
		s, err := w.Source(args.String("repository"))
		if err != nil {
			return "", err
		}
		file, err := cleanPath(args.String("path"))
		if err != nil {
			return "", err
		}
		base, err := w.Base(ctx, s)
		if err != nil {
			return "", err
		}
		out, err := w.git(ctx, s, "cat-file", "blob", base+":"+file)
		if err != nil {
			return "", fmt.Errorf("%s did not exist before the pull request.", file)
		}
		lines := splitLines(out)
		start, end, err := lineRange(args, len(lines), maxFileLines)
		if err != nil {
			return "", err
		}
		text := fmt.Sprintf("%s at %.12s, lines %d-%d of %d:\n", file, base, start, end, len(lines))
		return text + numbered(lines[start-1:end], start), nil
	},
}

var searchTool = Tool{
	Name: "search",
	Description: "Searches the code at the head of the pull request, or before it with revision \"base\". " +
		"The pattern is a POSIX extended regular expression: use [0-9] rather than \\d. " +
		"Paths limit the search: a folder, a file, or a pattern where * matches any characters, such as *.py. " +
		"Returns at most 100 lines.",
	Parameters: []Parameter{
		{Name: "pattern", Type: "string", Description: "Extended regular expression.", Required: true},
		{Name: "revision", Type: "string", Description: "\"head\" (default) or \"base\"."},
		{Name: "paths", Type: "array", Description: "Folders, files or patterns to search in."},
	},
	Run: func(ctx context.Context, w *Workspace, args Arguments) (string, error) {
		s, err := w.Source(args.String("repository"))
		if err != nil {
			return "", err
		}
		revision := strings.ToLower(args.String("revision"))
		if revision != "" && revision != "head" && revision != "base" {
			return "", errors.New("revision is \"head\" or \"base\".")
		}
		matches, more, err := w.Search(ctx, s, args.String("pattern"), revision == "base", args.Strings("paths"), maxSearchLines)
		if err != nil {
			return "", err
		}
		return FormatMatches(s, matches, more), nil
	},
}

// FormatMatches writes search results as "folder/path:line: text".
func FormatMatches(s Source, matches []Match, more bool) string {
	if len(matches) == 0 {
		return "No match."
	}
	var b strings.Builder
	for _, m := range matches {
		text := strings.TrimSpace(m.Text)
		if len(text) > 300 {
			text = text[:300] + "…"
		}
		fmt.Fprintf(&b, "%s/%s:%d: %s\n", s.Folder, m.Path, m.Line, text)
	}
	if more {
		b.WriteString("[More matches: narrow the pattern or the paths.]\n")
	}
	return b.String()
}

var blameTool = Tool{
	Name:        "blame",
	Description: "Shows who last changed each line of a file at the head of the pull request, and in which commit. At most 200 lines per call.",
	Parameters:  lineParameters,
	Run: func(ctx context.Context, w *Workspace, args Arguments) (string, error) {
		s, err := w.Source(args.String("repository"))
		if err != nil {
			return "", err
		}
		file, err := cleanPath(args.String("path"))
		if err != nil {
			return "", err
		}
		if !w.HasHistory(s) {
			return "", errNoHistory
		}
		content, err := w.git(ctx, s, "cat-file", "blob", s.SHA+":"+file)
		if err != nil {
			return "", fmt.Errorf("%s is not in %s at its head commit.", file, s.Folder)
		}
		start, end, err := lineRange(args, len(splitLines(content)), maxBlameLines)
		if err != nil {
			return "", err
		}
		out, err := w.git(ctx, s, "blame", "--date=short", "-L", fmt.Sprintf("%d,%d", start, end), s.SHA, "--", file)
		if err != nil {
			return "", err
		}
		return string(out), nil
	},
}

var historyTool = Tool{
	Name: "history",
	Description: "Lists commits with their date, author and subject. With a path, the commits that changed that file " +
		"before the head of the pull request; without, the commits of the pull request.",
	Parameters: []Parameter{
		{Name: "path", Type: "string", Description: "File path relative to the repository."},
		{Name: "limit", Type: "integer", Description: "Number of commits, 10 by default, at most 50."},
	},
	Run: func(ctx context.Context, w *Workspace, args Arguments) (string, error) {
		s, err := w.Source(args.String("repository"))
		if err != nil {
			return "", err
		}
		count := min(max(args.Int("limit", 10), 1), maxHistory)
		log := []string{"log", "--no-color", "--date=short", "--format=%h %ad %an%n    %s", "-n", strconv.Itoa(count)}
		if args.String("path") == "" {
			base, err := w.Base(ctx, s)
			if err != nil {
				return "", err
			}
			out, err := w.git(ctx, s, append(log, base+".."+s.SHA)...)
			if err != nil {
				return "", err
			}
			return "Commits of the pull request, newest first:\n" + string(out), nil
		}
		file, err := cleanPath(args.String("path"))
		if err != nil {
			return "", err
		}
		out, err := w.git(ctx, s, append(log, "--follow", s.SHA, "--", file)...)
		if err != nil {
			return "", err
		}
		if len(out) == 0 {
			return "No commit changed " + file + ".", nil
		}
		return string(out), nil
	},
}
