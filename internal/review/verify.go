package review

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"obvizard/internal/github"
)

// candidate is a finding as the assistant returned it, with the exact text of the
// cited line as evidence.
type candidate struct {
	Finding
	Evidence string `json:"evidence"`
}

// citation checks findings against the code of one check.
type citation struct {
	dir   string
	diffs map[string]diff
	// folders say which repository and commit each code folder holds, to
	// link a finding to GitHub.
	folders []CodeFolder
}

// verify checks that a finding cites a line that exists and matches its
// evidence. It returns the finding with its line corrected and its excerpt,
// or the reason it was rejected.
func (c citation) verify(ctx context.Context, cand candidate) (Finding, string) {
	finding := cand.Finding
	finding.Excerpt, finding.URL, finding.FileURL = nil, "", ""
	d, known := c.diffs[finding.PullRequest]
	if !known {
		return finding, "The finding did not cite one of the pull requests in this review."
	}
	excerpt, reason := c.sourceExcerpt(ctx, &finding, cand.Evidence)
	if reason != "" {
		return finding, reason
	}
	finding.Excerpt = excerpt
	pr, _ := github.ParsePullRequest(finding.PullRequest)
	finding.InDiff = pr.Repo == finding.Repository && d.adds(finding.Path, finding.Line)
	if finding.InDiff {
		if lines := d.excerpt(ctx, finding.Path, finding.Line); len(lines) > 0 {
			finding.Excerpt = lines
		}
	}
	finding.URL, finding.FileURL = c.link(pr, finding)
	return finding, ""
}

// link is where GitHub shows a verified finding's line, at the commit
// checked, so the line number still holds once the author pushes again: in
// the pull request's changes when it adds the line, where a review comment
// can be left on it, then in the file as fileURL; otherwise in the file
// alone. GitHub names a file of a pull request's changes after the SHA-256
// of its path, and its new lines with R. "" when the folder is unknown.
func (c citation) link(pr github.PullRequest, finding Finding) (string, string) {
	folder := slices.IndexFunc(c.folders, func(folder CodeFolder) bool {
		return strings.EqualFold(folder.Folder, finding.Repository) && folder.Repository != "" && github.IsCommitSHA(folder.SHA)
	})
	if folder < 0 {
		if finding.InDiff {
			return fmt.Sprintf("%s/files#diff-%xR%d", pr.URL(), sha256.Sum256([]byte(finding.Path)), finding.Line), ""
		}
		return "", ""
	}
	at := c.folders[folder]
	segments := strings.Split(finding.Path, "/")
	for i, segment := range segments {
		segments[i] = url.PathEscape(segment)
	}
	fileURL := fmt.Sprintf("https://github.com/%s/blob/%s/%s#L%d", at.Repository, at.SHA, strings.Join(segments, "/"), finding.Line)
	if !finding.InDiff {
		return fileURL, ""
	}
	return fmt.Sprintf("%s/files/%s#diff-%xR%d", pr.URL(), at.SHA, sha256.Sum256([]byte(finding.Path)), finding.Line), fileURL
}

// suggestedCommentLimit bounds a suggested review comment, in characters, as
// the schema tells the assistant.
const suggestedCommentLimit = 4000

func validateFields(finding *Finding) string {
	switch finding.Kind {
	case "regression", "test", "preexisting", "observation":
	default:
		return "The finding category was invalid."
	}
	switch finding.Severity {
	case "high", "medium", "low":
	default:
		return "The severity level was invalid."
	}
	finding.Title = cleanTitle(finding.Title)
	// A comment cut short is not ready to paste: one too long is left out,
	// and the finding kept.
	finding.SuggestedComment = strings.TrimSpace(finding.SuggestedComment)
	if utf8.RuneCountInString(finding.SuggestedComment) > suggestedCommentLimit {
		finding.SuggestedComment = ""
	}
	if strings.TrimSpace(finding.Title) == "" || strings.TrimSpace(finding.Scenario) == "" ||
		strings.TrimSpace(finding.Impact) == "" {
		return "The finding was missing a title, scenario, or impact."
	}
	return ""
}

// sourceExcerpt reads the lines around the citation in the code of the check.
func (c citation) sourceExcerpt(ctx context.Context, finding *Finding, evidence string) ([]CodeLine, string) {
	if reason := validateFields(finding); reason != "" {
		return nil, reason
	}
	repository := filepath.Join(c.dir, finding.Repository)
	if info, err := os.Stat(repository); !github.ValidRepositoryName(finding.Repository) || err != nil || !info.IsDir() {
		return nil, "The cited repository was not part of this review."
	}
	if finding.Line < 1 || !validPath(finding.Path) {
		return nil, "The finding did not cite a valid repository-relative file and line."
	}
	root, err := os.OpenRoot(repository)
	if err != nil {
		return nil, "Obvizard could not open the code of the cited repository."
	}
	defer root.Close()
	file, err := root.Open(filepath.FromSlash(finding.Path))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, "The cited file does not exist in the reviewed commit."
		}
		return nil, "Obvizard could not open the cited file in the reviewed commit."
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, "The cited path could not be read as a regular file."
	}
	line, reason := resolveLine(ctx, file, finding.Line, evidence)
	if reason != "" {
		return nil, reason
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, "Obvizard could not reread the cited file."
	}
	excerpt, reason := readExcerpt(ctx, file, line)
	if reason != "" {
		return nil, reason
	}
	finding.Line = line
	return excerpt, ""
}

func readExcerpt(ctx context.Context, file io.Reader, line int) ([]CodeLine, string) {
	scanner := newLineScanner(file)
	var excerpt []CodeLine
	found := false
	for number := 1; number-line <= excerptRadius && ctx.Err() == nil && scanner.Scan(); number++ {
		if number >= line-excerptRadius {
			excerpt = append(excerpt, CodeLine{Line: number, Text: clipCodeLine(scanner.Text()), Kind: "context"})
		}
		found = found || number == line
	}
	switch {
	case found:
		return excerpt, ""
	case scanner.Err() != nil:
		return nil, "Obvizard could not read far enough into the file to verify the cited line."
	case ctx.Err() != nil:
		return nil, "Verification stopped before Obvizard reached the cited line."
	default:
		return nil, "The cited line does not exist in the reviewed commit."
	}
}

func newLineScanner(r io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 32<<10), 4<<20)
	return scanner
}

// resolveLine keeps the cited line when it matches the evidence. Otherwise
// the evidence must match exactly one line before the citation is moved.
func resolveLine(ctx context.Context, file io.Reader, cited int, evidence string) (int, string) {
	evidence = strings.TrimSpace(evidence)
	if evidence == "" || len(evidence) > 1024 || strings.ContainsAny(evidence, "\r\n") {
		return 0, "The finding did not include a usable exact snippet from the cited line."
	}
	scanner := newLineScanner(file)
	match, count, lines := 0, 0, 0
	for ctx.Err() == nil && scanner.Scan() {
		lines++
		text := strings.TrimSpace(scanner.Text())
		if evidence != text && !(len(evidence) >= 16 && strings.Contains(text, evidence)) {
			continue
		}
		if lines == cited {
			return cited, ""
		}
		match = lines
		count++
	}
	if ctx.Err() != nil || scanner.Err() != nil {
		return 0, "Obvizard could not scan the cited file to verify the snippet."
	}
	switch {
	case count == 1:
		return match, ""
	case count > 1:
		return 0, "The snippet matched multiple lines and did not match the cited line."
	case cited > lines:
		return 0, "The cited line does not exist in the reviewed commit."
	default:
		return 0, "The snippet did not match any line in the reviewed commit."
	}
}

func validPath(candidate string) bool {
	path := filepath.FromSlash(candidate)
	return filepath.IsLocal(path) && path != "." && filepath.Clean(path) == path &&
		!strings.ContainsAny(candidate, "\\\r\n\t")
}

func omissionOf(rejected rejection) Omission {
	finding := rejected.Finding
	omission := Omission{Reason: rejected.Reason}
	if github.ValidRepositoryName(finding.Repository) {
		omission.Repository = finding.Repository
	}
	if validPath(finding.Path) {
		omission.Path = finding.Path
		if finding.Line > 0 {
			omission.Line = finding.Line
		}
	}
	return omission
}

// titlePrefixes are severity and kind labels the assistant sometimes puts in
// front of a title, although they have their own fields.
var titlePrefixes = []string{
	"critical", "high", "medium", "low", "info",
	"regression", "test", "tests", "preexisting", "pre-existing", "observation",
}

// cleanTitle removes leading emoji and a severity or kind label such as
// "🟠 HIGH — " or "[TEST]: " from a finding title.
func cleanTitle(title string) string {
	title = strings.TrimLeftFunc(title, isDecoration)
	word := strings.TrimLeft(title, "[(")
	end := strings.IndexFunc(word, func(r rune) bool { return !unicode.IsLetter(r) && r != '-' })
	if end > 0 && slices.Contains(titlePrefixes, strings.ToLower(word[:end])) {
		rest := strings.TrimLeft(word[end:], "])")
		trimmed := strings.TrimLeft(rest, " \t")
		if sep, size := utf8.DecodeRuneInString(trimmed); strings.ContainsRune(":—–-|", sep) {
			if cleaned := strings.TrimLeftFunc(trimmed[size:], isDecoration); cleaned != "" {
				title = cleaned
			}
		}
	}
	return strings.TrimSpace(title)
}

// isDecoration reports emoji, symbols, joiners and spaces.
func isDecoration(r rune) bool {
	return unicode.IsSpace(r) || unicode.Is(unicode.So, r) || unicode.Is(unicode.Sk, r) ||
		r == '‍' || r == '️' || (r >= 0x1f000 && r <= 0x1faff)
}
