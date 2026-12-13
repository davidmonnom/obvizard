package codex

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"obvizard/internal/agent"
)

type recorder struct{ activity []string }

func (r *recorder) Activity(message string) { r.activity = append(r.activity, message) }
func (r *recorder) Usage(agent.Usage)       {}

func TestDescribeCommand(t *testing.T) {
	for command, want := range map[string]string{
		`/bin/zsh -lc "sed -n '1,80p' app/lib/a.py"`: "Read · app/lib/a.py",
		`bash -lc 'cat /job/app/b.py | head -n 5'`:   "Read · app/b.py",
		`bash -lc "rg -n \"def foo\" app"`:           "Search sources · -n def foo app",
		`bash -lc 'python3 script.py'`:               "Command · python3 script.py",
		`cat /etc/passwd`:                            "Read",
	} {
		if got := describeCommand(command, "/job"); got != want {
			t.Errorf("%s: got %q, want %q", command, got, want)
		}
	}
}

func TestArgumentsKeepCodexReadOnly(t *testing.T) {
	args := arguments(agent.Task{Dir: "/job", Effort: "high"}, "/s/schema.json", "/s/answer.json")
	for _, want := range []string{"--sandbox", "read-only", "--ignore-user-config", "--ignore-rules", "--ephemeral",
		"features.computer_use=false", "features.hooks=false", `web_search="disabled"`, `model_reasoning_effort="high"`, "project_doc_max_bytes=0"} {
		if !slices.Contains(args, want) {
			t.Errorf("missing %s in %v", want, args)
		}
	}
	if slices.Contains(args, "--dangerously-bypass-approvals-and-sandbox") || args[len(args)-1] != "-" {
		t.Fatalf("unexpected arguments: %v", args)
	}
}

// fakeCodex writes a script that answers like codex exec --json.
func fakeCodex(t *testing.T, script string) Codex {
	t.Helper()
	path := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nset -eu\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	return New(path)
}

func TestRunReadsTheStructuredAnswer(t *testing.T) {
	dir := t.TempDir()
	prompt := filepath.Join(dir, "prompt.md")
	if err := os.WriteFile(prompt, []byte("Operator rule."), 0o400); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENAI_API_KEY", "secret")
	c := fakeCodex(t, `
[ -z "${OPENAI_API_KEY-}" ]
input=$(/bin/cat)
case "$input" in *'read-only sandbox'*'Operator rule.'*'Review this'*) ;; *) exit 10;; esac
out=""
while [ "$#" -gt 0 ]; do [ "$1" = --output-last-message ] && out="$2"; shift; done
/bin/cat <<'JSON'
{"type":"thread.started","thread_id":"t"}
{"type":"item.started","item":{"id":"1","type":"command_execution","command":"bash -lc 'cat app/a.py'","status":"in_progress"}}
{"type":"item.completed","item":{"id":"2","type":"reasoning","text":"private"}}
{"type":"item.completed","item":{"id":"3","type":"agent_message","text":"{\"from\":\"stream\"}"}}
{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}
JSON
printf '{"from":"file"}' > "$out"
`)
	observer := &recorder{}
	answer, err := c.Run(context.Background(), agent.Task{Dir: dir, PromptPath: prompt, Schema: []byte(`{}`), Effort: "low", Input: "Review this"}, observer)
	if err != nil {
		t.Fatal(err)
	}
	if string(answer) != `{"from":"file"}` {
		t.Fatalf("unexpected answer: %s", answer)
	}
	if strings.Join(observer.activity, "|") != "Codex session started · inspecting sources|Read · app/a.py" {
		t.Fatalf("unexpected activity: %q", observer.activity)
	}
}

func TestRunReportsAFailedTurn(t *testing.T) {
	dir := t.TempDir()
	prompt := filepath.Join(dir, "prompt.md")
	_ = os.WriteFile(prompt, []byte("x"), 0o400)
	c := fakeCodex(t, `/bin/cat >/dev/null
echo '{"type":"turn.failed","error":{"message":"You have hit your usage limit"}}'
exit 1
`)
	_, err := c.Run(context.Background(), agent.Task{Dir: dir, PromptPath: prompt, Schema: []byte(`{}`)}, &recorder{})
	if err == nil || !strings.Contains(err.Error(), "usage limit") {
		t.Fatalf("unexpected error: %v", err)
	}
}
