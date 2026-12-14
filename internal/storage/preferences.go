package storage

import (
	"encoding/json"
	"strconv"

	"obvizard/internal/agent"
)

// preferencePrefix starts the name of every preference.
const preferencePrefix = "obvizard."

// The preferences the page saves.
const (
	PreferenceAppearance = preferencePrefix + "appearance"
	// PreferenceAccent is the accent colour, one of accents.
	PreferenceAccent      = preferencePrefix + "accent"
	PreferenceEffort      = preferencePrefix + "effort"
	PreferenceWorkspace   = preferencePrefix + "workspace"
	PreferenceClaudeUsage = preferencePrefix + "claudeUsage"
	// The sidebar's width in pixels.
	PreferenceSidebarWidth = preferencePrefix + "sidebarWidth"
)

// accents are the palettes the page offers (frontend/src/lib/palettes.ts). Lagoon, Rose and
// Mocha were removed for sitting next to a severity colour: a saved one is still loaded, and the
// page moves it to its closest successor.
var accents = map[string]bool{
	"gold": true, "arcane": true, "midnight": true, "ocean": true, "fuchsia": true, "graphite": true,
}

// The widths the sidebar can be dragged to.
const (
	minSidebarWidth = 240
	maxSidebarWidth = 400
)

// ValidPreference returns ErrInvalidPreference unless name is known and
// value fits it.
func ValidPreference(name, value string) error {
	var ok bool
	switch name {
	case PreferenceAppearance:
		ok = value == "system" || value == "light" || value == "dark"
	case PreferenceAccent:
		ok = accents[value]
	case PreferenceEffort:
		ok = agent.ValidEffort(value)
	case PreferenceWorkspace, PreferenceClaudeUsage:
		ok = json.Valid([]byte(value))
	case PreferenceSidebarWidth:
		width, err := strconv.Atoi(value)
		ok = err == nil && width >= minSidebarWidth && width <= maxSidebarWidth
	}
	if !ok {
		return ErrInvalidPreference
	}
	return nil
}
