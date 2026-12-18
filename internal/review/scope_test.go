package review

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obvizard/internal/addons"
	"obvizard/internal/agent"
	"obvizard/internal/archive"
	"obvizard/internal/archivecache"
	"obvizard/internal/fixture"
	"obvizard/internal/github"
	"obvizard/internal/tools"
)

type scopeAgent struct {
	task     agent.Task
	manifest tools.Manifest
}

func (a *scopeAgent) Name() string                     { return "test" }
func (a *scopeAgent) CheckLogin(context.Context) error { return nil }
func (a *scopeAgent) Run(_ context.Context, task agent.Task, _ agent.Observer) (agent.Result, error) {
	a.task = task
	a.manifest, _ = tools.ReadManifest(task.Dir)
	return agent.Result{Output: json.RawMessage(`{"summary":"Checked.","complete":true,"findings":[]}`)}, nil
}
func (a *scopeAgent) Chat(context.Context, agent.ChatTask, agent.ChatObserver) (agent.ChatResult, error) {
	return agent.ChatResult{}, nil
}
func (a *scopeAgent) ResumeCommand(string, string) []string { return nil }

// contextAddon suggests acme/lib as context for a pull request in acme/app.
type contextAddon struct{}

func (contextAddon) ContextRepository(pulls []github.PullRequest) string {
	if len(pulls) == 1 && pulls[0].FullName() == "acme/app" {
		return "acme/lib"
	}
	return ""
}
func (contextAddon) Name() string                             { return "Context" }
func (contextAddon) AllTools() []tools.Tool                   { return nil }
func (contextAddon) CheckPulls([]addons.Pull) error           { return nil }
func (contextAddon) Tools([]github.PullRequest) []tools.Tool  { return nil }
func (contextAddon) Instructions([]github.PullRequest) string { return "" }
func (contextAddon) Ignored(github.PullRequest, string) bool  { return false }
func (contextAddon) Links(addons.PullDetails) []addons.Link   { return nil }

var testAddons = addons.Set{contextAddon{}}

func TestRepositoryScope(t *testing.T) {
	for _, tc := range []struct {
		repo, optional string
		optIn          bool
	}{
		{"acme/app", "acme/lib", false},
		{"acme/app", "acme/lib", true},
		{"acme/other", "", false},
	} {
		t.Run(fmt.Sprintf("%s/include=%t", tc.repo, tc.optIn), func(t *testing.T) {
			pr, err := github.ParsePullRequest("https://github.com/" + tc.repo + "/pull/42")
			if err != nil {
				t.Fatal(err)
			}
			sha, other := strings.Repeat("a", 40), strings.Repeat("b", 40)
			previewing := true
			metadata := "/repos/" + tc.repo + "/pulls/42"
			gh := github.NewClient("", fixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
				path := req.URL.Path
				diff := req.Header.Get("Accept") == "application/vnd.github.diff"
				if previewing && (path != metadata || diff) {
					t.Fatalf("preview read code: %s", path)
				}
				switch {
				case path == metadata && !diff:
					data := fmt.Sprintf(`{"base":{"sha":"%s","ref":"19.0","repo":{"full_name":"%s"}},"head":{"sha":"%s","ref":"feature","repo":{"full_name":"%s"}}}`, other, tc.repo, sha, tc.repo)
					return fixture.Response(200, strings.NewReader(data)), nil
				case path == metadata:
					return fixture.Response(200, strings.NewReader("diff --git a/a b/a\n")), nil
				case path == "/repos/"+tc.repo+"/git/commits/"+sha:
					return fixture.Response(200, strings.NewReader("{}")), nil
				case tc.optIn && path == "/repos/"+tc.optional+"/commits/19.0":
					return fixture.Response(200, strings.NewReader(`{"sha":"`+other+`"}`)), nil
				case path == "/repos/"+tc.repo+"/tarball/"+sha, tc.optIn && path == "/repos/"+tc.optional+"/tarball/"+other:
					return fixture.Response(200, bytes.NewReader(fixture.Archive(t, "root/a", "content"))), nil
				default:
					t.Fatalf("unexpected GitHub request %s", path)
					return nil, nil
				}
			}))
			preview, err := PreviewPulls(t.Context(), gh, testAddons, pr.URL(), "")
			if err != nil || preview.ContextRepository != tc.optional || len(preview.Pulls) != 1 {
				t.Fatalf("preview: %+v, %v", preview, err)
			}
			previewing = false
			a := &scopeAgent{}
			cache := archivecache.New(filepath.Join(t.TempDir(), "cache"), archivecache.DefaultLimit)
			launcher := &tools.Launcher{Executable: "/bin/obvizard", Registry: func([]github.PullRequest) []tools.Tool { return tools.Generic() }}
			rv := Reviewer{GitHub: gh, Code: Archives{Writer: archive.Writer{Source: gh, Cache: cache}}, Agent: a, Addons: testAddons, Tools: launcher}
			result, err := rv.Run(t.Context(), Request{Pulls: []github.PullRequest{pr}, ApprovedPulls: preview.Pulls, IncludeContext: tc.optIn, Effort: EffortMedium}, &recorder{})
			if err != nil {
				t.Fatal(err)
			}
			count := 1
			if tc.optIn {
				count = 2
			}
			if len(result.Report.Sources) != count || len(cache.Summary().Sources) != count {
				t.Fatalf("sources: %+v, cache: %+v", result.Report.Sources, cache.Summary())
			}
			otherRepo := "lib"
			if strings.Contains(a.task.Input, `"repository":"`+otherRepo+`"`) != tc.optIn || strings.Contains(string(a.task.Schema), `"`+otherRepo+`"`) != tc.optIn {
				t.Fatalf("wrong assistant scope: %s", a.task.Input)
			}
			if u := result.Report.Usage; u == nil || !u.Tools || u.History || u.Citations != nil {
				t.Fatalf("usage = %+v", u)
			}
			// The tools read the same code as the assistant.
			if a.task.Tools == nil || !strings.Contains(a.task.Input, "Obvizard's read-only tools are available: base_file, blame") ||
				len(a.manifest.Sources) != count || a.manifest.Sources[0].PullURL != pr.URL() || a.manifest.Sources[0].BaseSHA == "" {
				t.Fatalf("tools = %+v, manifest = %+v, input = %s", a.task.Tools, a.manifest, a.task.Input)
			}
			if _, err := os.Stat(a.task.Dir); !os.IsNotExist(err) {
				t.Fatal("temporary review folder still exists")
			}
		})
	}
}

func TestChangedScopeStopsBeforeDiff(t *testing.T) {
	pr, _ := github.ParsePullRequest("https://github.com/acme/app/pull/42")
	sha := strings.Repeat("a", 40)
	gh := github.NewClient("", fixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/repos/acme/app/pulls/42" || req.Header.Get("Accept") == "application/vnd.github.diff" {
			t.Fatal("read beyond metadata")
		}
		data := fmt.Sprintf(`{"base":{"sha":"%s","ref":"main","repo":{"full_name":"acme/app"}},"head":{"sha":"%s","repo":{"full_name":"acme-dev/app"}}}`, sha, sha)
		return fixture.Response(200, strings.NewReader(data)), nil
	}))
	preview, err := PreviewPulls(t.Context(), gh, testAddons, pr.URL(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*PullScope){
		func(p *PullScope) { p.Branch = "old" },
		func(p *PullScope) { p.HeadBranch = "old" },
		func(p *PullScope) { p.HeadRepository = "other/app" },
		func(p *PullScope) { p.HeadSHA = strings.Repeat("b", 40) },
	} {
		previous := preview.Pulls[0]
		change(&previous)
		_, err := (Reviewer{GitHub: gh, Addons: testAddons}).Run(t.Context(), Request{Pulls: []github.PullRequest{pr}, ApprovedPulls: []PullScope{previous}, IncludeContext: true}, &recorder{})
		if !errors.Is(err, errScopeChanged) {
			t.Fatalf("expected changed scope, got %v", err)
		}
	}
}

func TestScopeKeepsTheTitleToNameTheCheck(t *testing.T) {
	pr, err := github.ParsePullRequest("https://github.com/acme/app/pull/7")
	if err != nil {
		t.Fatal(err)
	}
	if scope := scopeOf(pr, github.PullMetadata{Title: "Use live shipping rates"}); scope.Title != "Use live shipping rates" {
		t.Errorf("scope = %+v", scope)
	}
}

// linkingAddon records what it is given to link a pull request.
type linkingAddon struct {
	contextAddon
	got *addons.PullDetails
}

func (a linkingAddon) Links(pull addons.PullDetails) []addons.Link {
	*a.got = pull
	return []addons.Link{{Label: "Build", URL: "https://ci.example.com/" + pull.HeadBranch}}
}

func TestPullLinksNeedNoCheck(t *testing.T) {
	sha := strings.Repeat("c", 40)
	var read []string
	gh := github.NewClient("", fixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		read = append(read, req.URL.Path)
		switch req.URL.Path {
		case "/repos/acme/app/pulls/42":
			data := fmt.Sprintf(`{"body":"Fixes it.","base":{"sha":"%s","ref":"main","repo":{"full_name":"acme/app"}},"head":{"sha":"%s","ref":"main-fix-x","label":"acme:main-fix-x","repo":{"full_name":"acme/app"}}}`, sha, sha)
			return fixture.Response(200, strings.NewReader(data)), nil
		case "/repos/acme/app/git/commits/" + sha:
			return fixture.Response(200, strings.NewReader(fmt.Sprintf(`{"sha":"%s","message":"[FIX] app: x\n\ntask-1234567"}`, sha))), nil
		}
		t.Fatalf("read %s", req.URL.Path)
		return nil, nil
	}))
	var got addons.PullDetails
	links, err := PullLinks(t.Context(), gh, addons.Set{linkingAddon{got: &got}}, "https://github.com/acme/app/pull/42")
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || links[0].URL != "https://ci.example.com/main-fix-x" {
		t.Fatalf("links = %+v", links)
	}
	if got.PR.Number != "42" || got.HeadBranch != "main-fix-x" || got.HeadLabel != "acme:main-fix-x" || got.Description != "Fixes it." || !strings.Contains(got.CommitMessage, "task-1234567") {
		t.Fatalf("the addon was given %+v", got)
	}
	if len(read) != 2 {
		t.Fatalf("read %v, want the pull request and its head commit only", read)
	}
	if links, err := PullLinks(t.Context(), gh, testAddons, "https://github.com/acme/app/pull/42"); err != nil || links == nil || len(links) != 0 {
		t.Fatalf("without links: %v, %v; want an empty list", links, err)
	}
	if _, err := PullLinks(t.Context(), gh, testAddons, "not a pull request"); err == nil {
		t.Fatal("a bad link should fail")
	}
}
