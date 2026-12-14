package review

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"obvizard/internal/agent"
)

var (
	//go:embed prompts/review.md
	reviewRules string
	//go:embed prompts/citations.md
	citationRules string
	//go:embed prompts/output-language.md
	outputLanguage string
	//go:embed prompts/review.schema.json
	reviewSchema []byte
	//go:embed prompts/citations.schema.json
	citationSchema []byte
)

// Where the repository field sits in each schema.
var (
	reviewRepositoryPath   = []string{"properties", "findings", "items", "properties", "repository"}
	citationRepositoryPath = []string{"properties", "corrections", "items", "properties", "repository"}
)

// withRepositories limits a schema's repository field to the snapshots of
// this check, so the assistant can only cite a folder that exists.
func withRepositories(schema []byte, path []string, sources []Source) ([]byte, error) {
	var root map[string]any
	if err := json.Unmarshal(schema, &root); err != nil {
		return nil, err
	}
	node := root
	for _, key := range path {
		next, ok := node[key].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("schema has no %s", strings.Join(path, "."))
		}
		node = next
	}
	names := make([]string, len(sources))
	for i, source := range sources {
		names[i] = source.Repository
	}
	node["enum"] = names
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(root); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(out.Bytes()), nil
}

// snapshotFolders tells the assistant where each repository's code is.
func snapshotFolders(sources []Source) string {
	folders := make([]string, len(sources))
	for i, source := range sources {
		folders[i] = source.Repository + "/"
	}
	return "Snapshots are in " + strings.Join(folders, " and ") + "."
}

// historyNote says which snapshots are Git worktrees, for an assistant that
// can run read-only commands: the base of a pull request is in the history,
// so the old code needs no rebuilding from the diff.
func historyNote(dir string, sources []Source) string {
	var folders []string
	for _, source := range sources {
		if hasHistory(filepath.Join(dir, source.Repository)) {
			folders = append(folders, source.Repository+"/")
		}
	}
	if len(folders) == 0 {
		return ""
	}
	subject := strings.Join(folders, " and ") + " are Git worktrees"
	if len(folders) == 1 {
		subject = folders[0] + " is a Git worktree"
	}
	return " " + subject + " at the head commit, with the baseSha of the pull request in the history." +
		" If you can run commands, read-only Git commands such as git diff, git show <baseSha>:<path>, git log and git blame work there."
}

// readingNote says how to read the changes: with Obvizard's tools, which
// save reading whole diffs and rebuilding the old code from them, or from the
// diffs when there are none.
func readingNote(offered *agent.Tools) string {
	if offered == nil || len(offered.Names) == 0 {
		return " Read each matching <repository>.diff for sources with a pullUrl."
	}
	return " Obvizard's read-only tools are available: " + strings.Join(offered.Names, ", ") + "." +
		" Start with changed_files, then read the diff of the files that matter with file_diff, and the old code" +
		" with base_file or search with revision base. Read a whole <repository>.diff only if the tools fail."
}

// operatorHeading starts the operator's own instructions in the review rules.
const operatorHeading = "Operator instructions:"

// withGuidance adds the addons' guidance to the review rules, before the
// operator's instructions, which have the last word.
func withGuidance(rules, guidance string) string {
	guidance = strings.TrimSpace(guidance)
	at := strings.LastIndex(rules, operatorHeading)
	if guidance == "" || at < 0 {
		return rules
	}
	return rules[:at] + "Guidance for these repositories, from Obvizard:\n\n" + guidance + "\n\n" + rules[at:]
}

// skippedHeader opens a diff whose noise was left out, saying what is missing.
func skippedHeader(skipped []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Obvizard left %d files out of this diff as noise, such as translations or vendored libraries:\n", len(skipped))
	for i, file := range skipped {
		if i == 20 {
			fmt.Fprintf(&b, "#   and %d more\n", len(skipped)-i)
			break
		}
		b.WriteString("#   " + file + "\n")
	}
	return b.String()
}

// writePrompt writes a read-only system prompt file into the analysis folder.
func writePrompt(dir, name, rules string, instructions Instructions, suffix string) (string, error) {
	path := filepath.Join(dir, name)
	content := rules + string(instructions.Content) + suffix
	if err := os.WriteFile(path, []byte(content), 0o400); err != nil {
		return "", fmt.Errorf("Could not prepare the review instructions: %w", err)
	}
	return path, nil
}
