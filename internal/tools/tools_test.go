package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"obvizard/internal/github"
	"obvizard/internal/gitrepo"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(gitrepo.Environment(""),
		"GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@example.com", "GIT_AUTHOR_DATE=2026-01-02T10:00:00Z",
		"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@example.com", "GIT_COMMITTER_DATE=2026-01-02T10:00:00Z")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

const pullURL = "https://github.com/acme/app/pull/7"

// gitPath is Git's absolute path, as Obvizard records it in a manifest.
func gitPath(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath("git")
	if err != nil {
		t.Skip("Git is not installed")
	}
	return path
}

// check prepares an analysis folder with the code of a pull request: a Git
// worktree when history is true, files alone otherwise, and its diff.
func check(t *testing.T, history bool) *Workspace {
	t.Helper()
	repo := t.TempDir()
	gitIn(t, repo, "init", "--quiet", "--initial-branch=main")
	write(t, filepath.Join(repo, "app", "orders.py"), "def total(order):\n    return order.amount\n\n\ndef tax(order):\n    return 0\n")
	write(t, filepath.Join(repo, "docs", "notes.md"), "total is computed in orders.py\n")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "--quiet", "-m", "Add orders")
	base := gitIn(t, repo, "rev-parse", "HEAD")
	write(t, filepath.Join(repo, "app", "orders.py"), "def total(order):\n    return order.amount + order.tax\n\n\ndef tax(order):\n    return 0\n")
	write(t, filepath.Join(repo, "app", "lines.py"), "def subtotal(line):\n    return line.price\n")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "--quiet", "-m", "Include the tax in the total")
	head := gitIn(t, repo, "rev-parse", "HEAD")
	diff := gitIn(t, repo, "diff", base, head) + "\n"

	dir := t.TempDir()
	write(t, filepath.Join(dir, "app.diff"), diff)
	m := Manifest{Sources: []Source{{Folder: "app", SHA: head, BaseSHA: base, PullURL: pullURL}}, Tools: Names(Generic())}
	if history {
		gitIn(t, repo, "worktree", "add", "--quiet", "--detach", filepath.Join(dir, "app"), head)
		m.Git = gitPath(t)
	} else {
		// The archive's folder: the files of the head commit, without Git.
		if err := os.MkdirAll(filepath.Join(dir, "app"), 0o700); err != nil {
			t.Fatal(err)
		}
		gitIn(t, repo, "--work-tree", filepath.Join(dir, "app"), "checkout", head, "--", ".")
	}
	if err := WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	w, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func callTool(t *testing.T, w *Workspace, name, input string) (string, error) {
	t.Helper()
	return call(context.Background(), w, Generic(), name, json.RawMessage(input))
}

func mustCall(t *testing.T, w *Workspace, name, input string, wants ...string) string {
	t.Helper()
	out, err := callTool(t, w, name, input)
	if err != nil {
		t.Fatalf("%s %s: %v", name, input, err)
	}
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("%s %s lacks %q:\n%s", name, input, want, out)
		}
	}
	return out
}

func TestToolsWithHistory(t *testing.T) {
	w := check(t, true)
	mustCall(t, w, "changed_files", `{}`, "2 files changed in app", "modified +1 -1\tapp/orders.py", "added    +2 -0\tapp/lines.py")
	mustCall(t, w, "file_diff", `{"path":"app/orders.py","context":0}`, "-    return order.amount\n", "+    return order.amount + order.tax")
	if out := mustCall(t, w, "file_diff", `{"path":"app/orders.py","context":0}`); strings.Contains(out, "def tax") {
		t.Errorf("context 0 showed unchanged lines:\n%s", out)
	}
	mustCall(t, w, "base_file", `{"path":"app/orders.py","start":2,"end":2}`, "lines 2-2 of 6", "     2\t    return order.amount\n")
	if _, err := callTool(t, w, "base_file", `{"path":"app/lines.py"}`); err == nil || !strings.Contains(err.Error(), "did not exist") {
		t.Errorf("a new file had a base: %v", err)
	}
	mustCall(t, w, "search", `{"pattern":"order\\.tax"}`, "app/app/orders.py:2:")
	if out := mustCall(t, w, "search", `{"pattern":"order\\.tax","revision":"base"}`); out != "No match." {
		t.Errorf("the base already had the change: %s", out)
	}
	if out := mustCall(t, w, "search", `{"pattern":"total","paths":["*.md"]}`); !strings.Contains(out, "docs/notes.md") || strings.Contains(out, "orders.py:1") {
		t.Errorf("paths *.md:\n%s", out)
	}
	if out := mustCall(t, w, "search", `{"pattern":"total","paths":["app"]}`); strings.Contains(out, "docs/") || !strings.Contains(out, "app/orders.py") {
		t.Errorf("paths app:\n%s", out)
	}
	// A pattern that looks like an option is still a pattern.
	mustCall(t, w, "search", `{"pattern":"--output=x"}`, "No match.")
	mustCall(t, w, "blame", `{"path":"app/orders.py","start":1,"end":2}`, "Ada", "2026-01-02", "return order.amount + order.tax")
	mustCall(t, w, "history", `{}`, "Include the tax in the total")
	if out := mustCall(t, w, "history", `{}`); strings.Contains(out, "Add orders") {
		t.Errorf("the pull request's commits include the base:\n%s", out)
	}
	mustCall(t, w, "history", `{"path":"app/orders.py"}`, "Include the tax in the total", "Add orders")
}

func TestChangedFilesNamesTheNoiseLeftOut(t *testing.T) {
	w := check(t, false)
	w.Sources[0].Skipped = []string{"app/i18n/fr.po"}
	mustCall(t, w, "changed_files", `{}`, "3 files changed in app", "Left out as noise, such as translations or vendored libraries (1):\napp/i18n/fr.po\n")
	if _, err := callTool(t, w, "file_diff", `{"path":"app/i18n/fr.po"}`); err == nil || !strings.Contains(err.Error(), "as noise") {
		t.Errorf("file_diff of a file left out: %v", err)
	}
}

func TestToolsWithoutHistory(t *testing.T) {
	w := check(t, false)
	mustCall(t, w, "changed_files", `{}`, "modified +1 -1\tapp/orders.py")
	mustCall(t, w, "file_diff", `{"path":"app/orders.py"}`, "+    return order.amount + order.tax")
	mustCall(t, w, "search", `{"pattern":"order\\.tax","paths":["*.py"]}`, "app/app/orders.py:2:")
	for _, name := range []string{"base_file", "blame", "history"} {
		if _, err := callTool(t, w, name, `{"path":"app/orders.py"}`); err == nil || !strings.Contains(err.Error(), "without its Git history") {
			t.Errorf("%s without history: %v", name, err)
		}
	}
	if _, err := callTool(t, w, "search", `{"pattern":"x","revision":"base"}`); err == nil {
		t.Error("searched the base without history")
	}
}

func TestToolsRefuseBadArguments(t *testing.T) {
	w := check(t, true)
	for _, c := range []struct{ tool, input string }{
		{"base_file", `{"path":"../outside"}`},
		{"base_file", `{"path":"/etc/passwd"}`},
		{"base_file", `{"path":"app/../../x"}`},
		{"blame", `{"path":""}`},
		{"search", `{"pattern":"x","paths":[":(top)x"]}`},
		{"search", `{"pattern":"x","paths":["../*"]}`},
		{"search", `{"pattern":"x","revision":"HEAD~3"}`},
		{"search", `{"pattern":""}`},
		{"changed_files", `{"repository":"other"}`},
		{"changed_files", `[1]`},
		{"unknown", `{}`},
	} {
		if out, err := callTool(t, w, c.tool, c.input); err == nil {
			t.Errorf("%s %s was accepted:\n%s", c.tool, c.input, out)
		}
	}
}

func TestManifestRunsOnlyAnAbsoluteGit(t *testing.T) {
	dir := t.TempDir()
	if err := WriteManifest(dir, Manifest{Git: "git", Sources: []Source{{Folder: "app"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Error("a manifest naming git without its path was accepted")
	}
}

func TestSourceNeedsANameAmongSeveralPulls(t *testing.T) {
	w := &Workspace{Manifest: Manifest{Sources: []Source{
		{Folder: "app", PullURL: pullURL}, {Folder: "lib", PullURL: "https://github.com/acme/lib/pull/1"}, {Folder: "enterprise"},
	}}}
	if _, err := w.Source(""); err == nil || !strings.Contains(err.Error(), "app, lib, enterprise") {
		t.Errorf("no name: %v", err)
	}
	if s, err := w.Source("LIB/"); err != nil || s.Folder != "lib" {
		t.Errorf("lib: %+v, %v", s, err)
	}
	single := &Workspace{Manifest: Manifest{Sources: []Source{{Folder: "app", PullURL: pullURL}, {Folder: "enterprise"}}}}
	if s, err := single.Source(""); err != nil || s.Folder != "app" {
		t.Errorf("the only pull request: %+v, %v", s, err)
	}
}

func TestPathMatchesLikeGit(t *testing.T) {
	cases := []struct {
		spec, file string
		want       bool
	}{
		{"*.py", "a/b/c.py", true},
		{"*.py", "c.pyc", false},
		{"addons/sale", "addons/sale/models/x.py", true},
		{"addons/sale", "addons/sale_stock/x.py", false},
		{"*/sale/*.xml", "addons/sale/views/v.xml", true},
		{"sale/*.xml", "sale/views/v.xml", true},
		{"sale/*.xml", "addons/sale/views/v.xml", false},
	}
	for _, c := range cases {
		if got := pathMatches(c.spec, c.file); got != c.want {
			t.Errorf("pathMatches(%q, %q) = %v", c.spec, c.file, got)
		}
	}
}

func TestServerSpeaksMCP(t *testing.T) {
	w := check(t, true)
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":"three","method":"tools/call","params":{"name":"changed_files","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"base_file","arguments":{"path":"../x"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"resources/list"}`,
		`not json`,
	}, "\n")
	var out bytes.Buffer
	if err := serve(w, Generic(), strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	var responses []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(out.String()), "\n") {
		var r map[string]any
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		responses = append(responses, r)
	}
	if len(responses) != 6 {
		t.Fatalf("%d responses, want 6 (no answer to the notification):\n%s", len(responses), out.String())
	}
	if v := responses[0]["result"].(map[string]any)["protocolVersion"]; v != "2025-11-25" {
		t.Errorf("protocol version = %v", v)
	}
	listed := responses[1]["result"].(map[string]any)["tools"].([]any)
	if len(listed) != len(Generic()) {
		t.Errorf("%d tools listed", len(listed))
	}
	first := listed[0].(map[string]any)
	schema := first["inputSchema"].(map[string]any)
	if first["name"] != "changed_files" || schema["type"] != "object" || schema["properties"].(map[string]any)["repository"] == nil {
		t.Errorf("first tool = %v", first)
	}
	if responses[2]["id"] != "three" || responses[2]["result"].(map[string]any)["isError"] != false {
		t.Errorf("call = %v", responses[2])
	}
	if responses[3]["result"].(map[string]any)["isError"] != true {
		t.Errorf("a bad call was not an error: %v", responses[3])
	}
	if responses[4]["error"].(map[string]any)["code"] != float64(-32601) || responses[5]["error"].(map[string]any)["code"] != float64(-32700) {
		t.Errorf("errors = %v, %v", responses[4], responses[5])
	}
}

func TestCallFromTheCommandLine(t *testing.T) {
	w := check(t, true)
	registry := func([]github.PullRequest) []Tool { return Generic() }
	var stdout, stderr bytes.Buffer
	if code := run([]string{"call", w.Dir, "file_diff", `{"path":"app/orders.py"}`}, registry, nil, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "order.tax") {
		t.Errorf("call = %d, %q, %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"call", w.Dir, "base_file", `{"path":"../x"}`}, registry, nil, &stdout, &stderr); code != 1 || stderr.Len() == 0 {
		t.Errorf("bad call = %d, %q", code, stderr.String())
	}
	if code := run([]string{"call", t.TempDir(), "changed_files"}, registry, nil, &stdout, &stderr); code != 2 {
		t.Errorf("a folder without manifest = %d", code)
	}
}

func TestLauncherOffersTheRegistryTools(t *testing.T) {
	dir := t.TempDir()
	registry := func(pulls []github.PullRequest) []Tool {
		if len(pulls) == 1 && pulls[0].Repo == "app" {
			return append(Generic(), Tool{Name: "acme_thing"})
		}
		return Generic()
	}
	l := Launcher{Executable: "/bin/obvizard", Git: "/usr/bin/git", Registry: registry}
	offered, err := l.Offer(dir, []Source{{Folder: "app", SHA: strings.Repeat("a", 40), PullURL: pullURL}})
	if err != nil || offered == nil {
		t.Fatalf("offer = %+v, %v", offered, err)
	}
	if !strings.Contains(strings.Join(offered.Names, ","), "acme_thing") || offered.Server[0] != "/bin/obvizard" || offered.Server[3] != dir {
		t.Errorf("offered = %+v", offered)
	}
	if again := l.Reopen(dir); again == nil || strings.Join(again.Names, ",") != strings.Join(offered.Names, ",") {
		t.Errorf("reopened = %+v", again)
	}
	if !strings.Contains(offered.Catalog, `- base_file: `) || !strings.Contains(offered.Catalog, `"path": string`) {
		t.Errorf("catalog:\n%s", offered.Catalog)
	}
	if (Launcher{Registry: registry}).Reopen(t.TempDir()) != nil {
		t.Error("a folder without manifest has tools")
	}
}
