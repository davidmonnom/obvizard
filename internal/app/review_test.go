package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"obvizard/internal/agent"
	"obvizard/internal/github"
	"obvizard/internal/gitrepo"
	"obvizard/internal/review"
	"obvizard/internal/storage"
)

type events struct {
	mu     sync.Mutex
	names  []string
	states chan ReviewJob
}

func newEvents() *events { return &events{states: make(chan ReviewJob, 16)} }

// testServices are the services as the application wires them, on an empty
// database with one check in the queue.
func testServices(t *testing.T) *Services {
	t.Helper()
	wired := NewServices(Config{
		Version: "1.2.3", DatabasePath: filepath.Join(t.TempDir(), "reviews.db"), SessionsRoot: t.TempDir(),
		ConcurrentReviews: 1, ConcurrentChats: 1,
	})
	if err := wired.store.Open(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = wired.store.Close() })
	draft := storage.Draft{Primary: approvedRequest("a", agent.KindClaude).Primary}
	if ok, err := wired.store.ReplaceDrafts(t.Context(), nil, []storage.Draft{draft}); !ok || err != nil {
		t.Fatalf("setup: %v, %v", ok, err)
	}
	return wired
}

func testReviewService(t *testing.T) *ReviewService {
	t.Helper()
	return testServices(t).Reviews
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
	journal := newJobs(&activity{})
	if _, err := journal.add(ctx, testReviewService(t).store, approvedRequest("1", agent.KindCodex), func() {}); err != nil {
		t.Fatal(err)
	}
	progress := progressEvents{ctx: ctx, events: recorded, jobID: "1", journal: journal}
	progress.Progress(review.StageSetup, "first")
	progress.Usage(agent.Usage{})
	cancel()
	progress.Progress(review.StageSetup, "late")
	if strings.Join(recorded.names, ",") != EventReviewProgress+","+EventAssistantUsage {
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
	job, err := s.jobs.add(ctx, s.store, approvedRequest("a", agent.KindCodex), cancel)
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
	if _, err := s.jobs.add(t.Context(), s.store, approvedRequest("b", agent.KindCodex), func() {}); err != nil {
		t.Fatal(err)
	}
	s.end("b", review.Report{Summary: "finished"}, nil)
	if got, err := s.CancelReview(t.Context(), "b"); err != nil || got.Status != JobDone || got.Report.Summary != "finished" {
		t.Fatalf("late cancellation = %+v, %v", got, err)
	}
}

// finish adds a check of the queued draft and ends it well with findings.
func finish(t *testing.T, s *ReviewService, id string, titles ...string) ReviewJob {
	t.Helper()
	if _, err := s.jobs.add(t.Context(), s.store, approvedRequest(id, agent.KindCodex), func() {}); err != nil {
		t.Fatal(err)
	}
	s.jobs.start(id)
	report := review.Report{Summary: id, Agent: "Codex", Usage: &review.Usage{Total: agent.Consumption{InputTokens: int64(len(titles))}}}
	for _, title := range titles {
		report.Findings = append(report.Findings, review.Finding{Title: title, Path: "a.go", Repository: "project"})
	}
	s.end(id, report, nil)
	job, ok := s.jobs.forget(id)
	if !ok || job.Status != JobDone {
		t.Fatalf("check %s = %+v", id, job)
	}
	return job
}

func TestAFinishedCheckIsSavedBeforeThePageHearsOfIt(t *testing.T) {
	wired := testServices(t)
	s, saved := wired.Reviews, wired.Storage
	recorded := newEvents()
	s.events = recorded
	draft := storage.Draft{Primary: approvedRequest("a", agent.KindCodex).Primary}
	load := func() SavedReview {
		t.Helper()
		state, err := saved.Load(t.Context())
		if err != nil || len(state.Reviews) != 1 {
			t.Fatalf("load = %+v, %v", state, err)
		}
		return state.Reviews[0]
	}

	first := finish(t, s, "first", "Null check", "Leak")
	if first.Previous != nil || first.Triage != nil || first.SaveError != "" || first.Superseded {
		t.Fatalf("first check = %+v", first)
	}
	if told := recorded.next(t); told.Status != JobDone || load().Run == nil {
		t.Fatalf("the page was told before the report was saved: %+v", told)
	}
	if got := load(); got.Run.Report.Summary != "first" || got.Run.Generation != first.Generation || got.Run.Agent != "Codex" ||
		got.Run.Previous != nil || got.Triage != nil || got.Run.Ended == 0 {
		t.Fatalf("saved = %+v", got.Run)
	}

	// Choices are saved against the report they were made on.
	if ok, err := saved.SaveTriage(t.Context(), draft, first.Generation, map[string]string{"leak": TriageHandled}); !ok || err != nil {
		t.Fatalf("triage: %v, %v", ok, err)
	}
	if _, err := saved.SaveTriage(t.Context(), draft, first.Generation, map[string]string{"leak": "maybe"}); err == nil {
		t.Fatal("an unknown choice was saved")
	}

	// The next check says what the one before found, and hands the choices
	// over to be carried.
	second := finish(t, s, "second", "Leak")
	want := []PastFinding{{Title: "Null check", Path: "a.go", Repository: "project"}, {Title: "Leak", Path: "a.go", Repository: "project"}}
	if len(second.Previous) != 2 || second.Previous[0] != want[0] || second.Previous[1] != want[1] ||
		second.PreviousUsage == nil || second.PreviousUsage.InputTokens != 2 ||
		second.Triage == nil || second.Triage.Generation != first.Generation || second.Triage.Choices["leak"] != TriageHandled {
		t.Fatalf("second check = %+v", second)
	}
	if got := load(); got.Run.Generation != second.Generation || len(got.Run.Previous) != 2 || got.Triage.Generation != first.Generation {
		t.Fatalf("saved = %+v, triage %+v", got.Run, got.Triage)
	}
	if ok, _ := saved.SaveTriage(t.Context(), draft, first.Generation, nil); ok {
		t.Fatal("choices were saved against a replaced report")
	}

	// Without a page to carry them, the choices stay with the findings
	// they were made on: the third check still compares with the first.
	third := finish(t, s, "third")
	if len(third.Previous) != 2 || third.Previous[0] != want[0] || third.PreviousUsage.InputTokens != 1 {
		t.Fatalf("third check = %+v", third)
	}
	// Once carried, the comparison moves on to the report before.
	if ok, err := saved.SaveTriage(t.Context(), draft, third.Generation, nil); !ok || err != nil {
		t.Fatalf("carried triage: %v, %v", ok, err)
	}
	if fourth := finish(t, s, "fourth"); fourth.Previous == nil || len(fourth.Previous) != 0 || fourth.Triage != nil {
		t.Fatalf("fourth check = %+v", fourth)
	}
}

func TestAReportWhoseCheckWasRemovedIsDiscardedWithItsConversation(t *testing.T) {
	wired := testServices(t)
	s := wired.Reviews
	request := approvedRequest("a", agent.KindCodex)
	draft := storage.Draft{Primary: request.Primary}
	if _, err := s.jobs.add(t.Context(), s.store, request, func() {}); err != nil {
		t.Fatal(err)
	}
	conversation, err := wired.conversations.create(t.Context(), agent.KindCodex)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := wired.Storage.ReplaceDrafts(t.Context(), []storage.Draft{draft}, nil); !ok || err != nil {
		t.Fatalf("remove: %v, %v", ok, err)
	}
	s.end("a", review.Report{Summary: "late", Conversation: conversation.ID}, nil)
	job := s.ReviewJobs()[0]
	if job.Status != JobDone || !job.Superseded || job.SaveError != "" {
		t.Fatalf("job = %+v", job)
	}
	if _, err := s.store.Conversation(t.Context(), conversation.ID); err == nil || wired.conversations.isHeld(conversation.ID) {
		t.Fatalf("the conversation of a discarded report remains: %v", err)
	}
	if _, err := s.RetrySave("a"); err == nil {
		t.Fatal("a discarded report was saved again")
	}
}

func TestAReportThatCantBeSavedStaysUntilItIs(t *testing.T) {
	wired := testServices(t)
	s := wired.Reviews
	if _, err := s.jobs.add(t.Context(), s.store, approvedRequest("a", agent.KindCodex), func() {}); err != nil {
		t.Fatal(err)
	}
	conversation, err := wired.conversations.create(t.Context(), agent.KindCodex)
	if err != nil {
		t.Fatal(err)
	}
	// The app is closing: its context no longer reaches the database.
	live := s.ctx
	closing, cancel := context.WithCancel(live)
	cancel()
	s.ctx = closing
	s.end("a", review.Report{Summary: "kept", Conversation: conversation.ID}, nil)
	s.ctx = live
	job := s.ReviewJobs()[0]
	if job.Status != JobDone || job.SaveError == "" || job.Report.Summary != "kept" || !wired.conversations.isHeld(conversation.ID) {
		t.Fatalf("unsaved job = %+v", job)
	}
	if wired.gate.beginUpdate() {
		wired.gate.cancelUpdate()
	} else {
		t.Fatal("an ended check still counts as work in progress")
	}
	job, err = s.RetrySave("a")
	if err != nil || job.SaveError != "" || job.Superseded || wired.conversations.isHeld(conversation.ID) {
		t.Fatalf("after retrying = %+v, %v", job, err)
	}
	if state, _ := wired.Storage.Load(t.Context()); state.Reviews[0].Run == nil || state.Reviews[0].Run.Report.Conversation != conversation.ID {
		t.Fatalf("saved = %+v", state.Reviews[0])
	}
	if _, err := s.store.Conversation(t.Context(), conversation.ID); err != nil {
		t.Fatalf("the conversation of the saved report is gone: %v", err)
	}
}

func TestLoadGivesThePageTheVersionAndTheLimitsGoEnforces(t *testing.T) {
	wired := testServices(t)
	if err := wired.Storage.SavePreference(t.Context(), storage.PreferenceAccent, string(storage.AccentArcane)); err != nil {
		t.Fatal(err)
	}
	state, err := wired.Storage.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := Limits{JournalEntries: maxJournalEntries, ChatMessage: chatMessageLimit, MinSidebarWidth: 240, MaxSidebarWidth: 400}
	got := state.Limits
	if state.Version != "1.2.3" || len(got.Accents) != 6 || got.Accents[0] != storage.AccentGold ||
		got.JournalEntries != want.JournalEntries || got.ChatMessage != want.ChatMessage ||
		got.MinSidebarWidth != want.MinSidebarWidth || got.MaxSidebarWidth != want.MaxSidebarWidth {
		t.Fatalf("state = %q, %+v", state.Version, got)
	}
	if state.Preferences[string(storage.PreferenceAccent)] != "arcane" {
		t.Fatalf("preferences = %v", state.Preferences)
	}
}

func TestUsageSaysWhichAssistantReportedIt(t *testing.T) {
	sent := make(chan AssistantUsage, 1)
	progress := progressEvents{ctx: t.Context(), events: usageEvents(sent), agent: agent.KindCodex}
	progress.Usage(agent.Usage{})
	if usage := <-sent; usage.Agent != agent.KindCodex {
		t.Fatalf("usage = %+v", usage)
	}
	if assistantKind("") != agent.KindClaude {
		t.Fatal("a setting that names no assistant isn't Claude Code")
	}
}

// usageEvents sends the usage events it is given.
type usageEvents chan AssistantUsage

func (e usageEvents) Emit(name string, data ...any) bool {
	if usage, ok := data[0].(AssistantUsage); ok && name == EventAssistantUsage {
		e <- usage
	}
	return true
}

func TestChecksCountAsWorkInProgressUntilTheyEnd(t *testing.T) {
	s := testReviewService(t)
	gate := s.jobs.gate
	if _, err := s.jobs.add(t.Context(), s.store, approvedRequest("a", agent.KindCodex), func() {}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.jobs.add(t.Context(), s.store, approvedRequest("a", agent.KindCodex), func() {}); err == nil {
		t.Fatal("the same check was added twice")
	}
	for _, step := range []func(){func() {}, func() { s.jobs.start("a") }, func() { s.jobs.update("a", func(e *jobEntry) { e.job.Status = JobStopping }) }} {
		step()
		if gate.beginUpdate() {
			t.Fatalf("an update started during a check that is %s", s.ReviewJobs()[0].Status)
		}
	}
	s.end("a", review.Report{}, nil)
	if !gate.beginUpdate() {
		t.Fatal("an ended check blocks the update")
	}
	if _, err := s.jobs.add(t.Context(), s.store, approvedRequest("b", agent.KindCodex), func() {}); err == nil {
		t.Fatal("a check started during an update")
	}
}

func TestSavedRunsOfEveryVersionAreRead(t *testing.T) {
	for name, tc := range map[string]struct {
		saved   string
		summary string
		ok      bool
	}{
		"run":          {`{"status":"done","entries":[{"stage":"setup","message":"m","at":1},{"stage":"claude","message":"n","at":2}],"report":{"summary":"S","findings":[],"sources":[]},"effort":"high","previous":[{"id":"x","title":"T","path":"p"}],"triage":{"x":"handled"}}`, "S", true},
		"bare report":  {`{"summary":"B","sources":[],"findings":[]}`, "B", true},
		"other effort": {`{"report":{"summary":"E"},"effort":"max"}`, "E", true},
		"empty":        {``, "", false},
		"not JSON":     {`{"report":`, "", false},
		"null report":  {`{"report":null}`, "", false},
		"other JSON":   {`{"status":"done"}`, "", false},
		"wrong types":  {`{"report":{"summary":3}}`, "", false},
	} {
		run, ok := decodeRun(tc.saved)
		if ok != tc.ok || run.Report.Summary != tc.summary {
			t.Errorf("%s: %+v, %v", name, run, ok)
		}
		if name == "run" && (len(run.Entries) != 2 || run.Entries[0].Stage != review.StageSetup || run.Entries[1].Stage != review.StageAssistant) {
			t.Errorf("journal saved before Codex = %+v", run.Entries)
		}
		if ok && (run.Status != JobDone || run.Entries == nil || run.Report.Findings == nil || run.Report.Sources == nil || (name == "other effort" && run.Effort != "")) {
			t.Errorf("%s: %+v", name, run)
		}
	}
	review := savedReview(storage.Review{Report: `{"report":{"summary":"S"},"generation":2}`, ReportGeneration: 4, Triage: `{"generation":4,"choices":{"a":"handled","b":"later"}}`})
	if review.Run.Generation != 4 || len(review.Triage.Choices) != 1 || review.Triage.Choices["a"] != TriageHandled {
		t.Fatalf("review = %+v, %+v", review.Run, review.Triage)
	}
	if broken := savedReview(storage.Review{Report: "not JSON", Triage: `{"generation":1,"choices":{"a":"handled"}}`}); broken.Run != nil || broken.Triage != nil {
		t.Fatalf("a broken report was read: %+v", broken)
	}
}

func TestTheNextCheckKnowsWhatWasFoundAndDecided(t *testing.T) {
	wired := testServices(t)
	s := wired.Reviews
	draft := storage.Draft{Primary: approvedRequest("a", agent.KindCodex).Primary}
	saved := func() storage.Review {
		t.Helper()
		review, err := s.store.Review(t.Context(), draft)
		if err != nil {
			t.Fatal(err)
		}
		return review
	}
	if got := earlierFindings(saved()); got != nil {
		t.Fatalf("a first check has earlier findings: %+v", got)
	}
	first := finish(t, s, "first", "Rounding: loses a cent!", "Leak")
	// The id the page computes for the first finding (triage.ts).
	id := "project\na.go\nrounding loses a cent"
	if findingID(review.Finding{Repository: "project", Path: "a.go", Title: " Rounding: loses a cent! "}) != id {
		t.Fatalf("finding id = %q", findingID(review.Finding{Repository: "project", Path: "a.go", Title: "Rounding: loses a cent!"}))
	}
	if ok, err := wired.Storage.SaveTriage(t.Context(), draft, first.Generation, map[string]string{id: TriageDismissed}); !ok || err != nil {
		t.Fatalf("triage: %v, %v", ok, err)
	}
	got := earlierFindings(saved())
	if len(got) != 2 || got[0] != (review.Earlier{Repository: "project", Path: "a.go", Title: "Rounding: loses a cent!", Choice: TriageDismissed}) || got[1].Choice != "" {
		t.Fatalf("earlier findings = %+v", got)
	}
	// Choices made on the report before aren't about these findings.
	finish(t, s, "second", "Leak")
	if got := earlierFindings(saved()); len(got) != 1 || got[0].Title != "Leak" || got[0].Choice != "" {
		t.Fatalf("earlier findings after a new report = %+v", got)
	}
	if other, err := s.store.Review(t.Context(), storage.Draft{Primary: "https://github.com/acme/app/pull/999"}); err != nil || other.Report != "" {
		t.Fatalf("a draft that isn't queued = %+v, %v", other, err)
	}
}

func TestSettingsListEveryToolOnce(t *testing.T) {
	groups := (&WorkspaceService{}).AssistantTools()
	titles, seen := []string{}, map[string]bool{}
	for _, group := range groups {
		titles = append(titles, group.Title)
		if group.Note == "" || len(group.Tools) == 0 {
			t.Errorf("group %q is empty: %+v", group.Title, group)
		}
		for _, tool := range group.Tools {
			if tool.Description == "" || seen[tool.Name] {
				t.Errorf("tool %q of %s has no description or is listed twice", tool.Name, group.Title)
			}
			seen[tool.Name] = true
		}
	}
	if strings.Join(titles, ",") != "Claude Code,Codex,Obvizard,Odoo" {
		t.Fatalf("groups = %v", titles)
	}
	for _, name := range []string{"Read", "Glob", "Grep", "shell", "changed_files", "definition", "related_tests", "odoo_model", "odoo_access"} {
		if !seen[name] {
			t.Errorf("%s is not listed", name)
		}
	}
	// Every tool a check can offer is there: the registry of any pull request.
	odoo, _ := github.ParsePullRequest("https://github.com/odoo/odoo/pull/1")
	for _, tool := range toolRegistry([]github.PullRequest{odoo}) {
		if !seen[tool.Name] {
			t.Errorf("%s is offered to checks but not listed", tool.Name)
		}
	}
}

func TestSkillsAreOptionalInSettings(t *testing.T) {
	if got := checkSkills(""); !got.OK || got.Message != "" {
		t.Fatalf("no folder: %+v", got)
	}
	dir := t.TempDir()
	if got := checkSkills(dir); got.OK || !strings.Contains(got.Message, "No SKILL.md") {
		t.Fatalf("folder without skill: %+v", got)
	}
	for name, content := range map[string]string{"SKILL.md": "---\nname: one\n---\n", "run.sh": "exit 0\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := checkSkills(dir); !got.OK || got.Message != "Ready. 1 skill to choose from for each check. Documents: 1. Left on this computer, such as scripts: 1." {
		t.Fatalf("skills folder: %+v", got)
	}
}

func TestChecksReadOnlyTheSkillsApproved(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"one/SKILL.md": "---\nname: one\n---\n", "two/SKILL.md": "---\nname: two\n---\n"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// None ticked, the check reads them all.
	if skills, err := chosenSkills(dir, nil); err != nil || len(skills.Entries) != 2 || skills.Chosen {
		t.Fatalf("no skill ticked: %+v, %v", skills, err)
	}
	if skills, err := chosenSkills("", nil); err != nil || len(skills.Entries) != 0 {
		t.Fatalf("no skills folder: %+v, %v", skills, err)
	}
	skills, err := chosenSkills(dir, []string{"two/SKILL.md"})
	if err != nil || len(skills.Entries) != 1 || skills.Entries[0].Name != "two" || len(skills.Files) != 1 || !skills.Chosen {
		t.Fatalf("one skill approved: %+v, %v", skills, err)
	}
	listed, err := (&WorkspaceService{}).Skills(dir)
	if err != nil || len(listed) != 2 || listed[0].Path != "one/SKILL.md" {
		t.Fatalf("listed: %+v, %v", listed, err)
	}
	if listed, err := (&WorkspaceService{}).Skills(""); err != nil || listed == nil || len(listed) != 0 {
		t.Fatalf("no folder: %+v, %v", listed, err)
	}
}

func TestLocalClonesAreOptionalInSettings(t *testing.T) {
	if got := checkLocalClones(t.Context(), nil, ""); !got.OK || got.Message != "" {
		t.Fatalf("no folder: %+v", got)
	}
	if got := checkLocalClones(t.Context(), nil, t.TempDir()); got.OK || !strings.Contains(got.Message, "Git 2.32") {
		t.Fatalf("no Git: %+v", got)
	}
	store := gitrepo.New(t.TempDir(), "git")
	workspace := t.TempDir()
	if got := checkLocalClones(t.Context(), store, workspace); got.OK || !strings.Contains(got.Message, "No clone of a GitHub repository") {
		t.Fatalf("no clone: %+v", got)
	}
	clone := filepath.Join(workspace, "enterprise")
	for _, args := range [][]string{
		{"init", "--quiet", clone},
		{"-C", clone, "remote", "add", "ent", "git@github.com:odoo/enterprise.git"},
		{"-C", clone, "-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "--quiet", "--allow-empty", "-m", "Base"},
		{"-C", clone, "update-ref", "refs/remotes/ent/master", "HEAD"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Env = gitrepo.Environment("")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	if got := checkLocalClones(t.Context(), store, workspace); !got.OK || got.Message != "Ready. Found odoo/enterprise in enterprise." {
		t.Fatalf("clone found: %+v", got)
	}
}
