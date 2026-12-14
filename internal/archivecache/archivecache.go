// Package archivecache keeps the source archives downloaded from GitHub, so
// a new check of the same commit skips the download.
//
// Archives are named by commit SHA: a commit has the same content in a fork
// and in its base repository. Next to each "<sha>.tar.gz", a "<sha>.json"
// record says where it came from and whether the user asked to keep it.
// When the cache outgrows its limit, the versions used longest ago go first;
// kept versions are never removed to make room.
package archivecache

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"obvizard/internal/github"
)

// DefaultLimit is the size the cache may grow to before pruning.
const DefaultLimit int64 = 100 << 30

// staleDownload is how long a half-written download may stay before it is
// considered abandoned.
const staleDownload = 24 * time.Hour

const (
	archiveSuffix  = ".tar.gz"
	recordSuffix   = ".json"
	downloadSuffix = ".part"
)

// DefaultRoot is the cache folder.
func DefaultRoot() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Obvizard", "sources"), nil
}

// Label says where a version comes from, for the list in Settings.
type Label struct {
	Repository string `json:"repository"`
	Branch     string `json:"branch,omitempty"`
	PullURL    string `json:"pullUrl,omitempty"`
	Title      string `json:"title,omitempty"`
}

type record struct {
	Label
	Kept bool `json:"kept,omitempty"`
}

// Source is one downloaded version.
type Source struct {
	SHA        string `json:"sha"`
	Repository string `json:"repository"`
	Branch     string `json:"branch,omitempty"`
	PullURL    string `json:"pullUrl,omitempty"`
	Title      string `json:"title,omitempty"`
	Bytes      int64  `json:"bytes"`
	LastUsed   int64  `json:"lastUsed"`
	Kept       bool   `json:"kept"`
}

// Summary describes the whole cache. Sources are most recently used first.
type Summary struct {
	Bytes   int64    `json:"bytes"`
	Limit   int64    `json:"limit"`
	Sources []Source `json:"sources"`
}

// Cache is safe for concurrent use by the checks of one app.
type Cache struct {
	root  string
	limit int64
	mu    sync.Mutex
}

// New returns a cache stored in root, pruned down to limit bytes.
func New(root string, limit int64) *Cache {
	return &Cache{root: root, limit: limit}
}

func (c *Cache) archivePath(sha string) string { return filepath.Join(c.root, sha+archiveSuffix) }
func (c *Cache) recordPath(sha string) string  { return filepath.Join(c.root, sha+recordSuffix) }

// Open returns the archive of a commit, or false when it isn't cached.
func (c *Cache) Open(sha string) (*os.File, bool) {
	if !github.IsCommitSHA(sha) {
		return nil, false
	}
	file, err := os.Open(c.archivePath(sha))
	return file, err == nil
}

// Used marks a cached archive as just used and notes where it came from.
func (c *Cache) Used(sha string, label Label) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	_ = os.Chtimes(c.archivePath(sha), now, now)
	c.label(sha, label)
}

// Discard removes a damaged archive.
func (c *Cache) Discard(sha string) {
	if !github.IsCommitSHA(sha) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.remove(sha)
}

// Download is an archive being written to the cache.
type Download struct {
	*os.File
	cache *Cache
	sha   string
}

// Begin starts writing the archive of a commit. Call Commit once the archive
// is complete, or Abort to drop it.
func (c *Cache) Begin(sha string) (*Download, error) {
	if !github.IsCommitSHA(sha) {
		return nil, errors.New("invalid commit")
	}
	if err := os.MkdirAll(c.root, 0o700); err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(c.root, sha+".*"+downloadSuffix)
	if err != nil {
		return nil, err
	}
	return &Download{File: file, cache: c, sha: sha}, nil
}

// Commit moves the finished archive into place, then prunes the cache.
func (d *Download) Commit(label Label) error {
	if err := d.Close(); err != nil {
		_ = os.Remove(d.Name())
		return err
	}
	c := d.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.Rename(d.Name(), c.archivePath(d.sha)); err != nil {
		_ = os.Remove(d.Name())
		return err
	}
	c.label(d.sha, label)
	c.prune(c.archivePath(d.sha))
	return nil
}

// Abort drops an incomplete archive.
func (d *Download) Abort() {
	_ = d.Close()
	_ = os.Remove(d.Name())
}

// label records where a version came from. A pull request says more than a
// bare branch, so it replaces a branch-only label, never the reverse.
// The caller holds c.mu.
func (c *Cache) label(sha string, label Label) {
	rec := c.read(sha)
	if rec.Repository == "" || (label.PullURL != "" && rec.PullURL == "") {
		rec.Label = label
	}
	_ = c.write(sha, rec)
}

func (c *Cache) read(sha string) record {
	var rec record
	if content, err := os.ReadFile(c.recordPath(sha)); err == nil {
		_ = json.Unmarshal(content, &rec)
	}
	return rec
}

func (c *Cache) write(sha string, rec record) error {
	content, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	temp := c.recordPath(sha) + ".tmp"
	if err := os.WriteFile(temp, content, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, c.recordPath(sha))
}

func (c *Cache) remove(sha string) error {
	if err := os.Remove(c.archivePath(sha)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	_ = os.Remove(c.recordPath(sha))
	return nil
}

type entry struct {
	sha      string
	size     int64
	modified time.Time
	record   record
}

// entries lists finished archives, most recently used first, and the bytes
// taken by downloads in progress. It also clears what an abandoned download
// or a deleted archive left behind. The caller holds c.mu.
func (c *Cache) entries() ([]entry, int64, error) {
	items, err := os.ReadDir(c.root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var list []entry
	var downloading int64
	for _, item := range items {
		info, err := item.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		name := item.Name()
		path := filepath.Join(c.root, name)
		switch {
		case strings.HasSuffix(name, downloadSuffix):
			if time.Since(info.ModTime()) > staleDownload {
				_ = os.Remove(path)
			} else {
				downloading += info.Size()
			}
		case strings.HasSuffix(name, recordSuffix):
			if _, err := os.Stat(strings.TrimSuffix(path, recordSuffix) + archiveSuffix); errors.Is(err, fs.ErrNotExist) {
				_ = os.Remove(path)
			}
		case strings.HasSuffix(name, archiveSuffix):
			sha := strings.TrimSuffix(name, archiveSuffix)
			if github.IsCommitSHA(sha) {
				list = append(list, entry{sha, info.Size(), info.ModTime(), c.read(sha)})
			}
		}
	}
	slices.SortFunc(list, func(a, b entry) int { return b.modified.Compare(a.modified) })
	return list, downloading, nil
}

// prune removes the versions used longest ago until the cache fits its limit.
// Kept versions and the archive just written stay. The caller holds c.mu.
func (c *Cache) prune(keep string) {
	list, total, err := c.entries()
	if err != nil {
		return
	}
	for _, e := range list {
		total += e.size
	}
	for i := len(list) - 1; i >= 0 && total > c.limit; i-- {
		e := list[i]
		if e.record.Kept || c.archivePath(e.sha) == keep {
			continue
		}
		if c.remove(e.sha) == nil {
			total -= e.size
		}
	}
}

// Summary lists the downloaded versions.
func (c *Cache) Summary() Summary {
	c.mu.Lock()
	defer c.mu.Unlock()
	list, downloading, _ := c.entries()
	summary := Summary{Bytes: downloading, Limit: c.limit, Sources: make([]Source, 0, len(list))}
	for _, e := range list {
		summary.Bytes += e.size
		summary.Sources = append(summary.Sources, Source{
			SHA: e.sha, Repository: e.record.Repository, Branch: e.record.Branch,
			PullURL: e.record.PullURL, Title: e.record.Title,
			Bytes: e.size, LastUsed: e.modified.UnixMilli(), Kept: e.record.Kept,
		})
	}
	return summary
}

// Keep marks a version so it is never removed to make room.
func (c *Cache) Keep(sha string, kept bool) error {
	if !github.IsCommitSHA(sha) {
		return errors.New("Obvizard doesn't know this version.")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, err := os.Stat(c.archivePath(sha)); err != nil {
		return errors.New("This version is no longer downloaded.")
	}
	rec := c.read(sha)
	rec.Kept = kept
	if err := c.write(sha, rec); err != nil {
		return errors.New("Obvizard couldn't save this choice.")
	}
	return nil
}

// Remove deletes one version, kept or not.
func (c *Cache) Remove(sha string) error {
	if !github.IsCommitSHA(sha) {
		return errors.New("Obvizard doesn't know this version.")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.remove(sha); err != nil {
		return errors.New("Obvizard couldn't delete this version.")
	}
	return nil
}

// ClearUnkept deletes every version that isn't kept. Downloads in progress
// are left alone.
func (c *Cache) ClearUnkept() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	list, _, err := c.entries()
	if err != nil {
		return errors.New("Obvizard couldn't open its download folder.")
	}
	for _, e := range list {
		if e.record.Kept {
			continue
		}
		if err := c.remove(e.sha); err != nil {
			return errors.New("Obvizard couldn't delete some downloaded code.")
		}
	}
	return nil
}
