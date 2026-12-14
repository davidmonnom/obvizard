package claude

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Claude Code keeps each conversation in
// <config folder>/projects/<folder slug>/<session>.jsonl, where the slug is
// the real path of the folder it ran in. A conversation can only be resumed
// from that same folder.

// configFolder is where Claude Code keeps its settings and conversations.
func configFolder() (string, error) {
	if folder := os.Getenv("CLAUDE_CONFIG_DIR"); folder != "" {
		return folder, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude"), nil
}

// TranscriptFolder is the folder where Claude Code keeps the conversations
// it has in dir. It is only used by Obvizard's conversations when dir is.
func TranscriptFolder(dir string) (string, error) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	config, err := configFolder()
	if err != nil {
		return "", err
	}
	return filepath.Join(config, "projects", projectSlug(real)), nil
}

// projectSlug is how Claude Code names the folder of a project: its path,
// with every character but ASCII letters and digits replaced by a dash.
// Claude Code shortens very long slugs; Obvizard's folders are short.
func projectSlug(path string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, path)
}

// transcriptPath is the file of one conversation.
func transcriptPath(folder, session string) string {
	return filepath.Join(folder, session+".jsonl")
}

// hasTranscript reports whether Claude Code still has the conversation.
// Claude Code deletes old conversations after a while (30 days by default).
func hasTranscript(folder, session string) bool {
	if !validSession(session) {
		return false
	}
	info, err := os.Stat(transcriptPath(folder, session))
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

// prepareTranscriptFolder creates the folder before Claude Code starts, as
// the sandbox only lets it write inside a folder that exists.
func prepareTranscriptFolder(dir string) (string, error) {
	folder, err := TranscriptFolder(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", fmt.Errorf("Could not prepare the Claude Code conversation folder: %w", err)
	}
	return folder, nil
}

// RemoveTranscripts deletes the conversations Claude Code kept for dir.
func RemoveTranscripts(dir string) error {
	config, err := configFolder()
	if err != nil {
		return err
	}
	// dir may already be gone: its parent then gives the real path.
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		parent, parentErr := filepath.EvalSymlinks(filepath.Dir(dir))
		if parentErr != nil {
			return nil
		}
		real = filepath.Join(parent, filepath.Base(dir))
	}
	return os.RemoveAll(filepath.Join(config, "projects", projectSlug(real)))
}

// newSession returns a random UUID (version 4), the form Claude Code expects.
func newSession() string {
	var id [16]byte
	_, _ = rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16])
}

// validSession accepts only a UUID, so a session never names another path.
func validSession(session string) bool {
	if len(session) != 36 {
		return false
	}
	for i, r := range session {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
				return false
			}
		}
	}
	return true
}
