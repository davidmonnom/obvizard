package review

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"obvizard/internal/addons"
	"obvizard/internal/agent"
	"obvizard/internal/github"
	"obvizard/internal/tools"
)

const (
	// A check is given reviewMaxTurns turns at Quick, more at the levels
	// that read further, and one more for every turnLines lines the pull
	// requests add, up to sizeMaxTurns: a large change takes more reading,
	// whatever the level.
	reviewMaxTurns     = 56
	turnLines          = 400
	sizeMaxTurns       = 64
	commitMessageLimit = 8000
	commitMessageWait  = 12 * time.Second
	analysisDirPrefix  = "obvizard-review-"
	reportLanguage     = "en"
	shortSHA           = 12
	diffFileExtension  = ".diff"
	reviewPromptName   = "review-prompt.md"
)

// Request is a validated check request.
type Request struct {
	// Pulls holds one pull request, or up to MaxPulls from different repositories.
	Pulls         []github.PullRequest
	ApprovedPulls []PullScope
	// IncludeContext adds the repository the addons suggest, once approved.
	IncludeContext bool
	// IncludeDiscussion shares each pull request's description, the issues
	// it closes and its review comments, and IncludeCI the CI results of
	// its head commit, once approved.
	IncludeDiscussion bool
	IncludeCI         bool
	// Earlier are the findings of the check before this one, with what the
	// person reviewing decided about them.
	Earlier      []Earlier
	Instructions Instructions
	// Skills are the operator's own guides, or empty without any.
	Skills Skills
	Effort Effort
	// Timeout bounds the assistant's work once the code is ready, so that
	// cloning a large repository for the first time doesn't count. Zero
	// leaves only ctx to bound it.
	Timeout time.Duration
	// Dir, when set, is where the check is read, so its conversation can be
	// continued there: it must not exist yet. The code itself is removed at
	// the end and restored by Restore. Otherwise a temporary folder is used,
	// and nothing is kept.
	Dir string
}

// Result is a finished check: its report, and what is needed to continue the
// conversation that wrote it.
type Result struct {
	Report  Report
	Session Session
}

// Session is the assistant's conversation about a check, and the code it read.
type Session struct {
	// ID names the conversation for the assistant, or is "" when the
	// assistant couldn't keep it.
	ID string `json:"id"`
	// Folders are the code folders of the analysis folder. Saved
	// conversations keep the former JSON name.
	Folders []CodeFolder `json:"snapshots"`
}

// CodeFolder is a repository the assistant read, at one commit.
type CodeFolder struct {
	// Folder is its name in the analysis folder.
	Folder string `json:"folder"`
	// Remote is where its code was downloaded from, and Repository the
	// repository it belongs to, which also serves it if Remote is gone.
	Remote     string `json:"remote"`
	Repository string `json:"repository"`
	SHA        string `json:"sha"`
	Branch     string `json:"branch,omitempty"`
	PullURL    string `json:"pullUrl,omitempty"`
	Title      string `json:"title,omitempty"`
	// BaseSHA and BaseBranch are the base of the pull request, fetched with
	// the code when it comes from a Git clone. Older checks have neither.
	BaseSHA    string `json:"baseSha,omitempty"`
	BaseBranch string `json:"baseBranch,omitempty"`
}

// TimeoutError reports that the assistant took longer than Request.Timeout.
type TimeoutError struct{ Limit time.Duration }

func (e TimeoutError) Error() string {
	return fmt.Sprintf("Analysis exceeded the %d-minute timeout.", int(e.Limit.Minutes()))
}

// MaxPulls is the most pull requests one check reads together: each adds its
// code and diff to what the assistant has to keep in mind.
const MaxPulls = 5

// ParsePulls reads the primary pull request and the related ones, given as
// links separated by spaces (a link never contains one), as drafts store them.
func ParsePulls(primary, related string) ([]github.PullRequest, error) {
	links := append([]string{primary}, strings.Fields(related)...)
	if len(links) > MaxPulls {
		return nil, fmt.Errorf("A check can read at most %d pull requests together.", MaxPulls)
	}
	pulls := make([]github.PullRequest, 0, len(links))
	// Each repository's code goes in a folder named after it, so names must differ.
	folders := make(map[string]bool, len(links))
	for _, link := range links {
		pr, err := github.ParsePullRequest(link)
		if err != nil {
			return nil, err
		}
		if folders[pr.Repo] {
			return nil, errors.New("The pull requests checked together must come from different repositories.")
		}
		folders[pr.Repo] = true
		pulls = append(pulls, pr)
	}
	return pulls, nil
}

// Reviewer runs checks with its GitHub client, the source of their code and
// assistant. Addons adapt the check to the repositories they recognise.
type Reviewer struct {
	GitHub *github.Client
	Code   Code
	Agent  agent.Agent
	Addons addons.Set
	// Tools serves read-only tools to the assistant, or is nil.
	Tools *tools.Launcher
}

// prepared is a pull request with its metadata and diff, read consistently.
type prepared struct {
	pr       github.PullRequest
	metadata github.PullMetadata
	diff     []byte
}

// run holds the state of one check.
type run struct {
	Reviewer
	dir          string
	observe      Observer
	instructions Instructions
	// skills are the operator's guides, and skillsDir their folder once written.
	skills         Skills
	skillsDir      string
	effort         Effort
	sources        []Source
	commitMessages map[string]string
	diffs          map[string]diff
	// keep saves the conversation, to be continued in the same folder.
	keep    bool
	folders []CodeFolder
	// citations is what the correction of citations used, if it ran.
	citations *agent.Consumption
	// skipped are the files of each repository's diff left out as noise.
	skipped map[string][]string
	// guidance is what the addons say about reviewing these pull requests.
	guidance string
	// discussions and ci name the files written for the assistant besides
	// the code, and earlier says the previous findings are there too.
	discussions, ci []string
	earlier         bool
}

// Run checks the pull requests and returns the verified report.
func (rv Reviewer) Run(ctx context.Context, req Request, observe Observer) (Result, error) {
	if err := ValidateScope(rv.Addons, req.Pulls, req.ApprovedPulls, req.IncludeContext); err != nil {
		return Result{}, err
	}
	pulls := make([]prepared, 0, len(req.Pulls))
	for i, pr := range req.Pulls {
		observe.Progress(StageGitHub, fmt.Sprintf("Reading %s and its diff from GitHub", pr))
		pull, err := rv.prepare(ctx, pr, req.ApprovedPulls[i])
		if err != nil {
			return Result{}, fmt.Errorf("%s: %w", pr, err)
		}
		pulls = append(pulls, pull)
		observe.Progress(StageGitHub, fmt.Sprintf("%s · branch %s · commit %.*s", pr, pull.metadata.Base.Ref, shortSHA, pull.metadata.Head.SHA))
	}
	targets := make([]addons.Pull, len(pulls))
	for i, pull := range pulls {
		targets[i] = addons.Pull{PR: pull.pr, BaseBranch: pull.metadata.Base.Ref}
	}
	if err := rv.Addons.CheckPulls(targets); err != nil {
		return Result{}, err
	}

	dir, err := analysisFolder(req.Dir)
	if err != nil {
		return Result{}, err
	}
	r := &run{
		Reviewer: rv, dir: dir, observe: observe, instructions: req.Instructions, skills: req.Skills, effort: req.Effort,
		commitMessages: make(map[string]string, len(pulls)), diffs: make(map[string]diff, len(pulls)),
		keep: req.Dir != "", guidance: rv.Addons.Instructions(req.Pulls),
	}
	result, err := r.check(ctx, req, pulls)
	// Only the small files stay with a kept conversation: the diffs and the
	// prompts. The code takes space, and Restore brings it back. Pruning
	// first also removes the worktrees from the clones.
	if pruneErr := Prune(dir, r.folders); pruneErr != nil {
		slog.Warn("could not remove the code of a check", "folder", dir, "error", pruneErr)
	}
	if err != nil || !r.keep {
		if removeErr := os.RemoveAll(dir); removeErr != nil {
			slog.Warn("could not remove the analysis folder of a check", "folder", dir, "error", removeErr)
		}
	}
	return result, err
}

// reviewTurns is how many turns the assistant gets for a check.
func reviewTurns(effort Effort, addedLines int) int {
	turns := reviewMaxTurns
	switch effort {
	case EffortMedium:
		turns += reviewMaxTurns / 2
	case EffortHigh:
		turns *= 2
	}
	return turns + min(addedLines/turnLines, sizeMaxTurns)
}

// addedLines counts the lines the pull requests of this check add.
func (r *run) addedLines() int {
	total := 0
	for _, diff := range r.diffs {
		for _, lines := range diff.added {
			total += len(lines)
		}
	}
	return total
}

// analysisFolder creates the folder the assistant reads: dir, or a temporary one.
func analysisFolder(dir string) (string, error) {
	if dir == "" {
		dir, err := os.MkdirTemp("", analysisDirPrefix)
		if err != nil {
			return "", errors.New("Could not create the temporary analysis directory.")
		}
		return dir, nil
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return "", fmt.Errorf("Could not create the analysis directory: %w", err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", fmt.Errorf("Could not create the analysis directory: %w", err)
	}
	return dir, nil
}

// check writes the code of every pull request, then asks for the report.
func (r *run) check(ctx context.Context, req Request, pulls []prepared) (Result, error) {
	for _, pull := range pulls {
		if err := r.addPull(ctx, pull); err != nil {
			return Result{}, err
		}
	}
	if req.IncludeContext {
		if err := r.addContextRepository(ctx, r.Addons.ContextRepository(req.Pulls), pulls[0].metadata.Base.Ref); err != nil {
			return Result{}, err
		}
	}
	r.addExtras(ctx, req, pulls)
	if err := r.addSkills(); err != nil {
		return Result{}, err
	}
	analysis := ctx
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		analysis, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}
	report, session, err := r.analyse(analysis)
	if err != nil {
		if ctx.Err() == nil && errors.Is(analysis.Err(), context.DeadlineExceeded) {
			return Result{}, TimeoutError{req.Timeout}
		}
		return Result{}, err
	}
	return Result{Report: report, Session: Session{ID: session, Folders: r.folders}}, nil
}

// prepare reads a pull request's metadata and diff, then reads the metadata
// again so the diff is known to match the commits.
func (rv Reviewer) prepare(ctx context.Context, pr github.PullRequest, approved PullScope) (prepared, error) {
	metadata, err := rv.GitHub.PullMetadata(ctx, pr)
	if err != nil {
		return prepared{}, err
	}
	if scopeOf(pr, metadata) != approved {
		return prepared{}, errScopeChanged
	}
	diff, err := rv.GitHub.PullDiff(ctx, pr)
	if err != nil {
		return prepared{}, err
	}
	current, err := rv.GitHub.PullMetadata(ctx, pr)
	if err != nil {
		return prepared{}, err
	}
	if current.Base != metadata.Base || current.Head != metadata.Head {
		return prepared{}, errors.New("The pull request commits changed while reading data. Run the analysis again.")
	}
	return prepared{pr: pr, metadata: metadata, diff: diff}, nil
}

func (r *run) progress(stage Stage, repository string) func(string) {
	return func(message string) { r.observe.Progress(stage, repository+" · "+message) }
}

// addPull writes the head folder and diff of a pull request.
func (r *run) addPull(ctx context.Context, pull prepared) error {
	pr, head, base := pull.pr, pull.metadata.Head, pull.metadata.Base
	report := r.progress(StageSources, pr.Repo)
	report(fmt.Sprintf("reading the message for commit %.*s", shortSHA, head.SHA))
	r.commitMessages[pr.URL()] = r.commitMessage(ctx, pull)
	if r.commitMessages[pr.URL()] == "" {
		report("Commit message unavailable")
	}

	report(fmt.Sprintf("Preparing commit %.*s", shortSHA, head.SHA))
	// A deleted fork has no head repository: GitHub serves its commits from
	// the base repository.
	remote := head.Repo.FullName
	if remote == "" {
		remote = base.Repo.FullName
	}
	destination := filepath.Join(r.dir, pr.Repo)
	folder := CodeFolder{
		Folder: pr.Repo, Remote: remote, Repository: base.Repo.FullName, SHA: head.SHA,
		Branch: head.Ref, PullURL: pr.URL(), Title: pull.metadata.Title, BaseSHA: base.SHA, BaseBranch: base.Ref,
	}
	if err := r.Code.Write(ctx, folder, destination, report); err != nil {
		return fmt.Errorf("%s sources at commit %.*s: %w", pr.Repo, shortSHA, head.SHA, err)
	}
	r.folders = append(r.folders, folder)
	// The assistant reads the diff without the noise; citations are still
	// checked against the whole of it.
	kept, skipped := filterDiff(pull.diff, func(path string) bool { return r.Addons.Ignored(pr, path) })
	if len(skipped) > 0 {
		report(fmt.Sprintf("Left out %d files as noise, such as translations", len(skipped)))
		if r.skipped == nil {
			r.skipped = map[string][]string{}
		}
		r.skipped[pr.Repo] = skipped
		kept = append([]byte(skippedHeader(skipped)), kept...)
	}
	if err := os.WriteFile(filepath.Join(r.dir, pr.Repo+diffFileExtension), kept, 0o400); err != nil {
		return err
	}
	r.diffs[pr.URL()] = newDiff(pull.diff)
	r.sources = append(r.sources, Source{
		Repository: pr.Repo, SHA: head.SHA, PullURL: pr.URL(), BaseSHA: base.SHA,
		Branch: base.Ref, HeadBranch: head.Ref, Title: pull.metadata.Title, Files: pull.metadata.ChangedFiles,
		Additions: pull.metadata.Additions, Deletions: pull.metadata.Deletions,
		// The description is read for its references only: it isn't shared
		// unless the discussion is.
		Links: r.Addons.Links(addons.PullDetails{
			PR: pr, HeadBranch: head.Ref, HeadLabel: head.Label, Description: pull.metadata.Body,
			CommitMessage: r.commitMessages[pr.URL()],
		}),
	})
	report("Sources and diff are ready")
	return nil
}

// addContextRepository adds a repository an addon suggested, at the head of
// the branch the pull request targets, so the assistant can follow calls into it.
func (r *run) addContextRepository(ctx context.Context, fullName, branch string) error {
	_, repo, _ := strings.Cut(fullName, "/")
	report := r.progress(StageSources, repo)
	report("Resolving context branch " + branch)
	sha, err := r.GitHub.BranchHead(ctx, fullName, branch)
	if err != nil {
		return fmt.Errorf("Branch %s in context repository %s: %w", branch, repo, err)
	}
	folder := CodeFolder{Folder: repo, Remote: fullName, Repository: fullName, SHA: sha, Branch: branch}
	if err := r.Code.Write(ctx, folder, filepath.Join(r.dir, repo), report); err != nil {
		return fmt.Errorf("Sources for context repository %s: %w", repo, err)
	}
	r.folders = append(r.folders, folder)
	r.sources = append(r.sources, Source{Repository: repo, SHA: sha, Branch: branch})
	report(fmt.Sprintf("Sources are ready at commit %.*s", shortSHA, sha))
	return nil
}

// commitMessage reads the head commit message, which says what the change
// claims to fix. It is optional: "" when GitHub can't serve it in time.
func (r *run) commitMessage(ctx context.Context, pull prepared) string {
	return headCommitMessage(ctx, r.GitHub, pull.metadata)
}

// headCommitMessage reads the message of a pull request's head commit, from
// the base repository or else from the fork. It is "" when GitHub can't serve
// it in time.
func headCommitMessage(ctx context.Context, gh *github.Client, metadata github.PullMetadata) string {
	ctx, cancel := context.WithTimeout(ctx, commitMessageWait)
	defer cancel()
	base, head := metadata.Base.Repo.FullName, metadata.Head
	message, err := gh.CommitMessage(ctx, base, head.SHA)
	if err != nil && head.Repo.FullName != "" && !strings.EqualFold(head.Repo.FullName, base) {
		message, err = gh.CommitMessage(ctx, head.Repo.FullName, head.SHA)
	}
	if err != nil {
		return ""
	}
	if runes := []rune(message); len(runes) > commitMessageLimit {
		return string(runes[:commitMessageLimit]) + "\n[Commit message truncated by Obvizard.]"
	}
	return message
}

// PullLinks reads on GitHub what the addons need to link a pull request
// outside GitHub, such as to its builds and its task: its branch, its
// description and its head commit's message. It needs no check, so the links
// show as soon as the pull request is open.
func PullLinks(ctx context.Context, gh *github.Client, known addons.Set, link string) ([]addons.Link, error) {
	pr, err := github.ParsePullRequest(link)
	if err != nil {
		return nil, err
	}
	metadata, err := gh.PullMetadata(ctx, pr)
	if err != nil {
		return nil, err
	}
	links := known.Links(addons.PullDetails{
		PR: pr, HeadBranch: metadata.Head.Ref, HeadLabel: metadata.Head.Label, Description: metadata.Body,
		CommitMessage: headCommitMessage(ctx, gh, metadata),
	})
	if links == nil {
		links = []addons.Link{}
	}
	return links, nil
}

// stageObserver forwards the assistant's activity as progress of one stage.
type stageObserver struct {
	observe Observer
	stage   Stage
}

func (o stageObserver) Activity(message string) { o.observe.Progress(o.stage, message) }
func (o stageObserver) Usage(usage agent.Usage) { o.observe.Usage(usage) }

func (r *run) observer(stage Stage) agent.Observer { return stageObserver{r.observe, stage} }

// answer is the structured output of the review prompt.
type answer struct {
	Summary      string      `json:"summary"`
	Complete     *bool       `json:"complete"`
	CoverageGaps []string    `json:"coverageGaps"`
	Findings     []candidate `json:"findings"`
}

// analyse asks the assistant for findings, then keeps only those it can verify.
func (r *run) analyse(ctx context.Context) (Report, string, error) {
	manifest, err := json.Marshal(struct {
		Sources        []Source          `json:"sources"`
		CommitMessages map[string]string `json:"headCommitMessagesByPR"`
	}{r.sources, r.commitMessages})
	if err != nil {
		return Report{}, "", err
	}
	promptPath, err := writePrompt(r.dir, reviewPromptName, withGuidance(reviewRules, r.guidance), r.instructions, r.skills.section(r.skillsDir)+outputLanguage)
	if err != nil {
		return Report{}, "", err
	}
	schema, err := withRepositories(reviewSchema, reviewRepositoryPath, r.sources)
	if err != nil {
		return Report{}, "", err
	}
	instructions := r.instructions.Source()
	offered := r.offerTools()
	r.observe.Progress(StageAssistant, fmt.Sprintf("Starting %s in read-only mode · Effort %s", r.Agent.Name(), r.effort))
	r.observe.Progress(StageAssistant, fmt.Sprintf("Instructions loaded · %s · SHA-256 %.*s", instructions.Name, shortSHA, instructions.SHA256))
	skills := r.skills.Source()
	if skills != nil {
		read := "all " + r.skills.Summary()
		if r.skills.Chosen {
			names := make([]string, len(r.skills.Entries))
			for i, skill := range r.skills.Entries {
				names[i] = skill.Name
			}
			read = strings.Join(names, ", ")
		}
		r.observe.Progress(StageAssistant, fmt.Sprintf("Skills loaded · %s · %s · SHA-256 %.*s", skills.Name, read, shortSHA, skills.SHA256))
	}
	result, err := r.Agent.Run(ctx, agent.Task{
		Dir: r.dir, PromptPath: promptPath, Schema: schema, Effort: string(r.effort), MaxTurns: reviewTurns(r.effort, r.addedLines()),
		Input:   folderList(r.sources) + historyNote(r.dir, r.sources) + readingNote(offered) + r.extrasNote() + " Review this manifest:\n" + string(manifest),
		Persist: r.keep, Tools: offered,
	}, r.observer(StageAssistant))
	if err != nil {
		return Report{}, "", err
	}

	r.observe.Progress(StageReport, "Validating findings and source references")
	var parsed answer
	if json.Unmarshal(result.Output, &parsed) != nil || parsed.Complete == nil || parsed.Findings == nil || strings.TrimSpace(parsed.Summary) == "" {
		return Report{}, "", fmt.Errorf("%s did not return a structured report.", r.Agent.Name())
	}
	report := Report{
		Language: reportLanguage, Agent: r.Agent.Name(), Summary: parsed.Summary, Complete: *parsed.Complete,
		Sources: r.sources, Findings: []Finding{}, Instructions: &instructions, Skills: skills, Raw: rawResult(result),
	}
	for _, gap := range parsed.CoverageGaps {
		if gap = strings.TrimSpace(gap); gap != "" {
			report.CoverageGaps = append(report.CoverageGaps, gap)
			report.Complete = false
		}
	}
	verified, omissions := r.verify(ctx, parsed.Findings)
	report.Usage = r.usage(result.Consumption, offered != nil)
	report.Omissions = omissions
	report.Omitted = len(omissions)
	report.Complete = report.Complete && report.Omitted == 0
	for _, finding := range verified {
		if len(finding.Excerpt) > 0 {
			report.Findings = append(report.Findings, finding)
		}
	}
	return report, result.Session, nil
}

// rawResult is the assistant's result as it gave it: its own words or, when
// it wrote none, its structured answer, indented to be read.
func rawResult(result agent.Result) string {
	if text := strings.TrimSpace(result.Text); text != "" {
		return text
	}
	var indented bytes.Buffer
	if json.Indent(&indented, result.Output, "", "  ") != nil {
		return string(result.Output)
	}
	return indented.String()
}

// verify checks every citation, gives the assistant one chance to correct the ones
// that fail, and returns findings in their original order. Unverified
// findings are left zero and described as omissions.
func (r *run) verify(ctx context.Context, candidates []candidate) ([]Finding, []Omission) {
	check := citation{dir: r.dir, diffs: r.diffs, folders: r.folders}
	verified := make([]Finding, len(candidates))
	var rejected []rejection
	relocated := 0
	for i, cand := range candidates {
		finding, reason := check.verify(ctx, cand)
		if reason != "" {
			rejected = append(rejected, rejection{ID: i + 1, Finding: finding, Reason: reason})
			continue
		}
		if finding.Line != cand.Line {
			relocated++
		}
		verified[i] = finding
	}
	if relocated > 0 {
		r.observe.Progress(StageReport, fmt.Sprintf("Corrected line numbers for %d citations using exact source text", relocated))
	}

	var corrections map[int]correction
	if len(rejected) > 0 && ctx.Err() == nil {
		r.observe.Progress(StageReport, fmt.Sprintf("Rechecking %d rejected citations with %s", len(rejected), r.Agent.Name()))
		var err error
		if corrections, err = r.retryCitations(ctx, rejected); err != nil {
			r.observe.Progress(StageReport, "Citation retry did not complete. Keeping verified findings.")
		} else {
			r.observe.Progress(StageReport, "Validating corrected source references")
		}
	}
	var omissions []Omission
	for _, failed := range rejected {
		if fix, ok := corrections[failed.ID]; ok {
			if finding, reason := check.verify(ctx, fix.apply(failed.Finding)); reason == "" {
				verified[failed.ID-1] = finding
				continue
			}
		}
		omissions = append(omissions, omissionOf(failed))
	}
	return verified, omissions
}

// offerTools prepares the assistant's tools for the code of this check. A
// check goes on without them when they can't be prepared.
func (r *run) offerTools() *agent.Tools {
	if r.Tools == nil {
		return nil
	}
	sources := make([]tools.Source, len(r.sources))
	for i, s := range r.sources {
		sources[i] = tools.Source{Folder: s.Repository, SHA: s.SHA, BaseSHA: s.BaseSHA, PullURL: s.PullURL, Skipped: r.skipped[s.Repository]}
	}
	offered, err := r.Tools.Offer(r.dir, sources)
	if err != nil {
		r.observe.Progress(StageAssistant, "Obvizard's tools are unavailable: "+err.Error())
		return nil
	}
	if offered != nil {
		r.observe.Progress(StageAssistant, "Tools offered · "+strings.Join(offered.Names, ", "))
	}
	return offered
}

// usage sums up what the assistant used for the check.
func (r *run) usage(review agent.Consumption, tools bool) *Usage {
	u := &Usage{Review: review, Citations: r.citations, Total: review, Tools: tools}
	if r.citations != nil {
		u.Total = review.Plus(*r.citations)
	}
	for _, source := range r.sources {
		if hasHistory(filepath.Join(r.dir, source.Repository)) {
			u.History = true
		}
	}
	return u
}
