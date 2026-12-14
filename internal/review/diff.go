package review

import (
	"bytes"
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	excerptRadius       = 3
	maxDiffExcerptLines = 15
	maxCodeLineBytes    = 512
)

var hunkHeader = regexp.MustCompile(`^@@ -([0-9]+)(?:,([0-9]+))? \+([0-9]+)(?:,([0-9]+))? @@`)

// diff is a pull request's unified diff with its added lines indexed.
type diff struct {
	contents []byte
	added    map[string][]int
}

func newDiff(contents []byte) diff {
	added := make(map[string][]int)
	visitDiffLines(contents, func(line diffLine) bool {
		if line.kind == '+' {
			added[line.file] = append(added[line.file], line.newLine)
		}
		return true
	})
	return diff{contents: contents, added: added}
}

func (d diff) adds(file string, line int) bool { return slices.Contains(d.added[file], line) }

type diffLine struct {
	file     string
	newLine  int
	oldLine  int
	kind     byte
	contents []byte
}

// visitDiffLines walks the lines of unified diff hunks. The hunk counts keep
// file headers apart from source lines that start with the same characters.
func visitDiffLines(contents []byte, visit func(diffLine) bool) {
	var file string
	var oldLine, newLine, oldRemaining, newRemaining int
	for len(contents) > 0 {
		var raw []byte
		raw, contents, _ = bytes.Cut(contents, []byte("\n"))
		switch {
		case bytes.HasPrefix(raw, []byte("diff --git ")):
			file, oldRemaining, newRemaining = "", 0, 0
		case oldRemaining > 0 || newRemaining > 0:
			if file == "" || len(raw) == 0 {
				continue
			}
			line := diffLine{file: file, newLine: newLine, oldLine: oldLine, kind: raw[0], contents: raw[1:]}
			switch {
			case line.kind == ' ' && oldRemaining > 0 && newRemaining > 0:
				oldLine++
				newLine++
				oldRemaining--
				newRemaining--
			case line.kind == '+' && newRemaining > 0:
				newLine++
				newRemaining--
			case line.kind == '-' && oldRemaining > 0:
				oldLine++
				oldRemaining--
			default:
				continue
			}
			if !visit(line) {
				return
			}
		case bytes.HasPrefix(raw, []byte("+++ ")):
			file = newFileName(string(raw[4:]))
		case file != "" && bytes.HasPrefix(raw, []byte("@@ ")):
			match := hunkHeader.FindStringSubmatch(string(raw))
			if match == nil {
				continue
			}
			oldLine, _ = strconv.Atoi(match[1])
			newLine, _ = strconv.Atoi(match[3])
			oldRemaining, newRemaining = 1, 1
			if match[2] != "" {
				oldRemaining, _ = strconv.Atoi(match[2])
			}
			if match[4] != "" {
				newRemaining, _ = strconv.Atoi(match[4])
			}
		}
	}
}

// newFileName reads the path of a "+++ b/path" header, or "" for a deleted file.
func newFileName(header string) string {
	name := strings.TrimSuffix(header, "\t")
	if strings.HasPrefix(name, `"`) {
		name, _ = strconv.Unquote(name)
	}
	file, ok := strings.CutPrefix(name, "b/")
	if !ok {
		return ""
	}
	return file
}

// excerpt returns the diff lines around an added line, or nil if target
// isn't an added line of file.
func (d diff) excerpt(ctx context.Context, file string, target int) []CodeLine {
	var result []CodeLine
	found := false
	visitDiffLines(d.contents, func(line diffLine) bool {
		if ctx.Err() != nil {
			return false
		}
		if line.file != file || line.newLine < target-excerptRadius || line.newLine > target+excerptRadius {
			return true
		}
		entry := CodeLine{Line: line.newLine, Text: clipCodeLine(string(line.contents)), Kind: "context"}
		switch line.kind {
		case '+':
			entry.Kind = "added"
		case '-':
			entry.Kind, entry.Line = "removed", line.oldLine
		}
		if len(result) >= maxDiffExcerptLines {
			if found {
				return false
			}
			result = result[1:]
		}
		result = append(result, entry)
		found = found || (line.kind == '+' && line.newLine == target)
		return true
	})
	if !found {
		return nil
	}
	return result
}

func clipCodeLine(text string) string {
	text = strings.TrimSuffix(text, "\r")
	if len(text) <= maxCodeLineBytes {
		return text
	}
	end := maxCodeLineBytes
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + "…"
}

// filterDiff leaves out of a unified diff the files ignored reports as
// noise, and returns their paths. The files that stay are unchanged.
func filterDiff(contents []byte, ignored func(path string) bool) ([]byte, []string) {
	var kept bytes.Buffer
	var skipped []string
	keep := true
	for len(contents) > 0 {
		line, rest, found := bytes.Cut(contents, []byte("\n"))
		contents = rest
		if header, ok := bytes.CutPrefix(line, []byte("diff --git ")); ok {
			keep = true
			if _, file, ok := bytes.Cut(header, []byte(" b/")); ok && ignored(string(file)) {
				keep = false
				skipped = append(skipped, string(file))
			}
		}
		if keep {
			kept.Write(line)
			if found {
				kept.WriteByte('\n')
			}
		}
	}
	return kept.Bytes(), skipped
}
