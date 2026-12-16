package app

import "sync"

// activity counts the work in progress, checks and answers alike, for the
// update that restarts the app: it only starts when there is none, and
// nothing starts once it has.
type activity struct {
	mu       sync.Mutex
	working  int
	updating bool
}

// begin counts one more check or answer, from its registration through its
// last database write, waiting for a slot included. It reports false when an
// update is taking over.
func (a *activity) begin() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.updating {
		return false
	}
	a.working++
	return true
}

// end is called once for each begin that reported true.
func (a *activity) end() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.working--
}

// beginUpdate reserves the idle app under the same lock as begin, so no new
// work can start before Wails takes over the restart.
func (a *activity) beginUpdate() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.updating || a.working != 0 {
		return false
	}
	a.updating = true
	return true
}

func (a *activity) cancelUpdate() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.updating = false
}
