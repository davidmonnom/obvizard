package app

import (
	"obvizard/internal/claude"
	"obvizard/internal/tools"
)

// ToolInfo is a tool an assistant can use during a check, as Settings lists it.
type ToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ToolGroup is the tools of one origin: an assistant's own, Obvizard's, or
// those an addon adds for its repositories.
type ToolGroup struct {
	Title string `json:"title"`
	// Note says when the tools are available and what bounds them.
	Note  string     `json:"note"`
	Tools []ToolInfo `json:"tools"`
}

// claudeTools describes the tools of its own Claude Code keeps.
var claudeTools = map[string]string{
	"Read": "Reads a file of the code.",
	"Glob": "Finds files by name pattern.",
	"Grep": "Searches the code for a regular expression.",
}

// AssistantTools lists everything an assistant can use during a check: its
// own read-only tools, the tools Obvizard serves, and those of each addon.
// The tools are described here and in their own packages, nowhere else.
func (*WorkspaceService) AssistantTools() []ToolGroup {
	own := ToolGroup{Title: "Claude Code", Note: "Its own tools, kept to reading: it can't edit files, run commands or reach the network."}
	for _, name := range claude.ReadOnlyTools() {
		own.Tools = append(own.Tools, ToolInfo{Name: name, Description: claudeTools[name]})
	}
	groups := []ToolGroup{
		own,
		{
			Title: "Codex", Note: "A sandbox that only reads, without network access.",
			Tools: []ToolInfo{{
				Name:        "shell",
				Description: "Runs read-only commands: rg, grep, find, ls, cat, head, tail and sed -n, and git log, show, diff, blame and grep.",
			}},
		},
		{
			Title: "Obvizard",
			Note:  "Served to either assistant, inside its sandbox. They read the code of the check and run Git with fixed arguments.",
			Tools: describe(tools.Generic()),
		},
	}
	for _, addon := range addons {
		if offered := addon.AllTools(); len(offered) > 0 {
			groups = append(groups, ToolGroup{
				Title: addon.Name(),
				Note:  "Added by Obvizard when a pull request is in a repository of " + addon.Name() + ".",
				Tools: describe(offered),
			})
		}
	}
	return groups
}

func describe(offered []tools.Tool) []ToolInfo {
	listed := make([]ToolInfo, len(offered))
	for i, tool := range offered {
		listed[i] = ToolInfo{Name: tool.Name, Description: tool.Description}
	}
	return listed
}
