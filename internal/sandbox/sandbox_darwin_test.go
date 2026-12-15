package sandbox

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReadOnlyProbe(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "probe files")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", dir)
	if err := Check(); err != nil {
		t.Fatal(err)
	}
	for name, policy := range map[string]string{
		"writes allowed":   "(version 1)(allow default)",
		"reads denied":     profile + "(deny file-read-data)",
		"child can create": profile + `(allow file-write* (regex #"/child$"))`,
		"invalid profile":  "(invalid)",
	} {
		t.Run(name, func(t *testing.T) {
			cmd := verifiedCommand(t.Context(), policy, "/usr/bin/true", nil)
			if err := cmd.Run(); !errors.Is(err, ErrUnavailable) || cmd.Process != nil {
				t.Fatalf("unverified command started or returned the wrong error: process=%v err=%v", cmd.Process, err)
			}
		})
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("sandbox probes left files behind: %v, %v", entries, err)
	}
}

func TestProfileQuotesWritableFolders(t *testing.T) {
	policy := profileWith([]string{`/tmp/a "b" \ c`})
	quoted := `"/tmp/a \"b\" \\ c"`
	want := profile + "(allow file-write* (subpath " + quoted + "))\n(deny file-write* (literal " + quoted + "))\n"
	if policy != want {
		t.Fatalf("profile = %q, want %q", policy, want)
	}
}

// Git opens /dev/null for writing to throw output away: its diff failed in
// the sandbox while every other file stayed read-only.
func TestProfileAllowsWritingToDevNull(t *testing.T) {
	output, err := sandboxedCommand(t.Context(), profile, "/bin/sh", "-c", "printf x > /dev/null && printf ok").CombinedOutput()
	if err != nil || string(output) != "ok" {
		t.Fatalf("writing to /dev/null failed in the sandbox: %v: %s", err, output)
	}
}
