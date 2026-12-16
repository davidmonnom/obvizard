package app

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/wailsapp/wails/v3/pkg/application"

	"obvizard/internal/storage"
)

// StorageService gives the page the queue, its results and the preferences,
// and saves what the person changes. The reports themselves are saved by the
// ReviewService, when their check ends.
type StorageService struct {
	store *storage.Store
	// version is the application's, which the page shows.
	version string
	// changed is called when the queue changes, as a conversation may then
	// have lost the last report that referred to it.
	changed func()
}

// newStorageService opens store at startup, before the services that read it.
func newStorageService(store *storage.Store, version string, changed func()) *StorageService {
	return &StorageService{store: store, version: version, changed: changed}
}

// ServiceStartup opens the database.
func (s *StorageService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	return s.store.Open(ctx)
}

// ServiceShutdown closes the database.
func (s *StorageService) ServiceShutdown() error {
	return s.store.Close()
}

// Load returns the saved checks and preferences.
func (s *StorageService) Load(ctx context.Context) (State, error) {
	saved, err := s.store.Load(ctx)
	if err != nil {
		return State{}, err
	}
	state := State{
		Reviews: make([]SavedReview, len(saved.Reviews)), Preferences: make(map[string]string, len(saved.Preferences)),
		Version: s.version, Limits: limits(),
	}
	for i, review := range saved.Reviews {
		state.Reviews[i] = savedReview(review)
	}
	for name, value := range saved.Preferences {
		state.Preferences[string(name)] = value
	}
	return state, nil
}

// ReplaceDrafts saves a new queue. It returns false when another window
// changed the queue since expected was loaded.
func (s *StorageService) ReplaceDrafts(ctx context.Context, expected, next []storage.Draft) (bool, error) {
	replaced, err := s.store.ReplaceDrafts(ctx, expected, next)
	if replaced && err == nil {
		s.changed()
	}
	return replaced, err
}

// SaveTriage records what the person decided about the findings of the
// report that launch generation wrote: choices are TriageHandled or
// TriageDismissed, by finding id. It returns false when that report is no
// longer the saved one.
func (s *StorageService) SaveTriage(ctx context.Context, draft storage.Draft, generation int64, choices map[string]string) (bool, error) {
	for _, choice := range choices {
		if !validChoice(choice) {
			return false, errors.New("invalid choice on a finding")
		}
	}
	if choices == nil {
		choices = map[string]string{}
	}
	triage, err := json.Marshal(Triage{Generation: generation, Choices: choices})
	if err != nil {
		return false, err
	}
	return s.store.SaveTriage(ctx, draft, generation, string(triage))
}

// SavePreference stores one preference.
func (s *StorageService) SavePreference(ctx context.Context, name storage.Preference, value string) error {
	return s.store.SavePreference(ctx, name, value)
}
