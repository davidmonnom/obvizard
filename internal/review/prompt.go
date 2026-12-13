package review

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

// writePrompt writes a read-only system prompt file into the analysis folder.
func writePrompt(dir, name, rules string, instructions Instructions, suffix string) (string, error) {
	path := filepath.Join(dir, name)
	content := rules + string(instructions.Content) + suffix
	if err := os.WriteFile(path, []byte(content), 0o400); err != nil {
		return "", fmt.Errorf("Could not prepare the review instructions: %w", err)
	}
	return path, nil
}
