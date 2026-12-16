// Package addons lets a family of repositories adapt how Obvizard checks
// their pull requests, without the rest of the code knowing about them.
//
// The core treats every repository the same way. An addon recognises its
// own repositories and can suggest a repository to read as context, reject a
// set of pull requests that can't be checked together, offer the assistant
// tools that know how its code is organised, guide the review, or leave out
// the files that are noise. Each addon lives in
// its own package under internal/addons.
package addons

import (
	"strings"

	"obvizard/internal/github"
	"obvizard/internal/tools"
)

// Pull is a pull request with the branch it targets.
type Pull struct {
	PR         github.PullRequest
	BaseBranch string
}

// Addon adapts the check to the repositories it recognises. Each method is
// only asked about pull requests; it returns its zero value for any it
// doesn't recognise.
type Addon interface {
	// Name is how people call the addon's repositories, such as "Odoo".
	Name() string
	// AllTools returns every tool the addon can offer, whatever the pull
	// requests: Settings lists them.
	AllTools() []tools.Tool
	// ContextRepository returns "owner/repository" of a repository worth
	// reading alongside the pull requests, on the branch the first one
	// targets, or "". It must not call the network: the answer is shown
	// before the user agrees to share anything.
	ContextRepository(pulls []github.PullRequest) string
	// CheckPulls returns an error, in words for the user, when the pull
	// requests can't be checked together.
	CheckPulls(pulls []Pull) error
	// Tools returns read-only tools for the assistant, when the addon
	// recognises one of the pull requests. Their names must not clash with
	// tools.Generic or another addon's: prefix them with the addon's name.
	Tools(pulls []github.PullRequest) []tools.Tool
	// Instructions returns guidance for reviewing the pull requests, in
	// English and Markdown, added to the review rules, or "".
	Instructions(pulls []github.PullRequest) string
	// Ignored reports whether a file a pull request changes is noise for a
	// review, such as translations or vendored libraries: its diff is left
	// out of what the assistant reads first.
	Ignored(pr github.PullRequest, path string) bool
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

// Tools gathers the tools of every addon that recognises the pull requests.
func (s Set) Tools(pulls []github.PullRequest) []tools.Tool {
	var all []tools.Tool
	for _, a := range s {
		all = append(all, a.Tools(pulls)...)
	}
	return all
}

// Instructions gathers the guidance of every addon that recognises the pull
// requests, one after another.
func (s Set) Instructions(pulls []github.PullRequest) string {
	var parts []string
	for _, a := range s {
		if text := strings.TrimSpace(a.Instructions(pulls)); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n\n")
}

// Ignored reports whether any addon finds a changed file to be noise.
func (s Set) Ignored(pr github.PullRequest, path string) bool {
	for _, a := range s {
		if a.Ignored(pr, path) {
			return true
		}
	}
	return false
}
