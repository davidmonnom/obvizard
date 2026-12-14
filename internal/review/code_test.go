package review

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCheckoutOfFetchesTheBaseAndFallsBackToReferences(t *testing.T) {
	head, base := strings.Repeat("a", 40), strings.Repeat("b", 40)
	pull := checkoutOf(Snapshot{
		Repository: "odoo/odoo", SHA: head, Branch: "18.0-fix-dle", PullURL: "https://github.com/odoo/odoo/pull/269216",
		BaseSHA: base, BaseBranch: "18.0",
	})
	if pull.Repository != "odoo/odoo" || pull.SHA != head || !slices.Equal(pull.Also, []string{base}) ||
		!slices.Equal(pull.Refs, []string{"refs/pull/269216/head", "refs/heads/18.0"}) {
		t.Errorf("pull request checkout = %+v", pull)
	}
	// A context repository follows its own branch, and has no base.
	context := checkoutOf(Snapshot{Repository: "odoo/enterprise", SHA: head, Branch: "18.0"})
	if len(context.Also) != 0 || !slices.Equal(context.Refs, []string{"refs/heads/18.0"}) {
		t.Errorf("context checkout = %+v", context)
	}
	// A check saved before the base was recorded, or a branch Git refuses,
	// still checks out the head.
	old := checkoutOf(Snapshot{Repository: "acme/app", SHA: head, Branch: "fix", PullURL: "https://github.com/acme/app/pull/3", BaseBranch: "bad..name"})
	if len(old.Also) != 0 || !slices.Equal(old.Refs, []string{"refs/pull/3/head"}) {
		t.Errorf("old checkout = %+v", old)
	}
}

// fakeCode writes a marker file, or fails.
type fakeCode struct {
	err   error
	calls *[]string
	name  string
}

func (f fakeCode) Write(_ context.Context, _ Snapshot, destination string, _ func(string)) error {
	*f.calls = append(*f.calls, f.name)
	if f.err != nil {
		return f.err
	}
	if err := os.Mkdir(destination, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(destination, f.name), nil, 0o600)
}

func TestFallbackDownloadsWhenGitFails(t *testing.T) {
	var calls, messages []string
	report := func(m string) { messages = append(messages, m) }
	dir := t.TempDir()

	ok := Fallback{Primary: fakeCode{calls: &calls, name: "git"}, Secondary: fakeCode{calls: &calls, name: "archive"}}
	if err := ok.Write(t.Context(), Snapshot{}, filepath.Join(dir, "a"), report); err != nil || !slices.Equal(calls, []string{"git"}) {
		t.Fatalf("calls = %q, %v", calls, err)
	}

	calls = nil
	failing := Fallback{Primary: fakeCode{calls: &calls, name: "git", err: errors.New("git fetch: Authentication failed\nmore")}, Secondary: fakeCode{calls: &calls, name: "archive"}}
	if err := failing.Write(t.Context(), Snapshot{}, filepath.Join(dir, "b"), report); err != nil || !slices.Equal(calls, []string{"git", "archive"}) {
		t.Fatalf("calls = %q, %v", calls, err)
	}
	if len(messages) != 1 || !strings.Contains(messages[0], "Authentication failed") || strings.Contains(messages[0], "more") {
		t.Errorf("messages = %q", messages)
	}

	// A stopped check doesn't start a download.
	calls = nil
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := failing.Write(ctx, Snapshot{}, filepath.Join(dir, "c"), report); err == nil || !slices.Equal(calls, []string{"git"}) {
		t.Errorf("calls = %q, %v", calls, err)
	}
}

func TestHistoryNoteNamesTheWorktrees(t *testing.T) {
	dir := t.TempDir()
	for _, folder := range []string{"odoo", "enterprise"} {
		if err := os.Mkdir(filepath.Join(dir, folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "odoo", ".git"), []byte("gitdir: /x/worktrees/odoo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sources := []Source{{Repository: "odoo"}, {Repository: "enterprise"}}
	note := historyNote(dir, sources)
	if !strings.HasPrefix(note, " odoo/ is a Git worktree at the head commit") || strings.Contains(note, "enterprise/") {
		t.Errorf("note = %q", note)
	}
	if note := historyNote(dir, sources[1:]); note != "" {
		t.Errorf("an archive got a note: %q", note)
	}
}
