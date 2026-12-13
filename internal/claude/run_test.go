package claude

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"obvizard/internal/agent"
)

func TestFailedSandboxCheckStopsEveryClaudeCommand(t *testing.T) {
	blocked := func(context.Context, ...string) *exec.Cmd {
		return &exec.Cmd{Err: ErrSandbox}
	}
	assistant := New(blocked)
	if _, err := Version(t.Context(), blocked); !errors.Is(err, ErrSandbox) {
		t.Fatalf("version: %v", err)
	}
	if err := assistant.CheckLogin(t.Context()); !errors.Is(err, ErrSandbox) {
		t.Fatalf("login: %v", err)
	}
	if _, err := assistant.Run(t.Context(), agent.Task{}, &recorder{}); !errors.Is(err, ErrSandbox) {
		t.Fatalf("review: %v", err)
	}
}

type recorder struct {
	activity []string
	usage    []agent.Usage
}

func (r *recorder) Activity(message string) { r.activity = append(r.activity, message) }
func (r *recorder) Usage(usage agent.Usage) { r.usage = append(r.usage, usage) }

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
