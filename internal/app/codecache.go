package app

import (
	"context"
	"errors"

	"obvizard/internal/archivecache"
	"obvizard/internal/gitrepo"
)

// CodeCacheService manages the code kept for checks: the Git clones of the
// repositories, and the archives downloaded when Git can't be used.
type CodeCacheService struct {
	archives     *archivecache.Cache
	repositories *gitrepo.Store
}

// NewCodeCacheService manages the archives in cache and, with Git, the
// clones in repositories, which may be nil.
func NewCodeCacheService(cache *archivecache.Cache, repositories *gitrepo.Store) *CodeCacheService {
	return &CodeCacheService{archives: cache, repositories: repositories}
}

// CodeSummary is the code kept on this computer.
type CodeSummary struct {
	// Git says whether checks read code from clones; without it they
	// download archives.
	Git bool `json:"git"`
	// Clones are most recently used first.
	Clones   []gitrepo.Clone      `json:"clones"`
	Archives archivecache.Summary `json:"archives"`
}

// Summary lists the clones and the archives.
func (s *CodeCacheService) Summary(ctx context.Context) (CodeSummary, error) {
	summary := CodeSummary{Git: s.repositories != nil, Clones: []gitrepo.Clone{}, Archives: s.archives.Summary()}
	if s.repositories != nil {
		clones, err := s.repositories.Clones(ctx)
		if err != nil {
			return summary, errors.New("Obvizard couldn't read its repositories folder.")
		}
		summary.Clones = clones
	}
	return summary, nil
}

// RemoveClone deletes a repository's clone: the next check clones it again.
func (s *CodeCacheService) RemoveClone(repository string) error {
	if s.repositories == nil {
		return gitrepo.ErrUnavailable
	}
	return s.repositories.RemoveClone(repository)
}

// KeepArchive marks an archive so it is never removed to make room, or unmarks it.
func (s *CodeCacheService) KeepArchive(sha string, kept bool) error {
	return s.archives.Keep(sha, kept)
}

// RemoveArchive deletes one archive.
func (s *CodeCacheService) RemoveArchive(sha string) error { return s.archives.Remove(sha) }

// ClearArchives deletes every archive that isn't kept.
func (s *CodeCacheService) ClearArchives() error { return s.archives.ClearUnkept() }
