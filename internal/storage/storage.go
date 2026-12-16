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

// Review is a draft with the result of its last finished check.
type Review struct {
	Draft
	// Report is the saved run, as JSON, or "" before the first result. The
	// app package defines its shape: storage never looks inside.
	Report string `json:"report"`
	// Generation is the latest launch of the check, or 0 before the first.
	Generation int64 `json:"generation"`
	// ReportGeneration is the launch that wrote Report.
	ReportGeneration int64 `json:"reportGeneration"`
	// Triage is what the person decided about the findings, as JSON, or "".
	Triage string `json:"triage"`
}

// State is everything a window needs to start.
type State struct {
	Reviews     []Review              `json:"reviews"`
	Preferences map[Preference]string `json:"preferences"`
}

// Store is the database. New names its file, and Open opens it: the services
// share one Store from the start, which the first of them opens at startup.
type Store struct {
	path string
	db   *sql.DB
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
		conversation TEXT NOT NULL DEFAULT '',
		report_generation INTEGER NOT NULL DEFAULT 0,
		triage TEXT NOT NULL DEFAULT '',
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

// New returns the database at path, which Open opens.
func New(path string) *Store { return &Store{path: path} }

// Open opens or creates the database at path.
func Open(ctx context.Context, path string) (*Store, error) {
	store := New(path)
	if err := store.Open(ctx); err != nil {
		return nil, err
	}
	return store, nil
}

// Open opens or creates the database. The file is private to the user.
func (s *Store) Open(ctx context.Context) error {
	db, err := open(ctx, s.path)
	if err != nil {
		return err
	}
	s.db = db
	return nil
}

func open(ctx context.Context, path string) (*sql.DB, error) {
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
	if err := migrate(ctx, db); err != nil {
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
	return db, nil
}

// Close closes the database, if it was opened.
func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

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
	rows, err := tx.QueryContext(ctx, `SELECT primary_url, companion_url, report, COALESCE(generation, 0), report_generation, triage
		FROM reviews LEFT JOIN review_runs USING (primary_url, companion_url)
		WHERE position IS NOT NULL ORDER BY position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reviews := []Review{}
	for rows.Next() {
		var review Review
		if err := rows.Scan(&review.Primary, &review.Companion, &review.Report, &review.Generation, &review.ReportGeneration, &review.Triage); err != nil {
			return nil, err
		}
		reviews = append(reviews, review)
	}
	return reviews, rows.Err()
}

func preferences(ctx context.Context, tx *sql.Tx) (map[Preference]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT name, value FROM preferences")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	prefs := make(map[Preference]string)
	for rows.Next() {
		var name Preference
		var value string
		if err := rows.Scan(&name, &value); err != nil {
			return nil, err
		}
		prefs[name] = value
	}
	return prefs, rows.Err()
}

// Review returns what is saved for a draft of the queue: its last result and
// the choices made on it. A draft that isn't queued has nothing saved.
func (s *Store) Review(ctx context.Context, draft Draft) (Review, error) {
	review := Review{Draft: draft}
	err := s.db.QueryRowContext(ctx, `SELECT report, report_generation, triage FROM reviews
		WHERE primary_url = ? AND companion_url = ? AND position IS NOT NULL`, draft.Primary, draft.Companion).
		Scan(&review.Report, &review.ReportGeneration, &review.Triage)
	if errors.Is(err, sql.ErrNoRows) {
		return review, nil
	}
	return review, err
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

// SaveReport replaces the result of a check with that of its latest launch,
// in one transaction. write receives the review as saved so far, and returns
// the run to save, as JSON; conversation names the conversation the run
// refers to, or is "". The choices on findings stay: they are carried to the
// new report by whoever shows it. A false result means the draft was removed
// or superseded, so retrying would be incorrect.
func (s *Store) SaveReport(ctx context.Context, draft Draft, generation int64, conversation string, write func(previous Review) (string, error)) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	previous := Review{Draft: draft, Generation: generation}
	err = tx.QueryRowContext(ctx, `SELECT report, report_generation, triage FROM reviews
		WHERE primary_url = ? AND companion_url = ? AND position IS NOT NULL
		AND EXISTS (SELECT 1 FROM review_runs r WHERE r.generation = ?
		    AND r.primary_url = reviews.primary_url AND r.companion_url = reviews.companion_url)`,
		draft.Primary, draft.Companion, generation).Scan(&previous.Report, &previous.ReportGeneration, &previous.Triage)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	report, err := write(previous)
	if err != nil {
		return false, err
	}
	if !json.Valid([]byte(report)) {
		return false, errors.New("invalid review report")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE reviews SET report = ?, report_generation = ?, conversation = ?
		WHERE primary_url = ? AND companion_url = ?`, report, generation, conversation, draft.Primary, draft.Companion); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// SaveTriage records what the person decided about the findings of the
// report that launch generation wrote. A false result means that report is
// no longer the saved one.
func (s *Store) SaveTriage(ctx context.Context, draft Draft, generation int64, triage string) (bool, error) {
	if !json.Valid([]byte(triage)) {
		return false, errors.New("invalid triage")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE reviews SET triage = ?
		WHERE primary_url = ? AND companion_url = ? AND position IS NOT NULL
		AND report <> '' AND report_generation = ?`, triage, draft.Primary, draft.Companion, generation)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

// SavePreference stores a known preference.
func (s *Store) SavePreference(ctx context.Context, name Preference, value string) error {
	if err := ValidPreference(name, value); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO preferences(name, value) VALUES (?, ?)
		ON CONFLICT(name) DO UPDATE SET value = excluded.value`, name, value)
	return err
}

// retiredPreferences were saved by earlier versions for settings the app no
// longer has: the folded sidebar and the sparkles switch.
var retiredPreferences = [2]Preference{preferencePrefix + "sidebarCollapsed", preferencePrefix + "sparkles"}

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

// schemaVersion is the PRAGMA user_version of a database whose reports are
// saved by Go, with their conversation, launch and triage in columns.
const schemaVersion = 1

// reportLaunch is the launch that wrote a report saved by the page: the one
// the report names, or else the latest launch of its draft.
const reportLaunch = `CASE WHEN json_type(report, '$.generation') = 'integer'
	THEN json_extract(report, '$.generation')
	ELSE COALESCE((SELECT generation FROM review_runs r
		WHERE r.primary_url = reviews.primary_url AND r.companion_url = reviews.companion_url), 0) END`

// migrate brings a database made by an older version up to schemaVersion,
// once. Until version 1 the page saved its own run with each report, and the
// conversation, launch and triage were read from inside it.
func migrate(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version >= schemaVersion {
		return nil
	}
	for _, column := range [][2]string{
		{"conversation", `TEXT NOT NULL DEFAULT ''`},
		{"report_generation", `INTEGER NOT NULL DEFAULT 0`},
		{"triage", `TEXT NOT NULL DEFAULT ''`},
	} {
		if err := addColumn(ctx, tx, "reviews", column[0], column[1]); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE reviews SET
		conversation = CASE WHEN json_type(report, '$.report.conversation') = 'text'
			THEN json_extract(report, '$.report.conversation') ELSE '' END,
		report_generation = `+reportLaunch+`,
		triage = CASE WHEN json_type(report, '$.triage') = 'object'
			THEN json_object('generation', `+reportLaunch+`, 'choices', json(json_extract(report, '$.triage')))
			ELSE '' END
		WHERE report <> '' AND json_valid(report)`); err != nil {
		return err
	}
	// PRAGMA takes no parameter: the version is a constant of this package.
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

// database is what addColumn needs: the database, or a transaction on it.
type database interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// addColumn adds a column to a table made by an older version. Table, column
// and definition are constants of this package.
func addColumn(ctx context.Context, db database, table, column, definition string) error {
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
