// Package bounded reads untrusted input with a size limit.
package bounded

import (
	"errors"
	"io"
)

// ErrTooLarge reports input longer than the allowed limit.
var ErrTooLarge = errors.New("size limit exceeded")

// ReadAll reads r to the end, failing if it holds more than limit bytes.
func ReadAll(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}
	return data, nil
}
