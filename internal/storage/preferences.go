package storage

import (
	"encoding/json"
	"slices"
	"strconv"

	"obvizard/internal/agent"
)

// preferencePrefix starts the name of every preference.
const preferencePrefix = "obvizard."

// Preference names a preference the page saves. The page takes the names
// from here, through its bindings.
type Preference string

const (
	PreferenceAppearance Preference = preferencePrefix + "appearance"
	// PreferenceAccent is the accent colour, an Accent.
	PreferenceAccent    Preference = preferencePrefix + "accent"
	PreferenceEffort    Preference = preferencePrefix + "effort"
	PreferenceWorkspace Preference = preferencePrefix + "workspace"
	// PreferenceClaudeUsage is the last rate limits Claude Code reported.
	// Codex is asked for its own when they are shown, so none are saved.
	PreferenceClaudeUsage Preference = preferencePrefix + "claudeUsage"
	// PreferenceSidebarWidth is the sidebar's width in pixels.
	PreferenceSidebarWidth Preference = preferencePrefix + "sidebarWidth"
)

// Accent names an accent colour. The page holds the colours of each one
// (frontend/src/lib/palettes.ts) and takes the names from here.
type Accent string

// Lagoon, Rose and Mocha were removed for sitting next to a severity colour:
// a saved one is still loaded, and the page moves it to its closest successor.
const (
	AccentGold     Accent = "gold"
	AccentArcane   Accent = "arcane"
	AccentMidnight Accent = "midnight"
	AccentOcean    Accent = "ocean"
	AccentFuchsia  Accent = "fuchsia"
	AccentGraphite Accent = "graphite"
)

// Accents are the accent colours a person can choose, in the order shown.
func Accents() []Accent {
	return []Accent{AccentGold, AccentArcane, AccentMidnight, AccentOcean, AccentFuchsia, AccentGraphite}
}

// The widths the sidebar can be dragged to, in pixels.
const (
	MinSidebarWidth = 240
	MaxSidebarWidth = 400
)

// ValidPreference returns ErrInvalidPreference unless name is known and
// value fits it.
func ValidPreference(name Preference, value string) error {
	var ok bool
	switch name {
	case PreferenceAppearance:
		ok = value == "system" || value == "light" || value == "dark"
	case PreferenceAccent:
		ok = slices.Contains(Accents(), Accent(value))
	case PreferenceEffort:
		ok = agent.ValidEffort(value)
	case PreferenceWorkspace, PreferenceClaudeUsage:
		ok = json.Valid([]byte(value))
	case PreferenceSidebarWidth:
		width, err := strconv.Atoi(value)
		ok = err == nil && width >= MinSidebarWidth && width <= MaxSidebarWidth
	}
	if !ok {
		return ErrInvalidPreference
	}
	return nil
}
