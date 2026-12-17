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
	EventAssistantUsage = "assistant:usage"
	EventChatState      = "chat:state"
	EventChatText       = "chat:text"
	EventUpdateProgress = "update:progress"
)

// ReviewProgress is one step of a running check.
type ReviewProgress struct {
	JobID string `json:"jobId"`
	JournalEntry
}

// AssistantUsage is how much of its plan's rate limits an assistant says is
// used, as it reports it while it works.
type AssistantUsage struct {
	// Agent is the assistant the limits belong to.
	Agent agent.Kind  `json:"agent"`
	Usage agent.Usage `json:"usage"`
}

func init() {
	application.RegisterEvent[ReviewProgress](EventReviewProgress)
	application.RegisterEvent[ReviewJob](EventReviewState)
	application.RegisterEvent[AssistantUsage](EventAssistantUsage)
	application.RegisterEvent[ChatTurn](EventChatState)
	application.RegisterEvent[ChatText](EventChatText)
	application.RegisterEvent[UpdateProgress](EventUpdateProgress)
}

// emitter sends events to the frontend: the application's event manager,
// or a recorder in tests.
type emitter interface {
	Emit(name string, data ...any) bool
}
