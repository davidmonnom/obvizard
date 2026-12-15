// Package webkit checks, before the window opens, that WebKit will be able to
// start its own sandbox. When it can't, WebKitGTK aborts with a trace trap
// instead of an error, so Obvizard explains what to do and stops first.
package webkit

// Check reports why WebKit can't start its sandbox on this computer, or nil
// when it can or when Obvizard can't tell.
func Check() error { return check() }
