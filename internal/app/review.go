package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	addon "obvizard/internal/addons"
	"obvizard/internal/addons/all"
	"obvizard/internal/agent"
	"obvizard/internal/archive"
	"obvizard/internal/archivecache"
	"obvizard/internal/claude"
	"obvizard/internal/codex"
	"obvizard/internal/github"
	"obvizard/internal/gitrepo"
	"obvizard/internal/review"
	"obvizard/internal/storage"
	"obvizard/internal/tools"
	"obvizard/internal/userpath"
)

// reviewTimeout bounds the assistant's work on a check. checkTimeout bounds
// the whole check: the first one of a large repository clones it.
const (
	reviewTimeout = 15 * time.Minute
	checkTimeout  = 2 * time.Hour
)

// addons are the repository families Obvizard knows about, listed in
// internal/addons/all. The rest of the code treats every repository the same way.
var addons = all.Addons()

// ReviewApproval is specific to one check. It is never restored from a saved report.
type ReviewApproval struct {
	Agent agent.Kind         `json:"agent"`
	Pulls []review.PullScope `json:"pulls"`
	// IncludeContext adds the repository an addon suggested in the preview.
	IncludeContext bool `json:"includeContext"`
	// IncludeDiscussion shares what people wrote about each pull request on
	// GitHub (description, issues it closes, review comments), and IncludeCI
	// the CI results of its head commit.
	IncludeDiscussion bool `json:"includeDiscussion"`
	IncludeCI         bool `json:"includeCI"`
	// Skills are the skills of the skills folder chosen for this check, by
	// the path of their SKILL.md: all of them when empty.
	Skills []string `json:"skills"`
}

// ReviewRequest starts a check from the frontend.
type ReviewRequest struct {
	// JobID tags the progress events of this check.
	JobID     string          `json:"jobId"`
	Primary   string          `json:"primary"`
	Companion string          `json:"companion"`
	Workspace WorkspaceConfig `json:"workspace"`
	Approval  ReviewApproval  `json:"approval"`
	Effort    review.Effort   `json:"effort,omitempty"`
}

// ReviewService runs checks, a few at a time. It owns each check from start
// to end, saved report included, so reloading the page doesn't stop it: the
// page asks for the checks with ReviewJobs and follows them again.
type ReviewService struct {
	store *storage.Store
	slots chan struct{}
	// code is where checks get their code.
	code codeSource
	// tools serves read-only tools to the assistants, or is nil.
	tools  *tools.Launcher
	events emitter
	// ctx lives as long as the application: Wails cancels it at shutdown.
	ctx  context.Context
	jobs *jobs
	// conversations keeps what is needed to continue a finished check.
	conversations *conversationKeeper
}

// newReviewService runs up to concurrent checks at once. The checks that can
// be continued keep their analysis folder with conversations.
func newReviewService(store *storage.Store, gate *activity, conversations *conversationKeeper, code codeSource, launcher *tools.Launcher, concurrent int) *ReviewService {
	return &ReviewService{
		store: store, slots: make(chan struct{}, concurrent), code: code, tools: launcher,
		ctx: context.Background(), jobs: newJobs(gate), conversations: conversations,
	}
}

// ServiceStartup connects the service to the application's events, then
// tidies the conversations an earlier run left.
func (s *ReviewService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.events = application.Get().Event
	s.ctx = ctx
	s.conversations.start(ctx)
	return nil
}

// PreviewReview reads PR metadata without fetching code or starting an assistant.
func (s *ReviewService) PreviewReview(ctx context.Context, primary, companion string) (review.Preview, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return review.PreviewPulls(ctx, github.NewClient(github.Token(ctx), nil), addons, primary, companion)
}

// PullTitle reads a pull request's title on GitHub, so a check waiting in the
// queue has a name before it starts. It reads nothing else.
func (s *ReviewService) PullTitle(ctx context.Context, link string) (string, error) {
	pr, err := github.ParsePullRequest(link)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	metadata, err := github.NewClient(github.Token(ctx), nil).PullMetadata(ctx, pr)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(metadata.Title), nil
}

// PullLinks returns the pages about a pull request outside GitHub, such as
// its builds and its task, from what its author wrote on GitHub.
func (s *ReviewService) PullLinks(ctx context.Context, link string) ([]addon.Link, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return review.PullLinks(ctx, github.NewClient(github.Token(ctx), nil), addons, link)
}

// StartReview queues a check of one or two pull requests and returns at once.
// Its progress and its end arrive as events, tagged with request.JobID.
func (s *ReviewService) StartReview(request ReviewRequest) error {
	if request.JobID == "" {
		return errors.New("A check needs an identifier.")
	}
	approved := request.Approval
	if approved.Agent != request.Workspace.Agent || (approved.Agent != agent.KindClaude && approved.Agent != agent.KindCodex) {
		return errors.New("Confirm the selected assistant before starting the check.")
	}
	pulls, err := review.ParsePulls(request.Primary, request.Companion)
	if err != nil {
		return err
	}
	if err := review.ValidateScope(addons, pulls, approved.Pulls, approved.IncludeContext); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(s.ctx)
	if request.Effort == "" {
		request.Effort = review.EffortLow
	}
	job, err := s.jobs.add(ctx, s.store, request, cancel)
	if err != nil {
		cancel()
		return err
	}
	s.emitState(job)
	go s.execute(ctx, cancel, request, pulls)
	return nil
}

// CancelReview waits for the worker to stop or returns the result if it finished first.
func (s *ReviewService) CancelReview(ctx context.Context, jobID string) (ReviewJob, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return s.jobs.cancel(ctx, jobID)
}

// ReviewJobs lists the checks the page hasn't let go of yet, running or ended,
// so a reloaded page can show them again.
func (s *ReviewService) ReviewJobs() []ReviewJob {
	return s.jobs.list()
}

// ForgetReview lets go of an ended check, once the page has shown how it
// ended. A report that was never saved goes with its conversation.
func (s *ReviewService) ForgetReview(jobID string) {
	if job, ok := s.jobs.forget(jobID); ok && job.SaveError != "" && job.Report != nil && job.Report.Conversation != "" {
		s.dropConversation(job.Report.Conversation)
	}
}

// RetrySave saves the report of a check whose SaveError says it couldn't be,
// and returns the check as it then stands.
func (s *ReviewService) RetrySave(jobID string) (ReviewJob, error) {
	return s.jobs.resave(jobID, s.save)
}

func (s *ReviewService) execute(ctx context.Context, cancel context.CancelFunc, request ReviewRequest, pulls []github.PullRequest) {
	defer cancel()
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		s.end(request.JobID, review.Report{}, stopped(ctx))
		return
	}
	job, ok := s.jobs.start(request.JobID)
	if !ok || job.Status == JobStopping {
		s.end(request.JobID, review.Report{}, stopped(ctx))
		return
	}
	s.emitState(job)
	ctx, stop := context.WithTimeout(ctx, checkTimeout)
	defer stop()
	report, err := s.run(ctx, request, pulls, progressEvents{ctx: ctx, events: s.events, jobID: request.JobID, journal: s.jobs, agent: assistantKind(request.Workspace.Agent)})
	if ctx.Err() != nil {
		err = stopped(ctx)
	}
	s.end(request.JobID, report, err)
}

// end records how a check ended, saves the report of one that ended well,
// then tells the page.
func (s *ReviewService) end(jobID string, report review.Report, err error) {
	job, ok := s.jobs.end(jobID, report, err, s.save)
	// A report that isn't the result of its check leaves no conversation.
	if (!ok || job.Status != JobDone) && report.Conversation != "" {
		s.dropConversation(report.Conversation)
	}
	if ok {
		s.emitState(job)
	}
}

// save writes the report of a check that ended well to the database, with
// what the check before it found, and returns the check with what the page
// needs to show the result. The conversation of the check is held until then:
// from there on, the saved report refers to it.
func (s *ReviewService) save(job ReviewJob) ReviewJob {
	draft := storage.Draft{Primary: job.Primary, Companion: job.Companion}
	conversation := job.Report.Conversation
	var run SavedRun
	var triage *Triage
	// The app context still works when the check was stopped as it ended.
	saved, err := s.store.SaveReport(s.ctx, draft, job.Generation, conversation, func(previous storage.Review) (string, error) {
		run, triage = savedRun(job, previous), decodeTriage(previous.Triage)
		data, err := json.Marshal(run)
		return string(data), err
	})
	switch {
	case err != nil:
		slog.Error("could not save the report of a check", "job", job.JobID, "error", err)
		job.SaveError = "The report is ready, but Obvizard couldn't save it on this computer."
		return job
	case !saved:
		job.Superseded = true
		if conversation != "" {
			s.dropConversation(conversation)
		}
		return job
	}
	job.Previous, job.PreviousUsage, job.Triage = run.Previous, run.PreviousUsage, triage
	if conversation != "" {
		s.conversations.release(conversation)
	}
	// The report it replaces may have been the last to refer to a conversation.
	s.conversations.sweepSoon()
	return job
}

func (s *ReviewService) emitState(job ReviewJob) {
	if s.events != nil {
		s.events.Emit(EventReviewState, job)
	}
}

func stopped(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("The check exceeded the 2-hour limit.")
	}
	return errors.New("Analysis canceled.")
}

func (s *ReviewService) run(ctx context.Context, request ReviewRequest, pulls []github.PullRequest, observe review.Observer) (review.Report, error) {
	effort := request.Effort
	if !review.ValidEffort(string(effort)) {
		return review.Report{}, errors.New("Choose Low, Medium, or High effort.")
	}
	observe.Progress(review.StageSetup, "Checking repositories, review instructions and the assistant session")
	assistant, err := newAgent(request.Workspace)
	if err != nil {
		return review.Report{}, err
	}
	instructions, err := review.LoadInstructions(request.Workspace.Instructions)
	if err != nil {
		return review.Report{}, err
	}
	skills, err := chosenSkills(request.Workspace.Skills, request.Approval.Skills)
	if err != nil {
		return review.Report{}, err
	}
	local := s.localClones(ctx, request.Workspace.LocalClones, observe)
	if err := assistant.CheckLogin(ctx); err != nil {
		return review.Report{}, err
	}
	token := github.Token(ctx)
	gh := github.NewClient(token, nil)
	reviewer := review.Reviewer{GitHub: gh, Code: s.code.reader(gh, token, local), Agent: assistant, Addons: addons, Tools: s.tools}
	reviewRequest := review.Request{
		Pulls: pulls, ApprovedPulls: request.Approval.Pulls, IncludeContext: request.Approval.IncludeContext,
		IncludeDiscussion: request.Approval.IncludeDiscussion, IncludeCI: request.Approval.IncludeCI,
		Instructions: instructions, Skills: skills, Effort: effort, Timeout: reviewTimeout,
	}
	// What the check before found and what was decided about it stays on
	// this computer until now: it goes with the code, to the same assistant.
	if saved, err := s.store.Review(ctx, storage.Draft{Primary: request.Primary, Companion: request.Companion}); err != nil {
		slog.Warn("could not read the previous check", "job", request.JobID, "error", err)
	} else {
		reviewRequest.Earlier = earlierFindings(saved)
	}
	// The app context outlives a stopped check, which must still be cleaned up.
	conversation, err := s.conversations.create(s.ctx, request.Workspace.Agent)
	if err != nil {
		// The check is worth more than its conversation: it runs without.
		slog.Warn("could not keep the conversation of a check", "job", request.JobID, "error", err)
		result, err := reviewer.Run(ctx, reviewRequest, observe)
		return result.Report, err
	}
	reviewRequest.Dir = s.conversations.folder(conversation.ID)
	result, err := reviewer.Run(ctx, reviewRequest, observe)
	if err != nil {
		s.dropConversation(conversation.ID)
		return review.Report{}, err
	}
	return s.keepConversation(conversation.ID, result), nil
}

// chosenSkills reads the skills folder again and keeps the skills approved
// for the check, so it shares what is there now: all of them when none was
// ticked.
func chosenSkills(folder string, approved []string) (review.Skills, error) {
	skills, err := review.LoadSkills(folder)
	if err != nil {
		return review.Skills{}, err
	}
	return skills.Choose(approved)
}

// localClones finds the person's own clones in the folder chosen in Settings.
// They only make the first check of a repository faster: a folder that can't
// be read is reported, and the check downloads the history instead.
func (s *ReviewService) localClones(ctx context.Context, folder string, observe review.Observer) gitrepo.LocalClones {
	folder = userpath.Expand(folder)
	if folder == "" || s.code.repositories == nil {
		return nil
	}
	found, err := s.code.repositories.FindLocalClones(ctx, folder)
	if err != nil {
		observe.Progress(review.StageSetup, "Local clones not used: "+err.Error())
		return nil
	}
	return found
}

// keepConversation records the conversation of a check that ended well, and
// returns its report, which refers to it.
func (s *ReviewService) keepConversation(id string, result review.Result) review.Report {
	if err := s.conversations.finish(s.ctx, id, result.Session); err != nil {
		// The report is verified already: it stays, without its conversation.
		slog.Warn("could not keep the conversation of a check", "conversation", id, "error", err)
		s.dropConversation(id)
		return result.Report
	}
	result.Report.Conversation = id
	return result.Report
}

// dropConversation removes the conversation of a check that didn't end well.
func (s *ReviewService) dropConversation(id string) {
	s.conversations.release(id)
	if err := s.conversations.discard(s.ctx, storage.Conversation{ID: id, Agent: s.conversationAgent(id)}); err != nil {
		slog.Warn("could not remove the conversation of a check", "conversation", id, "error", err)
	}
}

// conversationAgent is the kind of assistant of a saved conversation.
func (s *ReviewService) conversationAgent(id string) string {
	conversation, err := s.store.Conversation(s.ctx, id)
	if err != nil {
		return string(agent.KindClaude)
	}
	return conversation.Agent
}

// assistantKind is the assistant a setting names: Claude Code when it names
// none.
func assistantKind(kind agent.Kind) agent.Kind {
	if kind == "" {
		return agent.KindClaude
	}
	return kind
}

// agentName is the program name of the assistant chosen in Settings, shown
// while the check waits for its turn.
func agentName(kind agent.Kind) string {
	if kind == agent.KindCodex {
		return "Codex"
	}
	return "Claude Code"
}

// newAgent returns the assistant chosen in Settings, Claude Code by default.
func newAgent(config WorkspaceConfig) (agent.Agent, error) {
	switch config.Agent {
	case agent.KindCodex:
		path, err := codex.Resolve(config.Codex)
		if err != nil {
			return nil, err
		}
		return codex.New(path), nil
	case agent.KindClaude, "":
		path, err := claude.Resolve(config.Claude)
		if err != nil {
			return nil, err
		}
		return claude.New(path, claude.Sandboxed(path)), nil
	default:
		return nil, errors.New("Choose Claude Code or Codex in Settings.")
	}
}

// progressEvents records a check's progress in its journal and sends it to
// the frontend while it runs.
type progressEvents struct {
	ctx     context.Context
	events  emitter
	jobID   string
	journal *jobs
	// agent is the assistant running the check.
	agent agent.Kind
}

func (p progressEvents) Progress(stage review.Stage, message string) {
	if p.ctx.Err() != nil {
		return
	}
	entry := JournalEntry{Stage: stage, Message: message, At: time.Now().UnixMilli()}
	if p.journal != nil {
		p.journal.record(p.jobID, entry)
	}
	if p.events != nil {
		p.events.Emit(EventReviewProgress, ReviewProgress{JobID: p.jobID, JournalEntry: entry})
	}
}

func (p progressEvents) Usage(usage agent.Usage) {
	if p.ctx.Err() == nil && p.events != nil {
		p.events.Emit(EventAssistantUsage, AssistantUsage{Agent: p.agent, Usage: usage})
	}
}

// codeSource is where checks and conversations get their code: the Git
// clones, with history, or the GitHub archives when Git is missing or fails.
type codeSource struct {
	archives *archivecache.Cache
	// repositories is nil without Git.
	repositories *gitrepo.Store
}

// reader reads the code with one GitHub client and its token. local are the
// person's own clones, which the Git clones copy their history from.
func (c codeSource) reader(gh *github.Client, token string, local gitrepo.LocalClones) review.Code {
	archives := review.Archives{Writer: archive.Writer{Source: gh, Cache: c.archives}}
	if c.repositories == nil {
		return archives
	}
	return review.Fallback{Primary: review.Repositories{Store: c.repositories, Token: token, Local: local}, Secondary: archives}
}
