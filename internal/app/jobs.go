package app

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"obvizard/internal/agent"
	"obvizard/internal/review"
	"obvizard/internal/storage"
)

// JobStatus is where a check stands.
type JobStatus string

const (
	JobQueued    JobStatus = "queued"
	JobRunning   JobStatus = "running"
	JobStopping  JobStatus = "stopping"
	JobDone      JobStatus = "done"
	JobError     JobStatus = "error"
	JobCancelled JobStatus = "cancelled"
)

// maxJournalEntries bounds the journal kept for each check.
const maxJournalEntries = 160

// JournalEntry is one progress message of a check.
type JournalEntry struct {
	Stage   review.Stage `json:"stage"`
	Message string       `json:"message"`
	// At is when it happened, in Unix milliseconds.
	At int64 `json:"at"`
}

// ReviewJob is a check as the service runs it, sent to the page when it
// changes state and listed by ReviewJobs.
type ReviewJob struct {
	JobID      string         `json:"jobId"`
	Generation int64          `json:"generation"`
	Effort     review.Effort  `json:"effort"`
	Primary    string         `json:"primary"`
	Companion  string         `json:"companion"`
	Agent      string         `json:"agent"`
	Status     JobStatus      `json:"status"`
	Entries    []JournalEntry `json:"entries"`
	// Started and Ended are Unix milliseconds, or 0.
	Started int64          `json:"started,omitempty"`
	Ended   int64          `json:"ended,omitempty"`
	Report  *review.Report `json:"report,omitempty"`
	Error   string         `json:"error,omitempty"`
	// Titles are the pull requests' titles by URL, as read when the check was
	// approved, so the page names a check while it runs.
	Titles map[string]string `json:"titles,omitempty"`

	// What follows is known once the report of a check that ended well is
	// saved, which the service does before it says the check is done.

	// Previous and PreviousUsage are those of the saved run (SavedRun).
	Previous      []PastFinding      `json:"previous"`
	PreviousUsage *agent.Consumption `json:"previousUsage,omitempty"`
	// Triage are the choices made on the report this one replaces, for the
	// page to carry to the findings reported again.
	Triage *Triage `json:"triage,omitempty"`
	// Superseded says the report was discarded: its draft was removed, or
	// started again, in another window.
	Superseded bool `json:"superseded,omitempty"`
	// SaveError says why the report couldn't be saved. The check stays
	// here with its report, and RetrySave tries again.
	SaveError string `json:"saveError,omitempty"`
}

func (job ReviewJob) ended() bool {
	return job.Status == JobDone || job.Status == JobError || job.Status == JobCancelled
}

type jobEntry struct {
	job    ReviewJob
	cancel context.CancelFunc
	done   chan struct{}
	// saving is set while the report is being saved, outside the lock: the
	// check is ending, or its save is being retried.
	saving bool
}

// jobs keeps the checks of the service until the page lets go of them.
type jobs struct {
	// gate counts each check as work in progress, from add to end.
	gate *activity

	mu      sync.Mutex
	entries map[string]*jobEntry
}

func newJobs(gate *activity) *jobs {
	return &jobs{gate: gate, entries: map[string]*jobEntry{}}
}

func (j *jobs) add(ctx context.Context, store *storage.Store, request ReviewRequest, cancel context.CancelFunc) (ReviewJob, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if _, exists := j.entries[request.JobID]; exists {
		return ReviewJob{}, errors.New("This check has already started.")
	}
	if !j.gate.begin() {
		return ReviewJob{}, errors.New("Wait for Obvizard to finish updating before starting a check.")
	}
	// Reserve the generation only after rejecting duplicates. A duplicate
	// request must never invalidate a job that is already running.
	generation, err := store.BeginReview(ctx, storage.Draft{Primary: request.Primary, Companion: request.Companion})
	if err != nil {
		j.gate.end()
		return ReviewJob{}, err
	}
	job := ReviewJob{
		JobID: request.JobID, Generation: generation, Primary: request.Primary, Companion: request.Companion,
		Agent: agentName(request.Workspace.Agent), Effort: request.Effort, Status: JobQueued, Entries: []JournalEntry{},
		Titles: approvedTitles(request.Approval.Pulls),
	}
	j.entries[request.JobID] = &jobEntry{job: job, cancel: cancel, done: make(chan struct{})}
	return job.copy(), nil
}

// update changes a check that isn't ending or ended, and returns a copy of it.
func (j *jobs) update(jobID string, change func(*jobEntry)) (ReviewJob, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	entry, ok := j.entries[jobID]
	if !ok || entry.saving || entry.job.ended() {
		return ReviewJob{}, false
	}
	change(entry)
	return entry.job.copy(), true
}

func (j *jobs) start(jobID string) (ReviewJob, bool) {
	return j.update(jobID, func(entry *jobEntry) {
		job := &entry.job
		if job.Status == JobStopping {
			return
		}
		job.Status = JobRunning
		job.Started = time.Now().UnixMilli()
	})
}

func (j *jobs) record(jobID string, entry JournalEntry) {
	j.update(jobID, func(current *jobEntry) {
		job := &current.job
		job.Entries = append(job.Entries, entry)
		if len(job.Entries) > maxJournalEntries {
			job.Entries = slices.Delete(job.Entries, 0, len(job.Entries)-maxJournalEntries)
		}
	})
}

// end records how a check ended, and returns it. The report of a check
// that ended well goes through save first, which returns the check with what
// saving gave: the page only hears of a result that is already in the
// database. save runs outside the lock, as it waits for the database.
func (j *jobs) end(jobID string, report review.Report, err error, save func(ReviewJob) ReviewJob) (ReviewJob, bool) {
	j.mu.Lock()
	entry, ok := j.entries[jobID]
	if !ok || entry.saving || entry.job.ended() {
		j.mu.Unlock()
		return ReviewJob{}, false
	}
	entry.saving = true
	job := entry.job.copy()
	j.mu.Unlock()

	job.Ended = time.Now().UnixMilli()
	switch {
	case job.Status == JobStopping:
		job.Status = JobCancelled
	case err == nil:
		job.Status = JobDone
		job.Report = &report
		job = save(job)
	default:
		job.Status = JobError
		job.Error = err.Error()
	}

	// A Stop that arrived while the report was being saved finds the check
	// done: its reply says so.
	j.mu.Lock()
	entry.job, entry.saving = job, false
	close(entry.done)
	j.mu.Unlock()
	j.gate.end()
	return job.copy(), true
}

// resave gives the report of a check that couldn't be saved to save again,
// and returns the check with what it gave.
func (j *jobs) resave(jobID string, save func(ReviewJob) ReviewJob) (ReviewJob, error) {
	j.mu.Lock()
	entry, ok := j.entries[jobID]
	if !ok || entry.saving || entry.job.Status != JobDone || entry.job.SaveError == "" {
		j.mu.Unlock()
		return ReviewJob{}, errors.New("This check has no report waiting to be saved.")
	}
	entry.saving = true
	job := entry.job.copy()
	j.mu.Unlock()

	job.SaveError = ""
	job = save(job)

	j.mu.Lock()
	entry.job, entry.saving = job, false
	j.mu.Unlock()
	return job.copy(), nil
}

// cancel returns the actual terminal state even if the check finished first.
// The worker closes done after its last write, so the reply also covers a lost event.
func (j *jobs) cancel(ctx context.Context, jobID string) (ReviewJob, error) {
	j.mu.Lock()
	entry, ok := j.entries[jobID]
	if !ok {
		j.mu.Unlock()
		return ReviewJob{}, errors.New("This check is no longer available.")
	}
	if !entry.saving && !entry.job.ended() {
		entry.job.Status = JobStopping
	}
	j.mu.Unlock()
	entry.cancel()
	select {
	case <-entry.done:
		j.mu.Lock()
		defer j.mu.Unlock()
		return entry.job.copy(), nil
	case <-ctx.Done():
		return ReviewJob{}, ctx.Err()
	}
}

func (j *jobs) list() []ReviewJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	list := make([]ReviewJob, 0, len(j.entries))
	for _, entry := range j.entries {
		list = append(list, entry.job.copy())
	}
	slices.SortFunc(list, func(a, b ReviewJob) int { return cmp.Compare(a.JobID, b.JobID) })
	return list
}

// forget lets go of an ended check, and returns it.
func (j *jobs) forget(jobID string) (ReviewJob, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	entry, ok := j.entries[jobID]
	if !ok || entry.saving || !entry.job.ended() {
		return ReviewJob{}, false
	}
	delete(j.entries, jobID)
	return entry.job.copy(), true
}

// copy can leave the lock: the journal is cloned, and the report never
// changes once set.
func (job ReviewJob) copy() ReviewJob {
	job.Entries = slices.Clone(job.Entries)
	job.Titles = maps.Clone(job.Titles)
	job.Previous = slices.Clone(job.Previous)
	return job
}

// approvedTitles are the titles the person saw when approving the check.
func approvedTitles(pulls []review.PullScope) map[string]string {
	var titles map[string]string
	for _, pull := range pulls {
		if pull.Title == "" {
			continue
		}
		if titles == nil {
			titles = map[string]string{}
		}
		titles[pull.URL] = pull.Title
	}
	return titles
}
