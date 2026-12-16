package github

import (
	"net/http"
	"strings"
	"testing"

	"obvizard/internal/fixture"
)

// served answers each API path with its JSON, and 404 for the others.
func served(t *testing.T, answers map[string]string) *Client {
	t.Helper()
	return NewClient("", fixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.Host != "api.github.com" {
			t.Fatalf("unexpected request: %s %s", req.Method, req.URL)
		}
		if body, ok := answers[req.URL.Path]; ok {
			return fixture.Response(http.StatusOK, strings.NewReader(body)), nil
		}
		return fixture.Response(http.StatusNotFound, strings.NewReader("{}")), nil
	}))
}

func TestPullDiscussionReadsTheDescriptionItsIssuesAndTheReviews(t *testing.T) {
	pr, _ := ParsePullRequest("https://github.com/acme/app/pull/42")
	client := served(t, map[string]string{
		"/repos/acme/app/pulls/42": `{"title":"Fix rounding","user":{"login":"ada"},
			"body":"Fixes #7 and closes acme/Other#9.\nAlso resolves https://github.com/acme/app/issues/7, fixes #8, fixes #10, see #11."}`,
		"/repos/acme/app/issues/42/comments": `[{"body":"Does it cover refunds?","user":{"login":"bob"}}]`,
		"/repos/acme/app/pulls/42/reviews":   `[{"body":"","state":"APPROVED","user":{"login":"cy"}},{"body":"","state":"","user":{"login":"x"}}]`,
		"/repos/acme/app/pulls/42/comments":  `[{"body":"Off by one?","path":"tax.py","line":12,"user":{"login":"bob"}}]`,
		"/repos/acme/app/issues/7":           `{"title":"Wrong total","state":"open","body":"Totals differ by a cent."}`,
		"/repos/acme/other/issues/9":         `{"title":"Other","state":"closed","body":""}`,
		"/repos/acme/app/issues/10":          `{"title":"Third","state":"open","body":""}`,
	})
	d, err := client.PullDiscussion(t.Context(), pr)
	if err != nil {
		t.Fatal(err)
	}
	if d.Title != "Fix rounding" || d.Author != "ada" || !strings.HasPrefix(d.Body, "Fixes #7") {
		t.Fatalf("description = %+v", d)
	}
	// Each issue once, those that can be read, and no more than three.
	if len(d.Issues) != 3 || d.Issues[0] != (Issue{Repository: "acme/app", Number: "7", Title: "Wrong total", State: "open", Body: "Totals differ by a cent."}) ||
		d.Issues[1].Repository != "acme/other" || d.Issues[2].Number != "10" {
		t.Fatalf("issues = %+v", d.Issues)
	}
	if len(d.Comments) != 1 || d.Comments[0].Author != "bob" || len(d.Reviews) != 1 || d.Reviews[0].State != "APPROVED" ||
		len(d.ReviewComments) != 1 || d.ReviewComments[0].Path != "tax.py" || d.ReviewComments[0].Line != 12 {
		t.Fatalf("comments = %+v, reviews = %+v, review comments = %+v", d.Comments, d.Reviews, d.ReviewComments)
	}

	// The description is enough: comments that can't be read are left out.
	alone, err := served(t, map[string]string{"/repos/acme/app/pulls/42": `{"title":"T","body":"B"}`}).PullDiscussion(t.Context(), pr)
	if err != nil || alone.Body != "B" || alone.Comments != nil || alone.Issues != nil {
		t.Fatalf("description alone = %+v, %v", alone, err)
	}
	if _, err := served(t, nil).PullDiscussion(t.Context(), pr); err == nil {
		t.Fatal("a pull request that can't be read has a discussion")
	}
}

func TestCommitChecksReadsRunsWhatFailedSaysAndStatuses(t *testing.T) {
	sha := strings.Repeat("a", 40)
	client := served(t, map[string]string{
		"/repos/acme/app/commits/" + sha + "/check-runs": `{"check_runs":[
			{"id":1,"name":"lint","status":"completed","conclusion":"success","output":{"annotations_count":2}},
			{"id":2,"name":"tests","status":"completed","conclusion":"failure","html_url":"https://github.com/acme/app/runs/2",
			 "output":{"title":"2 failed","summary":"test_tax failed","annotations_count":1}},
			{"id":3,"name":"build","status":"in_progress","conclusion":null,"output":{}}]}`,
		"/repos/acme/app/check-runs/2/annotations":   `[{"path":"tests/test_tax.py","start_line":9,"annotation_level":"failure","message":"AssertionError: 10 != 11"}]`,
		"/repos/acme/app/commits/" + sha + "/status": `{"state":"failure","statuses":[{"context":"ci/runbot","state":"failure","description":"1 build failed","target_url":"https://runbot.example/1"}]}`,
	})
	checks, err := client.CommitChecks(t.Context(), "acme/app", sha)
	if err != nil {
		t.Fatal(err)
	}
	if len(checks.Runs) != 3 || checks.Runs[0].Failed() || checks.Runs[0].Annotations != nil || !checks.Runs[1].Failed() || checks.Runs[2].Failed() {
		t.Fatalf("runs = %+v", checks.Runs)
	}
	failed := checks.Runs[1]
	if failed.Title != "2 failed" || failed.Summary != "test_tax failed" || len(failed.Annotations) != 1 ||
		failed.Annotations[0] != (Annotation{Path: "tests/test_tax.py", Line: 9, Level: "failure", Message: "AssertionError: 10 != 11"}) {
		t.Fatalf("failed run = %+v", failed)
	}
	if len(checks.Statuses) != 1 || checks.Statuses[0] != (CommitStatus{Context: "ci/runbot", State: "failure", Description: "1 build failed", URL: "https://runbot.example/1"}) {
		t.Fatalf("statuses = %+v", checks.Statuses)
	}
	if _, err := served(t, nil).CommitChecks(t.Context(), "acme/app", sha); err == nil {
		t.Fatal("a commit whose CI can't be read has results")
	}
	if _, err := client.CommitChecks(t.Context(), "acme/app", "main"); err == nil {
		t.Fatal("a branch name was read as a commit")
	}
}
