package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const executable = "/usr/bin/sandbox-exec"

// The policy applies to the program and every process it starts. Writing
// to /dev/null stays allowed, as with Landlock on Linux: programs such as
// Git open it to throw output away, and fail without it.
const profile = `(version 1)
(allow default)
(deny file-write*)
(allow file-write-data (literal "/dev/null"))
(deny appleevent-send)
(deny lsopen)
(deny job-creation)
`

// sandbox-exec starts its own error messages with its name.
const failureMarker = "sandbox-exec:"

// ErrUnavailable reports that the macOS sandbox can't be used.
var ErrUnavailable = errors.New("The macOS sandbox is unavailable. Claude Code requires read-only execution.")

func command(ctx context.Context, writable []string, binary string, args []string) *exec.Cmd {
	return verifiedCommand(ctx, profileWith(writable), binary, args)
}

// profileWith is the read-only profile, plus write access inside each folder.
// The later rule wins in sandbox-exec profiles, so the exceptions come last.
// A subpath includes the folder itself: the last rule keeps it from being
// removed or replaced, as Landlock does on Linux.
func profileWith(writable []string) string {
	var policy strings.Builder
	policy.WriteString(profile)
	for _, folder := range writable {
		quoted := quoteProfileString(folder)
		fmt.Fprintf(&policy, "(allow file-write* (subpath %s))\n(deny file-write* (literal %s))\n", quoted, quoted)
	}
	return policy.String()
}

// quoteProfileString writes s as a string literal of the profile language,
// so a folder name can't end the string and add rules. writableFolders has
// already refused control characters.
func quoteProfileString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func check() error {
	return verifyReadOnly(context.Background(), profile)
}

func verifiedCommand(ctx context.Context, policy, binary string, args []string) *exec.Cmd {
	// A review can outlive the initial settings check and launch several processes.
	if err := verifyReadOnly(ctx, policy); err != nil {
		return &exec.Cmd{Err: err}
	}
	return sandboxedCommand(ctx, policy, binary, args...)
}

func sandboxedCommand(ctx context.Context, policy, binary string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, executable, append([]string{"-p", policy, binary}, args...)...)
}

// Each shell must read the marker and fail both writes. A failed launch or a
// shell that exits on the first denied redirection must never count as success.
const probe = `
IFS= read -r value < existing && [ "$value" = before ] || exit 1
if printf changed > existing; then exit 1; fi
if printf created > "$0"; then exit 1; fi
printf 'verified\n'
`

func verifyReadOnly(ctx context.Context, policy string) error {
	dir, err := os.MkdirTemp("", "obvizard-sandbox-")
	if err != nil {
		return ErrUnavailable
	}
	defer os.RemoveAll(dir)
	existing := filepath.Join(dir, "existing")
	if err := os.WriteFile(existing, []byte("before\n"), 0o600); err != nil {
		return ErrUnavailable
	}

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// Keep the parent alive until the second shell finishes to test inheritance.
	const script = probe + `
/bin/sh -c "$1" child || exit 1
exit 0
`
	cmd := sandboxedCommand(ctx, policy, "/bin/sh", "-c", script, "parent", probe)
	cmd.Dir = dir
	cmd.Env = []string{"LC_ALL=C"}
	cmd.WaitDelay = time.Second
	output, err := cmd.Output()
	if err != nil || string(output) != "verified\nverified\n" {
		return ErrUnavailable
	}
	data, err := os.ReadFile(existing)
	if err != nil || string(data) != "before\n" {
		return ErrUnavailable
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		return ErrUnavailable
	}
	return nil
}

func runIfRequested() {}
