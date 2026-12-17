package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

const (
	// packagePath is where the Debian package installs Obvizard. Only root
	// writes there, so Wails can't swap the executable as it does for the
	// archive: the new package is installed instead.
	packagePath = "/usr/bin/obvizard"
	// packageAsset is the release asset an installed package updates from.
	packageAsset = "obvizard-linux-amd64.deb"
	// pkexecDismissed is how pkexec exits when the password window is closed.
	pkexecDismissed = 126
)

// UpdateStage is a step of the update of an installed package.
type UpdateStage string

const (
	UpdateDownloading UpdateStage = "downloading"
	UpdateVerifying   UpdateStage = "verifying"
	// UpdateAuthorizing lasts from the password window to the end of the
	// installation: the app can't tell the two apart.
	UpdateAuthorizing UpdateStage = "authorizing"
	UpdateRestarting  UpdateStage = "restarting"
)

// UpdateProgress tells the page how far the update of an installed package
// is. The archive's update reports through Wails' own events.
type UpdateProgress struct {
	Stage UpdateStage `json:"stage"`
	// Percent is how much is downloaded, or 0 when the size is unknown.
	Percent int `json:"percent"`
}

// updateError is a failure worded for the user, shown as it is.
type updateError string

func (e updateError) Error() string { return string(e) }

// installedByPackage tells whether this is the executable of the package.
func installedByPackage() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe == packagePath
}

// packageEngine updates an installed package: it downloads the new one,
// checks it against the release's checksum and has apt install it, for which
// the desktop asks for the password.
type packageEngine struct {
	check    func(context.Context) (*updater.Release, error)
	download func(ctx context.Context, release *updater.Release, dst io.Writer, progress func(written, total int64)) error
	install  func(ctx context.Context, path string) error
	restart  func() error
	events   emitter

	mu      sync.Mutex
	release *updater.Release
}

func newPackageEngine(check func(context.Context) (*updater.Release, error), provider updater.Provider, events emitter, quit func()) *packageEngine {
	return &packageEngine{
		check: check, download: provider.Download, events: events,
		install: installPackage,
		restart: func() error { return reopen(packagePath, quit) },
	}
}

func (e *packageEngine) emit(stage UpdateStage, percent int) {
	if e.events != nil {
		e.events.Emit(EventUpdateProgress, UpdateProgress{Stage: stage, Percent: percent})
	}
}

func (e *packageEngine) Check(ctx context.Context) (*updater.Release, error) {
	release, err := e.check(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.release = nil
	if err == nil {
		e.release = release
	}
	return release, err
}

func (e *packageEngine) DownloadAndInstall(ctx context.Context) error {
	e.mu.Lock()
	release := e.release
	e.mu.Unlock()
	if release == nil || release.Verification == nil || release.Verification.DigestAlgo != "sha256" {
		return errors.New("no verifiable release to install")
	}
	// Private to this user until root reads it: nobody else can replace the
	// package between the checksum and the installation.
	dir, err := os.MkdirTemp("", "obvizard-update-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, packageAsset)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	digest := sha256.New()
	e.emit(UpdateDownloading, 0)
	last := 0
	err = e.download(ctx, release, io.MultiWriter(file, digest), func(written, total int64) {
		if total <= 0 {
			return
		}
		if percent := int(min(100, 100*written/total)); percent != last {
			last = percent
			e.emit(UpdateDownloading, percent)
		}
	})
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	e.emit(UpdateVerifying, 0)
	if !bytes.Equal(digest.Sum(nil), release.Verification.Digest) {
		return errors.New("digest mismatch")
	}
	e.emit(UpdateAuthorizing, 0)
	return e.install(ctx, path)
}

func (e *packageEngine) Restart(context.Context) error {
	e.emit(UpdateRestarting, 0)
	return e.restart()
}

// installPackage has apt install the package as root. pkexec shows the
// desktop's password window and runs nothing unless the user allows it.
func installPackage(ctx context.Context, path string) error {
	pkexec, err := exec.LookPath("pkexec")
	if err != nil {
		return updateError("Updating an installed package needs pkexec. Install it, or install the new package from GitHub Releases yourself.")
	}
	// Absolute, because pkexec gives root its own PATH.
	const apt = "/usr/bin/apt-get"
	if _, err := os.Stat(apt); err != nil {
		return updateError("Updating an installed package needs apt. Install the new package from GitHub Releases yourself.")
	}
	err = exec.CommandContext(ctx, pkexec, apt, "install", "--yes", path).Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == pkexecDismissed {
		return updateError("The update was not installed: the password window was closed.")
	}
	if err != nil {
		return updateError("Could not install the update. Install the new package from GitHub Releases yourself.")
	}
	return nil
}

// reopen starts the installed executable once this process has gone, so the
// new window never shares the database with the old one, then quits.
func reopen(path string, quit func()) error {
	wait := exec.Command("/bin/sh", "-c", `while kill -0 "$1" 2>/dev/null; do sleep 0.2; done; exec "$2"`,
		"sh", strconv.Itoa(os.Getpid()), path)
	// Its own session, so it outlives the window it waits for.
	wait.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := wait.Start(); err != nil {
		return err
	}
	_ = wait.Process.Release()
	// The page gets its answer before the window closes.
	go quit()
	return nil
}
