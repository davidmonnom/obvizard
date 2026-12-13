package review

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unicode/utf8"

	"obvizard/internal/bounded"
	"obvizard/internal/userpath"
)

const instructionsLimit = 64 << 10

// Instructions are the user's check guidelines, added to the prompt.
type Instructions struct {
	Name    string
	Content []byte
}

// Source identifies the guidelines in a report.
func (i Instructions) Source() InstructionSource {
	return InstructionSource{Name: i.Name, SHA256: fmt.Sprintf("%x", sha256.Sum256(i.Content))}
}

// LoadInstructions reads a UTF-8 guidelines file of at most 64 KiB.
func LoadInstructions(path string) (Instructions, error) {
	path = userpath.Expand(path)
	if path == "" {
		return Instructions{}, errors.New("Choose a review instructions file.")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return Instructions{}, errors.New("The review instructions file was not found.")
	}
	file, err := os.Open(path)
	if err != nil {
		return Instructions{}, errors.New("Could not read the review instructions file.")
	}
	defer file.Close()
	data, err := bounded.ReadAll(file, instructionsLimit)
	if err != nil {
		return Instructions{}, errors.New("The review instructions file is unreadable or exceeds 64 KiB.")
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return Instructions{}, errors.New("The review instructions must be a UTF-8 text file.")
	}
	if len(bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\ufeff")))) == 0 {
		return Instructions{}, errors.New("The review instructions file is empty.")
	}
	return Instructions{Name: filepath.Base(path), Content: data}, nil
}
