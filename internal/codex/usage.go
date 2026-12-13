package codex

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"obvizard/internal/agent"
)

// Obvizard runs Codex with --ephemeral, so its own checks leave no session
// log, and codex exec --json does not report rate limits. Codex does write
// them in the logs of the person's own sessions: LatestUsage reads the most
// recent figures there, with the time they were recorded.

const (
	// tailSize is how much of the end of a session log is read: the limits
	// are written after every turn, so the last ones are near the end.
	tailSize = 2 << 20
	// candidateFiles bounds how many recent session logs are opened.
	candidateFiles = 8
)

type logLine struct {
	Timestamp time.Time `json:"timestamp"`
	Payload   struct {
		RateLimits *rateLimits `json:"rate_limits"`
	} `json:"payload"`
}

type rateLimits struct {
	Primary   *rateWindow `json:"primary"`
	Secondary *rateWindow `json:"secondary"`
	Reached   *string     `json:"rate_limit_reached_type"`
}

type rateWindow struct {
	UsedPercent   *float64 `json:"used_percent"`
	WindowMinutes int      `json:"window_minutes"`
	ResetsAt      int64    `json:"resets_at"`
}

// Home is where Codex keeps its state: CODEX_HOME, or ~/.codex.
func Home() string {
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return home
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(userHome, ".codex")
}

// LatestUsage returns the most recent rate limits found in the session logs
// under home, and when Codex recorded them. It returns a zero time when no
// session has any.
func LatestUsage(home string) (agent.Usage, time.Time, error) {
	if home == "" {
		return agent.Usage{}, time.Time{}, nil
	}
	files, err := recentLogs(filepath.Join(home, "sessions"))
	if err != nil {
		return agent.Usage{}, time.Time{}, err
	}
	var best logLine
	for _, file := range files {
		line, ok := lastLimits(file)
		if ok && line.Timestamp.After(best.Timestamp) {
			best = line
		}
	}
	if best.Payload.RateLimits == nil {
		return agent.Usage{}, time.Time{}, nil
	}
	return best.Payload.RateLimits.usage(), best.Timestamp, nil
}

// recentLogs lists the session logs most recently written, newest first.
// Logs are stored as sessions/YYYY/MM/DD/rollout-*.jsonl.
func recentLogs(root string) ([]string, error) {
	type entry struct {
		path     string
		modified time.Time
	}
	var entries []entry
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return filepath.SkipAll
			}
			return nil
		}
		if d.IsDir() || !strings.HasPrefix(d.Name(), "rollout-") || filepath.Ext(d.Name()) != ".jsonl" {
			return nil
		}
		if info, err := d.Info(); err == nil {
			entries = append(entries, entry{path, info.ModTime()})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(entries, func(a, b entry) int { return b.modified.Compare(a.modified) })
	paths := make([]string, 0, min(len(entries), candidateFiles))
	for _, item := range entries[:min(len(entries), candidateFiles)] {
		paths = append(paths, item.path)
	}
	return paths, nil
}

// lastLimits finds the last line with rate limits near the end of a log.
func lastLimits(path string) (logLine, bool) {
	file, err := os.Open(path)
	if err != nil {
		return logLine{}, false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return logLine{}, false
	}
	start := max(0, info.Size()-tailSize)
	tail := make([]byte, info.Size()-start)
	if _, err := file.ReadAt(tail, start); err != nil && !errors.Is(err, io.EOF) {
		return logLine{}, false
	}
	lines := bytes.Split(tail, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		if !bytes.Contains(lines[i], []byte(`"rate_limits"`)) {
			continue
		}
		var line logLine
		if json.Unmarshal(lines[i], &line) == nil && line.Payload.RateLimits != nil {
			return line, true
		}
	}
	return logLine{}, false
}

func (limits rateLimits) usage() agent.Usage {
	var usage agent.Usage
	for _, window := range []*rateWindow{limits.Primary, limits.Secondary} {
		converted := window.convert()
		if converted == nil {
			continue
		}
		// Codex names its windows primary and secondary: their length says which is which.
		if window.WindowMinutes > 24*60 {
			usage.SevenDay = converted
		} else {
			usage.FiveHour = converted
		}
	}
	return usage
}

func (window *rateWindow) convert() *agent.UsageWindow {
	if window == nil || window.UsedPercent == nil || *window.UsedPercent < 0 {
		return nil
	}
	percent := *window.UsedPercent
	status := "allowed"
	if percent >= 100 {
		status = "rejected"
	}
	return &agent.UsageWindow{Percent: &percent, ResetsAt: window.ResetsAt, Status: status}
}
