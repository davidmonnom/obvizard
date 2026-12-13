package app

import "obvizard/internal/sourcecache"

// SourceCacheService manages the code downloaded for earlier checks.
type SourceCacheService struct {
	cache *sourcecache.Cache
}

// NewSourceCacheService manages cache.
func NewSourceCacheService(cache *sourcecache.Cache) *SourceCacheService {
	return &SourceCacheService{cache: cache}
}

// Summary lists the downloaded versions, most recently used first.
func (s *SourceCacheService) Summary() sourcecache.Summary { return s.cache.Summary() }

// Keep marks a version so it is never removed to make room, or unmarks it.
func (s *SourceCacheService) Keep(sha string, kept bool) error { return s.cache.Keep(sha, kept) }

// Remove deletes one version.
func (s *SourceCacheService) Remove(sha string) error { return s.cache.Remove(sha) }

// ClearUnkept deletes every version that isn't kept.
func (s *SourceCacheService) ClearUnkept() error { return s.cache.ClearUnkept() }
