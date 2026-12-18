package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// localPrefix is where the branches copied from a local clone are kept: they
// give the clone its history, and later fetches from GitHub start from them.
const localPrefix = "refs/obvizard/local/"

var (
	// gitHubRemoteURL matches the URL of a GitHub repository, as people set it
	// in their own clones: https://github.com/odoo/odoo.git,
	// git@github.com:odoo/enterprise.git or ssh://git@github.com/odoo/odoo.
	gitHubRemoteURL = regexp.MustCompile(`^(?:(?:https?|git|ssh)://(?:[^@/]+@)?github\.com(?::[0-9]+)?/|[^@/:]+@github\.com:)([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)
	// remoteName is a remote's name Obvizard puts in a refspec: no glob,
	// no option.
	remoteName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
)

// LocalClone is a clone of a GitHub repository the person already has, such
// as the one they work in. The first check of the repository copies the
// branch it reads, as the clone fetched it from GitHub, instead of
// downloading the whole history: only newer commits then come from GitHub.
// Their own branches and work are never copied, and the clone is only read.
type LocalClone struct {
	// Path is the clone's folder, absolute.
	Path string `json:"path"`
	// Remote names its remote on the GitHub repository, such as "origin".
	Remote string `json:"remote"`
}

// LocalClones are local clones by GitHub repository, "owner/name" in lower case.
type LocalClones map[string]LocalClone

// For is the local clone of a GitHub repository, if any.
func (l LocalClones) For(repository string) LocalClone {
	return l[strings.ToLower(repository)]
}

// valid accepts no clone, or one Obvizard can name on a command line.
func (l LocalClone) valid() bool {
	return l == (LocalClone{}) || filepath.IsAbs(l.Path) && remoteName.MatchString(l.Remote)
}

// FindLocalClones finds the clones of GitHub repositories in folder and in
// the folders directly in it, by the URL of their remotes. A repository's
// first clone found, in the order of the names, is kept, through a remote
// with branches. Hidden folders are skipped.
func (s *Store) FindLocalClones(ctx context.Context, folder string) (LocalClones, error) {
	// A clone is named on a command line by its absolute path.
	root, err := filepath.EvalSymlinks(folder)
	if err == nil {
		root, err = filepath.Abs(root)
	}
	if err != nil {
		return nil, errors.New("The local clones folder was not found.")
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return nil, errors.New("Choose a folder for the local clones, not a file.")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, errors.New("Could not read the local clones folder.")
	}
	folders := []string{root}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		path := filepath.Join(root, entry.Name())
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			folders = append(folders, path)
		}
	}
	found := LocalClones{}
	for _, dir := range folders {
		if !isClone(dir) || !s.fullClone(ctx, dir) {
			continue
		}
		for _, remote := range s.gitHubRemotes(ctx, dir) {
			if _, ok := found[remote.repository]; !ok {
				found[remote.repository] = LocalClone{Path: dir, Remote: remote.name}
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return found, nil
}

// isClone reports whether dir is a Git clone: a working copy, or a bare one.
func isClone(dir string) bool {
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
		return true
	}
	head, errHead := os.Stat(filepath.Join(dir, "HEAD"))
	objects, errObjects := os.Stat(filepath.Join(dir, "objects"))
	return errHead == nil && head.Mode().IsRegular() && errObjects == nil && objects.IsDir()
}

type gitHubRemote struct{ name, repository string }

// gitHubRemotes are the remotes of a clone that lead to GitHub and have
// branches, in the order of their names. Only the clone's own configuration
// is read, with Obvizard's isolated Git.
func (s *Store) gitHubRemotes(ctx context.Context, dir string) []gitHubRemote {
	output, err := s.output(ctx, dir, "config", "--get-regexp", `^remote\..*\.url$`)
	if err != nil {
		return nil
	}
	var remotes []gitHubRemote
	for line := range strings.Lines(string(output)) {
		key, url, ok := strings.Cut(strings.TrimSpace(line), " ")
		name := strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".url")
		match := gitHubRemoteURL.FindStringSubmatch(strings.TrimSpace(url))
		if !ok || match == nil || !remoteName.MatchString(name) {
			continue
		}
		branches, err := s.output(ctx, dir, "for-each-ref", "--count=1", "--format=%(refname)", "refs/remotes/"+name+"/")
		if err != nil || len(bytes.TrimSpace(branches)) == 0 {
			continue
		}
		remotes = append(remotes, gitHubRemote{name: name, repository: strings.ToLower(match[1] + "/" + match[2])})
	}
	slices.SortFunc(remotes, func(a, b gitHubRemote) int { return strings.Compare(a.name, b.name) })
	return remotes
}

// errNoLocalBranch reports a local clone without the branch a check reads.
var errNoLocalBranch = errors.New("no such branch in the local clone")

// copyLocal copies one branch, as a local clone fetched it from GitHub, into
// an empty clone: the one the pull request goes into, whose history the
// check reads. Only that branch is copied, not the many a clone may hold,
// and nothing of the person's own branches. Git reads the local clone as it
// would a server, without changing it.
func (s *Store) copyLocal(ctx context.Context, repo string, local LocalClone, branch string, progress func(string)) error {
	if !isClone(local.Path) {
		return errors.New("not a clone")
	}
	// Checked again: the clone may have changed since it was found.
	if !s.fullClone(ctx, local.Path) {
		return errors.New("a shallow or partial clone")
	}
	remoteBranch := "refs/remotes/" + local.Remote + "/" + branch
	if _, err := s.output(ctx, local.Path, "rev-parse", "--verify", "--quiet", remoteBranch+"^{commit}"); err != nil {
		return errNoLocalBranch
	}
	progress("Copying the history of " + local.Remote + "/" + branch + " from your local clone in " + local.Path + ": only newer commits are downloaded, and your clone is not changed")
	// Obvizard's Git allows HTTPS only: reading a local folder is allowed
	// for this command alone.
	return s.run(ctx, repo, "", newProgressWriter(progress),
		"-c", "protocol.file.allow=always",
		"fetch", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules", "--progress",
		local.Path, "+"+remoteBranch+":"+localPrefix+branch)
}

// fullClone reports whether a clone holds every object its branches need:
// not a shallow clone, whose history GitHub would refuse to extend, nor a
// partial one, which Git could complete by downloading into the person's own
// clone while Obvizard reads it.
func (s *Store) fullClone(ctx context.Context, dir string) bool {
	shallow, err := s.output(ctx, dir, "rev-parse", "--is-shallow-repository")
	if err != nil || strings.TrimSpace(string(shallow)) != "false" {
		return false
	}
	// Either setting makes a partial clone; "config" fails when neither is set.
	_, err = s.output(ctx, dir, "config", "--get-regexp", `^(extensions\.partialclone|remote\..*\.promisor)$`)
	return err != nil
}

// branchOf is the branch a checkout reads the history of: the one its pull
// request goes into, or the one it checks out. "" without one.
func branchOf(c Checkout) string {
	for _, ref := range c.Refs {
		if branch, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
			return branch
		}
	}
	return ""
}
