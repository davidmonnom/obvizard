package webkit

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fakeBwrap writes a bubblewrap stand-in that prints output and exits with code.
func fakeBwrap(t *testing.T, output string, code int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bwrap")
	script := "#!/bin/sh\necho '" + output + "' >&2\nexit " + strconv.Itoa(code) + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// setting writes a stand-in for the AppArmor restriction setting.
func setting(t *testing.T, value string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "restrict")
	if err := os.WriteFile(path, []byte(value+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheckExplainsABlockedSandbox(t *testing.T) {
	t.Setenv(sandboxDisabled, "")
	bwrap := fakeBwrap(t, "bwrap: setting up uid map: Permission denied", 1)
	err := checkWith(setting(t, "1"), bwrap)
	if err == nil {
		t.Fatal("expected an error when bubblewrap fails under the restriction")
	}
	for _, want := range []string{"setting up uid map: Permission denied", instructions} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestCheckAcceptsAWorkingSandbox(t *testing.T) {
	t.Setenv(sandboxDisabled, "")
	if err := checkWith(setting(t, "1"), fakeBwrap(t, "", 0)); err != nil {
		t.Fatalf("a profile allows bubblewrap, yet: %v", err)
	}
}

func TestCheckIgnoresBubblewrapWithoutTheRestriction(t *testing.T) {
	t.Setenv(sandboxDisabled, "")
	failing := fakeBwrap(t, "some other failure", 1)
	if err := checkWith(setting(t, "0"), failing); err != nil {
		t.Fatalf("restriction off, yet: %v", err)
	}
	if err := checkWith(filepath.Join(t.TempDir(), "missing"), failing); err != nil {
		t.Fatalf("no AppArmor setting, yet: %v", err)
	}
}

func TestCheckRespectsADisabledSandbox(t *testing.T) {
	t.Setenv(sandboxDisabled, "1")
	if err := checkWith(setting(t, "1"), fakeBwrap(t, "denied", 1)); err != nil {
		t.Fatalf("WebKit runs without its sandbox, yet: %v", err)
	}
}
