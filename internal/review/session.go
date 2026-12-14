package review

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"obvizard/internal/github"
	"obvizard/internal/snapshot"
	"obvizard/internal/sourcecache"
)

//go:embed prompts/chat.md
var chatRules string

const (
	chatPromptName = "chat-prompt.md"
	// restoringSuffix marks a code folder being restored: a folder without it
	// is complete. GitHub repository names never contain "~", so it never
	// names the folder of another repository.
	restoringSuffix = "~restoring"
)

// writeSnapshot writes the code of s into destination, from the cache or
// GitHub. A deleted fork has no head repository: GitHub serves its commits
// from the base repository.
func writeSnapshot(ctx context.Context, writer snapshot.Writer, s Snapshot, destination string, progress func(string)) error {
	label := sourcecache.Label{Repository: s.Repository, Branch: s.Branch, PullURL: s.PullURL, Title: s.Title}
	err := writer.Write(ctx, s.Remote, s.SHA, destination, label, progress)
	if errors.Is(err, github.ErrUnavailable) && !strings.EqualFold(s.Remote, s.Repository) {
		if removeErr := os.RemoveAll(destination); removeErr != nil {
			return removeErr
		}
		err = writer.Write(ctx, s.Repository, s.SHA, destination, label, progress)
	}
	return err
}

// snapshotFolder is where a snapshot's code goes in dir. A folder name is a
// repository name: it can't leave dir.
func snapshotFolder(dir string, s Snapshot) (string, error) {
	if s.Folder == "" || !filepath.IsLocal(s.Folder) || strings.ContainsAny(s.Folder, `/\`) {
		return "", fmt.Errorf("invalid snapshot folder %q", s.Folder)
	}
	return filepath.Join(dir, s.Folder), nil
}

// Restore brings back the code folders Prune removed, at the same commits, so
// the assistant finds the files where it read them. Each folder is written
// under another name first, so a folder that exists is always complete.
func Restore(ctx context.Context, writer snapshot.Writer, dir string, snapshots []Snapshot, progress func(string)) error {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return errors.New("The code of this check is no longer on this computer.")
	}
	for _, s := range snapshots {
		folder, err := snapshotFolder(dir, s)
		if err != nil {
			return err
		}
		if _, err := os.Stat(folder); err == nil {
			continue
		}
		partial := folder + restoringSuffix
		if err := os.RemoveAll(partial); err != nil {
			return err
		}
		report := func(message string) { progress(s.Folder + " · " + message) }
		if err := writeSnapshot(ctx, writer, s, partial, report); err != nil {
			os.RemoveAll(partial)
			return fmt.Errorf("%s sources at commit %.*s: %w", s.Folder, shortSHA, s.SHA, err)
		}
		if err := os.Rename(partial, folder); err != nil {
			os.RemoveAll(partial)
			return err
		}
	}
	return nil
}

// Prune removes the code folders of an analysis folder, and any left half
// restored. The diffs and prompts stay.
func Prune(dir string, snapshots []Snapshot) error {
	var errs []error
	for _, s := range snapshots {
		folder, err := snapshotFolder(dir, s)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, os.RemoveAll(folder), os.RemoveAll(folder+restoringSuffix))
	}
	return errors.Join(errs...)
}

// WriteChatPrompt writes the rules of a conversation about the check in dir:
// the conversation rules, then the review's own rules and guidelines, which
// still say what matters to the person.
func WriteChatPrompt(dir string) (string, error) {
	path := filepath.Join(dir, chatPromptName)
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		return path, nil
	}
	review, err := os.ReadFile(filepath.Join(dir, reviewPromptName))
	if err != nil {
		return "", errors.New("The rules of this check are no longer on this computer.")
	}
	content := chatRules + "\n\nRules and operator instructions the review followed:\n\n" + string(review)
	if err := os.WriteFile(path, []byte(content), 0o400); err != nil {
		return "", fmt.Errorf("Could not prepare the conversation rules: %w", err)
	}
	return path, nil
}

// Exchange is one message of a conversation about a check.
type Exchange struct {
	// Role is "user" or "assistant".
	Role string `json:"role"`
	Text string `json:"text"`
}

// SeedMessage starts a new conversation when the assistant no longer has the
// one that wrote the report: it gives the report and what was said since,
// then the new message.
func SeedMessage(report json.RawMessage, history []Exchange, message string) (string, error) {
	var seed strings.Builder
	seed.WriteString("You wrote the review below earlier, but that conversation is no longer available. ")
	seed.WriteString("Read the code again when you need to check something.\n\nYour review, as JSON:\n")
	compact, err := json.Marshal(report)
	if err != nil {
		return "", err
	}
	seed.Write(compact)
	if len(history) > 0 {
		transcript, err := json.Marshal(history)
		if err != nil {
			return "", err
		}
		seed.WriteString("\n\nThe conversation about it so far, as JSON:\n")
		seed.Write(transcript)
	}
	seed.WriteString("\n\nThe person's new message:\n")
	seed.WriteString(message)
	return seed.String(), nil
}
