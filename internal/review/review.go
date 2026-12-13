package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"obvizard/internal/addon"
	"obvizard/internal/agent"
	"obvizard/internal/github"
	"obvizard/internal/snapshot"
	"obvizard/internal/sourcecache"
)

const (
	reviewMaxTurns     = 56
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
	Instructions   Instructions
	Effort         Effort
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

// Reviewer runs checks with its GitHub client, snapshot writer and assistant.
// Addons adapt the check to the repositories they recognise.
type Reviewer struct {
	GitHub    *github.Client
	Snapshots snapshot.Writer
	Agent     agent.Agent
	Addons    addon.Set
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
	dir            string
	observe        Observer
	instructions   Instructions
	effort         Effort
	sources        []Source
	commitMessages map[string]string
	diffs          map[string]diff
}

// Run checks the pull requests and returns the verified report.
func (rv Reviewer) Run(ctx context.Context, req Request, observe Observer) (Report, error) {
	if err := ValidateScope(rv.Addons, req.Pulls, req.ApprovedPulls, req.IncludeContext); err != nil {
		return Report{}, err
	}
	pulls := make([]prepared, 0, len(req.Pulls))
	for i, pr := range req.Pulls {
		observe.Progress(StageGitHub, fmt.Sprintf("Reading %s and its diff from GitHub", pr))
		pull, err := rv.prepare(ctx, pr, req.ApprovedPulls[i])
		if err != nil {
			return Report{}, fmt.Errorf("%s: %w", pr, err)
		}
		pulls = append(pulls, pull)
		observe.Progress(StageGitHub, fmt.Sprintf("%s · branch %s · commit %.*s", pr, pull.metadata.Base.Ref, shortSHA, pull.metadata.Head.SHA))
	}
	targets := make([]addon.Pull, len(pulls))
	for i, pull := range pulls {
		targets[i] = addon.Pull{PR: pull.pr, BaseBranch: pull.metadata.Base.Ref}
	}
	if err := rv.Addons.CheckPulls(targets); err != nil {
		return Report{}, err
	}

	dir, err := os.MkdirTemp("", analysisDirPrefix)
	if err != nil {
		return Report{}, errors.New("Could not create the temporary analysis directory.")
	}
	defer os.RemoveAll(dir)
	r := &run{
		Reviewer: rv, dir: dir, observe: observe, instructions: req.Instructions, effort: req.Effort,
		commitMessages: make(map[string]string, len(pulls)), diffs: make(map[string]diff, len(pulls)),
	}
	for _, pull := range pulls {
		if err := r.addPull(ctx, pull); err != nil {
			return Report{}, err
		}
	}
	if req.IncludeContext {
		if err := r.addContextRepository(ctx, rv.Addons.ContextRepository(req.Pulls), pulls[0].metadata.Base.Ref); err != nil {
			return Report{}, err
		}
	}
	return r.analyse(ctx)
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

// addPull writes the head snapshot and diff of a pull request.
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
	label := sourcecache.Label{Repository: base.Repo.FullName, Branch: head.Ref, PullURL: pr.URL(), Title: pull.metadata.Title}
	destination := filepath.Join(r.dir, pr.Repo)
	err := r.Snapshots.Write(ctx, remote, head.SHA, destination, label, report)
	if errors.Is(err, github.ErrUnavailable) && !strings.EqualFold(remote, base.Repo.FullName) {
		err = r.Snapshots.Write(ctx, base.Repo.FullName, head.SHA, destination, label, report)
	}
	if err != nil {
		return fmt.Errorf("%s sources at commit %.*s: %w", pr.Repo, shortSHA, head.SHA, err)
	}
	if err := os.WriteFile(filepath.Join(r.dir, pr.Repo+diffFileExtension), pull.diff, 0o400); err != nil {
		return err
	}
	r.diffs[pr.URL()] = newDiff(pull.diff)
	r.sources = append(r.sources, Source{
		Repository: pr.Repo, SHA: head.SHA, PullURL: pr.URL(), BaseSHA: base.SHA,
		Branch: base.Ref, HeadBranch: head.Ref, Title: pull.metadata.Title, Files: pull.metadata.ChangedFiles,
		Additions: pull.metadata.Additions, Deletions: pull.metadata.Deletions,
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
	label := sourcecache.Label{Repository: fullName, Branch: branch}
	if err := r.Snapshots.Write(ctx, fullName, sha, filepath.Join(r.dir, repo), label, report); err != nil {
		return fmt.Errorf("Sources for context repository %s: %w", repo, err)
	}
	r.sources = append(r.sources, Source{Repository: repo, SHA: sha, Branch: branch})
	report(fmt.Sprintf("Sources are ready at commit %.*s", shortSHA, sha))
	return nil
}

// commitMessage reads the head commit message, which says what the change
// claims to fix. It is optional: "" when GitHub can't serve it in time.
func (r *run) commitMessage(ctx context.Context, pull prepared) string {
	ctx, cancel := context.WithTimeout(ctx, commitMessageWait)
	defer cancel()
	base, head := pull.metadata.Base.Repo.FullName, pull.metadata.Head
	message, err := r.GitHub.CommitMessage(ctx, base, head.SHA)
	if err != nil && head.Repo.FullName != "" && !strings.EqualFold(head.Repo.FullName, base) {
		message, err = r.GitHub.CommitMessage(ctx, head.Repo.FullName, head.SHA)
	}
	if err != nil {
		return ""
	}
	if runes := []rune(message); len(runes) > commitMessageLimit {
		return string(runes[:commitMessageLimit]) + "\n[Commit message truncated by Obvizard.]"
	}
	return message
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
func (r *run) analyse(ctx context.Context) (Report, error) {
	manifest, err := json.Marshal(struct {
		Sources        []Source          `json:"sources"`
		CommitMessages map[string]string `json:"headCommitMessagesByPR"`
	}{r.sources, r.commitMessages})
	if err != nil {
		return Report{}, err
	}
	promptPath, err := writePrompt(r.dir, reviewPromptName, reviewRules, r.instructions, outputLanguage)
	if err != nil {
		return Report{}, err
	}
	schema, err := withRepositories(reviewSchema, reviewRepositoryPath, r.sources)
	if err != nil {
		return Report{}, err
	}
	instructions := r.instructions.Source()
	r.observe.Progress(StageClaude, fmt.Sprintf("Starting %s in read-only mode · Effort %s", r.Agent.Name(), r.effort))
	r.observe.Progress(StageClaude, fmt.Sprintf("Instructions loaded · %s · SHA-256 %.*s", instructions.Name, shortSHA, instructions.SHA256))
	output, err := r.Agent.Run(ctx, agent.Task{
		Dir: r.dir, PromptPath: promptPath, Schema: schema, Effort: string(r.effort), MaxTurns: reviewMaxTurns,
		Input: snapshotFolders(r.sources) + " Read each matching <repository>.diff for sources with a pullUrl. Review this manifest:\n" + string(manifest),
	}, r.observer(StageClaude))
	if err != nil {
		return Report{}, err
	}

	r.observe.Progress(StageReport, "Validating findings and source references")
	var parsed answer
	if json.Unmarshal(output, &parsed) != nil || parsed.Complete == nil || parsed.Findings == nil || strings.TrimSpace(parsed.Summary) == "" {
		return Report{}, fmt.Errorf("%s did not return a structured report.", r.Agent.Name())
	}
	report := Report{
		Language: reportLanguage, Agent: r.Agent.Name(), Summary: parsed.Summary, Complete: *parsed.Complete,
		Sources: r.sources, Findings: []Finding{}, Instructions: &instructions,
	}
	for _, gap := range parsed.CoverageGaps {
		if gap = strings.TrimSpace(gap); gap != "" {
			report.CoverageGaps = append(report.CoverageGaps, gap)
			report.Complete = false
		}
	}
	verified, omissions := r.verify(ctx, parsed.Findings)
	report.Omissions = omissions
	report.Omitted = len(omissions)
	report.Complete = report.Complete && report.Omitted == 0
	for _, finding := range verified {
		if len(finding.Excerpt) > 0 {
			report.Findings = append(report.Findings, finding)
		}
	}
	return report, nil
}

// verify checks every citation, gives the assistant one chance to correct the ones
// that fail, and returns findings in their original order. Unverified
// findings are left zero and described as omissions.
func (r *run) verify(ctx context.Context, candidates []candidate) ([]Finding, []Omission) {
	check := citation{dir: r.dir, diffs: r.diffs}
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
