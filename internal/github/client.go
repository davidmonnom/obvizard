// Package github reads pull requests and source archives from GitHub.
//
// The client only sends GET requests to api.github.com and only follows
// redirects to GitHub hosts. It never changes anything on GitHub.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"obvizard/internal/bounded"
)

const (
	apiBase      = "https://api.github.com"
	jsonLimit    = 2 << 20
	diffLimit    = 8 << 20
	acceptJSON   = "application/vnd.github+json"
	acceptDiff   = "application/vnd.github.diff"
	apiVersion   = "2022-11-28"
	totalTimeout = 4 * time.Minute
	// filesPerPage and maxFilePages follow GitHub's limits for the files of a
	// pull request: 100 a page, and no more than 3,000 files in all.
	filesPerPage = 100
	maxFilePages = 30
)

// ErrUnavailable reports a missing resource or one the token can't read.
var ErrUnavailable = errors.New("GitHub resource is inaccessible. Check the link and private repository access with gh auth status.")

// Repository names a repository in GitHub API responses.
type Repository struct {
	FullName string `json:"full_name"`
}

// Revision is the base or head of a pull request.
type Revision struct {
	SHA  string     `json:"sha"`
	Ref  string     `json:"ref"`
	Repo Repository `json:"repo"`
	// Label is "owner:ref", the owner being the fork's for a pull request's head.
	Label string `json:"label"`
}

// PullMetadata is the part of a pull request that a check uses.
type PullMetadata struct {
	Base         Revision `json:"base"`
	Head         Revision `json:"head"`
	Title        string   `json:"title"`
	ChangedFiles int      `json:"changed_files"`
	Additions    int      `json:"additions"`
	Deletions    int      `json:"deletions"`
	// Body is the description, as its author wrote it.
	Body string `json:"body"`
}

// Client reads from the GitHub REST API.
type Client struct {
	http  *http.Client
	token string
}

// NewClient returns a read-only client. A nil transport uses the default one.
func NewClient(token string, transport http.RoundTripper) *Client {
	return &Client{
		token: token,
		http: &http.Client{
			Transport:     transport,
			Timeout:       totalTimeout,
			CheckRedirect: checkRedirect,
		},
	}
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if req.Method != http.MethodGet || len(via) >= 5 || req.URL.Scheme != "https" || req.URL.User != nil ||
		(req.URL.Host != "api.github.com" && req.URL.Host != "codeload.github.com") {
		return errors.New("GitHub redirect was blocked.")
	}
	if req.URL.Host != "api.github.com" {
		req.Header.Del("Authorization")
	}
	return nil
}

// get is the only method that sends a request.
func (c *Client) get(ctx context.Context, endpoint, accept string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBase+endpoint, nil)
	if err != nil {
		return nil, errors.New("Invalid GitHub read request.")
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("Could not read from GitHub. Check your connection and try again.")
	}
	if resp.StatusCode == http.StatusOK {
		return resp.Body, nil
	}
	resp.Body.Close()
	return nil, statusError(resp)
}

func statusError(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusUnauthorized:
		return ErrUnavailable
	case http.StatusForbidden:
		if resp.Header.Get("X-RateLimit-Remaining") != "0" {
			return errors.New("GitHub access denied. Check your account permissions and SSO authorization.")
		}
		return errRateLimit
	case http.StatusTooManyRequests:
		return errRateLimit
	case http.StatusNotAcceptable:
		return errDiffTooLarge
	default:
		return fmt.Errorf("GitHub returned HTTP %d while reading data.", resp.StatusCode)
	}
}

var errRateLimit = errors.New("GitHub rate limit reached. Try again later.")

// errDiffTooLarge is GitHub's HTTP 406 for a diff it won't send whole.
var errDiffTooLarge = errors.New("GitHub won't send the diff of this pull request: it is too large.")

func (c *Client) readJSON(ctx context.Context, endpoint string, result any) error {
	return c.readJSONUpTo(ctx, endpoint, jsonLimit, result)
}

func (c *Client) readJSONUpTo(ctx context.Context, endpoint string, limit int64, result any) error {
	body, err := c.get(ctx, endpoint, acceptJSON)
	if err != nil {
		return err
	}
	defer body.Close()
	data, err := bounded.ReadAll(body, limit)
	if err != nil || json.Unmarshal(data, result) != nil {
		return errors.New("Could not read the GitHub JSON response.")
	}
	return nil
}

// PullMetadata reads a pull request and checks the fields a check relies on.
func (c *Client) PullMetadata(ctx context.Context, pr PullRequest) (PullMetadata, error) {
	var metadata PullMetadata
	if err := c.readJSON(ctx, pr.endpoint(), &metadata); err != nil {
		return metadata, err
	}
	if !IsCommitSHA(metadata.Base.SHA) || !IsCommitSHA(metadata.Head.SHA) || metadata.Base.Ref == "" ||
		!strings.EqualFold(metadata.Base.Repo.FullName, pr.FullName()) {
		return metadata, errors.New("The pull request commits are unavailable.")
	}
	// The head repository is missing for a deleted fork. GitHub can still
	// serve the commit from the base repository.
	if metadata.Head.Repo.FullName != "" && !IsFullName(metadata.Head.Repo.FullName) {
		return metadata, errors.New("The pull request source repository is invalid.")
	}
	return metadata, nil
}

// PullDiff reads the unified diff of a pull request, up to 8 MiB. GitHub
// refuses the whole diff of a very large pull request (HTTP 406): the diff is
// then rebuilt from the pull request's files, as GitHub lists them.
func (c *Client) PullDiff(ctx context.Context, pr PullRequest) ([]byte, error) {
	body, err := c.get(ctx, pr.endpoint(), acceptDiff)
	if errors.Is(err, errDiffTooLarge) {
		return c.pullFilesDiff(ctx, pr)
	}
	if err != nil {
		return nil, err
	}
	defer body.Close()
	diff, err := bounded.ReadAll(body, diffLimit)
	if err != nil {
		return nil, errors.New("The diff is incomplete or exceeds 8 MiB.")
	}
	if len(bytes.TrimSpace(diff)) > 0 && !bytes.HasPrefix(diff, []byte("diff --git ")) {
		return nil, errors.New("GitHub did not return a usable diff.")
	}
	return diff, nil
}

type pullFile struct {
	Filename         string `json:"filename"`
	PreviousFilename string `json:"previous_filename"`
	Status           string `json:"status"`
	Patch            string `json:"patch"`
}

// pullFilesDiff rebuilds a unified diff from the files of a pull request.
// GitHub leaves out the patch of binary files and of very large ones: those
// keep their file header, without lines.
func (c *Client) pullFilesDiff(ctx context.Context, pr PullRequest) ([]byte, error) {
	var diff bytes.Buffer
	for page := 1; page <= maxFilePages; page++ {
		var files []pullFile
		endpoint := fmt.Sprintf("%s/files?per_page=%d&page=%d", pr.endpoint(), filesPerPage, page)
		if err := c.readJSONUpTo(ctx, endpoint, diffLimit, &files); err != nil {
			return nil, err
		}
		for _, file := range files {
			writeFileDiff(&diff, file)
			if diff.Len() > diffLimit {
				return nil, errors.New("The diff is incomplete or exceeds 8 MiB.")
			}
		}
		if len(files) < filesPerPage {
			return diff.Bytes(), nil
		}
	}
	return nil, errors.New("This pull request changes more than 3,000 files: GitHub can't list them all.")
}

func writeFileDiff(diff *bytes.Buffer, file pullFile) {
	if file.Filename == "" {
		return
	}
	previous := file.PreviousFilename
	if previous == "" {
		previous = file.Filename
	}
	oldName, newName := "a/"+previous, "b/"+file.Filename
	switch file.Status {
	case "added":
		oldName = "/dev/null"
	case "removed":
		newName = "/dev/null"
	}
	fmt.Fprintf(diff, "diff --git a/%s b/%s\n--- %s\n+++ %s\n", previous, file.Filename, oldName, newName)
	if file.Patch != "" {
		diff.WriteString(strings.TrimSuffix(file.Patch, "\n"))
		diff.WriteString("\n")
	}
}

// BranchHead returns the latest commit of a branch.
func (c *Client) BranchHead(ctx context.Context, repository, branch string) (string, error) {
	if !IsFullName(repository) {
		return "", errors.New("Invalid repository name.")
	}
	var commit struct {
		SHA string `json:"sha"`
	}
	if err := c.readJSON(ctx, "/repos/"+repository+"/commits/"+url.PathEscape(branch), &commit); err != nil {
		return "", err
	}
	if !IsCommitSHA(commit.SHA) {
		return "", fmt.Errorf("The latest commit of %s is unavailable.", branch)
	}
	return commit.SHA, nil
}

// CommitMessage returns the full message of a commit.
func (c *Client) CommitMessage(ctx context.Context, repository, sha string) (string, error) {
	if !IsFullName(repository) || !IsCommitSHA(sha) {
		return "", errors.New("Invalid commit reference.")
	}
	var result struct {
		SHA     string `json:"sha"`
		Message string `json:"message"`
	}
	if err := c.readJSON(ctx, "/repos/"+repository+"/git/commits/"+sha, &result); err != nil {
		return "", err
	}
	if result.SHA != sha || strings.TrimSpace(result.Message) == "" {
		return "", errors.New("Commit message unavailable.")
	}
	return result.Message, nil
}

// Tarball streams the gzip-compressed source archive of a commit.
// The caller closes the returned reader.
func (c *Client) Tarball(ctx context.Context, repository, sha string) (io.ReadCloser, error) {
	if !IsFullName(repository) || !IsCommitSHA(sha) {
		return nil, errors.New("Invalid commit reference.")
	}
	return c.get(ctx, "/repos/"+repository+"/tarball/"+sha, acceptJSON)
}
