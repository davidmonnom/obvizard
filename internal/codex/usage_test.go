package codex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeLog(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLatestUsageReadsTheMostRecentLimits(t *testing.T) {
	home := t.TempDir()
	older := `{"timestamp":"2026-12-08T10:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":3,"window_minutes":300,"resets_at":100},"secondary":{"used_percent":10,"window_minutes":10080,"resets_at":200}}}}`
	newer := `{"timestamp":"2026-12-09T13:47:01.959Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":6,"window_minutes":300,"resets_at":1796841765},"secondary":{"used_percent":100,"window_minutes":10080,"resets_at":1797367007}}}}`
	writeLog(t, filepath.Join(home, "sessions/2026/12/08/rollout-a.jsonl"), older, `{"timestamp":"2026-12-08T10:01:00Z","type":"response_item","payload":{}}`)
	writeLog(t, filepath.Join(home, "sessions/2026/12/09/rollout-b.jsonl"), older, newer, `{"type":"response_item"}`, "not json")
	writeLog(t, filepath.Join(home, "sessions/2026/12/09/notes.txt"), newer)

	usage, at, err := LatestUsage(home)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 9, 13, 47, 1, 959e6, time.UTC); !at.Equal(want) {
		t.Fatalf("recorded at %v, want %v", at, want)
	}
	if usage.FiveHour == nil || *usage.FiveHour.Percent != 6 || usage.FiveHour.ResetsAt != 1796841765 || usage.FiveHour.Status != "allowed" {
		t.Fatalf("five-hour window = %+v", usage.FiveHour)
	}
	if usage.SevenDay == nil || *usage.SevenDay.Percent != 100 || usage.SevenDay.Status != "rejected" {
		t.Fatalf("weekly window = %+v", usage.SevenDay)
	}
}

func TestLatestUsageWithoutSessions(t *testing.T) {
	usage, at, err := LatestUsage(t.TempDir())
	if err != nil || !at.IsZero() || usage.FiveHour != nil || usage.SevenDay != nil {
		t.Fatalf("got %+v, %v, %v", usage, at, err)
	}
}
