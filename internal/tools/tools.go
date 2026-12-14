// Package tools serves read-only tools about a check to the assistant: the
// files a pull request changes, their diff, the code at the base commit,
// blame, history and search. Addons add tools for the repositories they know.
//
// Obvizard runs the tools itself, as a small server the assistant starts
// (see Serve): Claude Code connects to it over MCP, and Codex runs one tool
// at a time from its shell (see Call). Either way the server runs inside the
// assistant's read-only sandbox. It reads the analysis folder and runs Git
// with fixed arguments, never a shell, and never a revision or option the
// assistant chose: patterns go after -e and paths after --.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"obvizard/internal/github"
)

// ManifestName is the file in the analysis folder that says which code the
// tools read and which tools the check offers. Obvizard writes it before the
// assistant starts; the assistant can't change it.
const ManifestName = "obvizard-tools.json"

// outputLimit bounds what a tool returns, so one call can't fill the context.
const outputLimit = 48 << 10

// Manifest describes the code of a check, for the tools.
type Manifest struct {
	// Git is the Git executable, or "" when the code has no history.
	Git     string   `json:"git,omitempty"`
	Sources []Source `json:"sources"`
	// Tools are the names of the tools offered for this check.
	Tools []string `json:"tools"`
}

// Source is a code folder of the check.
type Source struct {
	// Folder is its name in the analysis folder, and how the assistant names it.
	Folder string `json:"folder"`
	SHA    string `json:"sha"`
	// BaseSHA and PullURL are set for the code of a pull request.
	BaseSHA string `json:"baseSha,omitempty"`
	PullURL string `json:"pullUrl,omitempty"`
	// Skipped are the files of the pull request left out of its diff as
	// noise, such as translations.
	Skipped []string `json:"skipped,omitempty"`
}

// Pulls are the pull requests of the check, for addons to recognise.
func (m Manifest) Pulls() []github.PullRequest {
	var pulls []github.PullRequest
	for _, source := range m.Sources {
		if pr, err := github.ParsePullRequest(source.PullURL); err == nil {
			pulls = append(pulls, pr)
		}
	}
	return pulls
}

// WriteManifest saves m in the analysis folder dir.
func WriteManifest(dir string, m Manifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, ManifestName)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.WriteFile(path, data, 0o400)
}

// ReadManifest reads the manifest of the analysis folder dir.
func ReadManifest(dir string) (Manifest, error) {
	var m Manifest
	data, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, err
	}
	for _, source := range m.Sources {
		if !validFolder(source.Folder) {
			return m, fmt.Errorf("invalid folder %q", source.Folder)
		}
	}
	// Obvizard writes the path of the Git it found: anything else is not run.
	if m.Git != "" && !filepath.IsAbs(m.Git) {
		return m, fmt.Errorf("invalid Git executable %q", m.Git)
	}
	return m, nil
}

func validFolder(name string) bool {
	return name != "" && filepath.IsLocal(name) && !strings.ContainsAny(name, `/\`)
}

// Tool is one tool the assistant can call.
type Tool struct {
	// Name is how the assistant calls it: lower case words joined by "_".
	Name string
	// Description says what it returns and when to use it.
	Description string
	// Parameters describes each argument. The repository argument, which
	// names the code folder, is added to every tool.
	Parameters []Parameter
	// Run answers a call. Its error is shown to the assistant.
	Run func(ctx context.Context, w *Workspace, args Arguments) (string, error)
}

// Parameter is an argument of a tool.
type Parameter struct {
	Name        string
	Type        string // "string", "integer" or "array" (of strings)
	Description string
	Required    bool
}

var repositoryParameter = Parameter{
	Name: "repository", Type: "string",
	Description: "Code folder to read, such as the repository name of a pull request. Optional when the check reads one pull request.",
}

// schema is the JSON schema of the tool's arguments.
func (t Tool) schema() map[string]any {
	properties := map[string]any{}
	var required []string
	for _, p := range append([]Parameter{repositoryParameter}, t.Parameters...) {
		property := map[string]any{"type": p.Type, "description": p.Description}
		if p.Type == "array" {
			property["items"] = map[string]any{"type": "string"}
		}
		properties[p.Name] = property
		if p.Required {
			required = append(required, p.Name)
		}
	}
	schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

// Arguments are the arguments of a call.
type Arguments map[string]any

// String returns a string argument, or "".
func (a Arguments) String(name string) string {
	s, _ := a[name].(string)
	return strings.TrimSpace(s)
}

// Int returns an integer argument, or fallback when it is missing.
func (a Arguments) Int(name string, fallback int) int {
	switch v := a[name].(type) {
	case float64:
		return int(v)
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return int(n)
		}
	}
	return fallback
}

// Strings returns a list of strings, accepting a single string too.
func (a Arguments) Strings(name string) []string {
	switch v := a[name].(type) {
	case string:
		if v = strings.TrimSpace(v); v != "" {
			return []string{v}
		}
	case []any:
		var out []string
		for _, item := range v {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	}
	return nil
}

// Workspace is the code a check reads.
type Workspace struct {
	Dir string
	Manifest

	mu    sync.Mutex
	bases map[string]string
}

// Open reads the manifest of the analysis folder dir.
func Open(dir string) (*Workspace, error) {
	m, err := ReadManifest(dir)
	if err != nil {
		return nil, err
	}
	return &Workspace{Dir: dir, Manifest: m, bases: map[string]string{}}, nil
}

// Source returns the code folder named name. Without a name, it is the only
// pull request's, or the only folder.
func (w *Workspace) Source(name string) (Source, error) {
	name = strings.Trim(name, "/")
	var pulls []Source
	for _, source := range w.Sources {
		if strings.EqualFold(source.Folder, name) {
			return source, nil
		}
		if source.PullURL != "" {
			pulls = append(pulls, source)
		}
	}
	if name == "" && len(pulls) == 1 {
		return pulls[0], nil
	}
	if name == "" && len(w.Sources) == 1 {
		return w.Sources[0], nil
	}
	if name == "" {
		return Source{}, fmt.Errorf("Name the repository: one of %s.", strings.Join(w.folders(), ", "))
	}
	return Source{}, fmt.Errorf("Unknown repository %q: use one of %s.", name, strings.Join(w.folders(), ", "))
}

func (w *Workspace) folders() []string {
	names := make([]string, len(w.Sources))
	for i, source := range w.Sources {
		names[i] = source.Folder
	}
	return names
}

// Folder is where a source's code is.
func (w *Workspace) Folder(s Source) string { return filepath.Join(w.Dir, s.Folder) }

// HasHistory reports whether a source is a Git worktree Obvizard can read.
func (w *Workspace) HasHistory(s Source) bool {
	if w.Git == "" {
		return false
	}
	info, err := os.Lstat(filepath.Join(w.Folder(s), ".git"))
	return err == nil && info.Mode().IsRegular()
}

// errNoHistory is what history tools answer for code downloaded as an archive.
var errNoHistory = errors.New("This repository was downloaded without its Git history: only its head commit can be read, with Read, Grep and Glob.")

// errNoBase is what base tools answer for a folder that isn't a pull request.
var errNoBase = errors.New("This folder is not the code of a pull request: it has no base commit.")

// Base returns the commit the pull request's changes start from: the merge
// base of its base and head, as GitHub compares them.
func (w *Workspace) Base(ctx context.Context, s Source) (string, error) {
	if s.BaseSHA == "" {
		return "", errNoBase
	}
	if !w.HasHistory(s) {
		return "", errNoHistory
	}
	w.mu.Lock()
	base, ok := w.bases[s.Folder]
	w.mu.Unlock()
	if ok {
		return base, nil
	}
	out, err := w.git(ctx, s, "merge-base", s.BaseSHA, s.SHA)
	base = strings.TrimSpace(string(out))
	if err != nil || !github.IsCommitSHA(base) {
		// Without a merge base, the base commit itself is the best guess.
		base = s.BaseSHA
	}
	w.mu.Lock()
	w.bases[s.Folder] = base
	w.mu.Unlock()
	return base, nil
}

// Catalog describes tools for an assistant that calls them from its shell:
// their names, what they do, and their arguments as JSON.
func Catalog(tools []Tool) string {
	var b strings.Builder
	for _, t := range tools {
		fmt.Fprintf(&b, "- %s: %s\n  Arguments: {", t.Name, t.Description)
		for i, p := range append([]Parameter{repositoryParameter}, t.Parameters...) {
			if i > 0 {
				b.WriteString(", ")
			}
			optional := "?"
			if p.Required {
				optional = ""
			}
			fmt.Fprintf(&b, "%q%s: %s", p.Name, optional, p.Type)
		}
		b.WriteString("}\n")
	}
	return b.String()
}

// Select returns the tools named in names, in the order of all.
func Select(all []Tool, names []string) []Tool {
	var selected []Tool
	for _, t := range all {
		if slices.Contains(names, t.Name) {
			selected = append(selected, t)
		}
	}
	return selected
}

// Names returns the names of tools, sorted.
func Names(tools []Tool) []string {
	names := make([]string, len(tools))
	for i, t := range tools {
		names[i] = t.Name
	}
	sort.Strings(names)
	return names
}

// limit cuts text at the output limit, on a line, saying so.
func limit(text string) string {
	if len(text) <= outputLimit {
		return text
	}
	cut := strings.LastIndexByte(text[:outputLimit], '\n')
	if cut < 0 {
		cut = outputLimit
	}
	return text[:cut] + "\n[Output truncated by Obvizard: narrow the request.]\n"
}
