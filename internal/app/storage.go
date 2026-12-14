package app

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/application"

	"obvizard/internal/storage"
)

// StorageService saves the checks and preferences.
type StorageService struct {
	path  string
	store *storage.Store
	// changed, if set, is called when saved checks change, as a conversation
	// may then have lost the last report that referred to it.
	changed func()
}

// NewStorageService stores data in the database at path, opened at startup.
func NewStorageService(path string) *StorageService {
	return &StorageService{path: path}
}

// ServiceStartup opens the database.
func (s *StorageService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	store, err := storage.Open(ctx, s.path)
	s.store = store
	return err
}

// ServiceShutdown closes the database.
func (s *StorageService) ServiceShutdown() error {
	if s.store == nil {
		return nil
	}
	return s.store.Close()
}

// Load returns the saved checks and preferences.
func (s *StorageService) Load(ctx context.Context) (storage.State, error) {
	return s.store.Load(ctx)
}

// ReplaceDrafts saves a new queue. It returns false when another window
// changed the queue since expected was loaded.
func (s *StorageService) ReplaceDrafts(ctx context.Context, expected, next []storage.Draft) (bool, error) {
	replaced, err := s.store.ReplaceDrafts(ctx, expected, next)
	if replaced && err == nil {
		s.notify()
	}
	return replaced, err
}

// SaveReport returns false if the check no longer belongs to the current draft.
func (s *StorageService) SaveReport(ctx context.Context, draft storage.Draft, generation int64, report string) (bool, error) {
	saved, err := s.store.SaveReport(ctx, draft, generation, report)
	if saved && err == nil {
		s.notify()
	}
	return saved, err
}

func (s *StorageService) notify() {
	if s.changed != nil {
		s.changed()
	}
}

// SavePreference stores one preference.
func (s *StorageService) SavePreference(ctx context.Context, name, value string) error {
	return s.store.SavePreference(ctx, name, value)
}
