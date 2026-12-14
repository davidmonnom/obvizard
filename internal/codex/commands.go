package codex

import (
	"encoding/json"
	"path"
	"slices"
	"strings"

	"obvizard/internal/agent"
)

// describeCommand turns a shell command into an activity line in the format
// the frontend reads: "Read · path", "Search sources · …", or the command.
func describeCommand(command, dir string) string {
	words := shellWords(command)
	// Codex wraps commands in a login shell: bash -lc '<script>'.
	if len(words) == 3 && (words[1] == "-lc" || words[1] == "-c") {
		words = shellWords(words[2])
	}
	// Only the first command of a pipeline says what it does.
	for i, word := range words {
		if word == "|" || word == "&&" || word == ";" || word == "||" {
			words = words[:i]
			break
		}
	}
	if len(words) == 0 {
		return "Command"
	}
	// Obvizard's own tools: <obvizard> --obvizard-tools call <dir> <tool> <arguments>.
	if i := slices.Index(words, "--obvizard-tools"); i >= 0 && len(words) > i+3 && words[i+1] == "call" {
		var input map[string]any
		if len(words) > i+4 {
			json.Unmarshal([]byte(words[i+4]), &input)
		}
		return agent.ToolActivity(words[i+3], input)
	}
	switch path.Base(words[0]) {
	case "cat", "sed", "head", "tail", "nl", "less", "more", "bat", "wc":
		file := ""
		for _, word := range words[1:] {
			if !strings.HasPrefix(word, "-") {
				file = word
			}
		}
		if display := agent.RelativePath(dir, file); display != "" {
			return "Read · " + display
		}
		return "Read"
	case "rg", "grep", "egrep", "fgrep", "find", "fd", "ls", "tree", "git":
		return "Search sources · " + agent.ShortLine(strings.Join(words[1:], " "))
	default:
		return "Command · " + agent.ShortLine(strings.Join(words, " "))
	}
}

// shellWords splits a command line like a POSIX shell would for simple
// quoting. Operators such as | and && become separate words when spaced.
func shellWords(line string) []string {
	var words []string
	var word strings.Builder
	inWord := false
	var quote rune
	escaped := false
	for _, r := range line {
		switch {
		case escaped:
			word.WriteRune(r)
			escaped = false
		case quote != 0:
			if r == quote {
				quote = 0
			} else if r == '\\' && quote == '"' {
				escaped = true
			} else {
				word.WriteRune(r)
			}
		case r == '\\':
			escaped, inWord = true, true
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		default:
			word.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		words = append(words, word.String())
	}
	return words
}
