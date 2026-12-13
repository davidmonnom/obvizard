package github

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Token returns a GitHub token from GH_TOKEN, GITHUB_TOKEN or the gh CLI
// session, or "" to read public repositories anonymously.
func Token(ctx context.Context) string {
	for _, key := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if token := strings.TrimSpace(os.Getenv(key)); token != "" {
			return token
		}
	}
	gh := ghExecutable()
	if gh == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, gh, "auth", "token", "--hostname", "github.com").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

// ghExecutable finds gh on PATH, or where Homebrew and the usual packages put
// it: apps started from the Finder or a desktop launcher don't inherit the
// shell's PATH.
func ghExecutable() string {
	if path, err := exec.LookPath("gh"); err == nil {
		return path
	}
	for _, path := range []string{"/opt/homebrew/bin/gh", "/usr/local/bin/gh", "/usr/bin/gh", "/home/linuxbrew/.linuxbrew/bin/gh", "/snap/bin/gh"} {
		if _, err := exec.LookPath(path); err == nil {
			return path
		}
	}
	return ""
}
