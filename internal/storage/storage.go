// Package storage keeps the checks and preferences in a SQLite database
// shared by every Obvizard window.
package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "github.com/mattn/go-sqlite3"

	"obvizard/internal/formername"
)

// ErrInvalidPreference reports an unknown preference or an invalid value.
var ErrInvalidPreference = errors.New("invalid Obvizard preference")

// Draft is a check in the queue: one pull request, or several checked together.
// Companion holds the related links separated by spaces (a link never contains
// one): drafts stay comparable, and checks saved with one related link still read.
type Draft struct {
	Primary   string `json:"primary"`
	Companion string `json:"companion,omitempty"`
}

// Pulls returns every link of the draft, the primary one first.
func (d Draft) Pulls() []string {
	return append([]string{d.Primary}, strings.Fields(d.Companion)...)
}

// Review is a draft with its last report, as JSON, or "".
type Review struct {
	Draft
	Report     string `json:"report"`
	Generation int64  `json:"generation"`
}

// State is everything a window needs to start.
type State struct {
	Reviews     []Review          `json:"reviews"`
	Preferences map[string]string `json:"preferences"`
}

// Store is the database.
type Store struct {
	db *sql.DB
}

// DefaultPath is the database file.
func DefaultPath() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "Obvizard", "obvizard.db"), nil
}

const schema = `
	CREATE TABLE IF NOT EXISTS reviews (
		primary_url TEXT NOT NULL,
		companion_url TEXT NOT NULL,
		position INTEGER,
		report TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (primary_url, companion_url)
	);
	CREATE TABLE IF NOT EXISTS review_runs (
		generation INTEGER PRIMARY KEY AUTOINCREMENT,
		primary_url TEXT NOT NULL,
		companion_url TEXT NOT NULL,
		UNIQUE (primary_url, companion_url)
	);
	CREATE TABLE IF NOT EXISTS preferences (name TEXT PRIMARY KEY, value TEXT NOT NULL);
	CREATE TABLE IF NOT EXISTS conversations (
		id TEXT PRIMARY KEY,
		agent TEXT NOT NULL,
		session TEXT NOT NULL DEFAULT '',
		snapshots TEXT NOT NULL DEFAULT '[]',
		created INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS chat_messages (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		conversation TEXT NOT NULL,
		role TEXT NOT NULL,
		text TEXT NOT NULL,
		at INTEGER NOT NULL,
		restarted INTEGER NOT NULL DEFAULT 0,
		stopped INTEGER NOT NULL DEFAULT 0,
		usage TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX IF NOT EXISTS chat_messages_by_conversation ON chat_messages (conversation, id);
`

// Open opens or creates the database at path. The file is private to the user.
func Open(ctx context.Context, path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	// Several windows share the file: wait for locks, and take the write lock
	// when a transaction starts so read-then-write transactions don't deadlock.
	dsn := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "_busy_timeout=5000&_txlock=immediate"}
	db, err := sql.Open("sqlite3", dsn.String())
	if err != nil {
		return nil, err
	}
	// SQLite allows one writer at a time, and database/sql opens connections
	// without limit by default: one connection per process avoids lock
	// contention inside the app. Other windows still wait on busy_timeout.
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize Obvizard storage: %w", err)
	}
	if err := addColumn(ctx, db, "chat_messages", "usage", `TEXT NOT NULL DEFAULT ''`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("upgrade Obvizard storage: %w", err)
	}
	if err := renamePreferences(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("rename Obvizard preferences: %w", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM preferences WHERE name IN (?, ?)`, retiredPreferences[0], retiredPreferences[1]); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("remove retired Obvizard preferences: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Load returns the queue and preferences.
func (s *Store) Load(ctx context.Context) (State, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return State{}, err
	}
	defer tx.Rollback()
	reviews, err := queuedReviews(ctx, tx)
	if err != nil {
		return State{}, err
	}
	preferences, err := preferences(ctx, tx)
	if err != nil {
		return State{}, err
	}
	return State{Reviews: reviews, Preferences: preferences}, tx.Commit()
}

func queuedReviews(ctx context.Context, tx *sql.Tx) ([]Review, error) {
	rows, err := tx.QueryContext(ctx, `SELECT primary_url, companion_url, report, COALESCE(generation, 0)
		FROM reviews LEFT JOIN review_runs USING (primary_url, companion_url)
		WHERE position IS NOT NULL ORDER BY position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reviews := []Review{}
	for rows.Next() {
		var review Review
		if err := rows.Scan(&review.Primary, &review.Companion, &review.Report, &review.Generation); err != nil {
			return nil, err
		}
		reviews = append(reviews, review)
	}
	return reviews, rows.Err()
}

func preferences(ctx context.Context, tx *sql.Tx) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT name, value FROM preferences")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	prefs := make(map[string]string)
	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			return nil, err
		}
		prefs[name] = value
	}
	return prefs, rows.Err()
}

// ReplaceDrafts saves a new queue and deletes the reports of removed drafts,
// in one transaction. It returns false without saving when the queue no
// longer matches expected, because another window changed it.
func (s *Store) ReplaceDrafts(ctx context.Context, expected, next []Draft) (bool, error) {
	if err := validQueue(next); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	current, err := queuedReviews(ctx, tx)
	if err != nil {
		return false, err
	}
	if len(expected) != len(current) {
		return false, nil
	}
	for i, draft := range expected {
		if draft != current[i].Draft {
			return false, nil
		}
	}
	keep := make(map[Draft]bool, len(next))
	for i, draft := range next {
		keep[draft] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO reviews(primary_url, companion_url, position)
			VALUES (?, ?, ?) ON CONFLICT(primary_url, companion_url) DO UPDATE SET position = excluded.position`,
			draft.Primary, draft.Companion, i); err != nil {
			return false, err
		}
	}
	for _, draft := range expected {
		if keep[draft] {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM review_runs
			WHERE primary_url = ? AND companion_url = ?`, draft.Primary, draft.Companion); err != nil {
			return false, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM reviews
			WHERE primary_url = ? AND companion_url = ?`, draft.Primary, draft.Companion); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

// validQueue requires every pull request to appear at most once.
func validQueue(drafts []Draft) error {
	seen := make(map[string]bool, 2*len(drafts))
	for _, draft := range drafts {
		if draft.Primary == "" || draft.Companion != strings.Join(strings.Fields(draft.Companion), " ") {
			return errors.New("invalid pull request in queue")
		}
		for _, link := range draft.Pulls() {
			if seen[link] {
				return errors.New("duplicate pull request in queue")
			}
			seen[link] = true
		}
	}
	return nil
}

// BeginReview assigns a fresh generation to a queued draft across all windows.
// AUTOINCREMENT prevents reuse even after removing and re-adding the same URLs.
// Keep the last successful report until its replacement is available.
func (s *Store) BeginReview(ctx context.Context, draft Draft) (int64, error) {
	var generation int64
	err := s.db.QueryRowContext(ctx, `INSERT OR REPLACE INTO review_runs(primary_url, companion_url)
		SELECT primary_url, companion_url FROM reviews
		WHERE primary_url = ? AND companion_url = ? AND position IS NOT NULL
		RETURNING generation`, draft.Primary, draft.Companion).Scan(&generation)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errors.New("review was removed from the queue")
	}
	return generation, err
}

// SaveReport only replaces the result of the latest launch. A false result
// means the draft was removed or superseded, so retrying would be incorrect.
func (s *Store) SaveReport(ctx context.Context, draft Draft, generation int64, report string) (bool, error) {
	if !json.Valid([]byte(report)) {
		return false, errors.New("invalid review report")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE reviews SET report = ?
		WHERE primary_url = ? AND companion_url = ? AND position IS NOT NULL
		AND EXISTS (SELECT 1 FROM review_runs r WHERE r.generation = ?
		    AND r.primary_url = reviews.primary_url AND r.companion_url = reviews.companion_url)`,
		report, draft.Primary, draft.Companion, generation)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

// SavePreference stores a known preference.
func (s *Store) SavePreference(ctx context.Context, name, value string) error {
	if err := ValidPreference(name, value); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO preferences(name, value) VALUES (?, ?)
		ON CONFLICT(name) DO UPDATE SET value = excluded.value`, name, value)
	return err
}

// retiredPreferences were saved by earlier versions for settings the app no
// longer has: the folded sidebar and the sparkles switch.
var retiredPreferences = [2]string{preferencePrefix + "sidebarCollapsed", preferencePrefix + "sparkles"}

// renamePreferences gives the preferences saved under the app's former name
// their current name. A preference already saved under the current name wins.
func renamePreferences(ctx context.Context, db *sql.DB) error {
	pattern := formername.PreferencePrefix + "%"
	start := len(formername.PreferencePrefix) + 1
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO preferences(name, value)
		SELECT ? || substr(name, ?), value FROM preferences WHERE name LIKE ?`, preferencePrefix, start, pattern); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM preferences WHERE name LIKE ?`, pattern); err != nil {
		return err
	}
	return tx.Commit()
}

// addColumn adds a column to a table made by an older version. Table, column
// and definition are constants of this package.
func addColumn(ctx context.Context, db *sql.DB, table, column, definition string) error {
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, column).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	_, err := db.ExecContext(ctx, "ALTER TABLE "+table+" ADD COLUMN "+column+" "+definition)
	return err
}
