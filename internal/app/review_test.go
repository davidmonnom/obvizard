package app

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"obvizard/internal/agent"
	"obvizard/internal/review"
	"obvizard/internal/storage"
)

type events struct {
	mu     sync.Mutex
	names  []string
	states chan ReviewJob
}

func newEvents() *events { return &events{states: make(chan ReviewJob, 16)} }

func testReviewService(t *testing.T) *ReviewService {
	t.Helper()
	store, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "reviews.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	draft := storage.Draft{Primary: approvedRequest("a", agent.KindClaude).Primary}
	if ok, err := store.ReplaceDrafts(t.Context(), nil, []storage.Draft{draft}); !ok || err != nil {
		t.Fatalf("setup: %v, %v", ok, err)
	}
	return NewReviewService(nil, nil, 1, &StorageService{store: store}, t.TempDir())
}

func (e *events) Emit(name string, data ...any) bool {
	e.mu.Lock()
	e.names = append(e.names, name)
	e.mu.Unlock()
	if job, ok := data[0].(ReviewJob); ok && name == EventReviewState {
		e.states <- job
	}
	return true
}

// next waits for the next state of a check.
func (e *events) next(t *testing.T) ReviewJob {
	t.Helper()
	select {
	case job := <-e.states:
		return job
	case <-time.After(5 * time.Second):
		t.Fatal("no state change")
		return ReviewJob{}
	}
}

func TestProgressIsJournaledAndStopsOnceTheCheckIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	recorded := newEvents()
	var journal jobs
	if _, err := journal.add(ctx, testReviewService(t).saved.store, approvedRequest("1", agent.KindCodex), func() {}); err != nil {
		t.Fatal(err)
	}
	progress := progressEvents{ctx: ctx, events: recorded, jobID: "1", journal: &journal}
	progress.Progress(review.StageSetup, "first")
	progress.Usage(agent.Usage{})
	cancel()
	progress.Progress(review.StageSetup, "late")
	if strings.Join(recorded.names, ",") != EventReviewProgress+","+EventClaudeUsage {
		t.Fatalf("unexpected events: %v", recorded.names)
	}
	if entries := journal.list()[0].Entries; len(entries) != 1 || entries[0].Message != "first" || entries[0].At == 0 {
		t.Fatalf("journal = %+v", entries)
	}
}

func approvedRequest(id string, kind agent.Kind) ReviewRequest {
	const url = "https://github.com/acme/project/pull/42"
	return ReviewRequest{
		JobID: id, Primary: url, Workspace: WorkspaceConfig{Agent: kind},
		Approval: ReviewApproval{Agent: kind, Pulls: []review.PullScope{{
			URL: url, Repository: "acme/project", HeadRepository: "acme/project", Branch: "main", HeadSHA: strings.Repeat("a", 40),
			Title: "Fix the login form",
		}}},
	}
}

func TestStartRequiresMatchingApproval(t *testing.T) {
	s := testReviewService(t)
	for _, change := range []func(*ReviewRequest){
		func(r *ReviewRequest) { r.Approval = ReviewApproval{} },
		func(r *ReviewRequest) { r.Workspace.Agent = agent.KindCodex },
		func(r *ReviewRequest) { r.Primary = "https://github.com/acme/project/pull/43" },
		func(r *ReviewRequest) { r.Companion = "https://github.com/acme/other/pull/42" },
		func(r *ReviewRequest) { r.Approval.IncludeContext = true },
	} {
		request := approvedRequest("a", agent.KindClaude)
		change(&request)
		if err := s.StartReview(request); err == nil || len(s.ReviewJobs()) != 0 {
			t.Fatal("unapproved request was queued")
		}
	}
}

func TestStartReviewRunsWithoutTheCallerAndKeepsTheResult(t *testing.T) {
	service := testReviewService(t)
	recorded := newEvents()
	service.events = recorded
	request := approvedRequest("a", agent.KindClaude)
	request.Effort = "max"
	if err := service.StartReview(request); err != nil {
		t.Fatal(err)
	}
	// The check is named from the start, with the title seen when approving it.
	if job := recorded.next(t); job.Status != JobQueued || job.Agent != "Claude Code" || job.Titles[request.Primary] != "Fix the login form" {
		t.Fatalf("first state = %+v", job)
	}
	if job := recorded.next(t); job.Status != JobRunning {
		t.Fatalf("second state = %+v", job)
	}
	job := recorded.next(t)
	if job.Status != JobError || !strings.Contains(job.Error, "effort") || job.Ended == 0 {
		t.Fatalf("last state = %+v", job)
	}
	// A reloaded page finds the ended check until it lets go of it.
	if listed := service.ReviewJobs(); len(listed) != 1 || listed[0].Status != JobError || listed[0].Primary != request.Primary {
		t.Fatalf("listed = %+v", listed)
	}
	if err := service.StartReview(request); err == nil {
		t.Fatal("the same check started twice")
	}
	service.ForgetReview("a")
	if listed := service.ReviewJobs(); len(listed) != 0 {
		t.Fatalf("still listed: %+v", listed)
	}
}

func TestCancelReviewStopsAWaitingCheck(t *testing.T) {
	service := testReviewService(t)
	recorded := newEvents()
	service.events = recorded
	service.slots <- struct{}{} // another check holds the only slot
	if err := service.StartReview(approvedRequest("b", agent.KindCodex)); err != nil {
		t.Fatal(err)
	}
	if job := recorded.next(t); job.Status != JobQueued || job.Agent != "Codex" || job.Effort != review.EffortLow {
		t.Fatalf("first state = %+v", job)
	}
	if reply, err := service.CancelReview(t.Context(), "b"); err != nil || reply.Status != JobCancelled || reply.Ended == 0 {
		t.Fatalf("cancel reply = %+v, %v", reply, err)
	}
	if job := recorded.next(t); job.Status != JobCancelled || job.Error != "" {
		t.Fatalf("after cancel = %+v", job)
	}
	// A running job isn't forgotten, an ended one is.
	service.ForgetReview("b")
	if len(service.ReviewJobs()) != 0 {
		t.Fatal("the cancelled check is still listed")
	}
}

func TestCancellationWaitsForWorkerAndPreservesCompletedResults(t *testing.T) {
	s := testReviewService(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	job, err := s.jobs.add(ctx, s.saved.store, approvedRequest("a", agent.KindCodex), cancel)
	if err != nil || job.Generation == 0 {
		t.Fatalf("add = %+v, %v", job, err)
	}
	s.jobs.start("a")
	reply := make(chan ReviewJob, 1)
	go func() {
		result, _ := s.CancelReview(t.Context(), "a")
		reply <- result
	}()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("worker was not cancelled")
	}
	if got := s.ReviewJobs()[0]; got.Status != JobStopping || got.Ended != 0 {
		t.Fatalf("before worker stopped: %+v", got)
	}
	s.end("a", review.Report{}, ctx.Err())
	if got := <-reply; got.Status != JobCancelled || got.Ended == 0 {
		t.Fatalf("after worker stopped: %+v", got)
	}
	if _, err := s.jobs.add(t.Context(), s.saved.store, approvedRequest("b", agent.KindCodex), func() {}); err != nil {
		t.Fatal(err)
	}
	s.end("b", review.Report{Summary: "finished"}, nil)
	if got, err := s.CancelReview(t.Context(), "b"); err != nil || got.Status != JobDone || got.Report.Summary != "finished" {
		t.Fatalf("late cancellation = %+v, %v", got, err)
	}
}
