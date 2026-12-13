package snapshot

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obvizard/internal/fixture"
	"obvizard/internal/sourcecache"
)

// archives serves the same archive for every commit and counts downloads.
type archives struct {
	content   []byte
	downloads int
}

func (a *archives) Tarball(context.Context, string, string) (io.ReadCloser, error) {
	a.downloads++
	return io.NopCloser(bytes.NewReader(a.content)), nil
}

func write(t *testing.T, w Writer, sha string) (string, error) {
	t.Helper()
	destination := filepath.Join(t.TempDir(), "app")
	err := w.Write(context.Background(), "acme/app", sha, destination, sourcecache.Label{Repository: "acme/app"}, func(string) {})
	return destination, err
}

func TestSnapshotIsDownloadedOnceThenCached(t *testing.T) {
	root := t.TempDir()
	source := &archives{content: fixture.Archive(t, "app-abc/addons/module.py", "cached\n")}
	w := Writer{Source: source, Cache: sourcecache.New(root, sourcecache.DefaultLimit)}
	sha := strings.Repeat("c", 40)
	for range 3 {
		destination, err := write(t, w, sha)
		if err != nil {
			t.Fatal(err)
		}
		if content, err := os.ReadFile(filepath.Join(destination, "addons", "module.py")); err != nil || string(content) != "cached\n" {
			t.Fatalf("unexpected snapshot %q, %v", content, err)
		}
	}
	if source.downloads != 1 {
		t.Fatalf("expected one download, got %d", source.downloads)
	}
	if _, err := os.Stat(filepath.Join(root, sha+".tar.gz")); err != nil {
		t.Fatal("archive was not kept:", err)
	}
}

func TestDamagedCachedArchiveIsDownloadedAgain(t *testing.T) {
	root := t.TempDir()
	sha := strings.Repeat("d", 40)
	if err := os.WriteFile(filepath.Join(root, sha+".tar.gz"), []byte("not an archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	source := &archives{content: fixture.Archive(t, "app-abc/addons/module.py", "fresh\n")}
	destination, err := write(t, Writer{Source: source, Cache: sourcecache.New(root, sourcecache.DefaultLimit)}, sha)
	if err != nil {
		t.Fatal(err)
	}
	if content, _ := os.ReadFile(filepath.Join(destination, "addons", "module.py")); string(content) != "fresh\n" || source.downloads != 1 {
		t.Fatalf("unexpected result: %q after %d downloads", content, source.downloads)
	}
}

func TestIncompleteDownloadIsNotCached(t *testing.T) {
	root := t.TempDir()
	archive := fixture.Archive(t, "repo/module.py", "partial\n")
	source := &archives{content: archive[:len(archive)-6]}
	if _, err := write(t, Writer{Source: source, Cache: sourcecache.New(root, sourcecache.DefaultLimit)}, strings.Repeat("e", 40)); err == nil {
		t.Fatal("a truncated archive was accepted")
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Fatalf("truncated archive left in the cache: %v", entries)
	}
}

func TestSafePathFiltersConfigurationAndTraversal(t *testing.T) {
	for _, raw := range []string{"repo/../secret", "repo/.git/config", "repo/.claude/settings.json", "repo/addons/CLAUDE.md", "repo/.mcp.json", "repo/AGENTS.md", "repo/addons/.codex/config.toml", "repo/.agents/skills/x.md", "/repo/module.py", "module.py"} {
		if _, ok := SafePath(raw); ok {
			t.Errorf("unsafe snapshot path accepted: %s", raw)
		}
	}
	if name, ok := SafePath("repo/addons/module.py"); !ok || name != filepath.FromSlash("addons/module.py") {
		t.Errorf("valid snapshot path rejected: %s", name)
	}
}
