package archivecache

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func store(t *testing.T, c *Cache, sha, content string, label Label) {
	t.Helper()
	download, err := c.Begin(sha)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := download.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if err := download.Commit(label); err != nil {
		t.Fatal(err)
	}
}

func TestPullRequestLabelWinsOverBranch(t *testing.T) {
	c := New(t.TempDir(), DefaultLimit)
	sha := strings.Repeat("c", 40)
	branch := Label{Repository: "acme/app", Branch: "master"}
	pull := Label{Repository: "acme/app", Branch: "master-fix", PullURL: "https://github.com/acme/app/pull/1", Title: "Fix"}
	store(t, c, sha, "archive", branch)
	c.Used(sha, pull)
	c.Used(sha, branch)
	summary := c.Summary()
	if len(summary.Sources) != 1 || summary.Sources[0].PullURL != pull.PullURL || summary.Sources[0].Branch != "master-fix" || summary.Bytes == 0 {
		t.Fatalf("a pull request label should win over a branch label: %+v", summary)
	}
}

func TestKeptSourcesSurviveClearingAndPruning(t *testing.T) {
	content := strings.Repeat("x", 4096)
	c := New(t.TempDir(), 3*int64(len(content)))
	kept, old, mid, recent := strings.Repeat("1", 40), strings.Repeat("2", 40), strings.Repeat("3", 40), strings.Repeat("4", 40)
	for i, sha := range []string{kept, old, mid} {
		store(t, c, sha, content, Label{Repository: "acme/app", Branch: "master"})
		when := time.Now().Add(time.Duration(i-3) * time.Hour)
		if err := os.Chtimes(c.archivePath(sha), when, when); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Keep(kept, true); err != nil {
		t.Fatal(err)
	}
	// A fourth archive goes over the limit: the oldest one that isn't kept goes.
	store(t, c, recent, content, Label{Repository: "acme/app"})
	remaining := map[string]bool{}
	for _, source := range c.Summary().Sources {
		remaining[source.SHA] = source.Kept
	}
	if _, ok := remaining[old]; len(remaining) != 3 || !remaining[kept] || ok {
		t.Fatalf("unexpected cache after pruning: %v", remaining)
	}
	if err := c.ClearUnkept(); err != nil {
		t.Fatal(err)
	}
	if sources := c.Summary().Sources; len(sources) != 1 || sources[0].SHA != kept {
		t.Fatalf("clearing should leave only the kept version: %+v", sources)
	}
	if err := c.Remove(kept); err != nil {
		t.Fatal(err)
	}
	if summary := c.Summary(); len(summary.Sources) != 0 || summary.Bytes != 0 {
		t.Fatalf("cache not empty: %+v", summary)
	}
	if err := c.Keep("../../etc", true); err == nil {
		t.Fatal("an invalid SHA was accepted")
	}
}

func TestAbortedDownloadLeavesNothing(t *testing.T) {
	root := t.TempDir()
	c := New(root, DefaultLimit)
	download, err := c.Begin(strings.Repeat("e", 40))
	if err != nil {
		t.Fatal(err)
	}
	download.Abort()
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Fatalf("aborted download left files: %v", entries)
	}
	if _, ok := c.Open(strings.Repeat("e", 40)); ok {
		t.Fatal("aborted download is readable")
	}
}

func TestOrphanRecordsAndStaleDownloadsAreCleaned(t *testing.T) {
	root := t.TempDir()
	c := New(root, DefaultLimit)
	sha := strings.Repeat("f", 40)
	stale := filepath.Join(root, sha+".123"+downloadSuffix)
	for _, name := range []string{c.recordPath(sha), stale} {
		if err := os.WriteFile(name, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-2 * staleDownload)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	c.Summary()
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Fatalf("leftovers were not cleaned: %v", entries)
	}
}
