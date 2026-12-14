package storage

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/mattn/go-sqlite3"
)

func openAt(t *testing.T, path string) *Store {
	t.Helper()
	store, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func load(t *testing.T, store *Store) State {
	t.Helper()
	state, err := store.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func TestOpenReservesWriteLockAtBegin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.db")
	first, second := openAt(t, path), openAt(t, path)
	var timeout int
	if err := second.db.QueryRowContext(t.Context(), "PRAGMA busy_timeout").Scan(&timeout); err != nil || timeout != 5000 {
		t.Fatalf("busy_timeout = %d, %v", timeout, err)
	}
	// Fail immediately instead of waiting for the first window to release its lock.
	if _, err := second.db.ExecContext(t.Context(), "PRAGMA busy_timeout = 0"); err != nil {
		t.Fatal(err)
	}
	tx, err := first.db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	other, err := second.db.BeginTx(t.Context(), nil)
	if err == nil {
		other.Rollback()
		t.Fatal("two windows acquired the write lock")
	}
	var sqliteError sqlite3.Error
	if !errors.As(err, &sqliteError) || sqliteError.Code != sqlite3.ErrBusy {
		t.Fatalf("expected a busy database, got %v", err)
	}
}

func TestStorageSharedQueue(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "Obvizard test #1.db")
	first, second := openAt(t, path), openAt(t, path)
	pair := Draft{Primary: "https://github.com/acme/app/pull/42", Companion: "https://github.com/acme/plugins/pull/7"}
	other := Draft{Primary: "https://github.com/acme/app/pull/99"}
	report := `{"summary":"Archived","sources":[],"findings":[]}`
	replace := func(store *Store, expected, next []Draft, want bool) {
		t.Helper()
		if ok, err := store.ReplaceDrafts(ctx, expected, next); err != nil || ok != want {
			t.Fatalf("ReplaceDrafts = %v, %v, want %v", ok, err, want)
		}
	}

	replace(first, []Draft{}, []Draft{pair, other}, true)
	firstRun := begin(t, first, pair)
	secondRun := begin(t, second, other)
	if ok, err := second.SaveReport(ctx, other, secondRun, report); err != nil || !ok {
		t.Fatalf("SaveReport = %v, %v", ok, err)
	}
	replace(first, []Draft{pair, other}, []Draft{other}, true)
	// The second window still expects the old queue: its change is refused.
	replace(second, []Draft{pair, other}, []Draft{pair}, false)
	if ok, err := second.SaveReport(ctx, pair, firstRun, report); err != nil || ok {
		t.Fatal("late report write succeeded for a removed review")
	}
	if state := load(t, second); len(state.Reviews) != 1 || state.Reviews[0] != (Review{Draft: other, Report: report, Generation: secondRun}) {
		t.Fatalf("removed review came back, or a report was lost: %+v", state.Reviews)
	}
}

func begin(t *testing.T, store *Store, draft Draft) int64 {
	t.Helper()
	id, err := store.BeginReview(t.Context(), draft)
	if err != nil || id < 1 {
		t.Fatalf("BeginReview = %d, %v", id, err)
	}
	return id
}

func TestLateReportCannotOverwriteNewerRun(t *testing.T) {
	for _, readd := range []bool{false, true} {
		name := "overlapping runs"
		if readd {
			name = "remove and re-add"
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "reviews.db")
			a, b := openAt(t, path), openAt(t, path)
			ctx := t.Context()
			d := Draft{Primary: "https://github.com/acme/app/pull/42"}
			queue := []Draft{d}
			replace := func(from, to []Draft) {
				t.Helper()
				if ok, err := b.ReplaceDrafts(ctx, from, to); !ok || err != nil {
					t.Fatalf("ReplaceDrafts = %v, %v", ok, err)
				}
			}
			replace(nil, queue)
			old := begin(t, a, d)
			if readd {
				replace(queue, nil)
				if _, err := a.BeginReview(ctx, d); err == nil {
					t.Fatal("started a removed review")
				}
				replace(nil, queue)
				if ok, err := a.SaveReport(ctx, d, old, "{}"); ok || err != nil {
					t.Fatalf("old generation survived removal: %v, %v", ok, err)
				}
			}
			current := begin(t, b, d)
			const fresh = `{"summary":"new"}`
			if ok, err := b.SaveReport(ctx, d, current, fresh); !ok || err != nil {
				t.Fatalf("current write = %v, %v", ok, err)
			}
			if ok, err := a.SaveReport(ctx, d, old, `{"summary":"old"}`); ok || err != nil {
				t.Fatalf("late write = %v, %v", ok, err)
			}
			if got := load(t, openAt(t, path)).Reviews[0]; got.Report != fresh || got.Generation != current {
				t.Fatalf("after reopening: %+v", got)
			}
		})
	}
}

func TestOpenRenamesFormerPreferences(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "obvizard.db")
	store := openAt(t, path)
	if _, err := store.db.ExecContext(ctx, `INSERT INTO preferences(name, value) VALUES
		('revo.appearance', 'dark'), ('revo.effort', 'low'), ('obvizard.effort', 'high')`); err != nil {
		t.Fatal(err)
	}
	state := load(t, openAt(t, path))
	if len(state.Preferences) != 2 || state.Preferences[PreferenceAppearance] != "dark" || state.Preferences[PreferenceEffort] != "high" {
		t.Fatalf("preferences = %v", state.Preferences)
	}
}

func TestOpenRemovesRetiredPreferences(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "obvizard.db")
	store := openAt(t, path)
	if _, err := store.db.ExecContext(ctx, `INSERT INTO preferences(name, value) VALUES
		('obvizard.sidebarCollapsed', 'on'), ('obvizard.sparkles', 'off'), ('obvizard.sidebarWidth', '320')`); err != nil {
		t.Fatal(err)
	}
	state := load(t, openAt(t, path))
	if len(state.Preferences) != 1 || state.Preferences[PreferenceSidebarWidth] != "320" {
		t.Fatalf("preferences = %v", state.Preferences)
	}
}

func TestPreferencesAcceptSystemAppearance(t *testing.T) {
	for _, value := range []string{"system", "light", "dark"} {
		if err := ValidPreference(PreferenceAppearance, value); err != nil {
			t.Errorf("%s rejected", value)
		}
	}
	for name, value := range map[string]string{PreferenceSidebarWidth: "288", PreferenceAccent: "arcane"} {
		if err := ValidPreference(name, value); err != nil {
			t.Errorf("%s=%s rejected", name, value)
		}
	}
	for name, value := range map[string]string{
		PreferenceAppearance: "sepia", PreferenceEffort: "max", PreferenceWorkspace: "{", "other": "x",
		PreferenceSidebarWidth: "1000", PreferenceAccent: "purple", preferencePrefix + "sidebarCollapsed": "on", preferencePrefix + "sparkles": "off",
	} {
		if ValidPreference(name, value) == nil {
			t.Errorf("%s=%s accepted", name, value)
		}
	}
	// Retired palettes can no longer be chosen; the page maps a saved one to its successor.
	for _, retired := range []string{"lagoon", "rose", "mocha"} {
		if ValidPreference(PreferenceAccent, retired) == nil {
			t.Errorf("retired accent %s accepted", retired)
		}
	}
}

func TestQueueKeepsChecksWithSeveralRelatedPullRequests(t *testing.T) {
	ctx := context.Background()
	store := openAt(t, filepath.Join(t.TempDir(), "obvizard.db"))
	group := Draft{Primary: "https://github.com/acme/app/pull/1", Companion: "https://github.com/acme/plugins/pull/2 https://github.com/acme/themes/pull/3"}
	if ok, err := store.ReplaceDrafts(ctx, []Draft{}, []Draft{group}); err != nil || !ok {
		t.Fatalf("ReplaceDrafts = %v, %v", ok, err)
	}
	if state := load(t, store); len(state.Reviews) != 1 || state.Reviews[0].Draft != group || len(group.Pulls()) != 3 {
		t.Fatalf("reviews = %+v", state.Reviews)
	}
	for _, next := range [][]Draft{
		// A related link already checked on its own.
		{group, {Primary: "https://github.com/acme/themes/pull/3"}},
		// The same link twice in one check, or links not separated by exactly one space.
		{{Primary: "https://github.com/acme/app/pull/1", Companion: "https://github.com/acme/app/pull/1"}},
		{{Primary: "https://github.com/acme/app/pull/1", Companion: "https://github.com/acme/plugins/pull/2  https://github.com/acme/themes/pull/3"}},
	} {
		if _, err := store.ReplaceDrafts(ctx, []Draft{group}, next); err == nil {
			t.Errorf("queue accepted: %+v", next)
		}
	}
}
