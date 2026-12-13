package formername

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestMoveDataMovesTheFormerFolders(t *testing.T) {
	config, cache := t.TempDir(), t.TempDir()
	write(t, filepath.Join(config, "Revo", "revo.db"), "checks")
	write(t, filepath.Join(config, "Revo", "revo.db-wal"), "journal")
	write(t, filepath.Join(cache, "Revo", "sources", "abc.tar.gz"), "archive")

	if err := MoveData(config, cache); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(config, "Obvizard", "obvizard.db")) != "checks" ||
		read(t, filepath.Join(config, "Obvizard", "obvizard.db-wal")) != "journal" ||
		read(t, filepath.Join(cache, "Obvizard", "sources", "abc.tar.gz")) != "archive" {
		t.Fatal("data not moved")
	}
	for _, former := range []string{filepath.Join(config, "Revo"), filepath.Join(cache, "Revo")} {
		if _, err := os.Stat(former); !os.IsNotExist(err) {
			t.Fatalf("%s still exists", former)
		}
	}
	// A second start finds nothing to move.
	if err := MoveData(config, cache); err != nil {
		t.Fatal(err)
	}
}

func TestMoveDataKeepsWhatIsAlreadyThere(t *testing.T) {
	config, cache := t.TempDir(), t.TempDir()
	write(t, filepath.Join(config, "Revo", "revo.db"), "former")
	write(t, filepath.Join(config, "Obvizard", "obvizard.db"), "current")

	if err := MoveData(config, cache); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(config, "Obvizard", "obvizard.db")) != "current" || read(t, filepath.Join(config, "Revo", "revo.db")) != "former" {
		t.Fatal("existing data was replaced")
	}
}
