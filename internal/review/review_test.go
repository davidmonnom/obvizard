package review

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"obvizard/internal/agent"
	"obvizard/internal/archive"
	"obvizard/internal/claude"
	"obvizard/internal/fixture"
	"obvizard/internal/github"
)

// recorder keeps the progress of a check.
type recorder struct {
	events []string
	usage  agent.Usage
}

func (r *recorder) Progress(stage Stage, message string) {
	r.events = append(r.events, string(stage)+": "+message)
}
func (r *recorder) Usage(usage agent.Usage) { r.usage = usage }

func reviewer(gh *github.Client, command claude.Command) Reviewer {
	return Reviewer{GitHub: gh, Code: Archives{Writer: archive.Writer{Source: gh}}, Agent: claude.New("claude", command)}
}

func TestReviewPairReadsBothHeadsAndChecksFindingAnchors(t *testing.T) {
	app, _ := github.ParsePullRequest("https://github.com/acme/app/pull/42")
	plugins, _ := github.ParsePullRequest("https://github.com/acme/plugins/pull/7")
	appSHA := strings.Repeat("a", 40)
	pluginsSHA := strings.Repeat("b", 40)
	gh := github.NewClient("fixture-token", fixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.Body != nil {
			t.Fatalf("unexpected outbound request: %s %s", req.Method, req.URL)
		}
		if req.URL.Host == "codeload.github.com" {
			if req.Header.Get("Authorization") != "" {
				t.Fatal("credential forwarded to the archive host")
			}
			archive := fixture.Archive(t, "repo-at-head/module.py", strings.TrimPrefix(req.URL.Path, "/")+"\nunchanged context\n")
			return fixture.Response(200, bytes.NewReader(archive)), nil
		}
		if req.URL.Host != "api.github.com" || req.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Fatalf("invalid API request setup: %s", req.URL)
		}

		switch req.URL.Path {
		case "/repos/acme/app/git/commits/" + appSHA:
			return fixture.Response(200, strings.NewReader(fmt.Sprintf(`{"sha":"%s","message":"App fixture: preserve order state"}`, appSHA))), nil
		case "/repos/acme/plugins/git/commits/" + pluginsSHA:
			return fixture.Response(200, strings.NewReader(fmt.Sprintf(`{"sha":"%s","message":"Plugins fixture: cover invoice settlement"}`, pluginsSHA))), nil
		case "/repos/acme/app/pulls/42", "/repos/acme/plugins/pulls/7":
			repo, sha := "app", appSHA
			if req.URL.Path == "/repos/acme/plugins/pulls/7" {
				repo, sha = "plugins", pluginsSHA
			}
			if req.Header.Get("Accept") == "application/vnd.github.diff" {
				diff := fmt.Sprintf("diff --git a/module.py b/module.py\n--- a/module.py\n+++ b/module.py\n@@ -1 +1 @@\n-old\n+%s\n", sha)
				return fixture.Response(200, strings.NewReader(diff)), nil
			}
			metadata := fmt.Sprintf(`{"base":{"sha":"%s","ref":"19.0","repo":{"full_name":"acme/%s"}},"head":{"sha":"%s","repo":{"full_name":"acme-dev/%s"}}}`,
				strings.Repeat("f", 40), repo, sha, repo)
			return fixture.Response(200, strings.NewReader(metadata)), nil
		case "/repos/acme-dev/app/tarball/" + appSHA, "/repos/acme-dev/plugins/tarball/" + pluginsSHA:
			resp := fixture.Response(302, strings.NewReader(""))
			resp.Header.Set("Location", "https://codeload.github.com/"+filepath.Base(req.URL.Path))
			return resp, nil
		default:
			t.Fatalf("unexpected GitHub route: %s", req.URL.Path)
			return nil, nil
		}
	}))

	dir := t.TempDir()
	fakeClaude := filepath.Join(dir, "claude")
	script := fmt.Sprintf(`#!/bin/sh
set -eu
[ -z "${GH_TOKEN-}${GITHUB_TOKEN-}${ANTHROPIC_API_KEY-}" ]
[ "$(/usr/bin/head -n 1 app/module.py)" = "%s" ]
[ "$(/usr/bin/head -n 1 plugins/module.py)" = "%s" ]
[ -s app.diff ] && [ -s plugins.diff ]
while [ "$#" -gt 0 ] && [ "$1" != --effort ]; do shift; done
[ "$#" -ge 2 ] && [ "$2" = medium ]
while [ "$#" -gt 0 ] && [ "$1" != --append-system-prompt-file ]; do shift; done
[ "$#" -ge 2 ]
/usr/bin/grep -q -F 'Règle synthétique Obvizard.' "$2"
/usr/bin/grep -q -F 'Réponds uniquement en français.' "$2"
input=$(/bin/cat)
case "$2" in
*/citation-prompt.md)
  case "$input" in *'"id":3'*'"id":4'*) ;; *) exit 20;; esac
  case "$input" in *'"id":1'*|*'"id":2'*|*'App fixture: preserve order state'*) exit 21;; esac
  /bin/cat <<'JSON'
{"type":"result","structured_output":{"corrections":[{"id":3,"pullRequest":"%s","repository":"app","path":"module.py","line":1,"evidence":"%s"}]}}
JSON
  exit 0;;
esac
case "$(/usr/bin/tail -n 1 "$2")" in 'Obvizard output requirement: write the summary and every finding title, scenario, and impact in English,'*) ;; *) exit 15;; esac
case "$input" in *instructions.md*) exit 12;; esac
/usr/bin/grep -q -F -- '- skills/rounding/SKILL.md · rounding: Money is rounded once.' "$2" || exit 16
/usr/bin/grep -q -F 'Round at the end.' skills/rounding/SKILL.md || exit 17
[ ! -e skills/rounding/check.sh ] || exit 18
case "$input" in *'App fixture: preserve order state'*) ;; *) exit 13;; esac
case "$input" in *'Plugins fixture: cover invoice settlement'*) ;; *) exit 14;; esac
/bin/cat <<'JSON'
{"type":"system","subtype":"init"}
{"type":"rate_limit_event","rate_limit_info":{"rateLimitType":"five_hour","status":"allowed","unifiedWindows":{"five_hour":{"utilization":0.24,"resetsAt":1796803200,"status":"allowed"},"seven_day":{"utilization":0,"resetsAt":1797110000,"status":"allowed"}}}}
{"type":"assistant","message":{"content":[{"type":"text","text":"ne pas publier ce texte"},{"type":"tool_use","name":"Read","input":{"file_path":"plugins/module.py"}}]}}
{"type":"result","structured_output":{"summary":"Pair reviewed.","complete":false,"coverageGaps":["Could not confirm the Plugins fixture setup."],"findings":[{"pullRequest":"%s","repository":"plugins","kind":"regression","severity":"high","path":"module.py","line":779,"evidence":"%s","title":"Error","scenario":"Call","impact":"Failure","suggestedComment":"Keep the old value here."},{"pullRequest":"%s","repository":"app","kind":"test","severity":"medium","path":"module.py","line":2,"evidence":"unchanged context","title":"Outside diff","scenario":"Call","impact":"Coverage lost"},{"pullRequest":"%s","repository":"app","kind":"observation","severity":"low","path":"module.py","line":3,"evidence":"wrong evidence","title":"Corrected on retry","scenario":"Call","impact":"Failure"},{"pullRequest":"%s","repository":"app","kind":"observation","severity":"low","path":"module.py","line":4,"evidence":"no such line","title":"Unverified","scenario":"Call","impact":"Failure"}]}}
JSON
`, appSHA, pluginsSHA, app.URL(), appSHA, plugins.URL(), pluginsSHA, plugins.URL(), app.URL(), app.URL())
	if err := os.WriteFile(fakeClaude, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GH_TOKEN", "local-test-secret")
	t.Setenv("ANTHROPIC_API_KEY", "local-test-secret")
	instructions := Instructions{Name: "agend.md", Content: []byte("Règle synthétique Obvizard.\nRéponds uniquement en français.\n")}
	skillsRoot := filepath.Join(t.TempDir(), "team-skills")
	if err := os.MkdirAll(filepath.Join(skillsRoot, "rounding"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"SKILL.md": "---\nname: rounding\ndescription: Money is rounded once.\n---\nRound at the end.\n",
		"check.sh": "#!/bin/sh\nexit 1\n",
	} {
		if err := os.WriteFile(filepath.Join(skillsRoot, "rounding", name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	skills, err := LoadSkills(skillsRoot)
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	command := func(ctx context.Context, _ []string, args ...string) *exec.Cmd {
		calls++
		cmd := exec.CommandContext(ctx, fakeClaude, args...)
		cmd.Env = claude.Environment()
		return cmd
	}
	observer := &recorder{}
	preview, err := PreviewPulls(t.Context(), gh, nil, app.URL(), plugins.URL())
	if err != nil || len(preview.Pulls) != 2 || preview.ContextRepository != "" || preview.Pulls[0].HeadRepository != "acme-dev/app" {
		t.Fatalf("unexpected preview: %+v %v", preview, err)
	}
	result, err := reviewer(gh, command).Run(context.Background(),
		Request{Pulls: []github.PullRequest{app, plugins}, ApprovedPulls: preview.Pulls, Instructions: instructions, Skills: skills, Effort: EffortMedium}, observer)
	report := result.Report
	events, usage := observer.events, observer.usage
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(events, "\n"), "assistant: Read · plugins/module.py") ||
		!strings.Contains(strings.Join(events, "\n"), "Instructions loaded · agend.md · SHA-256 ") ||
		!strings.Contains(strings.Join(events, "\n"), "Skills loaded · team-skills · all 1 skill · SHA-256 ") ||
		strings.Contains(strings.Join(events, "\n"), "Règle synthétique Obvizard.") ||
		strings.Contains(strings.Join(events, "\n"), "ne pas publier") ||
		!strings.HasPrefix(events[len(events)-1], "report:") {
		t.Fatalf("unexpected progress: %v", events)
	}
	if len(report.Sources) != 2 || report.Sources[0].SHA != appSHA || report.Sources[1].SHA != pluginsSHA ||
		report.Complete || report.Omitted != 1 || len(report.Findings) != 3 || report.Findings[0].PullRequest != plugins.URL() {
		t.Fatalf("unexpected report: %+v", report)
	}
	if calls != 2 || !report.Findings[0].InDiff || report.Findings[0].Line != 1 || report.Findings[1].InDiff ||
		report.Findings[1].Repository != "app" || report.Findings[1].Kind != "test" ||
		report.Findings[2].Title != "Corrected on retry" || report.Findings[2].Line != 1 {
		t.Fatalf("unexpected finding references: %+v", report.Findings)
	}
	// Each verified finding opens its own line on GitHub: among the changes
	// when the pull request adds it, otherwise in the file at the commit read.
	if got, want := report.Findings[0].URL, fmt.Sprintf("%s/files#diff-%xR1", plugins.URL(), sha256.Sum256([]byte("module.py"))); got != want {
		t.Fatalf("link to a changed line = %q, want %q", got, want)
	}
	if got, want := report.Findings[1].URL, "https://github.com/"+app.FullName()+"/blob/"+appSHA+"/module.py#L2"; got != want {
		t.Fatalf("link to a line outside the diff = %q, want %q", got, want)
	}
	if report.Findings[0].SuggestedComment != "Keep the old value here." || report.Findings[1].SuggestedComment != "" {
		t.Fatalf("suggested comments: %q, %q", report.Findings[0].SuggestedComment, report.Findings[1].SuggestedComment)
	}
	if len(report.CoverageGaps) != 1 || report.CoverageGaps[0] != "Could not confirm the Plugins fixture setup." ||
		len(report.Omissions) != 1 || report.Omissions[0] != (Omission{
		Repository: "app", Path: "module.py", Line: 4, Reason: "The cited line does not exist in the reviewed commit.",
	}) {
		t.Fatalf("unexpected partial review details: %v, %v", report.CoverageGaps, report.Omissions)
	}
	if excerpt := report.Findings[0].Excerpt; len(excerpt) != 2 || excerpt[0].Kind != "removed" || excerpt[0].Text != "old" || excerpt[1].Kind != "added" || excerpt[1].Text != pluginsSHA {
		t.Fatalf("unexpected diff excerpt: %+v", excerpt)
	}
	if excerpt := report.Findings[1].Excerpt; len(excerpt) != 2 || excerpt[1].Line != 2 || excerpt[1].Kind != "context" || excerpt[1].Text != "unchanged context" {
		t.Fatalf("unexpected folder excerpt: %+v", excerpt)
	}
	if report.Language != "en" {
		t.Fatalf("unexpected report language: %q", report.Language)
	}
	// What the assistant wrote while it worked is kept with the report, to
	// be shown on demand, and never goes into the progress messages.
	if report.Raw != "ne pas publier ce texte" || report.WithoutRaw().Raw != "" || report.WithoutRaw().Summary != report.Summary {
		t.Fatalf("unexpected raw result: %q", report.Raw)
	}
	if report.Instructions == nil || report.Instructions.Name != instructions.Name || len(report.Instructions.SHA256) != 64 {
		t.Fatalf("unexpected instructions provenance: %+v", report.Instructions)
	}
	if report.Skills == nil || report.Skills.Name != "team-skills" || report.Skills.Count != 1 || len(report.Skills.SHA256) != 64 {
		t.Fatalf("unexpected skills provenance: %+v", report.Skills)
	}
	if usage.FiveHour == nil || usage.FiveHour.Percent == nil || *usage.FiveHour.Percent != 24 || usage.FiveHour.ResetsAt != 1796803200 ||
		usage.SevenDay == nil || usage.SevenDay.Percent == nil || *usage.SevenDay.Percent != 0 {
		t.Fatalf("unexpected usage: %+v", usage)
	}
}

func TestSinglePullRequestWithoutAddonHasNoContext(t *testing.T) {
	pr, _ := github.ParsePullRequest("https://github.com/acme/fluvy/pull/337")
	sha := strings.Repeat("a", 40)
	gh := github.NewClient("", fixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/repos/acme/fluvy/pulls/337":
			if req.Header.Get("Accept") == "application/vnd.github.diff" {
				return fixture.Response(200, strings.NewReader("diff --git a/app.py b/app.py\n--- a/app.py\n+++ b/app.py\n@@ -1 +1 @@\n-old\n+new\n")), nil
			}
			metadata := fmt.Sprintf(`{"title":"Fix login","base":{"sha":"%s","ref":"main","repo":{"full_name":"acme/fluvy"}},"head":{"sha":"%s","ref":"fix-login","repo":{"full_name":"acme/fluvy"}}}`, strings.Repeat("f", 40), sha)
			return fixture.Response(200, strings.NewReader(metadata)), nil
		case "/repos/acme/fluvy/git/commits/" + sha:
			return fixture.Response(200, strings.NewReader(`{"message":"Fix login"}`)), nil
		case "/repos/acme/fluvy/tarball/" + sha:
			return fixture.Response(200, bytes.NewReader(fixture.Archive(t, "fluvy-abc/app.py", "new\n"))), nil
		default:
			t.Fatalf("unexpected GitHub route: %s", req.URL.Path)
			return nil, nil
		}
	}))

	dir := t.TempDir()
	fakeClaude := filepath.Join(dir, "claude")
	script := fmt.Sprintf(`#!/bin/sh
set -eu
[ -s fluvy/app.py ] && [ -s fluvy.diff ]
case "$*" in *'"repository":{"enum":["fluvy"],"type":"string"}'*) ;; *) exit 30;; esac
input=$(/bin/cat)
case "$input" in 'The code is in fluvy/.'*) ;; *) exit 31;; esac
# Like Claude Code, save the transcript of a kept conversation, in the
# folder Obvizard prepared for it.
session=""
previous=""
for arg in "$@"; do
	[ "$previous" = "--session-id" ] && session="$arg"
	previous="$arg"
done
if [ -n "$session" ]; then
	for folder in "$CLAUDE_CONFIG_DIR"/projects/*/; do echo "{}" > "$folder$session.jsonl"; done
fi
/bin/cat <<'JSON'
{"type":"result","structured_output":{"summary":"Checked.","complete":true,"coverageGaps":[],"findings":[{"pullRequest":"%s","repository":"fluvy","kind":"regression","severity":"high","path":"app.py","line":1,"evidence":"new","title":"Login","scenario":"Sign in","impact":"Fails"}]}}
JSON
`, pr.URL())
	if err := os.WriteFile(fakeClaude, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	command := func(ctx context.Context, _ []string, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, fakeClaude, args...)
		cmd.Env = claude.Environment()
		return cmd
	}
	preview, err := PreviewPulls(t.Context(), gh, nil, pr.URL(), "")
	if err != nil || preview.ContextRepository != "" {
		t.Fatalf("unexpected preview: %+v %v", preview, err)
	}
	result, err := reviewer(gh, command).Run(context.Background(), Request{
		Pulls: []github.PullRequest{pr}, ApprovedPulls: preview.Pulls, Instructions: Instructions{Name: "rules.md", Content: []byte("Check carefully.\n")}, Effort: EffortMedium,
	}, &recorder{})
	if err != nil {
		t.Fatal(err)
	}
	report := result.Report
	// The assistant wrote nothing besides its structured answer: that is its result.
	if !strings.HasPrefix(report.Raw, "{\n  \"summary\": \"Checked.\"") || !strings.Contains(report.Raw, `"evidence": "new"`) {
		t.Fatalf("unexpected raw result: %q", report.Raw)
	}
	if len(report.Sources) != 1 || report.Sources[0].Repository != "fluvy" || report.Sources[0].Branch != "main" ||
		len(report.Findings) != 1 || !report.Findings[0].InDiff {
		t.Fatalf("unexpected report: %+v", report)
	}
	if result.Session.ID != "" {
		t.Fatalf("a temporary check kept its conversation: %+v", result.Session)
	}

	// A kept check reads the code in its own folder, keeps its conversation
	// there, and leaves only the small files behind.
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	kept := filepath.Join(t.TempDir(), "sessions", "c1")
	result, err = reviewer(gh, command).Run(context.Background(), Request{
		Pulls: []github.PullRequest{pr}, ApprovedPulls: preview.Pulls, Instructions: Instructions{Name: "rules.md", Content: []byte("Check carefully.\n")}, Effort: EffortMedium,
		Dir: kept,
	}, &recorder{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Session.ID == "" {
		t.Fatal("a kept check lost its conversation")
	}
	if want := []CodeFolder{{Folder: "fluvy", Remote: "acme/fluvy", Repository: "acme/fluvy", SHA: sha, Branch: "fix-login", PullURL: pr.URL(), Title: "Fix login", BaseSHA: strings.Repeat("f", 40), BaseBranch: "main"}}; !slices.Equal(result.Session.Folders, want) {
		t.Fatalf("folders = %+v", result.Session.Folders)
	}
	if _, err := os.Stat(filepath.Join(kept, "fluvy")); !os.IsNotExist(err) {
		t.Fatalf("the code stayed after the check: %v", err)
	}
	for _, name := range []string{"fluvy.diff", "review-prompt.md"} {
		if _, err := os.Stat(filepath.Join(kept, name)); err != nil {
			t.Fatalf("%s was not kept: %v", name, err)
		}
	}

	if err := Restore(t.Context(), Archives{Writer: archive.Writer{Source: gh}}, kept, result.Session.Folders, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(kept, "fluvy", "app.py")); err != nil || string(data) != "new\n" {
		t.Fatalf("restored code = %q, %v", data, err)
	}
	chatPrompt, err := WriteChatPrompt(kept)
	if data, _ := os.ReadFile(chatPrompt); err != nil || !strings.Contains(string(data), "Never answer in JSON") || !strings.Contains(string(data), "Check carefully.") {
		t.Fatalf("chat prompt = %q, %v", data, err)
	}
	if err := Prune(kept, result.Session.Folders); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(kept, "fluvy")); !os.IsNotExist(err) {
		t.Fatalf("the code stayed after pruning: %v", err)
	}

	// A check that fails leaves nothing behind.
	failed := filepath.Join(t.TempDir(), "failed")
	if _, err := reviewer(gh, func(ctx context.Context, _ []string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "/usr/bin/false")
	}).Run(context.Background(), Request{
		Pulls: []github.PullRequest{pr}, ApprovedPulls: preview.Pulls, Instructions: Instructions{Name: "rules.md"}, Effort: EffortMedium, Dir: failed,
	}, &recorder{}); err == nil {
		t.Fatal("the failing check succeeded")
	}
	if _, err := os.Stat(failed); !os.IsNotExist(err) {
		t.Fatalf("a failed check left its folder: %v", err)
	}
}

func TestRestoreRefusesFoldersOutsideTheCheck(t *testing.T) {
	dir := t.TempDir()
	for _, folder := range []string{"", "..", "../x", "a/b", "/etc"} {
		if err := Restore(t.Context(), Archives{Writer: archive.Writer{}}, dir, []CodeFolder{{Folder: folder}}, func(string) {}); err == nil {
			t.Errorf("folder %q was accepted", folder)
		}
	}
	if err := Restore(t.Context(), Archives{Writer: archive.Writer{}}, filepath.Join(dir, "gone"), nil, func(string) {}); err == nil {
		t.Error("a missing check folder was accepted")
	}
}

func TestSeedMessageCarriesTheReportAndTheConversation(t *testing.T) {
	message, err := SeedMessage(json.RawMessage(`{"summary": "Checked."}`), []Exchange{{Role: "user", Text: "Why?"}, {Role: "assistant", Text: "Because."}}, "And now?")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`{"summary":"Checked."}`, `[{"role":"user","text":"Why?"},{"role":"assistant","text":"Because."}]`} {
		if !strings.Contains(message, want) {
			t.Errorf("missing %s in %q", want, message)
		}
	}
	if !strings.HasSuffix(message, "\nAnd now?") {
		t.Fatalf("the new message isn't last: %q", message)
	}
}

func TestResolveFindingLineRequiresMatchingEvidence(t *testing.T) {
	const source = "changed code\n    repeated()\n    repeated()\nvery_long_distinctive_expression()\n"
	for _, tt := range []struct {
		name     string
		evidence string
		cited    int
		want     int
	}{
		{"correct line", "repeated()", 3, 3},
		{"unique matching line", "very_long_distinctive_expression", 779, 4},
		{"multiple possible lines", "repeated()", 1, 0},
		{"wrong evidence on an existing line", "nonexistent code", 1, 0},
		{"missing evidence", "", 1, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, reason := resolveLine(context.Background(), strings.NewReader(source), tt.cited, tt.evidence)
			if got != tt.want || (reason != "") != (tt.want == 0) {
				t.Fatalf("got line %d, reason %q, want line %d", got, reason, tt.want)
			}
		})
	}
}

func TestLoadInstructionsRejectsAnEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agend.md")
	if err := os.WriteFile(path, []byte("\ufeff\n \t"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadInstructions(path); err == nil {
		t.Fatal("an empty instruction file was accepted")
	}
}

func TestSchemasListOnlyTheCheckedRepositories(t *testing.T) {
	sources := []Source{{Repository: "fluvy"}, {Repository: "fluvy-api"}}
	schema, err := withRepositories(reviewSchema, reviewRepositoryPath, sources)
	if err != nil || !bytes.Contains(schema, []byte(`"repository":{"enum":["fluvy","fluvy-api"],"type":"string"}`)) {
		t.Fatalf("unexpected review schema: %s, %v", schema, err)
	}
	schema, err = withRepositories(citationSchema, citationRepositoryPath, sources[:1])
	if err != nil || !bytes.Contains(schema, []byte(`"repository":{"enum":["fluvy"],"type":"string"}`)) {
		t.Fatalf("unexpected citation schema: %s, %v", schema, err)
	}
	if folders := folderList(sources); folders != "The code is in fluvy/ and fluvy-api/." {
		t.Fatalf("unexpected folders: %s", folders)
	}
}

func TestParsePullsRequiresDifferentRepositories(t *testing.T) {
	if _, err := ParsePulls("https://github.com/acme/app/pull/1", "https://github.com/acme-dev/app/pull/2"); err == nil {
		t.Fatal("two pull requests from the same repository were accepted")
	}
	if pulls, err := ParsePulls("https://github.com/acme/app/pull/1", "https://github.com/acme/plugins/pull/2"); err != nil || len(pulls) != 2 {
		t.Fatalf("unexpected pulls: %v, %v", pulls, err)
	}
}

func TestParsePullsReadsSeveralRelatedPullRequests(t *testing.T) {
	pulls, err := ParsePulls("https://github.com/acme/app/pull/1",
		"https://github.com/acme/plugins/pull/2 https://github.com/acme/themes/pull/3")
	if err != nil || len(pulls) != 3 || pulls[2].Repo != "themes" {
		t.Fatalf("unexpected pulls: %v, %v", pulls, err)
	}
	if _, err := ParsePulls("https://github.com/acme/app/pull/1",
		"https://github.com/acme/plugins/pull/2 https://github.com/other/plugins/pull/3"); err == nil {
		t.Error("two related pull requests from repositories with the same name were accepted")
	}
	if _, err := ParsePulls("https://github.com/acme/a/pull/1",
		"https://github.com/acme/b/pull/1 https://github.com/acme/c/pull/1 https://github.com/acme/d/pull/1 https://github.com/acme/e/pull/1 https://github.com/acme/f/pull/1"); err == nil {
		t.Errorf("more than %d pull requests were accepted", MaxPulls)
	}
	if _, err := ParsePulls("https://github.com/acme/app/pull/1", "https://github.com/acme/plugins/pull/2 not-a-link"); err == nil {
		t.Error("an invalid related link was accepted")
	}
}

func TestALargeOrThoroughCheckGetsMoreTurns(t *testing.T) {
	for _, tc := range []struct {
		effort Effort
		lines  int
		want   int
	}{
		{EffortLow, 0, 56},
		{EffortLow, 399, 56},
		{EffortMedium, 800, 86},
		{EffortHigh, 0, 112},
		{EffortHigh, 26000, 176},
		// The size never adds more than sizeMaxTurns.
		{EffortLow, 1_000_000, 120},
	} {
		if got := reviewTurns(tc.effort, tc.lines); got != tc.want {
			t.Errorf("%s, %d lines: %d turns, want %d", tc.effort, tc.lines, got, tc.want)
		}
	}
	r := run{diffs: map[string]diff{
		"app":     newDiff([]byte("diff --git a/a.py b/a.py\n--- a/a.py\n+++ b/a.py\n@@ -1 +1,2 @@\n-old\n+new\n+more\n")),
		"plugins": newDiff([]byte("diff --git a/b.py b/b.py\n--- a/b.py\n+++ b/b.py\n@@ -1 +1 @@\n-old\n+new\n")),
	}}
	if got := r.addedLines(); got != 3 {
		t.Fatalf("added lines = %d", got)
	}
}

func TestSuggestedCommentIsReadyToPasteOrLeftOut(t *testing.T) {
	base := Finding{Kind: "regression", Severity: "high", Title: "T", Scenario: "S", Impact: "I"}
	for comment, want := range map[string]string{
		"  Keep the old value.\n":                    "Keep the old value.",
		strings.Repeat("é", suggestedCommentLimit):   strings.Repeat("é", suggestedCommentLimit),
		strings.Repeat("é", suggestedCommentLimit+1): "",
		"": "",
	} {
		finding := base
		finding.SuggestedComment = comment
		if reason := validateFields(&finding); reason != "" {
			t.Fatalf("a long comment should not reject the finding: %s", reason)
		}
		if finding.SuggestedComment != want {
			t.Errorf("comment of %d characters kept as %d", len([]rune(comment)), len([]rune(finding.SuggestedComment)))
		}
	}
}
