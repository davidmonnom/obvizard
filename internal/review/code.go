package review

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"obvizard/internal/archive"
	"obvizard/internal/github"
	"obvizard/internal/gitrepo"
)

// Code writes the code a check reads into its analysis folder.
type Code interface {
	// Write puts the code of s into destination, which must not exist yet.
	// The folder appears only once complete: a failed write leaves nothing.
	Write(ctx context.Context, s CodeFolder, destination string, progress func(string)) error
}

// Archives downloads the code as GitHub archives, through the download cache.
// The folders have no Git history.
type Archives struct {
	Writer archive.Writer
}

func (a Archives) Write(ctx context.Context, s CodeFolder, destination string, progress func(string)) error {
	partial := destination + restoringSuffix
	if err := os.RemoveAll(partial); err != nil {
		return err
	}
	if err := writeArchive(ctx, a.Writer, s, partial, progress); err != nil {
		discard(partial)
		return err
	}
	if err := os.Rename(partial, destination); err != nil {
		discard(partial)
		return err
	}
	return nil
}

// Repositories checks the code out of Obvizard's Git clones, as worktrees
// whose history holds the base commit of the pull request.
type Repositories struct {
	Store *gitrepo.Store
	// Token reads private repositories, or is "" for public ones.
	Token string
	// Local are the person's own clones, to copy the history of a
	// repository from on its first check.
	Local gitrepo.LocalClones
}

func (r Repositories) Write(ctx context.Context, s CodeFolder, destination string, progress func(string)) error {
	c := checkoutOf(s)
	c.Local = r.Local.For(s.Repository)
	return r.Store.Worktree(ctx, r.Token, c, destination, destination+restoringSuffix, progress)
}

// checkoutOf says what to fetch for a code folder: its commit and the base of
// its pull request, or failing that, the references that lead to them.
// Commits of forks are fetched from the base repository.
func checkoutOf(s CodeFolder) gitrepo.Checkout {
	c := gitrepo.Checkout{Repository: s.Repository, SHA: s.SHA}
	if github.IsCommitSHA(s.BaseSHA) {
		c.Also = []string{s.BaseSHA}
	}
	var refs []string
	branch := s.Branch
	if s.PullURL != "" {
		if pr, err := github.ParsePullRequest(s.PullURL); err == nil {
			refs = append(refs, "refs/pull/"+pr.Number+"/head")
		}
		// The branch of a pull request's folder is its head, in a fork maybe.
		branch = s.BaseBranch
	}
	if branch != "" {
		refs = append(refs, "refs/heads/"+branch)
	}
	for _, ref := range refs {
		if gitrepo.ValidRef(ref) {
			c.Refs = append(c.Refs, ref)
		}
	}
	return c
}

// Fallback writes with Primary, and with Secondary when Primary fails.
type Fallback struct {
	Primary, Secondary Code
}

func (f Fallback) Write(ctx context.Context, s CodeFolder, destination string, progress func(string)) error {
	err := f.Primary.Write(ctx, s, destination, progress)
	if err == nil || ctx.Err() != nil {
		return err
	}
	reason, _, _ := strings.Cut(err.Error(), "\n")
	progress("Git could not prepare the code (" + reason + "). Downloading it without history instead")
	return f.Secondary.Write(ctx, s, destination, progress)
}

// hasHistory reports whether a code folder is a Git worktree.
func hasHistory(folder string) bool {
	info, err := os.Lstat(filepath.Join(folder, ".git"))
	return err == nil && info.Mode().IsRegular()
}

// discard removes a code folder that couldn't be finished. The error that
// stopped it is the one to report: a folder that stays is only logged, and
// the next attempt removes it first.
func discard(partial string) {
	if err := os.RemoveAll(partial); err != nil {
		slog.Warn("could not remove an unfinished code folder", "folder", partial, "error", err)
	}
}
