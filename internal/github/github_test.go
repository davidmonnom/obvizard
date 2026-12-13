package github

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"obvizard/internal/fixture"
)

func TestParsePullRequestAcceptsAnyRepository(t *testing.T) {
	pr, err := ParsePullRequest("https://github.com/Acme-Labs/fluvy.app/pull/337/")
	if err != nil || pr.Repo != "fluvy.app" || pr.URL() != "https://github.com/acme-labs/fluvy.app/pull/337" {
		t.Fatalf("unexpected pull request: %+v, %v", pr, err)
	}
	for _, raw := range []string{
		"https://github.com/acme/../pull/1", "https://github.com/acme/notes.md/pull/1",
		"https://github.com/acme/x.diff/pull/1", "https://gitlab.com/acme/fluvy/pull/1",
		"http://github.com/acme/fluvy/pull/1", "https://user@github.com/acme/fluvy/pull/1",
		"https://github.com/acme/fluvy/pull/0",
	} {
		if _, err := ParsePullRequest(raw); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestClientRefusesRedirectOutsideGitHub(t *testing.T) {
	client := NewClient("fixture-token", fixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "api.github.com" {
			t.Fatalf("unexpected outbound host: %s", req.URL.Host)
		}
		resp := fixture.Response(http.StatusFound, strings.NewReader(""))
		resp.Header.Set("Location", "https://example.com/collect")
		return resp, nil
	}))
	if _, err := client.Tarball(context.Background(), "acme/app", strings.Repeat("a", 40)); err == nil {
		t.Fatal("redirect to an external host was accepted")
	}
}

func TestClientDropsTokenForArchiveHost(t *testing.T) {
	client := NewClient("fixture-token", fixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			t.Fatalf("unexpected method %s", req.Method)
		}
		if req.URL.Host == "codeload.github.com" {
			if req.Header.Get("Authorization") != "" {
				t.Fatal("credential forwarded to the archive host")
			}
			return fixture.Response(http.StatusOK, strings.NewReader("archive")), nil
		}
		if req.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Fatal("missing credential for the API")
		}
		resp := fixture.Response(http.StatusFound, strings.NewReader(""))
		resp.Header.Set("Location", "https://codeload.github.com/archive")
		return resp, nil
	}))
	body, err := client.Tarball(context.Background(), "acme/app", strings.Repeat("a", 40))
	if err != nil {
		t.Fatal(err)
	}
	body.Close()
}

func TestStatusErrors(t *testing.T) {
	for status, want := range map[int]error{http.StatusNotFound: ErrUnavailable, http.StatusUnauthorized: ErrUnavailable, http.StatusTooManyRequests: errRateLimit} {
		if err := statusError(fixture.Response(status, strings.NewReader(""))); err != want {
			t.Errorf("HTTP %d: got %v", status, err)
		}
	}
}

func TestPullDiffFallsBackToFilesWhenTooLarge(t *testing.T) {
	pages := map[string]string{
		"1": `[` + strings.Repeat(`{"filename":"same.py","status":"modified","patch":"@@ -1 +1 @@\n-a\n+b"},`, 96) +
			`{"filename":"new.py","status":"added","patch":"@@ -0,0 +1,2 @@\n+one\n+two"},` +
			`{"filename":"old.py","status":"removed","patch":"@@ -1 +0,0 @@\n-gone"},` +
			`{"filename":"moved.py","previous_filename":"before.py","status":"renamed","patch":"@@ -3 +3 @@\n-x\n+y"},` +
			`{"filename":"logo.png","status":"modified"}]`,
		"2": `[{"filename":"last.py","status":"modified","patch":"@@ -9 +9 @@\n-p\n+q"}]`,
	}
	client := NewClient("", fixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Accept") == acceptDiff {
			return fixture.Response(http.StatusNotAcceptable, strings.NewReader(`{"message":"diff too large"}`)), nil
		}
		if req.URL.Path != "/repos/acme/app/pulls/7/files" || req.URL.Query().Get("per_page") != "100" {
			t.Fatalf("unexpected request %s", req.URL)
		}
		return fixture.Response(http.StatusOK, strings.NewReader(pages[req.URL.Query().Get("page")])), nil
	}))
	diff, err := client.PullDiff(context.Background(), PullRequest{Owner: "acme", Repo: "app", Number: "7"})
	if err != nil {
		t.Fatal(err)
	}
	text := string(diff)
	for _, want := range []string{
		"diff --git a/new.py b/new.py\n--- /dev/null\n+++ b/new.py\n@@ -0,0 +1,2 @@\n+one\n+two\n",
		"diff --git a/old.py b/old.py\n--- a/old.py\n+++ /dev/null\n",
		"diff --git a/before.py b/moved.py\n--- a/before.py\n+++ b/moved.py\n",
		"diff --git a/logo.png b/logo.png\n--- a/logo.png\n+++ b/logo.png\ndiff --git",
		"+++ b/last.py\n@@ -9 +9 @@\n-p\n+q\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("rebuilt diff misses %q", want)
		}
	}
	if !strings.HasPrefix(text, "diff --git ") || strings.Count(text, "diff --git ") != 101 {
		t.Errorf("rebuilt diff has %d files", strings.Count(text, "diff --git "))
	}
}
