package review

import (
	"context"
	"errors"
	"strings"

	"obvizard/internal/addons"
	"obvizard/internal/github"
)

// PullScope identifies the repositories and revision shown before a check.
// A PR's head can be in a fork, separate from the target repository.
type PullScope struct {
	URL            string `json:"url"`
	Repository     string `json:"repository"`
	Branch         string `json:"branch"`
	HeadRepository string `json:"headRepository"`
	HeadBranch     string `json:"headBranch"`
	HeadSHA        string `json:"headSha"`
	// Title is the pull request's title on GitHub, so a check can be named
	// before its report.
	Title string `json:"title,omitempty"`
}

// Preview is what the user approves before a check: the pull requests, and
// a repository an addon suggests reading as context, if any.
type Preview struct {
	Pulls             []PullScope `json:"pulls"`
	ContextRepository string      `json:"contextRepository"`
}

func scopeOf(pr github.PullRequest, metadata github.PullMetadata) PullScope {
	head := metadata.Head
	remote := head.Repo.FullName
	if remote == "" {
		remote = metadata.Base.Repo.FullName
	}
	return PullScope{
		URL: pr.URL(), Repository: pr.FullName(), Branch: metadata.Base.Ref,
		HeadRepository: strings.ToLower(remote), HeadBranch: head.Ref, HeadSHA: head.SHA,
		Title: metadata.Title,
	}
}

// PreviewPulls reads only the metadata of the PRs entered by the user.
// The context repository is derived locally: it is not queried until the user opts in.
func PreviewPulls(ctx context.Context, gh *github.Client, known addons.Set, primary, companion string) (Preview, error) {
	pulls, err := ParsePulls(primary, companion)
	if err != nil {
		return Preview{}, err
	}
	preview := Preview{ContextRepository: known.ContextRepository(pulls)}
	for _, pr := range pulls {
		meta, err := gh.PullMetadata(ctx, pr)
		if err != nil {
			return Preview{}, err
		}
		preview.Pulls = append(preview.Pulls, scopeOf(pr, meta))
	}
	return preview, nil
}

var errScopeChanged = errors.New("The pull request or its sources changed. Review the repositories again before starting.")

// ValidateScope rejects missing approvals, reordered PRs and unexpected context.
func ValidateScope(known addons.Set, pulls []github.PullRequest, approved []PullScope, includeContext bool) error {
	if len(pulls) == 0 || len(pulls) != len(approved) || (includeContext && known.ContextRepository(pulls) == "") {
		return errScopeChanged
	}
	for i, pr := range pulls {
		if approved[i].URL != pr.URL() || approved[i].Repository != pr.FullName() || approved[i].Branch == "" || !github.IsCommitSHA(approved[i].HeadSHA) {
			return errScopeChanged
		}
	}
	return nil
}
