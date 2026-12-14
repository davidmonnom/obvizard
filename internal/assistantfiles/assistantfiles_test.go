package assistantfiles

import "testing"

func TestReservedIgnoresCase(t *testing.T) {
	for _, name := range []string{".git", ".GIT", ".claude", ".Codex", ".agents", ".mcp.json", "claude.md", "CLAUDE.local.md", "Agents.MD", "AGENTS.override.md"} {
		if !Reserved(name) {
			t.Errorf("%s is not reserved", name)
		}
	}
	for _, name := range []string{"README.md", "claude", "agents", ".github", "CLAUDE.md.txt", "models.py"} {
		if Reserved(name) {
			t.Errorf("%s is reserved", name)
		}
	}
}
