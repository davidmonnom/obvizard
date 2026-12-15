package app

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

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
// to end, so reloading the page doesn't stop it: the page asks for the checks
// with ReviewJobs and follows them again.
type ReviewService struct {
	saved *StorageService
	slots chan struct{}
	cache *archivecache.Cache
	// repositories are the Git clones checks read, or nil without Git.
	repositories *gitrepo.Store
	// tools serves read-only tools to the assistants, or is nil.
	tools  *tools.Launcher
	events emitter
	// ctx lives as long as the application: Wails cancels it at shutdown.
	ctx  context.Context
	jobs jobs
	// conversations keeps what is needed to continue a finished check.
	conversations *conversationKeeper
}

// NewReviewService runs up to concurrent checks at once, sharing the Git
// clones in repositories, or without them the archives in cache. The checks
// that can be continued keep their analysis folder in sessions.
func NewReviewService(cache *archivecache.Cache, repositories *gitrepo.Store, concurrent int, saved *StorageService, sessions string) *ReviewService {
	service := &ReviewService{
		slots: make(chan struct{}, concurrent), cache: cache, repositories: repositories, tools: newLauncher(repositories),
		saved: saved, ctx: context.Background(),
		conversations: newConversationKeeper(sessions, saved),
	}
	// A saved report can replace the last one that referred to a conversation.
	saved.changed = service.conversations.sweepSoon
	return service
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
	job, err := s.jobs.add(ctx, s.saved.store, request, cancel)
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

// ForgetReview lets go of an ended check, once the page has saved its result.
// Its conversation is kept as long as the saved report refers to it.
func (s *ReviewService) ForgetReview(jobID string) {
	if job, ok := s.jobs.forget(jobID); ok && job.Report != nil && job.Report.Conversation != "" {
		s.conversations.release(job.Report.Conversation)
		s.conversations.sweepSoon()
	}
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
	report, err := s.run(ctx, request, pulls, progressEvents{ctx: ctx, events: s.events, jobID: request.JobID, journal: &s.jobs})
	if ctx.Err() != nil {
		err = stopped(ctx)
	}
	if err != nil && report.Conversation != "" {
		s.dropConversation(report.Conversation)
	}
	s.end(request.JobID, report, err)
}

func (s *ReviewService) end(jobID string, report review.Report, err error) {
	if job, ok := s.jobs.end(jobID, report, err); ok {
		s.emitState(job)
	}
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
	if err := assistant.CheckLogin(ctx); err != nil {
		return review.Report{}, err
	}
	token := github.Token(ctx)
	gh := github.NewClient(token, nil)
	reviewer := review.Reviewer{GitHub: gh, Code: s.code(gh, token), Agent: assistant, Addons: addons, Tools: s.tools}
	reviewRequest := review.Request{
		Pulls: pulls, ApprovedPulls: request.Approval.Pulls, IncludeContext: request.Approval.IncludeContext,
		Instructions: instructions, Effort: effort, Timeout: reviewTimeout,
	}
	// The app context outlives a stopped check, which must still be cleaned up.
	conversation, err := s.conversations.create(s.ctx, request.Workspace.Agent)
	if err != nil {
		// The check is worth more than its conversation: it runs without.
		log.Printf("could not keep the conversation of a check: %v", err)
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

// keepConversation records the conversation of a check that ended well, and
// returns its report, which refers to it.
func (s *ReviewService) keepConversation(id string, result review.Result) review.Report {
	if err := s.conversations.finish(s.ctx, id, result.Session); err != nil {
		// The report is verified already: it stays, without its conversation.
		log.Printf("could not keep the conversation of a check: %v", err)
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
		log.Printf("could not remove the conversation of a check: %v", err)
	}
}

// conversationAgent is the kind of assistant of a saved conversation.
func (s *ReviewService) conversationAgent(id string) string {
	conversation, err := s.saved.store.Conversation(s.ctx, id)
	if err != nil {
		return string(agent.KindClaude)
	}
	return conversation.Agent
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
		p.events.Emit(EventClaudeUsage, usage)
	}
}

// code is where checks get their code: the Git clones, with history, or the
// GitHub archives when Git is missing or fails.
func (s *ReviewService) code(gh *github.Client, token string) review.Code {
	archives := review.Archives{Writer: archive.Writer{Source: gh, Cache: s.cache}}
	if s.repositories == nil {
		return archives
	}
	return review.Fallback{Primary: review.Repositories{Store: s.repositories, Token: token}, Secondary: archives}
}
