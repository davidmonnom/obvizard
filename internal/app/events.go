// Package app holds the Wails services the frontend calls.
package app

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"obvizard/internal/agent"
)

// Events sent to the frontend.
const (
	EventReviewProgress = "review:progress"
	EventReviewState    = "review:state"
	EventClaudeUsage    = "claude:usage"
	EventChatState      = "chat:state"
	EventChatText       = "chat:text"
)

// ReviewProgress is one step of a running check.
type ReviewProgress struct {
	JobID string `json:"jobId"`
	JournalEntry
}

func init() {
	application.RegisterEvent[ReviewProgress](EventReviewProgress)
	application.RegisterEvent[ReviewJob](EventReviewState)
	application.RegisterEvent[agent.Usage](EventClaudeUsage)
	application.RegisterEvent[ChatTurn](EventChatState)
	application.RegisterEvent[ChatText](EventChatText)
}

// emitter sends events to the frontend: the application's event manager,
// or a recorder in tests.
type emitter interface {
	Emit(name string, data ...any) bool
}
