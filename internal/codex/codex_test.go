package codex

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"obvizard/internal/agent"
)

type recorder struct {
	activity []string
	text     strings.Builder
}

func (r *recorder) Activity(message string) { r.activity = append(r.activity, message) }
func (r *recorder) Usage(agent.Usage)       {}
func (r *recorder) Text(delta string)       { r.text.WriteString(delta) }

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
	result, err := c.Run(context.Background(), agent.Task{Dir: dir, PromptPath: prompt, Schema: []byte(`{}`), Effort: "low", Input: "Review this"}, observer)
	if err != nil {
		t.Fatal(err)
	}
	if string(result.Output) != `{"from":"file"}` || result.Session != "" {
		t.Fatalf("unexpected result: %s, session %q", result.Output, result.Session)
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

func TestArgumentsKeepOnlyTheReviewSession(t *testing.T) {
	kept := arguments(agent.Task{Dir: "/job", Effort: "high", Persist: true}, "/s/schema.json", "/s/answer.json")
	if slices.Contains(kept, "--ephemeral") {
		t.Fatalf("a kept review is ephemeral: %v", kept)
	}
	resumed := chatArguments(agent.ChatTask{Dir: "/job", Effort: "low", Session: "019a-thread"})
	resume := slices.Index(resumed, "resume")
	if resume < 0 || resumed[resume+1] != "019a-thread" || resumed[len(resumed)-1] != "-" || slices.Contains(resumed, "--ephemeral") {
		t.Fatalf("unexpected resume arguments: %v", resumed)
	}
	// Codex reads its sandbox and folder only before the subcommand.
	for _, flag := range []string{"--sandbox", "--cd", "-c", "--json"} {
		if i := slices.Index(resumed, flag); i < 0 || i > resume {
			t.Errorf("%s must come before resume in %v", flag, resumed)
		}
	}
	if started := chatArguments(agent.ChatTask{Dir: "/job"}); slices.Contains(started, "resume") {
		t.Fatalf("a new conversation resumed: %v", started)
	}
}

func TestChatContinuesTheThreadAndStreamsMessages(t *testing.T) {
	dir := t.TempDir()
	prompt := filepath.Join(dir, "chat.md")
	if err := os.WriteFile(prompt, []byte("Chat rules."), 0o400); err != nil {
		t.Fatal(err)
	}
	c := fakeCodex(t, `
input=$(/bin/cat)
case " $* " in
*" resume thread-1 - "*) case "$input" in *'Markdown prose'*'Why?'*) ;; *) exit 10;; esac ;;
*) case "$input" in *'Chat rules.'*'Why?'*) ;; *) exit 11;; esac ;;
esac
/bin/cat <<'JSON'
{"type":"thread.started","thread_id":"thread-1"}
{"type":"item.started","item":{"id":"1","type":"command_execution","command":"bash -lc 'cat app/a.py'"}}
{"type":"item.completed","item":{"id":"2","type":"agent_message","text":"Checking."}}
{"type":"item.completed","item":{"id":"3","type":"agent_message","text":"It holds."}}
{"type":"turn.completed"}
JSON
`)
	for _, session := range []string{"", "thread-1"} {
		observer := &recorder{}
		result, err := c.Chat(t.Context(), agent.ChatTask{Dir: dir, PromptPath: prompt, Session: session, Message: "Why?"}, observer)
		if err != nil || result.Session != "thread-1" || result.Text != "Checking.\n\nIt holds." || observer.text.String() != result.Text {
			t.Fatalf("session %q: %+v, %v, streamed %q", session, result, err, observer.text.String())
		}
	}
}

func TestChatReportsAMissingThread(t *testing.T) {
	c := fakeCodex(t, `/bin/cat >/dev/null
echo 'Error: thread/resume failed: no rollout found for thread id 0199' >&2
exit 1
`)
	if _, err := c.Chat(t.Context(), agent.ChatTask{Dir: t.TempDir(), Session: "0199"}, &recorder{}); !errors.Is(err, agent.ErrSessionNotFound) {
		t.Fatalf("unexpected error: %v", err)
	}
	if !sessionMissing("No saved session found with ID x") || sessionMissing("bash: rg: command not found") {
		t.Fatal("sessionMissing misread the output")
	}
}

func TestResumeCommandKeepsCodexReadOnlyAtTheEffort(t *testing.T) {
	got := New("/opt/codex").ResumeCommand("thread-1", "medium")
	want := []string{"/opt/codex", "resume", "thread-1", "--sandbox", "read-only", "-c", `model_reasoning_effort="medium"`}
	if !slices.Equal(got, want) {
		t.Fatalf("command = %q", got)
	}
}

func TestToolRulesAndActivity(t *testing.T) {
	tools := &agent.Tools{Call: []string{"/opt/obvizard", "--obvizard-tools", "call", "/tmp/it's here"}, Catalog: "- changed_files: Lists files.\n"}
	rules := toolRules(tools)
	if !strings.Contains(rules, `'/opt/obvizard' '--obvizard-tools' 'call' '/tmp/it'\''s here' <tool>`) || !strings.Contains(rules, "- changed_files") {
		t.Errorf("rules:\n%s", rules)
	}
	if toolRules(nil) != "" {
		t.Error("rules without tools")
	}
	command := `/bin/zsh -lc "'/opt/obvizard' '--obvizard-tools' 'call' '/tmp/c' odoo_model '{\"model\":\"sale.order\"}'"`
	if got := describeCommand(command, "/tmp/c"); got != "Search sources · odoo_model sale.order" {
		t.Errorf("activity = %q", got)
	}
}

func TestReadStreamAddsUpWhatCodexUsed(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"thread.started","thread_id":"t"}`,
		`{"type":"item.started","item":{"type":"command_execution","command":"bash -lc 'rg total'"}}`,
		`{"type":"item.started","item":{"type":"command_execution","command":"bash -lc \"'/opt/obvizard' '--obvizard-tools' 'call' '/c' changed_files '{}'\""}}`,
		`{"type":"turn.completed","usage":{"input_tokens":5000,"cached_input_tokens":4000,"output_tokens":300}}`,
	}, "\n")
	result, err := readStream(strings.NewReader(stream), "/c", &recorder{})
	if err != nil {
		t.Fatal(err)
	}
	want := agent.Consumption{InputTokens: 5000, CachedInputTokens: 4000, OutputTokens: 300, ToolCalls: 2, ObvizardToolCalls: 1}
	if result.consumption != want {
		t.Fatalf("consumption = %+v, want %+v", result.consumption, want)
	}
}

func TestProseLeavesOutTheStructuredAnswer(t *testing.T) {
	for _, tc := range []struct {
		messages []string
		want     string
	}{
		{[]string{"Reading the diff.", "The tax mapping changed.", `{"summary":"S"}`}, "Reading the diff.\n\nThe tax mapping changed."},
		{[]string{`{"summary":"S"}`}, ""},
		{[]string{"Only words."}, "Only words."},
		{nil, ""},
	} {
		if got := prose(tc.messages); got != tc.want {
			t.Errorf("prose(%q) = %q", tc.messages, got)
		}
	}
}

func TestReviewIsWhatCodexWroteAfterItsLastCommand(t *testing.T) {
	var result streamResult
	event := func(kind, item, field, value string) streamEvent {
		line, _ := json.Marshal(map[string]any{"type": kind, "item": map[string]string{"type": item, field: value}})
		var decoded streamEvent
		if err := json.Unmarshal(line, &decoded); err != nil {
			t.Fatal(err)
		}
		return decoded
	}
	message := func(text string) streamEvent { return event("item.completed", "agent_message", "text", text) }
	command := event("item.started", "command_execution", "command", "rg tax")
	for _, event := range []streamEvent{message("Reading the diff."), command, message("I found no crashes."), message(`{"summary":"S"}`)} {
		handle(event, t.TempDir(), &recorder{}, &result)
	}
	if got := review(result); got != "I found no crashes." {
		t.Fatalf("review = %q", got)
	}
	// Nothing written after the last command: the notes are all there is.
	result = streamResult{}
	for _, event := range []streamEvent{message("Reading the diff."), command, message(`{"summary":"S"}`)} {
		handle(event, t.TempDir(), &recorder{}, &result)
	}
	if got := review(result); got != "Reading the diff." {
		t.Fatalf("review without a conclusion = %q", got)
	}
}
