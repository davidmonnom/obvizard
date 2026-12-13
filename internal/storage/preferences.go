package storage

import (
	"encoding/json"
	"strconv"

	"obvizard/internal/review"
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

// accents are the palettes the page offers (frontend/src/lib/palettes.ts).
var accents = map[string]bool{
	"arcane": true, "midnight": true, "ocean": true, "lagoon": true,
	"fuchsia": true, "rose": true, "mocha": true, "graphite": true,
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
		ok = review.ValidEffort(value)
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
