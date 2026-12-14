// Package assistantfiles names the files and folders that configure Claude
// Code and Codex. A repository under review may contain them, written by
// anyone: the code an assistant reads never has them, whether it comes from
// an archive or a Git worktree, so they can't act as instructions or settings.
package assistantfiles

import "strings"

// Folders and Files are spelled as the assistants look for them.
var (
	Folders = []string{".claude", ".codex", ".agents"}
	Files   = []string{".mcp.json", "CLAUDE.md", "CLAUDE.local.md", "AGENTS.md", "AGENTS.override.md"}
)

// Reserved reports whether a file or folder name, in any case, is Git's own
// folder or one of the assistants' files and folders.
func Reserved(name string) bool {
	if strings.EqualFold(name, ".git") {
		return true
	}
	for _, list := range [][]string{Folders, Files} {
		for _, reserved := range list {
			if strings.EqualFold(name, reserved) {
				return true
			}
		}
	}
	return false
}
