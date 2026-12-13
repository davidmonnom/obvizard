// Package formername moves what the app saved under its former name, Revo, to
// where Obvizard keeps it now. It is the only place that still names Revo.
package formername

import (
	"errors"
	"os"
	"path/filepath"
)

// PreferencePrefix starts the names of preferences saved under the former name.
const PreferencePrefix = "revo."

const (
	formerFolder   = "Revo"
	formerDatabase = "revo.db"
)

// MoveData moves the former settings folder, with its database, and the former
// download cache to their new places: configRoot/Obvizard/obvizard.db and
// cacheRoot/Obvizard. Nothing moves when the new place already exists, so it is
// safe to call at every start.
func MoveData(configRoot, cacheRoot string) error {
	return errors.Join(moveDatabase(configRoot), moveFolder(filepath.Join(cacheRoot, formerFolder), filepath.Join(cacheRoot, "Obvizard")))
}

func moveDatabase(configRoot string) error {
	folder := filepath.Join(configRoot, "Obvizard")
	if err := moveFolder(filepath.Join(configRoot, formerFolder), folder); err != nil {
		return err
	}
	// SQLite keeps a journal next to the database: it moves with it.
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err := move(filepath.Join(folder, formerDatabase+suffix), filepath.Join(folder, "obvizard.db"+suffix)); err != nil {
			return err
		}
	}
	return nil
}

func moveFolder(from, to string) error {
	return move(from, to)
}

// move renames from to to, unless from is missing or to already exists.
func move(from, to string) error {
	if _, err := os.Lstat(from); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if _, err := os.Lstat(to); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(from, to)
}
