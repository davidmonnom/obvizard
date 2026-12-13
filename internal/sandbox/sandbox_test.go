//go:build darwin || linux

package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The tests start this test binary as the helper, as the app starts itself.
func TestMain(m *testing.M) {
	RunIfRequested()
	os.Exit(m.Run())
}

// requireSandbox skips a test without Landlock, unless CI asks for it.
func requireSandbox(t *testing.T) {
	t.Helper()
	if err := Check(); err != nil {
		if os.Getenv("OBVIZARD_REQUIRE_SANDBOX") != "" {
			t.Fatal(err)
		}
		t.Skip("the sandbox is unavailable here")
	}
}

func TestCommandReadsButCannotWrite(t *testing.T) {
	requireSandbox(t)
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing")
	if err := os.WriteFile(existing, []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}

	output, err := Command(context.Background(), "/bin/sh", "-c", "cat "+existing).CombinedOutput()
	if err != nil || string(output) != "before" {
		t.Fatalf("reading in the sandbox = %q, %v", output, err)
	}
	// Linux allows /dev/null, which some programs open for writing; macOS doesn't.
	if runtime.GOOS == "linux" {
		if output, err := Command(context.Background(), "/bin/sh", "-c", "echo x > /dev/null").CombinedOutput(); err != nil {
			t.Fatalf("writing to /dev/null in the sandbox = %q, %v", output, err)
		}
	}

	for _, script := range []string{
		"echo after > " + existing,
		": > " + existing,
		"rm " + existing,
		"touch " + filepath.Join(dir, "created"),
		"mkdir " + filepath.Join(dir, "folder"),
		"mv " + existing + " " + filepath.Join(dir, "moved"),
	} {
		if output, err := Command(context.Background(), "/bin/sh", "-c", script).CombinedOutput(); err == nil {
			t.Errorf("%q succeeded in the sandbox: %q", script, output)
		}
	}
	if data, err := os.ReadFile(existing); err != nil || string(data) != "before" {
		t.Fatalf("the file changed: %q, %v", data, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("the sandbox created files: %v", entries)
	}
}

func TestHelperReportsAMissingProgram(t *testing.T) {
	requireSandbox(t)
	output, err := Command(context.Background(), "/nonexistent/program").CombinedOutput()
	if err == nil || !Failed(string(output)) || !strings.Contains(strings.ToLower(string(output)), "no such file") {
		t.Fatalf("output = %q, %v", output, err)
	}
}
