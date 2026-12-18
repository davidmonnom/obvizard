// Package gitrepo keeps one Git clone per GitHub repository and checks out
// the commits of a check as worktrees, so the assistant reads the code with
// its history: the base commit, the log and blame.
//
// Obvizard runs Git itself, outside the sandbox, without the system or global
// configuration, hooks, credential helpers or file system monitor, and over
// HTTPS only. The token, when there is one, is given to each fetch in the
// environment and never written to disk. A worktree leaves out the files
// that configure the assistants, like the archives do (assistantfiles),
// and checks symbolic links out as plain files holding their target.
//
// Clones are complete: the first check of a repository downloads its whole
// history, or copies it from the person's own clone when they have one, and
// later checks only download what changed since.
package gitrepo

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"obvizard/internal/assistantfiles"
)

// keepPrefix holds a reference to each commit a check read, so Git never
// removes it and a conversation can restore it later.
const keepPrefix = "refs/obvizard/commits/"

// fetchedPrefix is where the references fetched by name are kept.
const fetchedPrefix = "refs/obvizard/fetched/"

// excluded are the sparse checkout patterns that leave the files configuring
// the assistants out of a worktree. They match at any depth. Matching
// follows core.ignoreCase, so the worktree is also swept afterwards.
func excluded() string {
	patterns := []string{"/*"}
	for _, folder := range assistantfiles.Folders {
		patterns = append(patterns, "!"+folder+"/")
	}
	for _, file := range assistantfiles.Files {
		patterns = append(patterns, "!"+file)
	}
	return strings.Join(patterns, "\n") + "\n"
}

var (
	repositoryName = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	commitSHA      = regexp.MustCompile(`^[0-9a-f]{40}$`)
	pullRef        = regexp.MustCompile(`^refs/pull/[0-9]+/head$`)
)

// DefaultRoot is the folder of the clones.
func DefaultRoot() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Obvizard", "repositories"), nil
}

// Store keeps the clones under one folder. It is safe for concurrent use by
// the checks of one app: each repository is used by one check at a time.
type Store struct {
	root string
	git  string
	// remote is where a repository is fetched from, and extra configures
	// every command: tests serve repositories from local folders.
	remote func(repository string) string
	extra  [][2]string

	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// New keeps clones in root, running the git executable.
func New(root, git string) *Store {
	return &Store{root: root, git: git, locks: map[string]*sync.Mutex{}, remote: gitHubURL}
}

// Git is the Git executable the store runs.
func (s *Store) Git() string { return s.git }

func gitHubURL(repository string) string { return "https://github.com/" + repository + ".git" }

// Checkout is a commit to check out, and what else to fetch with it.
type Checkout struct {
	// Repository is "owner/name" on GitHub. Forks are read through it.
	Repository string
	// SHA is the commit to check out.
	SHA string
	// Also are commits to fetch if possible, such as the base of a pull
	// request. A missing one is reported, not an error.
	Also []string
	// Refs are references to fetch when GitHub refuses the commits by SHA,
	// such as "refs/pull/12/head" or "refs/heads/main".
	Refs []string
	// Local is the person's own clone of the repository, if any: an empty
	// clone copies its history from there before fetching from GitHub.
	Local LocalClone
}

// Worktree checks c out in destination, which must not exist. The worktree
// is prepared in staging first, so a destination that exists is complete.
func (s *Store) Worktree(ctx context.Context, token string, c Checkout, destination, staging string, progress func(string)) error {
	if err := c.validate(); err != nil {
		return err
	}
	if _, err := os.Lstat(destination); err == nil {
		return fmt.Errorf("%s already exists", destination)
	}
	unlock := s.lock(c.Repository, progress)
	defer unlock()

	repo, err := s.repository(ctx, c.Repository)
	if err != nil {
		return err
	}
	if err := s.fetch(ctx, token, repo, c, progress); err != nil {
		return err
	}
	if err := Remove(staging); err != nil {
		return err
	}
	// Worktrees whose folder is gone leave entries behind: drop them first,
	// so their names can be used again.
	if err := s.run(ctx, repo, "", nil, "worktree", "prune"); err != nil {
		return err
	}
	progress(fmt.Sprintf("Checking out commit %.12s", c.SHA))
	if err := s.checkout(ctx, repo, c.SHA, staging); err != nil {
		Remove(staging)
		return err
	}
	if err := s.run(ctx, repo, "", nil, "worktree", "move", staging, destination); err != nil {
		Remove(staging)
		return err
	}
	markUsed(repo)
	return nil
}

func (c Checkout) validate() error {
	if !repositoryName.MatchString(c.Repository) || strings.Contains(c.Repository, "..") {
		return fmt.Errorf("invalid repository %q", c.Repository)
	}
	for _, sha := range append([]string{c.SHA}, c.Also...) {
		if !commitSHA.MatchString(sha) {
			return fmt.Errorf("invalid commit %q", sha)
		}
	}
	for _, ref := range c.Refs {
		if !ValidRef(ref) {
			return fmt.Errorf("invalid reference %q", ref)
		}
	}
	if !c.Local.valid() {
		return fmt.Errorf("invalid local clone %q", c.Local.Path)
	}
	return nil
}

// ValidRef accepts a pull request head or a branch whose name Git accepts.
// The name comes from GitHub, but it still goes on a command line.
func ValidRef(ref string) bool {
	if pullRef.MatchString(ref) {
		return true
	}
	branch, ok := strings.CutPrefix(ref, "refs/heads/")
	if !ok || branch == "" || strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "/") ||
		strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".lock") || strings.HasSuffix(branch, ".") ||
		strings.Contains(branch, "..") || strings.Contains(branch, "//") || strings.Contains(branch, "@{") {
		return false
	}
	return !strings.ContainsFunc(branch, func(r rune) bool {
		return r <= ' ' || r == 0x7f || strings.ContainsRune(`~^:?*[\`, r)
	})
}

// lock waits until no other check uses the repository.
func (s *Store) lock(repository string, progress func(string)) func() {
	lock := s.repositoryLock(repository)
	if !lock.TryLock() {
		progress("Waiting for another check that uses this repository")
		lock.Lock()
	}
	return lock.Unlock
}

// repositoryLock is the lock of one repository's clone.
func (s *Store) repositoryLock(repository string) *sync.Mutex {
	key := strings.ToLower(repository)
	s.mu.Lock()
	defer s.mu.Unlock()
	lock := s.locks[key]
	if lock == nil {
		lock = &sync.Mutex{}
		s.locks[key] = lock
	}
	return lock
}

// clonePath is where a repository's clone is. GitHub names are
// case-insensitive, so the folder name is in lower case.
func (s *Store) clonePath(repository string) string {
	return filepath.Join(s.root, filepath.FromSlash(strings.ToLower(repository))+".git")
}

// discard removes a clone that couldn't be set up. The error that stopped it
// is the one to report: a folder that stays is only logged, and the next
// attempt removes it first.
func discard(partial string) {
	if err := os.RemoveAll(partial); err != nil {
		slog.Warn("could not remove an unfinished clone", "folder", partial, "error", err)
	}
}

// repository returns the clone of a repository, creating it empty if needed.
func (s *Store) repository(ctx context.Context, repository string) (string, error) {
	path := s.clonePath(repository)
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	// The clone is set up under another name, so one that exists is usable.
	partial := path + "~init"
	if err := os.RemoveAll(partial); err != nil {
		return "", err
	}
	settings := [][2]string{
		{"core.repositoryFormatVersion", "1"},
		{"extensions.worktreeConfig", "true"},
		{"core.hooksPath", os.DevNull},
		{"core.fsmonitor", "false"},
		{"core.symlinks", "false"},
		{"remote.origin.url", s.remote(repository)},
	}
	if err := s.run(ctx, "", "", nil, "init", "--bare", "--quiet", partial); err != nil {
		discard(partial)
		return "", err
	}
	for _, setting := range settings {
		if err := s.run(ctx, partial, "", nil, "config", setting[0], setting[1]); err != nil {
			discard(partial)
			return "", err
		}
	}
	// With per-worktree configuration, core.bare must belong to the clone
	// alone: worktrees would read it and think they are bare too.
	for _, args := range [][]string{{"config", "--unset", "core.bare"}, {"config", "--worktree", "core.bare", "true"}} {
		if err := s.run(ctx, partial, "", nil, args...); err != nil {
			discard(partial)
			return "", err
		}
	}
	if err := os.Rename(partial, path); err != nil {
		discard(partial)
		return "", err
	}
	return path, nil
}

// fetch makes sure the clone has c.SHA, and c.Also when GitHub serves them.
// Every commit gets a reference, so Git keeps it.
func (s *Store) fetch(ctx context.Context, token string, repo string, c Checkout, progress func(string)) error {
	wanted := append([]string{c.SHA}, c.Also...)
	missing := s.missing(ctx, repo, wanted)
	empty := len(missing) > 0 && s.empty(ctx, repo)
	// The commits still come from GitHub: the local clone only saves
	// downloading the history they share with it.
	if branch := branchOf(c); empty && c.Local.Path != "" && branch != "" {
		switch err := s.copyLocal(ctx, repo, c.Local, branch, progress); {
		case errors.Is(err, errNoLocalBranch):
			progress(fmt.Sprintf("Your local clone has no %s/%s branch, so the whole history is downloaded from GitHub", c.Local.Remote, branch))
		case err != nil && ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			slog.Warn("could not copy the history of a local clone", "repository", c.Repository, "clone", c.Local.Path, "error", err)
			progress("Your local clone couldn't be read, so the whole history is downloaded from GitHub")
		}
		missing = s.missing(ctx, repo, wanted)
		empty = len(missing) > 0 && s.empty(ctx, repo)
	}
	if len(missing) > 0 {
		if empty {
			progress("Cloning the repository: the first time takes a while, later checks only download what changed")
		} else {
			progress("Fetching new commits from GitHub")
		}
		refspecs := make([]string, len(missing))
		for i, sha := range missing {
			refspecs[i] = sha + ":" + keepPrefix + sha
		}
		err := s.fetchRefspecs(ctx, token, repo, refspecs, progress)
		if err != nil && len(c.Refs) > 0 {
			// GitHub may refuse a commit by SHA. The references lead to it.
			refspecs = refspecs[:0]
			for _, ref := range c.Refs {
				refspecs = append(refspecs, "+"+ref+":"+fetchedPrefix+strings.TrimPrefix(ref, "refs/"))
			}
			err = s.fetchRefspecs(ctx, token, repo, refspecs, progress)
		}
		if err != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		if s.has(ctx, repo, c.SHA) {
			err = nil
		} else if err == nil {
			err = fmt.Errorf("GitHub did not serve commit %.12s", c.SHA)
		}
		if err != nil {
			return err
		}
	}
	for _, sha := range wanted {
		if !s.has(ctx, repo, sha) {
			progress(fmt.Sprintf("Commit %.12s is not available: its history can't be compared", sha))
			continue
		}
		if err := s.run(ctx, repo, "", nil, "update-ref", keepPrefix+sha, sha); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) fetchRefspecs(ctx context.Context, token, repo string, refspecs []string, progress func(string)) error {
	args := append([]string{"fetch", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules", "--progress", "origin"}, refspecs...)
	return s.run(ctx, repo, token, newProgressWriter(progress), args...)
}

func (s *Store) missing(ctx context.Context, repo string, shas []string) []string {
	var missing []string
	for _, sha := range shas {
		if !s.has(ctx, repo, sha) {
			missing = append(missing, sha)
		}
	}
	return missing
}

func (s *Store) has(ctx context.Context, repo, sha string) bool {
	return s.run(ctx, repo, "", nil, "cat-file", "-e", sha+"^{commit}") == nil
}

// empty reports whether the clone has no commit yet.
func (s *Store) empty(ctx context.Context, repo string) bool {
	out, err := s.output(ctx, repo, "for-each-ref", "--count=1", "--format=%(refname)")
	return err != nil || len(bytes.TrimSpace(out)) == 0
}

// checkout creates a worktree of sha in folder, without the reserved files.
func (s *Store) checkout(ctx context.Context, repo, sha, folder string) error {
	if err := s.run(ctx, repo, "", nil, "worktree", "add", "--detach", "--no-checkout", folder, sha); err != nil {
		return err
	}
	if err := s.run(ctx, folder, "", nil, "config", "--worktree", "core.sparseCheckout", "true"); err != nil {
		return err
	}
	admin, err := s.output(ctx, folder, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	info := filepath.Join(strings.TrimSpace(string(admin)), "info")
	if err := os.MkdirAll(info, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(info, "sparse-checkout"), []byte(excluded()), 0o600); err != nil {
		return err
	}
	if err := s.run(ctx, folder, "", nil, "read-tree", "-m", "-u", "HEAD"); err != nil {
		return err
	}
	return sweep(folder)
}

// sweep removes what the sparse checkout let through in another case. The
// worktree's own .git file stays: it isn't part of the commit.
func sweep(folder string) error {
	var reserved []string
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == folder {
			return nil
		}
		if path == filepath.Join(folder, ".git") {
			if entry.IsDir() {
				return errors.New("the worktree has a .git folder")
			}
			return nil
		}
		if assistantfiles.Reserved(entry.Name()) {
			reserved = append(reserved, path)
			if entry.IsDir() {
				return filepath.SkipDir
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, path := range reserved {
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	return nil
}

// Remove deletes a folder. When it is a worktree, its entry in the clone goes
// too. A folder that doesn't exist is not an error.
func Remove(folder string) error {
	admin := worktreeAdmin(folder)
	if err := os.RemoveAll(folder); err != nil {
		return err
	}
	if admin != "" {
		return os.RemoveAll(admin)
	}
	return nil
}

// worktreeAdmin returns the folder Git keeps about the worktree in folder, or
// "" when folder isn't one. The two must point at each other.
func worktreeAdmin(folder string) string {
	link := filepath.Join(folder, ".git")
	info, err := os.Lstat(link)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return ""
	}
	content, err := os.ReadFile(link)
	if err != nil {
		return ""
	}
	admin, ok := strings.CutPrefix(strings.TrimSpace(string(content)), "gitdir: ")
	if !ok || !filepath.IsAbs(admin) || filepath.Base(filepath.Dir(admin)) != "worktrees" {
		return ""
	}
	back, err := os.ReadFile(filepath.Join(admin, "gitdir"))
	if err != nil || !samePath(strings.TrimSpace(string(back)), link) {
		return ""
	}
	return filepath.Clean(admin)
}

func samePath(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

func (s *Store) output(ctx context.Context, dir string, args ...string) ([]byte, error) {
	var stdout bytes.Buffer
	cmd := s.command(ctx, dir, "", args...)
	cmd.Stdout = &stdout
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, gitError(args, err, stderr.Bytes())
	}
	return stdout.Bytes(), nil
}

// run runs git in dir. Progress, when given, receives what Git reports.
func (s *Store) run(ctx context.Context, dir, token string, progress *progressWriter, args ...string) error {
	cmd := s.command(ctx, dir, token, args...)
	var stderr bytes.Buffer
	if progress != nil {
		cmd.Stderr = &teeWriter{&stderr, progress}
	} else {
		cmd.Stderr = &stderr
	}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return gitError(args, err, stderr.Bytes())
	}
	return nil
}

func gitError(args []string, err error, stderr []byte) error {
	// The command is named after the settings given for it alone.
	for len(args) > 2 && args[0] == "-c" {
		args = args[2:]
	}
	detail := strings.TrimSpace(string(stderr))
	if lines := strings.Split(detail, "\n"); len(lines) > 3 {
		detail = strings.Join(lines[len(lines)-3:], "\n")
	}
	if detail == "" {
		detail = err.Error()
	}
	return fmt.Errorf("git %s: %s", args[0], detail)
}

func (s *Store) command(ctx context.Context, dir, token string, args ...string) *exec.Cmd {
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	cmd := exec.CommandContext(ctx, s.git, args...)
	cmd.Env = environment(token, s.extra)
	cmd.Stdin = nil
	return cmd
}

// Environment is what Obvizard's own Git commands run with: the user's Git
// configuration is ignored, nothing can ask for a password, and the token,
// if any, authenticates requests to github.com only.
func Environment(token string) []string { return environment(token, nil) }

func environment(token string, extra [][2]string) []string {
	var env []string
	for _, name := range []string{
		"HOME", "PATH", "TMPDIR", "SSL_CERT_FILE", "SSL_CERT_DIR",
		"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "NO_PROXY", "no_proxy", "ALL_PROXY", "all_proxy",
	} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	settings := [][2]string{
		{"core.hooksPath", os.DevNull},
		{"core.fsmonitor", "false"},
		{"core.symlinks", "false"},
		{"credential.helper", ""},
		{"protocol.allow", "never"},
		{"protocol.https.allow", "always"},
		{"submodule.recurse", "false"},
		// A download that stalls fails instead of holding the check.
		{"http.lowSpeedLimit", "1000"},
		{"http.lowSpeedTime", "120"},
	}
	if token != "" {
		credentials := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
		settings = append(settings, [2]string{"http.https://github.com/.extraHeader", "Authorization: Basic " + credentials})
	}
	settings = append(settings, extra...)
	env = append(env,
		"LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS=", "GIT_OPTIONAL_LOCKS=0",
		// Obvizard's clones are complete: no object is ever fetched on demand,
		// in them or in a local clone they copy from.
		"GIT_NO_LAZY_FETCH=1",
		fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(settings)),
	)
	for i, setting := range settings {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, setting[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, setting[1]))
	}
	return env
}
