package gitrepo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"time"
)

// minimumVersion is the oldest Git that reads GIT_CONFIG_GLOBAL, which keeps
// the user's own configuration out of Obvizard's commands.
var minimumVersion = [2]int{2, 32}

// ErrUnavailable reports that no usable Git was found: checks then download
// archives, without history.
var ErrUnavailable = errors.New("Git 2.32 or newer was not found. Checks download the code without its history.")

var versionLine = regexp.MustCompile(`^git version ([0-9]+)\.([0-9]+)`)

// Find returns a Git executable recent enough for Obvizard.
//
// On macOS, /usr/bin/git is a stub that offers to install the developer tools
// when they are missing, in a window: it is only used when they are there.
func Find(ctx context.Context) (string, error) {
	for _, candidate := range candidates() {
		path, err := exec.LookPath(candidate)
		if err != nil {
			continue
		}
		if runtime.GOOS == "darwin" && path == "/usr/bin/git" && !developerToolsInstalled() {
			continue
		}
		if supported(ctx, path) {
			return path, nil
		}
	}
	return "", ErrUnavailable
}

// candidates are where Git usually is. Apps started from the Finder or a
// desktop launcher don't inherit the shell's PATH.
func candidates() []string {
	if runtime.GOOS == "darwin" {
		return []string{
			"/opt/homebrew/bin/git", "/usr/local/bin/git",
			"/Library/Developer/CommandLineTools/usr/bin/git",
			"/Applications/Xcode.app/Contents/Developer/usr/bin/git",
			"git", "/usr/bin/git",
		}
	}
	return []string{"git", "/usr/bin/git", "/usr/local/bin/git", "/home/linuxbrew/.linuxbrew/bin/git"}
}

func developerToolsInstalled() bool {
	for _, path := range []string{"/Library/Developer/CommandLineTools/usr/bin/git", "/Applications/Xcode.app/Contents/Developer/usr/bin/git"} {
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return false
}

func supported(ctx context.Context, path string) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "version")
	cmd.Env = Environment("")
	output, err := cmd.Output()
	if err != nil {
		return false
	}
	return versionSupported(string(output))
}

func versionSupported(output string) bool {
	match := versionLine.FindStringSubmatch(output)
	if match == nil {
		return false
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	return major > minimumVersion[0] || (major == minimumVersion[0] && minor >= minimumVersion[1])
}
