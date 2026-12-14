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

// writableFlag, before the program, names a folder the program may change.
const writableFlag = "--obvizard-writable"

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

// writableAccess is what the program may do inside a writable folder: create,
// change, rename and remove what it saved there.
const writableAccess = unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_REMOVE_DIR |
	unix.LANDLOCK_ACCESS_FS_REMOVE_FILE | unix.LANDLOCK_ACCESS_FS_MAKE_DIR | unix.LANDLOCK_ACCESS_FS_MAKE_REG |
	unix.LANDLOCK_ACCESS_FS_REFER | unix.LANDLOCK_ACCESS_FS_TRUNCATE

func command(ctx context.Context, writable []string, binary string, args []string) *exec.Cmd {
	helper := []string{helperFlag}
	for _, folder := range writable {
		helper = append(helper, writableFlag, folder)
	}
	// /proc/self/exe is read by the new process before it runs anything else:
	// it is Obvizard's own executable, even if it moved since it started.
	return exec.CommandContext(ctx, "/proc/self/exe", append(append(helper, binary), args...)...)
}

// helperArguments splits the helper's arguments into the writable folders and
// the program to run with its own arguments.
func helperArguments(args []string) (writable []string, program []string) {
	for len(args) >= 2 && args[0] == writableFlag {
		writable = append(writable, args[1])
		args = args[2:]
	}
	return writable, args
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
	writable, program := helperArguments(os.Args[2:])
	if len(program) == 0 {
		fmt.Fprintln(os.Stderr, failureMarker, "no program to run")
		os.Exit(126)
	}
	// The restriction applies to this thread, and execve keeps only this thread.
	runtime.LockOSThread()
	if err := restrict(writable); err != nil {
		fmt.Fprintln(os.Stderr, failureMarker, err)
		os.Exit(126)
	}
	err := syscall.Exec(program[0], program, os.Environ())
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
// file outside the writable folders. Reading stays allowed, and so does
// writing to /dev/null.
func restrict(writable []string) error {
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

	for _, folder := range writable {
		if err := allowBeneath(ruleset, folder, access&writableAccess); err != nil {
			return err
		}
	}

	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("set no_new_privs: %w", err)
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, ruleset, 0, 0); errno != 0 {
		return fmt.Errorf("restrict: %w", errno)
	}
	return nil
}

// allowBeneath lets the restricted process do access inside folder.
func allowBeneath(ruleset uintptr, folder string, access uint64) error {
	fd, err := unix.Open(folder, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open writable folder %s: %w", folder, err)
	}
	defer unix.Close(fd)
	rule := unix.LandlockPathBeneathAttr{Allowed_access: access, Parent_fd: int32(fd)}
	if _, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, ruleset, unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&rule)), 0, 0, 0); errno != 0 {
		return fmt.Errorf("allow writable folder %s: %w", folder, errno)
	}
	return nil
}
