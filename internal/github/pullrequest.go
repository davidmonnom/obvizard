package github

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var (
	pullPath  = regexp.MustCompile(`^/([a-zA-Z0-9-]+)/([a-zA-Z0-9_.-]+)/pull/([1-9][0-9]*)/?$`)
	fullName  = regexp.MustCompile(`^[a-zA-Z0-9-]+/[a-zA-Z0-9_.-]+$`)
	commitSHA = regexp.MustCompile(`^[a-f0-9]{40}$`)
)

// IsCommitSHA reports whether s is a full, lowercase commit SHA.
func IsCommitSHA(s string) bool { return commitSHA.MatchString(s) }

// IsFullName reports whether s looks like "owner/repository".
func IsFullName(s string) bool { return fullName.MatchString(s) }

// PullRequest identifies a pull request on github.com.
type PullRequest struct {
	Owner  string
	Repo   string
	Number string
}

// ParsePullRequest accepts a canonical https://github.com/owner/repo/pull/N link.
func ParsePullRequest(raw string) (PullRequest, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err == nil && u.Scheme == "https" && strings.EqualFold(u.Host, "github.com") && u.User == nil && u.RawPath == "" {
		if match := pullPath.FindStringSubmatch(strings.ToLower(u.Path)); match != nil && ValidRepositoryName(match[2]) {
			return PullRequest{Owner: match[1], Repo: match[2], Number: match[3]}, nil
		}
	}
	return PullRequest{}, errors.New("Enter the link to a GitHub pull request, like https://github.com/owner/repository/pull/123.")
}

// ValidRepositoryName reports whether a repository name can name a snapshot
// folder in an analysis directory, next to the prompt and diff files.
func ValidRepositoryName(name string) bool {
	return name != "" && name != "." && name != ".." &&
		!strings.HasSuffix(name, ".md") && !strings.HasSuffix(name, ".diff") &&
		!strings.ContainsAny(name, `/\`)
}

// FullName returns "owner/repository".
func (pr PullRequest) FullName() string { return pr.Owner + "/" + pr.Repo }

// URL returns the canonical link to the pull request.
func (pr PullRequest) URL() string {
	return fmt.Sprintf("https://github.com/%s/%s/pull/%s", pr.Owner, pr.Repo, pr.Number)
}

// String returns a short label such as "app #123".
func (pr PullRequest) String() string { return pr.Repo + " #" + pr.Number }

func (pr PullRequest) endpoint() string {
	return fmt.Sprintf("/repos/%s/%s/pulls/%s", pr.Owner, pr.Repo, pr.Number)
}
