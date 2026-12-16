package github

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

const (
	// commentsPerPage is how many comments of each kind are read: the first
	// page, which holds the oldest ones.
	commentsPerPage = 50
	// maxLinkedIssues bounds the issues read because the description says
	// the pull request closes them.
	maxLinkedIssues = 3
)

// Comment is something a person wrote on a pull request.
type Comment struct {
	Author string
	Body   string
	// State is how a review ended, such as APPROVED or CHANGES_REQUESTED.
	State string
	// Path and Line say where a review comment sits in the code.
	Path string
	Line int
}

// Issue is an issue the pull request says it closes.
type Issue struct {
	Repository string
	Number     string
	Title      string
	State      string
	Body       string
}

// Discussion is what people wrote about a pull request: its description,
// the issues it closes, its conversation and its reviews.
type Discussion struct {
	Title  string
	Author string
	Body   string
	Issues []Issue
	// Comments are those of the conversation, Reviews the summaries of the
	// reviews, and ReviewComments those left on lines of code.
	Comments       []Comment
	Reviews        []Comment
	ReviewComments []Comment
}

type user struct {
	Login string `json:"login"`
}

// closing finds the issues a description closes: "Fixes #12",
// "closes owner/repository#12" or the link to an issue.
var closing = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?):?\s+(?:([a-z0-9-]+/[a-z0-9_.-]+)?#([1-9][0-9]{0,9})\b|https://github\.com/([a-z0-9-]+/[a-z0-9_.-]+)/issues/([1-9][0-9]{0,9})\b)`)

// PullDiscussion reads what people wrote about a pull request. What can't be
// read beyond the description is left out: the description alone is useful.
func (c *Client) PullDiscussion(ctx context.Context, pr PullRequest) (Discussion, error) {
	var pull struct {
		Title string `json:"title"`
		Body  string `json:"body"`
		User  user   `json:"user"`
	}
	if err := c.readJSON(ctx, pr.endpoint(), &pull); err != nil {
		return Discussion{}, err
	}
	d := Discussion{Title: pull.Title, Author: pull.User.Login, Body: pull.Body}

	type comment struct {
		Body  string `json:"body"`
		State string `json:"state"`
		Path  string `json:"path"`
		Line  int    `json:"line"`
		User  user   `json:"user"`
	}
	read := func(endpoint string) []Comment {
		var found []comment
		if c.readJSON(ctx, fmt.Sprintf("%s?per_page=%d", endpoint, commentsPerPage), &found) != nil {
			return nil
		}
		var comments []Comment
		for _, item := range found {
			// A review without words only says how it ended.
			if strings.TrimSpace(item.Body) == "" && item.State == "" {
				continue
			}
			comments = append(comments, Comment{Author: item.User.Login, Body: item.Body, State: item.State, Path: item.Path, Line: item.Line})
		}
		return comments
	}
	issue := fmt.Sprintf("/repos/%s/issues/%s", pr.FullName(), pr.Number)
	d.Comments = read(issue + "/comments")
	d.Reviews = read(pr.endpoint() + "/reviews")
	d.ReviewComments = read(pr.endpoint() + "/comments")

	seen := map[string]bool{}
	for _, match := range closing.FindAllStringSubmatch(pull.Body, -1) {
		repository, number := match[1], match[2]
		if match[4] != "" {
			repository, number = match[3], match[4]
		}
		if repository == "" {
			repository = pr.FullName()
		}
		repository = strings.ToLower(repository)
		key := repository + "#" + number
		if seen[key] || !IsFullName(repository) || len(d.Issues) == maxLinkedIssues {
			continue
		}
		seen[key] = true
		var linked struct {
			Title string `json:"title"`
			State string `json:"state"`
			Body  string `json:"body"`
		}
		if c.readJSON(ctx, "/repos/"+repository+"/issues/"+number, &linked) == nil {
			d.Issues = append(d.Issues, Issue{Repository: repository, Number: number, Title: linked.Title, State: linked.State, Body: linked.Body})
		}
	}
	return d, nil
}
