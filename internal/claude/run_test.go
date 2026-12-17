package claude

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"obvizard/internal/agent"
)

func TestFailedSandboxCheckStopsEveryClaudeCommand(t *testing.T) {
	// A chat prepares its transcript folder before running Claude Code.
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	blocked := func(context.Context, []string, ...string) *exec.Cmd {
		return &exec.Cmd{Err: ErrSandbox}
	}
	assistant := New("/bin/claude", blocked)
	if _, err := Version(t.Context(), blocked); !errors.Is(err, ErrSandbox) {
		t.Fatalf("version: %v", err)
	}
	if err := assistant.CheckLogin(t.Context()); !errors.Is(err, ErrSandbox) {
		t.Fatalf("login: %v", err)
	}
	if _, err := assistant.Run(t.Context(), agent.Task{}, &recorder{}); !errors.Is(err, ErrSandbox) {
		t.Fatalf("review: %v", err)
	}
	if _, err := assistant.Chat(t.Context(), agent.ChatTask{Dir: t.TempDir()}, &recorder{}); !errors.Is(err, ErrSandbox) {
		t.Fatalf("chat: %v", err)
	}
}

type recorder struct {
	activity []string
	usage    []agent.Usage
	text     strings.Builder
}

func (r *recorder) Activity(message string) { r.activity = append(r.activity, message) }
func (r *recorder) Usage(usage agent.Usage) { r.usage = append(r.usage, usage) }
func (r *recorder) Text(delta string)       { r.text.WriteString(delta) }

func TestReadStreamReportsToolsAndUsage(t *testing.T) {
	stream := strings.Join([]string{
		`not json`,
		`{"type":"system","subtype":"init"}`,
		`{"type":"rate_limit_event","rate_limit_info":{"rateLimitType":"five_hour","utilization":0.5,"resetsAt":10,"status":"allowed_warning"}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"private"},{"type":"tool_use","name":"Read","input":{"file_path":"/job/app/a.py"}},{"type":"tool_use","name":"Grep","input":{"path":"/job/app","pattern":"def  foo"}},{"type":"tool_use","name":"Read","input":{"file_path":"/etc/passwd"}}]}}`,
		`{"type":"result","structured_output":{"ok":true}}`,
	}, "\n")
	observer := &recorder{}
	result, err := readStream(strings.NewReader(stream), "/job", observer)
	if err != nil || string(result.Structured) != `{"ok":true}` {
		t.Fatalf("unexpected result: %+v, %v", result, err)
	}
	want := []string{"Claude Code session started · inspecting sources", "Read · app/a.py", "Search sources · def foo in app", "Read"}
	if strings.Join(observer.activity, "|") != strings.Join(want, "|") {
		t.Fatalf("unexpected activity: %q", observer.activity)
	}
	if len(observer.usage) != 1 || observer.usage[0].SevenDay != nil || observer.usage[0].FiveHour.Status != "allowed_warning" ||
		*observer.usage[0].FiveHour.Percent != 50 {
		t.Fatalf("unexpected usage: %+v", observer.usage)
	}
}

func TestReadStreamRequiresAResult(t *testing.T) {
	if _, err := readStream(strings.NewReader(`{"type":"system"}`), "/job", &recorder{}); err == nil {
		t.Fatal("a stream without a result was accepted")
	}
}

func TestEnvironmentLeavesOutTokens(t *testing.T) {
	t.Setenv("GH_TOKEN", "secret")
	t.Setenv("ANTHROPIC_API_KEY", "secret")
	for _, entry := range Environment() {
		if strings.Contains(entry, "secret") {
			t.Fatalf("token passed to Claude: %s", entry)
		}
	}
}

func TestProjectSlugMatchesClaudeCode(t *testing.T) {
	// Checked against Claude Code 2.1: the transcript of a run in this folder
	// was saved under this name.
	got := projectSlug("/private/tmp/claude-501/s/045281417778/scratchpad/sess/work.dir_1")
	if want := "-private-tmp-claude-501-s-045281417778-scratchpad-sess-work-dir-1"; got != want {
		t.Fatalf("slug = %q, want %q", got, want)
	}
	if got := projectSlug("/Users/zoé/Caches/Obvizard/sessions/ab12"); got != "-Users-zo--Caches-Obvizard-sessions-ab12" {
		t.Fatalf("slug = %q", got)
	}
}

func TestNewSessionIsAUUID(t *testing.T) {
	first, second := newSession(), newSession()
	if !validSession(first) || first == second || first[14] != '4' {
		t.Fatalf("sessions = %q, %q", first, second)
	}
	for _, session := range []string{"", "../../etc/passwd", "zzzzzzzz-zzzz-4zzz-8zzz-zzzzzzzzzzzz", first + "x"} {
		if validSession(session) {
			t.Errorf("%q accepted as a session", session)
		}
	}
}

// fakeClaude records each call and answers with stream, after saving the
// transcript of the session it was given, as Claude Code does.
type fakeClaude struct {
	t        *testing.T
	stream   string
	save     bool
	args     [][]string
	writable [][]string
}

func (f *fakeClaude) command(ctx context.Context, writable []string, args ...string) *exec.Cmd {
	f.args = append(f.args, args)
	f.writable = append(f.writable, writable)
	session := ""
	for i, arg := range args {
		if (arg == "--session-id" || arg == "--resume") && i+1 < len(args) {
			session = args[i+1]
		}
	}
	if f.save && session != "" && len(writable) == 1 {
		if err := os.WriteFile(filepath.Join(writable[0], session+".jsonl"), []byte("{}\n"), 0o600); err != nil {
			f.t.Fatal(err)
		}
	}
	return exec.CommandContext(ctx, "/bin/sh", "-c", "/bin/cat > /dev/null; printf '%s\\n' \"$0\"", f.stream)
}

func argument(args []string, name string) (string, bool) {
	i := slices.Index(args, name)
	if i < 0 || i+1 >= len(args) {
		return "", i >= 0
	}
	return args[i+1], true
}

func TestRunKeepsTheConversationOnlyWhenAsked(t *testing.T) {
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	dir := t.TempDir()
	fake := &fakeClaude{t: t, save: true, stream: `{"type":"result","structured_output":{"ok":true}}`}
	assistant := New("/bin/claude", fake.command)

	result, err := assistant.Run(t.Context(), agent.Task{Dir: dir, Effort: "low", MaxTurns: 3}, &recorder{})
	if err != nil || result.Session != "" || string(result.Output) != `{"ok":true}` {
		t.Fatalf("ephemeral run = %+v, %v", result, err)
	}
	if _, ok := argument(fake.args[0], "--no-session-persistence"); !ok || fake.writable[0] != nil {
		t.Fatalf("ephemeral run arguments = %q, writable = %q", fake.args[0], fake.writable[0])
	}

	result, err = assistant.Run(t.Context(), agent.Task{Dir: dir, Effort: "low", MaxTurns: 3, Persist: true}, &recorder{})
	if err != nil || !validSession(result.Session) {
		t.Fatalf("kept run = %+v, %v", result, err)
	}
	folder, _ := TranscriptFolder(dir)
	if session, _ := argument(fake.args[1], "--session-id"); session != result.Session || !slices.Equal(fake.writable[1], []string{folder}) {
		t.Fatalf("kept run arguments = %q, writable = %q", fake.args[1], fake.writable[1])
	}
	if _, ok := argument(fake.args[1], "--no-session-persistence"); ok {
		t.Fatal("a kept run was told not to keep its conversation")
	}
	for _, args := range fake.args {
		if tools, _ := argument(args, "--tools"); tools != "Read,Glob,Grep" || !slices.Contains(args, "--safe-mode") {
			t.Fatalf("a run was not read-only: %q", args)
		}
	}

	// Without a saved transcript, the review stands but can't be continued.
	fake.save = false
	if result, err := assistant.Run(t.Context(), agent.Task{Dir: dir, Persist: true}, &recorder{}); err != nil || result.Session != "" {
		t.Fatalf("run without transcript = %+v, %v", result, err)
	}
}

func TestChatResumesAndStreamsTheAnswer(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	stream := strings.Join([]string{
		`{"type":"system","subtype":"init","session_id":"x"}`,
		`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"text"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"The finding "}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"secret"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"holds."}}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"The finding holds."},{"type":"tool_use","name":"Read","input":{"file_path":"` + dir + `/app/a.py"}}]}}`,
		`{"type":"stream_event","event":{"type":"message_start"}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"See a.py."}}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"See a.py."}]}}`,
		`{"type":"result","subtype":"success","result":"See a.py."}`,
	}, "\n")
	fake := &fakeClaude{t: t, save: true, stream: stream}
	assistant := New("/bin/claude", fake.command)
	observer := &recorder{}

	first, err := assistant.Chat(t.Context(), agent.ChatTask{Dir: dir, Message: "Why?", Effort: "medium", MaxTurns: 5}, observer)
	if err != nil || !validSession(first.Session) || first.Text != "The finding holds.\n\nSee a.py." {
		t.Fatalf("new conversation = %+v, %v", first, err)
	}
	if observer.text.String() != first.Text || !slices.Contains(observer.activity, "Read · app/a.py") {
		t.Fatalf("streamed %q, activity %q", observer.text.String(), observer.activity)
	}
	if _, ok := argument(fake.args[0], "--include-partial-messages"); !ok {
		t.Fatalf("chat arguments = %q", fake.args[0])
	}

	second, err := assistant.Chat(t.Context(), agent.ChatTask{Dir: dir, Session: first.Session, Message: "And?"}, &recorder{})
	if err != nil || second.Session != first.Session {
		t.Fatalf("resumed conversation = %+v, %v", second, err)
	}
	if session, _ := argument(fake.args[1], "--resume"); session != first.Session {
		t.Fatalf("resume arguments = %q", fake.args[1])
	}
}

func TestChatReportsAConversationClaudeNoLongerHas(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	fake := &fakeClaude{t: t, stream: `{"type":"result","subtype":"error_during_execution","is_error":true,"errors":["No conversation found with session ID: x"]}`}
	assistant := New("/bin/claude", fake.command)

	// Without a transcript, Claude Code isn't even started.
	if _, err := assistant.Chat(t.Context(), agent.ChatTask{Dir: dir, Session: newSession()}, &recorder{}); !errors.Is(err, agent.ErrSessionNotFound) || len(fake.args) != 0 {
		t.Fatalf("missing transcript: %v, %d calls", err, len(fake.args))
	}
	if _, err := assistant.Chat(t.Context(), agent.ChatTask{Dir: dir, Session: "../../x"}, &recorder{}); !errors.Is(err, agent.ErrSessionNotFound) {
		t.Fatalf("invalid session: %v", err)
	}
	// With a transcript Claude Code can't read, its own answer says so.
	session := newSession()
	folder, _ := prepareTranscriptFolder(dir)
	if err := os.WriteFile(transcriptPath(folder, session), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := assistant.Chat(t.Context(), agent.ChatTask{Dir: dir, Session: session}, &recorder{}); !errors.Is(err, agent.ErrSessionNotFound) {
		t.Fatalf("unknown session: %v", err)
	}
}

func TestRemoveTranscriptsDeletesOnlyThatFolder(t *testing.T) {
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	root := t.TempDir()
	dir, other := filepath.Join(root, "a"), filepath.Join(root, "b")
	for _, folder := range []string{dir, other} {
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := prepareTranscriptFolder(folder); err != nil {
			t.Fatal(err)
		}
	}
	kept, _ := TranscriptFolder(other)
	removed, _ := TranscriptFolder(dir)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := RemoveTranscripts(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(removed); !os.IsNotExist(err) {
		t.Fatalf("transcripts of the removed folder remain: %v", err)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Fatalf("transcripts of another folder were removed: %v", err)
	}
}

func TestResumeCommandKeepsReadOnlyTools(t *testing.T) {
	got := New("/opt/claude", nil).ResumeCommand("abc", "low")
	if !slices.Equal(got, []string{"/opt/claude", "--resume", "abc", "--tools", "Read,Glob,Grep", "--effort", "low"}) {
		t.Fatalf("command = %q", got)
	}
}

func TestToolsReplaceSafeModeWithTheirOwnServer(t *testing.T) {
	plain := restrictedArguments(nil)
	if !slices.Contains(plain, "--safe-mode") {
		t.Fatalf("a run without tools left safe mode: %q", plain)
	}
	if deny, _ := argument(plain, "--disallowedTools"); deny != "mcp__*" {
		t.Fatalf("a run without tools may use MCP tools: %q", plain)
	}

	tools := &agent.Tools{Name: "obvizard", Server: []string{"/Applications/obvizard.app/Contents/MacOS/obvizard", "--obvizard-tools", "serve", "/tmp/c 1"}}
	args := restrictedArguments(tools)
	if slices.Contains(args, "--safe-mode") || slices.Contains(args, "--disallowedTools") {
		t.Fatalf("safe mode or the MCP deny rule would hide the tools: %q", args)
	}
	if allow, _ := argument(args, "--allowedTools"); allow != "mcp__obvizard__*" {
		t.Fatalf("allowed = %q", allow)
	}
	if tools, _ := argument(args, "--tools"); tools != "Read,Glob,Grep" || !slices.Contains(args, "--restricted") || !slices.Contains(args, "--strict-mcp-config") {
		t.Fatalf("a run with tools was not read-only: %q", args)
	}
	config, _ := argument(args, "--mcp-config")
	var parsed struct {
		Servers map[string]struct {
			Type    string   `json:"type"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(config), &parsed); err != nil {
		t.Fatal(err)
	}
	server := parsed.Servers["obvizard"]
	if len(parsed.Servers) != 1 || server.Type != "stdio" || server.Command != tools.Server[0] || !slices.Equal(server.Args, tools.Server[1:]) {
		t.Fatalf("config = %s", config)
	}
	// A server name that would widen the permission rule falls back to no tools.
	for _, name := range []string{"", "a__b", "Obvizard", "x*"} {
		if args := restrictedArguments(&agent.Tools{Name: name, Server: tools.Server}); !slices.Contains(args, "--safe-mode") {
			t.Errorf("server %q was accepted", name)
		}
	}
	for _, want := range []string{"CLAUDE_CODE_DISABLE_CLAUDE_MDS=1", "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1"} {
		if !slices.Contains(Environment(), want) {
			t.Errorf("environment lacks %s", want)
		}
	}
}

func TestDescribeToolNamesObvizardTools(t *testing.T) {
	cases := map[string]string{
		`{"type":"tool_use","name":"mcp__obvizard__base_file","input":{"path":"app/x.py","repository":"app"}}`: "Read · app/app/x.py (base_file)",
		`{"type":"tool_use","name":"mcp__obvizard__search","input":{"pattern":"def total","path":"app"}}`:      "Search sources · search def total",
		`{"type":"tool_use","name":"mcp__obvizard__odoo_model","input":{"model":"sale.order"}}`:                "Search sources · odoo_model sale.order",
		`{"type":"tool_use","name":"mcp__obvizard__changed_files","input":{}}`:                                 "Search sources · changed_files",
	}
	for block, want := range cases {
		var parsed struct {
			Name  string         `json:"name"`
			Input map[string]any `json:"input"`
		}
		if err := json.Unmarshal([]byte(block), &parsed); err != nil {
			t.Fatal(err)
		}
		if got := describeTool(parsed.Name, parsed.Input, "/job"); got != want {
			t.Errorf("describeTool(%s) = %q, want %q", parsed.Name, got, want)
		}
	}
}

func TestRunReportsWhatItUsed(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	stream := strings.Join([]string{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"` + dir + `/a.py"}},{"type":"tool_use","name":"mcp__obvizard__changed_files","input":{}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"mcp__obvizard__base_file","input":{"path":"a.py"}}]}}`,
		`{"type":"result","structured_output":{"ok":true},"num_turns":4,"total_cost_usd":0.42,` +
			`"usage":{"input_tokens":1000,"cache_creation_input_tokens":2000,"cache_read_input_tokens":30000,"output_tokens":900}}`,
	}, "\n")
	fake := &fakeClaude{t: t, stream: stream}
	result, err := New("/bin/claude", fake.command).Run(t.Context(), agent.Task{Dir: dir}, &recorder{})
	if err != nil {
		t.Fatal(err)
	}
	got := result.Consumption
	got.DurationMS = 0
	want := agent.Consumption{InputTokens: 33000, CachedInputTokens: 30000, CacheWriteTokens: 2000, OutputTokens: 900, Turns: 4, ToolCalls: 3, ObvizardToolCalls: 2, CostUSD: 0.42}
	if got != want {
		t.Fatalf("consumption = %+v, want %+v", got, want)
	}

	// A continued conversation reports the cost of all of it: it is left out.
	fake.save = true
	fake.stream = `{"type":"result","result":"Sure.","num_turns":1,"total_cost_usd":0.42,"usage":{"input_tokens":10,"output_tokens":5}}`
	answer, err := New("/bin/claude", fake.command).Chat(t.Context(), agent.ChatTask{Dir: dir}, &recorder{})
	if err != nil || answer.Consumption.CostUSD != 0.42 {
		t.Fatalf("new conversation = %+v, %v", answer.Consumption, err)
	}
	fake.stream = `{"type":"result","result":"Yes.","num_turns":1,"total_cost_usd":0.9,"usage":{"input_tokens":10,"output_tokens":5}}`
	answer, err = New("/bin/claude", fake.command).Chat(t.Context(), agent.ChatTask{Dir: dir, Session: answer.Session}, &recorder{})
	if err != nil || answer.Consumption.CostUSD != 0 || answer.Consumption.InputTokens != 10 || answer.Consumption.OutputTokens != 5 {
		t.Fatalf("continued conversation = %+v, %v", answer.Consumption, err)
	}
}

func TestRunKeepsWhatTheAssistantWrote(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	for name, tc := range map[string]struct{ stream, want string }{
		"its review, without the notes made while reading": {
			`{"type":"assistant","message":{"content":[{"type":"text","text":" I read the diff. "},{"type":"tool_use","name":"Read","input":{}}]}}` + "\n" +
				`{"type":"assistant","message":{"content":[{"type":"text","text":"Checking the callers."},{"type":"tool_use","name":"mcp__obvizard__changed_files","input":{}}]}}` + "\n" +
				`{"type":"assistant","message":{"content":[{"type":"text","text":"I found no crashes."}]}}` + "\n" +
				`{"type":"assistant","message":{"content":[{"type":"text","text":"MEDIUM: the mapping ignores archived taxes."},{"type":"tool_use","name":"StructuredOutput","input":{}}]}}` + "\n" +
				`{"type":"result","result":"Done.","structured_output":{"ok":true}}`,
			"I found no crashes.\n\nMEDIUM: the mapping ignores archived taxes.",
		},
		"else every note": {
			`{"type":"assistant","message":{"content":[{"type":"text","text":"I read the diff."},{"type":"tool_use","name":"Grep","input":{}}]}}` + "\n" +
				`{"type":"result","result":"Done.","structured_output":{"ok":true}}`,
			"I read the diff.",
		},
		"else the text of its result": {`{"type":"result","result":" Done. ","structured_output":{"ok":true}}`, "Done."},
		"or nothing":                  {`{"type":"result","structured_output":{"ok":true}}`, ""},
	} {
		fake := &fakeClaude{t: t, save: true, stream: tc.stream}
		result, err := New("/bin/claude", fake.command).Run(t.Context(), agent.Task{Dir: t.TempDir(), Effort: "low", MaxTurns: 3}, &recorder{})
		if err != nil || result.Text != tc.want || string(result.Output) != `{"ok":true}` {
			t.Errorf("%s: %q, %v", name, result.Text, err)
		}
	}
}

func TestAFailedRunSaysWhy(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	for name, tc := range map[string]struct {
		stream, message, logged string
	}{
		// A failed result has no text: only its subtype says the turns ran out.
		"turn limit": {
			`{"type":"result","subtype":"error_max_turns","is_error":true,"num_turns":56,"errors":[]}`,
			"Claude Code used the 56 steps a check allows before it finished",
			"Claude Code stopped · error_max_turns · after 56 turns",
		},
		"report format": {
			`{"type":"result","subtype":"error_max_structured_output_retries","is_error":true,"num_turns":12}`,
			"could not write its report in the expected form",
			"Claude Code stopped · error_max_structured_output_retries · after 12 turns",
		},
		"too much to read": {
			`{"type":"result","subtype":"success","is_error":true,"num_turns":40,"result":"Prompt is too long"}`,
			"too much to read at once",
			"Claude Code stopped · after 40 turns · Prompt is too long",
		},
		"anything else": {
			`{"type":"result","subtype":"error_during_execution","is_error":true,"errors":["  spawn\n failed  "]}`,
			"did not complete the analysis. The technical log says what it reported.",
			"Claude Code stopped · error_during_execution · spawn failed",
		},
	} {
		observer := &recorder{}
		fake := &fakeClaude{t: t, stream: tc.stream}
		_, err := New("/bin/claude", fake.command).Run(t.Context(), agent.Task{Dir: t.TempDir(), Effort: "high", MaxTurns: 56}, observer)
		if err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Errorf("%s: message %v", name, err)
		}
		if !slices.Contains(observer.activity, tc.logged) {
			t.Errorf("%s: technical log %q", name, observer.activity)
		}
	}
	// An answer that runs out of turns keeps its own advice.
	fake := &fakeClaude{t: t, stream: `{"type":"result","subtype":"error_max_turns","is_error":true,"num_turns":30}`}
	_, err := New("/bin/claude", fake.command).Chat(t.Context(), agent.ChatTask{Dir: t.TempDir(), Message: "Why?", Effort: "low", MaxTurns: 30}, &recorder{})
	if err == nil || err.Error() != "Claude Code stopped before finishing. Ask a narrower question." {
		t.Fatalf("chat: %v", err)
	}
	// Long diagnostics are cut, and what the assistant wrote is never logged.
	long := failureDetail(streamResult{streamEvent: streamEvent{Errors: []string{strings.Repeat("é", detailLimit+50)}}, Answer: "prose"}, "", nil, nil)
	if len([]rune(long)) > detailLimit+40 || strings.Contains(long, "prose") || !strings.HasSuffix(long, "…") {
		t.Fatalf("detail: %d characters", len([]rune(long)))
	}
	if failureDetail(streamResult{}, "", nil, nil) != "" {
		t.Fatal("a detail without anything reported")
	}
}
