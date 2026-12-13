// Package addon lets a family of repositories adapt how Obvizard checks
// their pull requests, without the rest of the code knowing about them.
//
// The core treats every repository the same way. An addon recognises its
// own repositories and can suggest a repository to read as context, or reject
// a set of pull requests that can't be checked together.
package addon

import "obvizard/internal/github"

// Pull is a pull request with the branch it targets.
type Pull struct {
	PR         github.PullRequest
	BaseBranch string
}

// Addon adapts the check to the repositories it recognises. Each method is
// only asked about pull requests; it returns its zero value for any it
// doesn't recognise.
type Addon interface {
	// ContextRepository returns "owner/repository" of a repository worth
	// reading alongside the pull requests, on the branch the first one
	// targets, or "". It must not call the network: the answer is shown
	// before the user agrees to share anything.
	ContextRepository(pulls []github.PullRequest) string
	// CheckPulls returns an error, in words for the user, when the pull
	// requests can't be checked together.
	CheckPulls(pulls []Pull) error
}

// Set is the addons in use. The first that answers wins.
type Set []Addon

// ContextRepository asks each addon in turn.
func (s Set) ContextRepository(pulls []github.PullRequest) string {
	for _, a := range s {
		if repository := a.ContextRepository(pulls); repository != "" {
			return repository
		}
	}
	return ""
}

// CheckPulls returns the first error an addon reports.
func (s Set) CheckPulls(pulls []Pull) error {
	for _, a := range s {
		if err := a.CheckPulls(pulls); err != nil {
			return err
		}
	}
	return nil
}
