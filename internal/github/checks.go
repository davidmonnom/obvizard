package github

import (
	"context"
	"errors"
	"fmt"
)

const (
	checkRunsPerPage = 100
	// maxAnnotatedRuns and annotationsPerRun bound the details read about
	// the check runs that failed.
	maxAnnotatedRuns  = 5
	annotationsPerRun = 30
)

// CheckRun is one job a CI service ran on a commit, as GitHub Checks reports it.
type CheckRun struct {
	Name string
	// Status is queued, in_progress or completed, and Conclusion how a
	// completed run ended, such as success or failure.
	Status     string
	Conclusion string
	// Title, Summary and Text are what the service wrote about the run.
	Title       string
	Summary     string
	Text        string
	URL         string
	Annotations []Annotation
}

// Failed reports a completed run that didn't pass.
func (r CheckRun) Failed() bool {
	switch r.Conclusion {
	case "failure", "timed_out", "cancelled", "action_required", "startup_failure":
		return true
	}
	return false
}

// Annotation is a message a failed check run attached to a line of code.
type Annotation struct {
	Path    string
	Line    int
	Level   string
	Title   string
	Message string
}

// CommitStatus is a status a CI service set on a commit, the way services
// that don't use GitHub Checks report.
type CommitStatus struct {
	Context string
	// State is success, failure, error or pending.
	State       string
	Description string
	URL         string
}

// Checks are the CI results of a commit.
type Checks struct {
	Runs     []CheckRun
	Statuses []CommitStatus
}

// CommitChecks reads the CI results of a commit in a repository: its check
// runs, with what the failed ones say, and its statuses. It reads no log:
// only what the services reported to GitHub.
func (c *Client) CommitChecks(ctx context.Context, repository, sha string) (Checks, error) {
	if !IsFullName(repository) || !IsCommitSHA(sha) {
		return Checks{}, errors.New("Invalid commit reference.")
	}
	commit := "/repos/" + repository + "/commits/" + sha
	var runs struct {
		CheckRuns []struct {
			ID         int64  `json:"id"`
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			URL        string `json:"html_url"`
			Output     struct {
				Title       string `json:"title"`
				Summary     string `json:"summary"`
				Text        string `json:"text"`
				Annotations int    `json:"annotations_count"`
			} `json:"output"`
		} `json:"check_runs"`
	}
	runsErr := c.readJSON(ctx, fmt.Sprintf("%s/check-runs?per_page=%d", commit, checkRunsPerPage), &runs)
	var combined struct {
		Statuses []struct {
			Context     string `json:"context"`
			State       string `json:"state"`
			Description string `json:"description"`
			URL         string `json:"target_url"`
		} `json:"statuses"`
	}
	statusErr := c.readJSON(ctx, commit+"/status", &combined)
	if runsErr != nil && statusErr != nil {
		return Checks{}, runsErr
	}

	var checks Checks
	annotated := 0
	for _, run := range runs.CheckRuns {
		check := CheckRun{
			Name: run.Name, Status: run.Status, Conclusion: run.Conclusion, URL: run.URL,
			Title: run.Output.Title, Summary: run.Output.Summary, Text: run.Output.Text,
		}
		if check.Failed() && run.Output.Annotations > 0 && annotated < maxAnnotatedRuns {
			annotated++
			var found []struct {
				Path    string `json:"path"`
				Line    int    `json:"start_line"`
				Level   string `json:"annotation_level"`
				Title   string `json:"title"`
				Message string `json:"message"`
			}
			endpoint := fmt.Sprintf("/repos/%s/check-runs/%d/annotations?per_page=%d", repository, run.ID, annotationsPerRun)
			if c.readJSON(ctx, endpoint, &found) == nil {
				for _, a := range found {
					check.Annotations = append(check.Annotations, Annotation{Path: a.Path, Line: a.Line, Level: a.Level, Title: a.Title, Message: a.Message})
				}
			}
		}
		checks.Runs = append(checks.Runs, check)
	}
	for _, status := range combined.Statuses {
		checks.Statuses = append(checks.Statuses, CommitStatus{Context: status.Context, State: status.State, Description: status.Description, URL: status.URL})
	}
	return checks, nil
}
