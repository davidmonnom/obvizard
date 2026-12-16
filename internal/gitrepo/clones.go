package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// usedMarker is a file in each clone whose time says when a check last
// checked code out of it.
const usedMarker = "obvizard-used"

// ErrInUse reports that a clone can't be removed while a check or a
// conversation reads code out of it.
var ErrInUse = errors.New("A check or a conversation is reading this repository. Try again once it ends.")

// Clone describes a repository's clone, for Settings.
type Clone struct {
	// Repository is "owner/name", as the clone fetches it from GitHub.
	Repository string `json:"repository"`
	Bytes      int64  `json:"bytes"`
	// LastUsed is when a check last read code out of it, in Unix
	// milliseconds, or zero when none did.
	LastUsed int64 `json:"lastUsed"`
	// Commits counts the commits checks read, which the clone keeps.
	Commits int `json:"commits"`
	// InUse says a check or a conversation reads code out of it now.
	InUse bool `json:"inUse"`
}

// markUsed records that a check read code out of the clone at repo.
func markUsed(repo string) {
	marker := filepath.Join(repo, usedMarker)
	now := time.Now()
	if err := os.Chtimes(marker, now, now); errors.Is(err, os.ErrNotExist) {
		os.WriteFile(marker, nil, 0o600)
	}
}

// Clones lists the clones, most recently used first.
func (s *Store) Clones(ctx context.Context) ([]Clone, error) {
	owners, err := os.ReadDir(s.root)
	if errors.Is(err, os.ErrNotExist) {
		return []Clone{}, nil
	}
	if err != nil {
		return nil, err
	}
	clones := []Clone{}
	for _, owner := range owners {
		if !owner.IsDir() {
			continue
		}
		repos, err := os.ReadDir(filepath.Join(s.root, owner.Name()))
		if err != nil {
			return nil, err
		}
		for _, entry := range repos {
			name, ok := strings.CutSuffix(entry.Name(), ".git")
			if !entry.IsDir() || !ok {
				// Clones being set up end in "~init".
				continue
			}
			clones = append(clones, s.describe(ctx, owner.Name()+"/"+name, filepath.Join(s.root, owner.Name(), entry.Name())))
		}
	}
	sort.SliceStable(clones, func(i, j int) bool { return clones[i].LastUsed > clones[j].LastUsed })
	return clones, nil
}

func (s *Store) describe(ctx context.Context, fallback, repo string) Clone {
	c := Clone{Repository: fallback, Bytes: folderSize(repo), InUse: inUse(repo)}
	if url, err := s.output(ctx, repo, "config", "--get", "remote.origin.url"); err == nil {
		name := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(string(url)), "https://github.com/"), ".git")
		if repositoryName.MatchString(name) {
			c.Repository = name
		}
	}
	if info, err := os.Stat(filepath.Join(repo, usedMarker)); err == nil {
		c.LastUsed = info.ModTime().UnixMilli()
	}
	if refs, err := s.output(ctx, repo, "for-each-ref", "--format=x", keepPrefix); err == nil {
		c.Commits = strings.Count(string(refs), "\n")
	}
	if lock := s.repositoryLock(c.Repository); lock.TryLock() {
		lock.Unlock()
	} else {
		c.InUse = true
	}
	return c
}

// folderSize adds up the files under dir.
func folderSize(dir string) int64 {
	var total int64
	filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// inUse reports whether a worktree of the clone at repo still has its folder:
// a check or a conversation reads it.
func inUse(repo string) bool {
	worktrees, err := os.ReadDir(filepath.Join(repo, "worktrees"))
	if err != nil {
		return false
	}
	for _, worktree := range worktrees {
		link, err := os.ReadFile(filepath.Join(repo, "worktrees", worktree.Name(), "gitdir"))
		if err != nil {
			continue
		}
		if _, err := os.Stat(strings.TrimSpace(string(link))); err == nil {
			return true
		}
	}
	return false
}

// RemoveClone deletes a repository's clone. The next check of it clones it
// again. It refuses while a check or a conversation reads code out of it.
func (s *Store) RemoveClone(repository string) error {
	if !repositoryName.MatchString(repository) || strings.Contains(repository, "..") {
		return fmt.Errorf("invalid repository %q", repository)
	}
	lock := s.repositoryLock(repository)
	if !lock.TryLock() {
		return ErrInUse
	}
	defer lock.Unlock()
	path := s.clonePath(repository)
	if inUse(path) {
		return ErrInUse
	}
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	// The owner's folder goes with its last clone: it stays, as expected,
	// while it holds another one.
	owner := filepath.Dir(path)
	if err := os.Remove(owner); err != nil && !errors.Is(err, syscall.ENOTEMPTY) && !errors.Is(err, syscall.EEXIST) && !errors.Is(err, fs.ErrNotExist) {
		slog.Warn("could not remove the empty folder of a repository owner", "folder", owner, "error", err)
	}
	return nil
}
