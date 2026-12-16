package app

import (
	"log/slog"
	"os"

	"obvizard/internal/github"
	"obvizard/internal/gitrepo"
	"obvizard/internal/tools"
)

// toolRegistry is every tool a check may offer: the generic ones, and those
// of the addons that recognise its pull requests.
func toolRegistry(pulls []github.PullRequest) []tools.Tool {
	return append(tools.Generic(), addons.Tools(pulls)...)
}

// RunToolsIfRequested turns the process into the tool server an assistant
// started, and never returns then. main calls it before anything else.
func RunToolsIfRequested() { tools.RunIfRequested(toolRegistry) }

// newLauncher serves the tools from Obvizard's own program, or returns nil
// when it can't be found: checks then run without them.
func newLauncher(repositories *gitrepo.Store) *tools.Launcher {
	executable, err := os.Executable()
	if err != nil {
		slog.Warn("Obvizard's tools are unavailable: checks run without them", "error", err)
		return nil
	}
	git := ""
	if repositories != nil {
		git = repositories.Git()
	}
	return &tools.Launcher{Executable: executable, Git: git, Registry: toolRegistry}
}
