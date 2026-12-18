package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// localClone clones the origin as a person would, onto a private branch of
// their own with a commit GitHub never had, and calls its remote GitHub.
func localClone(t *testing.T, o origin, dir, remote, url string) (private string) {
	t.Helper()
	gitIn(t, filepath.Dir(dir), "-c", "protocol.file.allow=always", "clone", "--quiet", "--origin", remote, o.dir, dir)
	gitIn(t, dir, "remote", "set-url", remote, url)
	gitIn(t, dir, "switch", "--quiet", "-c", "my-work")
	write(t, filepath.Join(dir, "notes.md"), "Not pushed.\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "--quiet", "-m", "Private")
	return gitIn(t, dir, "rev-parse", "HEAD")
}

func TestFindLocalClonesByTheirGitHubRemotes(t *testing.T) {
	o := newOrigin(t, true)
	workspace := t.TempDir()
	localClone(t, o, filepath.Join(workspace, "community"), "dev", "git@github.com:Acme/App.git")
	localClone(t, o, filepath.Join(workspace, "copy"), "origin", "https://github.com/acme/app")
	localClone(t, o, filepath.Join(workspace, "theirs"), "upstream", "ssh://git@github.com/acme/other.git")
	localClone(t, o, filepath.Join(workspace, "elsewhere"), "origin", "https://gitlab.com/acme/tools.git")
	localClone(t, o, filepath.Join(workspace, ".old"), "origin", "https://github.com/acme/old.git")
	// A remote without branches gives no history to copy.
	gitIn(t, filepath.Join(workspace, "community"), "remote", "add", "bare", "https://github.com/acme/empty.git")
	write(t, filepath.Join(workspace, "notes", "todo.md"), "\n")

	found, err := newStore(t, o).FindLocalClones(context.Background(), workspace)
	if err != nil {
		t.Fatal(err)
	}
	want := LocalClones{
		"acme/app":   {Path: filepath.Join(workspace, "community"), Remote: "dev"},
		"acme/other": {Path: filepath.Join(workspace, "theirs"), Remote: "upstream"},
	}
	if len(found) != len(want) || found["acme/app"] != want["acme/app"] || found["acme/other"] != want["acme/other"] {
		t.Fatalf("found %+v", found)
	}
	if found.For("Acme/App") != want["acme/app"] {
		t.Fatal("repositories are not matched whatever their case")
	}
	// The folder may itself be the clone.
	if found, err := newStore(t, o).FindLocalClones(context.Background(), filepath.Join(workspace, "theirs")); err != nil || len(found) != 1 {
		t.Fatalf("clone as the folder: %+v, %v", found, err)
	}
	for _, path := range []string{filepath.Join(workspace, "missing"), filepath.Join(workspace, "notes", "todo.md")} {
		if _, err := newStore(t, o).FindLocalClones(context.Background(), path); err == nil {
			t.Errorf("%s was accepted", path)
		}
	}
}

func TestWorktreeCopiesTheHistoryOfALocalClone(t *testing.T) {
	o := newOrigin(t, true)
	local := filepath.Join(t.TempDir(), "app")
	private := localClone(t, o, local, "origin", "https://github.com/acme/app.git")
	gitIn(t, local, "update-ref", "refs/remotes/origin/staging.main", o.base)
	before := gitIn(t, local, "for-each-ref")

	store := newStore(t, o)
	c := o.checkout()
	c.Local = LocalClone{Path: local, Remote: "origin"}
	folder, messages := worktree(t, store, c)

	joined := strings.Join(messages, "\n")
	// The base came from the local clone; the head, which it hadn't, from GitHub.
	if !strings.Contains(joined, "Copying the history of origin/main from your local clone in "+local) ||
		!strings.Contains(joined, "Fetching new commits from GitHub") || strings.Contains(joined, "Cloning the repository") {
		t.Fatalf("progress: %v", messages)
	}
	if got := gitIn(t, folder, "rev-parse", "HEAD"); got != o.head {
		t.Fatalf("HEAD = %s, want %s", got, o.head)
	}
	repo := store.clonePath("acme/app")
	// Only the branch the pull request goes into: not the others the clone fetched.
	if got := gitIn(t, repo, "for-each-ref", "--format=%(refname)", localPrefix); got != localPrefix+"main" {
		t.Fatalf("copied branches: %q", got)
	}
	// The person's own work stays theirs, and their clone is as it was.
	if store.has(context.Background(), repo, private) {
		t.Fatal("a commit of the person's own branch was copied")
	}
	if after := gitIn(t, local, "for-each-ref"); after != before {
		t.Fatalf("the local clone changed:\n%s\n%s", before, after)
	}
}

func TestWorktreeDownloadsWhenTheLocalCloneCantBeRead(t *testing.T) {
	o := newOrigin(t, true)
	c := o.checkout()
	c.Local = LocalClone{Path: filepath.Join(t.TempDir(), "gone"), Remote: "origin"}
	folder, messages := worktree(t, newStore(t, o), c)
	if !strings.Contains(strings.Join(messages, "\n"), "couldn't be read, so the whole history is downloaded") {
		t.Fatalf("progress: %v", messages)
	}
	// A clone that never fetched the branch the pull request goes into gives nothing.
	clone := filepath.Join(t.TempDir(), "app")
	localClone(t, o, clone, "origin", "https://github.com/acme/app.git")
	gitIn(t, clone, "update-ref", "-d", "refs/remotes/origin/main")
	c.Local = LocalClone{Path: clone, Remote: "origin"}
	if _, messages := worktree(t, newStore(t, o), c); !strings.Contains(strings.Join(messages, "\n"), "Your local clone has no origin/main branch") {
		t.Fatalf("progress: %v", messages)
	}
	if got := gitIn(t, folder, "rev-parse", "HEAD"); got != o.head {
		t.Fatalf("HEAD = %s", got)
	}
	// A path Git could take for an option, or a remote for a pattern, is refused.
	for _, local := range []LocalClone{{Path: "-upload-pack=x", Remote: "origin"}, {Path: "/tmp/app", Remote: "*"}} {
		c.Local = local
		if err := newStore(t, o).Worktree(context.Background(), "", c, filepath.Join(t.TempDir(), "app"), filepath.Join(t.TempDir(), "s"), func(string) {}); err == nil {
			t.Errorf("%+v was accepted", local)
		}
	}
	if _, err := os.Stat(c.Local.Path); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestFindLocalClonesSkipsShallowAndPartialClones(t *testing.T) {
	o := newOrigin(t, true)
	workspace := t.TempDir()
	// GitHub would refuse to extend a shallow history, and Git could complete a
	// partial clone by downloading into the person's own clone.
	gitIn(t, workspace, "-c", "protocol.file.allow=always", "clone", "--quiet", "--depth", "1", "file://"+o.dir, "shallow")
	gitIn(t, filepath.Join(workspace, "shallow"), "remote", "set-url", "origin", "https://github.com/acme/shallow.git")
	localClone(t, o, filepath.Join(workspace, "partial"), "origin", "https://github.com/acme/partial.git")
	gitIn(t, filepath.Join(workspace, "partial"), "config", "remote.origin.promisor", "true")
	localClone(t, o, filepath.Join(workspace, "full"), "origin", "https://github.com/acme/full.git")

	store := newStore(t, o)
	found, err := store.FindLocalClones(context.Background(), workspace)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found.For("acme/full").Path == "" {
		t.Fatalf("found %+v, want the full clone only", found)
	}
	// A clone that became partial after it was found isn't copied either.
	gitIn(t, filepath.Join(workspace, "full"), "config", "extensions.partialClone", "origin")
	err = store.copyLocal(context.Background(), t.TempDir(), found.For("acme/full"), "main", func(string) {})
	if err == nil || !strings.Contains(err.Error(), "partial") {
		t.Fatalf("copied from a partial clone: %v", err)
	}
}

func TestFindLocalClonesNamesThemByAbsolutePath(t *testing.T) {
	o := newOrigin(t, true)
	workspace := t.TempDir()
	localClone(t, o, filepath.Join(workspace, "community"), "origin", "https://github.com/acme/app.git")
	t.Chdir(filepath.Dir(workspace))
	found, err := newStore(t, o).FindLocalClones(context.Background(), filepath.Base(workspace))
	if err != nil {
		t.Fatal(err)
	}
	if clone := found.For("acme/app"); !filepath.IsAbs(clone.Path) || !clone.valid() {
		t.Fatalf("a folder typed relative gives %+v, which no check could use", clone)
	}
}
