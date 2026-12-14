package tools

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"obvizard/internal/gitrepo"
)

// gitOutputLimit bounds what Obvizard reads from one Git command.
const gitOutputLimit = 8 << 20

// git runs a read-only Git command in a source's worktree. Its arguments
// come from the tools, never as a whole from the assistant.
func (w *Workspace) git(ctx context.Context, s Source, args ...string) ([]byte, error) {
	if !w.HasHistory(s) {
		return nil, errNoHistory
	}
	cmd := exec.CommandContext(ctx, w.Git, append([]string{"--no-pager", "-C", w.Folder(s)}, args...)...)
	cmd.Env = gitrepo.Environment("")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &cappedWriter{buffer: &stdout, limit: gitOutputLimit}
	cmd.Stderr = &cappedWriter{buffer: &stderr, limit: 16 << 10}
	err := cmd.Run()
	if err != nil {
		var exit *exec.ExitError
		// git grep exits with 1 when nothing matches.
		if errors.As(err, &exit) && exit.ExitCode() == 1 && args[0] == "grep" && stderr.Len() == 0 {
			return nil, nil
		}
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return nil, fmt.Errorf("git %s: %s", args[0], firstLine(detail))
	}
	return stdout.Bytes(), nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// cappedWriter keeps the first bytes written to it, and drops the rest.
type cappedWriter struct {
	buffer *bytes.Buffer
	limit  int
}

func (c *cappedWriter) Write(p []byte) (int, error) {
	if room := c.limit - c.buffer.Len(); room > 0 {
		c.buffer.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// cleanPath checks a path the assistant gave: relative to the repository,
// without "..", and in the form Git prints.
func cleanPath(p string) (string, error) {
	p = strings.TrimPrefix(strings.TrimSpace(p), "./")
	if p == "" {
		return "", errors.New("Give a path relative to the repository.")
	}
	if strings.ContainsRune(p, '\\') || strings.ContainsRune(p, 0) || strings.HasPrefix(p, ":") || path.IsAbs(p) || !filepath.IsLocal(p) || path.Clean(p) != p {
		return "", fmt.Errorf("Invalid path %q: give it relative to the repository, like addons/sale/models/sale_order.py.", p)
	}
	return p, nil
}

// Match is a line found by Search.
type Match struct {
	Path string
	Line int
	Text string
}

// Search finds the lines matching pattern, a POSIX extended regular
// expression, in a source at its head or, with base, at the base of its pull
// request. Paths limit the search: a path without wildcard names a file or a
// folder, and "*" matches any characters, "/" included, as in "*.py". It
// returns at most max matches, and whether there were more.
func (w *Workspace) Search(ctx context.Context, s Source, pattern string, base bool, paths []string, max int) ([]Match, bool, error) {
	if strings.TrimSpace(pattern) == "" {
		return nil, false, errors.New("Give a pattern to search for.")
	}
	for _, p := range paths {
		if _, err := cleanPathSpec(p); err != nil {
			return nil, false, err
		}
	}
	if !w.HasHistory(s) {
		if base {
			return nil, false, errNoHistory
		}
		return w.walk(ctx, s, pattern, paths, max)
	}
	revision := s.SHA
	if base {
		var err error
		if revision, err = w.Base(ctx, s); err != nil {
			return nil, false, err
		}
	}
	args := []string{"grep", "--null", "-n", "-I", "-E", "--no-color", "-e", pattern, revision, "--"}
	for _, p := range paths {
		args = append(args, pathSpec(p))
	}
	out, err := w.git(ctx, s, args...)
	if err != nil {
		return nil, false, err
	}
	var matches []Match
	for line := range bytes.SplitSeq(out, []byte("\n")) {
		// revision:path NUL line NUL text
		parts := bytes.SplitN(line, []byte{0}, 3)
		if len(parts) != 3 {
			continue
		}
		if len(matches) == max {
			return matches, true, nil
		}
		number, _ := strconv.Atoi(string(parts[1]))
		file := strings.TrimPrefix(string(parts[0]), revision+":")
		matches = append(matches, Match{Path: file, Line: number, Text: string(parts[2])})
	}
	return matches, false, nil
}

// cleanPathSpec checks a path the assistant gave to limit a search.
func cleanPathSpec(p string) (string, error) {
	if strings.ContainsAny(p, "*?[") {
		if strings.ContainsRune(p, '\\') || strings.Contains(p, "..") || strings.HasPrefix(p, "/") || strings.HasPrefix(p, ":") {
			return "", fmt.Errorf("Invalid path %q.", p)
		}
		return p, nil
	}
	return cleanPath(p)
}

// pathSpec turns a path given to Search into a Git pathspec: a plain path is
// taken literally, and covers the folder's files; Git's default wildcards
// already let "*" match "/" too.
func pathSpec(p string) string {
	if !strings.ContainsAny(p, "*?[") {
		return ":(literal)" + p
	}
	return p
}

// pathMatches is pathSpec's meaning, for code without history.
func pathMatches(spec, file string) bool {
	if !strings.ContainsAny(spec, "*?[") {
		return file == spec || strings.HasPrefix(file, spec+"/")
	}
	var re strings.Builder
	re.WriteString("^")
	for _, r := range spec {
		switch r {
		case '*':
			re.WriteString(".*")
		case '?':
			re.WriteString(".")
		default:
			re.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	re.WriteString("$")
	matched, err := regexp.MatchString(re.String(), file)
	return err == nil && matched
}

// walk searches the files of a folder without history.
func (w *Workspace) walk(ctx context.Context, s Source, pattern string, paths []string, max int) ([]Match, bool, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, false, fmt.Errorf("Invalid pattern: %v", err)
	}
	root := w.Folder(s)
	var matches []Match
	more := false
	errStop := errors.New("stop")
	err = filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return ctx.Err()
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel := filepath.ToSlash(strings.TrimPrefix(file, root+string(filepath.Separator)))
		if len(paths) > 0 && !anyMatches(paths, rel) {
			return nil
		}
		found, done := searchFile(file, rel, re, max-len(matches))
		matches = append(matches, found...)
		if done {
			more = true
			return errStop
		}
		return nil
	})
	if err != nil && !errors.Is(err, errStop) {
		return nil, false, err
	}
	return matches, more, nil
}

func anyMatches(specs []string, file string) bool {
	for _, spec := range specs {
		if pathMatches(spec, file) {
			return true
		}
	}
	return false
}

// searchFile returns the matching lines of a text file, at most room, and
// whether there were more.
func searchFile(file, rel string, re *regexp.Regexp, room int) ([]Match, bool) {
	f, err := os.Open(file)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	reader := bufio.NewReader(f)
	if head, _ := reader.Peek(8000); bytes.IndexByte(head, 0) >= 0 {
		return nil, false
	}
	var matches []Match
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for number := 1; scanner.Scan(); number++ {
		if re.Match(scanner.Bytes()) {
			if len(matches) == room {
				return matches, true
			}
			matches = append(matches, Match{Path: rel, Line: number, Text: scanner.Text()})
		}
	}
	return matches, false
}

// ReadHead returns a file of a source at its head commit: the file on disk,
// which the worktree or the archive holds as the commit has it.
func (w *Workspace) ReadHead(s Source, file string) ([]byte, error) {
	file, err := cleanPath(file)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(w.Folder(s))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(file))
	if err != nil {
		return nil, fmt.Errorf("%s is not in %s at its head commit.", file, s.Folder)
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, gitOutputLimit))
}

// changedFile is one file of a unified diff.
type changedFile struct {
	path, oldPath string
	status        string
	added         int
	removed       int
	text          string
}

// parseDiff splits the unified diff GitHub served for a pull request.
func parseDiff(contents []byte) []changedFile {
	var files []changedFile
	var current *changedFile
	var text strings.Builder
	inHunk := false
	flush := func() {
		if current != nil {
			current.text = text.String()
			files = append(files, *current)
		}
		text.Reset()
	}
	for line := range strings.SplitSeq(string(contents), "\n") {
		if rest, ok := strings.CutPrefix(line, "diff --git "); ok {
			flush()
			current = &changedFile{status: "modified"}
			inHunk = false
			if a, b, ok := strings.Cut(rest, " b/"); ok {
				current.oldPath = strings.TrimPrefix(a, "a/")
				current.path = b
			}
		}
		if current == nil {
			continue
		}
		text.WriteString(line)
		text.WriteByte('\n')
		switch {
		case strings.HasPrefix(line, "@@"):
			inHunk = true
		case !inHunk && strings.HasPrefix(line, "new file mode"):
			current.status = "added"
		case !inHunk && strings.HasPrefix(line, "deleted file mode"):
			current.status = "deleted"
		case !inHunk && strings.HasPrefix(line, "rename from "):
			current.status = "renamed"
			current.oldPath = strings.TrimPrefix(line, "rename from ")
		case !inHunk && strings.HasPrefix(line, "rename to "):
			current.path = strings.TrimPrefix(line, "rename to ")
		case !inHunk && strings.HasPrefix(line, "+++ b/"):
			current.path = strings.TrimPrefix(line, "+++ b/")
		case !inHunk && strings.HasPrefix(line, "--- a/"):
			current.oldPath = strings.TrimPrefix(line, "--- a/")
		case inHunk && strings.HasPrefix(line, "+"):
			current.added++
		case inHunk && strings.HasPrefix(line, "-"):
			current.removed++
		}
	}
	flush()
	return files
}

// pullDiff reads the diff GitHub served for a source's pull request.
func (w *Workspace) pullDiff(s Source) ([]changedFile, error) {
	if s.PullURL == "" {
		return nil, errNoBase
	}
	contents, err := os.ReadFile(filepath.Join(w.Dir, s.Folder+".diff"))
	if err != nil {
		return nil, errors.New("The diff of this pull request is not available.")
	}
	return parseDiff(contents), nil
}

// numbered writes lines with their one-based numbers, from first.
func numbered(lines []string, first int) string {
	var b strings.Builder
	for i, line := range lines {
		fmt.Fprintf(&b, "%6d\t%s\n", first+i, line)
	}
	return b.String()
}

// splitLines splits a file into lines, without the last empty one.
func splitLines(contents []byte) []string {
	text := strings.TrimSuffix(string(contents), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}
