package claude

import "obvizard/internal/agent"

type rateLimit struct {
	rateWindow
	Type    string                `json:"rateLimitType"`
	Windows map[string]rateWindow `json:"unifiedWindows"`
}

type rateWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    int64    `json:"resetsAt"`
	Status      string   `json:"status"`
}

func (limits rateLimit) usage() agent.Usage {
	return agent.Usage{FiveHour: limits.window("five_hour"), SevenDay: limits.window("seven_day")}
}

// window merges a named window with the event's top-level figures, which
// describe the window named by Type.
func (limits rateLimit) window(kind string) *agent.UsageWindow {
	window := limits.Windows[kind]
	if limits.Type == kind {
		if window.Utilization == nil {
			window.Utilization = limits.Utilization
		}
		if window.ResetsAt == 0 {
			window.ResetsAt = limits.ResetsAt
		}
		if window.Status == "" {
			window.Status = limits.Status
		}
	}
	var percent *float64
	if window.Utilization != nil && *window.Utilization >= 0 {
		used := *window.Utilization * 100
		percent = &used
	}
	switch window.Status {
	case "allowed", "allowed_warning", "rejected":
	default:
		window.Status = ""
	}
	if percent == nil && window.ResetsAt <= 0 && window.Status != "rejected" && window.Status != "allowed_warning" {
		return nil
	}
	return &agent.UsageWindow{Percent: percent, ResetsAt: window.ResetsAt, Status: window.Status}
}
