package codex

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeAppServer writes a stand-in for `codex app-server` that answers with the given lines.
func fakeAppServer(t *testing.T, replies ...string) Codex {
	t.Helper()
	path := filepath.Join(t.TempDir(), "codex")
	script := "#!/bin/sh\n[ \"$1\" = app-server ] || exit 2\nread init\nread notified\nread request\n"
	for _, reply := range replies {
		script += "printf '%s\\n' '" + reply + "'\n"
	}
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return New(path)
}

func TestLiveUsage(t *testing.T) {
	c := fakeAppServer(t,
		`{"id":1,"result":{"userAgent":"x"}}`,
		`{"method":"account/rateLimits/updated","params":{}}`,
		`{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":6,"windowDurationMins":300,"resetsAt":1797158357},"secondary":{"usedPercent":18,"windowDurationMins":10080,"resetsAt":1797683219}}}}`,
	)
	usage, err := c.LiveUsage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if usage.FiveHour == nil || *usage.FiveHour.Percent != 6 || usage.FiveHour.ResetsAt != 1797158357 {
		t.Fatalf("five-hour window: %+v", usage.FiveHour)
	}
	if usage.SevenDay == nil || *usage.SevenDay.Percent != 18 || usage.SevenDay.Status != "allowed" {
		t.Fatalf("seven-day window: %+v", usage.SevenDay)
	}
}

func TestLiveUsageErrors(t *testing.T) {
	for name, reply := range map[string]string{
		"error":     `{"id":2,"error":{"message":"not signed in"}}`,
		"no limits": `{"id":2,"result":{}}`,
		"stopped":   `{"id":1,"result":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := fakeAppServer(t, reply).LiveUsage(context.Background()); err == nil {
				t.Fatal("expected an error")
			} else if name == "error" && !strings.Contains(err.Error(), "not signed in") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
