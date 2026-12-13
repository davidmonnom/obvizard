package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// helperFlag, as the first argument, starts Obvizard as the sandbox helper.
const helperFlag = "--obvizard-read-only-helper"

// The helper starts its error messages with this.
const failureMarker = "obvizard-sandbox:"

// ErrUnavailable reports that Landlock can't be used.
var ErrUnavailable = errors.New("The Linux sandbox (Landlock, Linux 5.13 or newer) is unavailable. Claude Code requires read-only execution.")

// Every way to change the file system that Landlock can deny: writing,
// creating, removing, renaming and truncating files, whatever the path.
const denied = unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_REMOVE_DIR |
	unix.LANDLOCK_ACCESS_FS_REMOVE_FILE | unix.LANDLOCK_ACCESS_FS_MAKE_CHAR |
	unix.LANDLOCK_ACCESS_FS_MAKE_DIR | unix.LANDLOCK_ACCESS_FS_MAKE_REG |
	unix.LANDLOCK_ACCESS_FS_MAKE_SOCK | unix.LANDLOCK_ACCESS_FS_MAKE_FIFO |
	unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK | unix.LANDLOCK_ACCESS_FS_MAKE_SYM

func command(ctx context.Context, binary string, args []string) *exec.Cmd {
	// /proc/self/exe is read by the new process before it runs anything else:
	// it is Obvizard's own executable, even if it moved since it started.
	return exec.CommandContext(ctx, "/proc/self/exe", append([]string{helperFlag, binary}, args...)...)
}

func check() error {
	if _, err := abi(); err != nil {
		return ErrUnavailable
	}
	return nil
}

func runIfRequested() {
	if len(os.Args) < 3 || os.Args[1] != helperFlag {
		return
	}
	// The restriction applies to this thread, and execve keeps only this thread.
	runtime.LockOSThread()
	if err := restrict(); err != nil {
		fmt.Fprintln(os.Stderr, failureMarker, err)
		os.Exit(126)
	}
	err := syscall.Exec(os.Args[2], os.Args[2:], os.Environ())
	fmt.Fprintln(os.Stderr, failureMarker, err)
	os.Exit(126)
}

// abi returns the Landlock version the kernel offers.
func abi() (int, error) {
	version, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		return 0, errno
	}
	if version < 1 {
		return 0, ErrUnavailable
	}
	return int(version), nil
}

// restrict forbids this thread, and every process it starts, to change any
// file. Reading stays allowed, and so does writing to /dev/null.
func restrict() error {
	version, err := abi()
	if err != nil {
		return ErrUnavailable
	}
	access := uint64(denied)
	if version >= 2 {
		access |= unix.LANDLOCK_ACCESS_FS_REFER
	}
	if version >= 3 {
		access |= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	// Only the first field: older kernels don't know the others.
	attr := unix.LandlockRulesetAttr{Handled_access_fs: access}
	ruleset, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr.Handled_access_fs), 0)
	if errno != 0 {
		return fmt.Errorf("create the ruleset: %w", errno)
	}
	defer unix.Close(int(ruleset))

	null, err := unix.Open("/dev/null", unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open /dev/null: %w", err)
	}
	defer unix.Close(null)
	rule := unix.LandlockPathBeneathAttr{Allowed_access: access & (unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE), Parent_fd: int32(null)}
	if _, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, ruleset, unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&rule)), 0, 0, 0); errno != 0 {
		return fmt.Errorf("allow /dev/null: %w", errno)
	}

	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("set no_new_privs: %w", err)
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, ruleset, 0, 0); errno != 0 {
		return fmt.Errorf("restrict: %w", errno)
	}
	return nil
}
