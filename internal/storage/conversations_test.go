package storage

import (
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"obvizard/internal/agent"
)

func conversationIDs(conversations []Conversation) []string {
	ids := make([]string, len(conversations))
	for i, c := range conversations {
		ids[i] = c.ID
	}
	return ids
}

func TestConversationsFollowTheSavedReports(t *testing.T) {
	ctx := t.Context()
	store := openAt(t, filepath.Join(t.TempDir(), "obvizard.db"))
	draft := Draft{Primary: "https://github.com/acme/app/pull/1"}
	if ok, err := store.ReplaceDrafts(ctx, nil, []Draft{draft}); !ok || err != nil {
		t.Fatalf("queue: %v, %v", ok, err)
	}
	for i, id := range []string{"first", "second"} {
		if err := store.SaveConversation(ctx, Conversation{ID: id, Agent: "claude", Session: "s-" + id, Snapshots: `[]`, Created: int64(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SaveConversation(ctx, Conversation{ID: "first", Agent: "claude", Snapshots: `[]`}); err == nil {
		t.Fatal("a conversation was saved twice")
	}

	// The first report refers to the first conversation.
	generation, err := store.BeginReview(ctx, draft)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := store.SaveReport(ctx, draft, generation, `{"status":"done","report":{"summary":"One.","conversation":"first"}}`); !ok || err != nil {
		t.Fatalf("save: %v, %v", ok, err)
	}
	unreferenced, err := store.UnreferencedConversations(ctx)
	if err != nil || !slices.Equal(conversationIDs(unreferenced), []string{"second"}) {
		t.Fatalf("unreferenced = %v, %v", conversationIDs(unreferenced), err)
	}
	report, err := store.ConversationReport(ctx, "first")
	if err != nil || string(report) != `{"summary":"One.","conversation":"first"}` {
		t.Fatalf("report = %s, %v", report, err)
	}

	// A re-run that fails keeps the report, and so its conversation.
	if _, err := store.BeginReview(ctx, draft); err != nil {
		t.Fatal(err)
	}
	if unreferenced, _ := store.UnreferencedConversations(ctx); slices.Contains(conversationIDs(unreferenced), "first") {
		t.Fatal("the conversation of the shown report became unreferenced")
	}

	// Once removed from the queue, no report refers to it.
	if ok, err := store.ReplaceDrafts(ctx, []Draft{draft}, nil); !ok || err != nil {
		t.Fatalf("remove: %v, %v", ok, err)
	}
	unreferenced, err = store.UnreferencedConversations(ctx)
	if err != nil || !slices.Equal(conversationIDs(unreferenced), []string{"first", "second"}) {
		t.Fatalf("unreferenced = %v, %v", conversationIDs(unreferenced), err)
	}
	if _, err := store.ConversationReport(ctx, "first"); !errors.Is(err, ErrNoConversation) {
		t.Fatalf("report of a removed check: %v", err)
	}
}

func TestConversationsIgnoreReportsThatArentJSON(t *testing.T) {
	ctx := t.Context()
	store := openAt(t, filepath.Join(t.TempDir(), "obvizard.db"))
	draft := Draft{Primary: "https://github.com/acme/app/pull/1"}
	if ok, err := store.ReplaceDrafts(ctx, nil, []Draft{draft}); !ok || err != nil {
		t.Fatalf("queue: %v, %v", ok, err)
	}
	// A draft without a report has report = ''.
	if err := store.SaveConversation(ctx, Conversation{ID: "c", Agent: "codex", Snapshots: `[]`}); err != nil {
		t.Fatal(err)
	}
	if unreferenced, err := store.UnreferencedConversations(ctx); err != nil || len(unreferenced) != 1 {
		t.Fatalf("unreferenced = %v, %v", unreferenced, err)
	}
}

func TestChatMessagesBelongToTheirConversation(t *testing.T) {
	ctx := t.Context()
	store := openAt(t, filepath.Join(t.TempDir(), "obvizard.db"))
	if err := store.SaveConversation(ctx, Conversation{ID: "c", Agent: "claude", Snapshots: `[]`, Created: 1}); err != nil {
		t.Fatal(err)
	}
	question, err := store.AddChatMessage(ctx, "c", ChatMessage{Role: "user", Text: "Why?", At: 10})
	if err != nil || question.ID == 0 {
		t.Fatalf("question: %+v, %v", question, err)
	}
	if _, err := store.AddChatMessage(ctx, "c", ChatMessage{Role: "assistant", Text: "Because.", At: 11, Restarted: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddChatMessage(ctx, "gone", ChatMessage{Role: "user", Text: "x"}); !errors.Is(err, ErrNoConversation) {
		t.Fatalf("message in a missing conversation: %v", err)
	}
	if _, err := store.AddChatMessage(ctx, "c", ChatMessage{Role: "system", Text: "x"}); err == nil {
		t.Fatal("a message with an unknown role was saved")
	}
	messages, err := store.ChatMessages(ctx, "c")
	if err != nil || len(messages) != 2 || messages[0].Text != "Why?" || !messages[1].Restarted || messages[1].Role != "assistant" {
		t.Fatalf("messages = %+v, %v", messages, err)
	}

	if err := store.FinishConversation(ctx, "c", "first-session", `[{"folder":"app"}]`); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishConversation(ctx, "gone", "x", `[]`); !errors.Is(err, ErrNoConversation) {
		t.Fatalf("finishing a missing conversation: %v", err)
	}
	if err := store.SetConversationSession(ctx, "c", "new-session"); err != nil {
		t.Fatal(err)
	}
	if c, err := store.Conversation(ctx, "c"); err != nil || c.Session != "new-session" || c.Snapshots != `[{"folder":"app"}]` {
		t.Fatalf("conversation = %+v, %v", c, err)
	}
	if err := store.SetConversationSession(ctx, "gone", "x"); !errors.Is(err, ErrNoConversation) {
		t.Fatalf("session of a missing conversation: %v", err)
	}

	if err := store.DeleteChatMessage(ctx, "c", question.ID); err != nil {
		t.Fatal(err)
	}
	if messages, _ := store.ChatMessages(ctx, "c"); len(messages) != 1 {
		t.Fatalf("messages after deleting the question = %+v", messages)
	}
	if err := store.DeleteConversation(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Conversation(ctx, "c"); !errors.Is(err, ErrNoConversation) {
		t.Fatalf("deleted conversation: %v", err)
	}
	if messages, _ := store.ChatMessages(ctx, "c"); len(messages) != 0 {
		t.Fatalf("messages of a deleted conversation remain: %+v", messages)
	}
}

func TestChatMessagesKeepTheirUsage(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "obvizard.db")
	// A database from before answers recorded what they used.
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(ctx, `CREATE TABLE chat_messages (id INTEGER PRIMARY KEY AUTOINCREMENT, conversation TEXT NOT NULL,
		role TEXT NOT NULL, text TEXT NOT NULL, at INTEGER NOT NULL, restarted INTEGER NOT NULL DEFAULT 0, stopped INTEGER NOT NULL DEFAULT 0);
		INSERT INTO chat_messages(conversation, role, text, at) VALUES ('c', 'user', 'Why?', 1);`); err != nil {
		t.Fatal(err)
	}
	old.Close()

	store := openAt(t, path)
	if err := store.SaveConversation(ctx, Conversation{ID: "c", Agent: "claude", Snapshots: `[]`}); err != nil {
		t.Fatal(err)
	}
	used := agent.Consumption{InputTokens: 48000, CachedInputTokens: 40000, OutputTokens: 1200, Turns: 6, DurationMS: 42000, ObvizardToolCalls: 3}
	if _, err := store.AddChatMessage(ctx, "c", ChatMessage{Role: "assistant", Text: "Because.", At: 2, Usage: &used}); err != nil {
		t.Fatal(err)
	}
	messages, err := store.ChatMessages(ctx, "c")
	if err != nil || len(messages) != 2 {
		t.Fatalf("messages = %+v, %v", messages, err)
	}
	if messages[0].Usage != nil || messages[1].Usage == nil || *messages[1].Usage != used {
		t.Fatalf("usage = %+v, %+v", messages[0].Usage, messages[1].Usage)
	}
	// Opening it again leaves the column as it is.
	store.Close()
	openAt(t, path)
}
