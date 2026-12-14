package review

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"obvizard/internal/agent"
)

func TestCheckoutOfFetchesTheBaseAndFallsBackToReferences(t *testing.T) {
	head, base := strings.Repeat("a", 40), strings.Repeat("b", 40)
	pull := checkoutOf(CodeFolder{
		Repository: "odoo/odoo", SHA: head, Branch: "18.0-fix-dle", PullURL: "https://github.com/odoo/odoo/pull/269216",
		BaseSHA: base, BaseBranch: "18.0",
	})
	if pull.Repository != "odoo/odoo" || pull.SHA != head || !slices.Equal(pull.Also, []string{base}) ||
		!slices.Equal(pull.Refs, []string{"refs/pull/269216/head", "refs/heads/18.0"}) {
		t.Errorf("pull request checkout = %+v", pull)
	}
	// A context repository follows its own branch, and has no base.
	context := checkoutOf(CodeFolder{Repository: "odoo/enterprise", SHA: head, Branch: "18.0"})
	if len(context.Also) != 0 || !slices.Equal(context.Refs, []string{"refs/heads/18.0"}) {
		t.Errorf("context checkout = %+v", context)
	}
	// A check saved before the base was recorded, or a branch Git refuses,
	// still checks out the head.
	old := checkoutOf(CodeFolder{Repository: "acme/app", SHA: head, Branch: "fix", PullURL: "https://github.com/acme/app/pull/3", BaseBranch: "bad..name"})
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

func (f fakeCode) Write(_ context.Context, _ CodeFolder, destination string, _ func(string)) error {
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
	if err := ok.Write(t.Context(), CodeFolder{}, filepath.Join(dir, "a"), report); err != nil || !slices.Equal(calls, []string{"git"}) {
		t.Fatalf("calls = %q, %v", calls, err)
	}

	calls = nil
	failing := Fallback{Primary: fakeCode{calls: &calls, name: "git", err: errors.New("git fetch: Authentication failed\nmore")}, Secondary: fakeCode{calls: &calls, name: "archive"}}
	if err := failing.Write(t.Context(), CodeFolder{}, filepath.Join(dir, "b"), report); err != nil || !slices.Equal(calls, []string{"git", "archive"}) {
		t.Fatalf("calls = %q, %v", calls, err)
	}
	if len(messages) != 1 || !strings.Contains(messages[0], "Authentication failed") || strings.Contains(messages[0], "more") {
		t.Errorf("messages = %q", messages)
	}

	// A stopped check doesn't start a download.
	calls = nil
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := failing.Write(ctx, CodeFolder{}, filepath.Join(dir, "c"), report); err == nil || !slices.Equal(calls, []string{"git"}) {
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

func TestFilterDiffLeavesOutNoise(t *testing.T) {
	diff := "diff --git a/app/x.py b/app/x.py\n@@ -1 +1 @@\n-a\n+b\n" +
		"diff --git a/app/i18n/fr.po b/app/i18n/fr.po\n@@ -1 +1 @@\n-msgstr \"a\"\n+msgstr \"b\"\n" +
		"diff --git a/app/y.py b/app/y.py\n@@ -1 +1 @@\n-c\n+d"
	kept, skipped := filterDiff([]byte(diff), func(path string) bool { return strings.HasSuffix(path, ".po") })
	want := "diff --git a/app/x.py b/app/x.py\n@@ -1 +1 @@\n-a\n+b\n" + "diff --git a/app/y.py b/app/y.py\n@@ -1 +1 @@\n-c\n+d"
	if string(kept) != want || !slices.Equal(skipped, []string{"app/i18n/fr.po"}) {
		t.Errorf("kept = %q, skipped = %q", kept, skipped)
	}
	if kept, skipped := filterDiff([]byte(diff), func(string) bool { return false }); string(kept) != diff || skipped != nil {
		t.Errorf("nothing to leave out: %q, %q", kept, skipped)
	}
	header := skippedHeader(skipped)
	if !strings.HasPrefix(header, "# Obvizard left 1 files out") || !strings.Contains(header, "#   app/i18n/fr.po\n") {
		t.Errorf("header = %q", header)
	}
}

func TestGuidanceComesBeforeTheOperatorInstructions(t *testing.T) {
	rules := withGuidance(reviewRules, "## Odoo\n\nFollow models.")
	guidance, operator := strings.Index(rules, "## Odoo"), strings.LastIndex(rules, operatorHeading)
	if guidance < 0 || operator < guidance || !strings.HasSuffix(strings.TrimSpace(rules), operatorHeading) {
		t.Errorf("rules end:\n%s", rules[max(0, guidance-200):])
	}
	if withGuidance(reviewRules, " ") != reviewRules {
		t.Error("empty guidance changed the rules")
	}
}

func TestReadingNoteFollowsTheTools(t *testing.T) {
	if note := readingNote(nil); !strings.Contains(note, "Read each matching <repository>.diff") {
		t.Errorf("without tools: %q", note)
	}
	note := readingNote(&agent.Tools{Names: []string{"base_file", "changed_files"}})
	if !strings.Contains(note, "Start with changed_files") || !strings.Contains(note, "only if the tools fail") {
		t.Errorf("with tools: %q", note)
	}
}

func TestEffortLevelsAreTheAssistants(t *testing.T) {
	for _, effort := range []Effort{EffortLow, EffortMedium, EffortHigh} {
		if !agent.ValidEffort(string(effort)) {
			t.Errorf("%s is not an effort the assistants accept", effort)
		}
	}
	if ValidEffort("max") {
		t.Error("max was accepted")
	}
}
