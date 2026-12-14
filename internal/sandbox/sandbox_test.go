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

func TestCommandWritableAllowsOnlyItsFolders(t *testing.T) {
	requireSandbox(t)
	parent := t.TempDir()
	allowed := filepath.Join(parent, "allowed folder")
	if err := os.Mkdir(allowed, 0o700); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(parent, "existing")
	if err := os.WriteFile(existing, []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(script string) ([]byte, error) {
		return CommandWritable(context.Background(), []string{allowed}, "/bin/sh", "-c", script).CombinedOutput()
	}

	// A child process keeps the exception, as an assistant's own tools would.
	inside := filepath.Join(allowed, "session.jsonl")
	if output, err := run(`/bin/sh -c 'mkdir "$0/sub" && echo saved > "$0/session.jsonl" && mv "$0/session.jsonl" "$0/sub/s" && mv "$0/sub/s" "$0/session.jsonl"' "` + allowed + `"`); err != nil {
		t.Fatalf("writing inside the writable folder = %q, %v", output, err)
	}
	if data, err := os.ReadFile(inside); err != nil || string(data) != "saved\n" {
		t.Fatalf("the saved file = %q, %v", data, err)
	}

	for _, script := range []string{
		"echo after > " + existing,
		"touch '" + filepath.Join(parent, "created") + "'",
		"mkdir '" + filepath.Join(parent, "folder") + "'",
		"mv '" + inside + "' '" + filepath.Join(parent, "moved") + "'",
		"rmdir '" + allowed + "/sub'; rm -r '" + allowed + "' && test ! -e '" + allowed + "'",
	} {
		if output, err := run(script); err == nil {
			t.Errorf("%q succeeded in the sandbox: %q", script, output)
		}
	}
	if data, err := os.ReadFile(existing); err != nil || string(data) != "before" {
		t.Fatalf("the file outside changed: %q, %v", data, err)
	}
	if entries, _ := os.ReadDir(parent); len(entries) != 2 {
		t.Fatalf("the sandbox changed the parent folder: %v", entries)
	}
}

func TestCommandWritableRefusesUnsafeFolders(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, folder := range map[string]string{
		"relative":          "relative/folder",
		"missing":           filepath.Join(t.TempDir(), "missing"),
		"file":              file,
		"root":              "/",
		"control character": t.TempDir() + "\n(allow default)",
	} {
		t.Run(name, func(t *testing.T) {
			cmd := CommandWritable(context.Background(), []string{folder}, "/usr/bin/true")
			if err := cmd.Run(); err == nil || cmd.Process != nil {
				t.Fatalf("the command started with writable folder %q", folder)
			}
		})
	}
}
