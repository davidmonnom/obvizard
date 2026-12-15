//go:build !linux

package webkit

// check has nothing to do: WebKit has no bubblewrap sandbox outside Linux.
func check() error { return nil }
