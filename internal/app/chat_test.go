package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"obvizard/internal/agent"
	"obvizard/internal/review"
	"obvizard/internal/storage"
)

// chatAgent answers like an assistant: answer decides, for each message.
type chatAgent struct {
	mu     sync.Mutex
	tasks  []agent.ChatTask
	answer func(ctx context.Context, task agent.ChatTask, observer agent.ChatObserver) (agent.ChatResult, error)
}

func (a *chatAgent) Name() string                     { return "Claude Code" }
func (a *chatAgent) CheckLogin(context.Context) error { return nil }
func (a *chatAgent) Run(context.Context, agent.Task, agent.Observer) (agent.Result, error) {
	return agent.Result{}, errors.New("not a check")
}
func (a *chatAgent) ResumeCommand(session, effort string) []string {
	return []string{"/bin/claude", "--resume", session, "--effort", effort}
}
func (a *chatAgent) Chat(ctx context.Context, task agent.ChatTask, observer agent.ChatObserver) (agent.ChatResult, error) {
	a.mu.Lock()
	a.tasks = append(a.tasks, task)
	a.mu.Unlock()
	return a.answer(ctx, task, observer)
}

func (a *chatAgent) task(i int) agent.ChatTask {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.tasks[i]
}

// chatEvents records the states of the turns.
type chatEvents struct {
	states chan ChatTurn
}

func (e *chatEvents) Emit(name string, data ...any) bool {
	if turn, ok := data[0].(ChatTurn); ok && name == EventChatState {
		e.states <- turn
	}
	return true
}

// ended waits for the end of the current turn.
func (e *chatEvents) ended(t *testing.T) ChatTurn {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case turn := <-e.states:
			if turn.ended() {
				return turn
			}
		case <-deadline:
			t.Fatal("the turn didn't end")
			return ChatTurn{}
		}
	}
}

const chatDraft = "https://github.com/acme/project/pull/42"

// testChat is a chat service with one finished check, whose saved report
// refers to its conversation.
func testChat(t *testing.T, session string, assistant *chatAgent) (*ChatService, *chatEvents, storage.Conversation) {
	t.Helper()
	wired := testServices(t)
	reviews, store := wired.Reviews, wired.store
	conversation, err := reviews.conversations.create(t.Context(), agent.KindClaude)
	if err != nil {
		t.Fatal(err)
	}
	folder := reviews.conversations.folder(conversation.ID)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "review-prompt.md"), []byte("Review rules."), 0o400); err != nil {
		t.Fatal(err)
	}
	if err := reviews.conversations.finish(t.Context(), conversation.ID, review.Session{ID: session}); err != nil {
		t.Fatal(err)
	}
	draft := storage.Draft{Primary: chatDraft}
	generation, err := store.BeginReview(t.Context(), draft)
	if err != nil {
		t.Fatal(err)
	}
	run, _ := json.Marshal(map[string]any{"status": "done", "report": review.Report{Summary: "One finding.", Conversation: conversation.ID, Raw: "As first written."}})
	if ok, err := saveRun(store, draft, generation, conversation.ID, run); !ok || err != nil {
		t.Fatalf("save: %v, %v", ok, err)
	}
	reviews.conversations.release(conversation.ID)
	conversation, _ = store.Conversation(t.Context(), conversation.ID)

	chat := wired.Chat
	events := &chatEvents{states: make(chan ChatTurn, 64)}
	chat.events = events
	chat.assistant = func(WorkspaceConfig) (agent.Agent, error) { return assistant, nil }
	return chat, events, conversation
}

// saveRun saves a run as it is, as the check that wrote it would.
func saveRun(store *storage.Store, draft storage.Draft, generation int64, conversation string, run []byte) (bool, error) {
	return store.SaveReport(context.Background(), draft, generation, conversation, func(storage.Review) (string, error) { return string(run), nil })
}

func send(t *testing.T, chat *ChatService, conversation, turnID, message string) {
	t.Helper()
	if err := chat.SendChatMessage(ChatRequest{Conversation: conversation, TurnID: turnID, Message: message}); err != nil {
		t.Fatal(err)
	}
}

func TestChatContinuesTheConversationOfTheReport(t *testing.T) {
	assistant := &chatAgent{answer: func(_ context.Context, task agent.ChatTask, observer agent.ChatObserver) (agent.ChatResult, error) {
		observer.Activity("Read · app/a.py")
		observer.Text("It ")
		observer.Text("holds.")
		return agent.ChatResult{Session: task.Session, Text: "It holds."}, nil
	}}
	chat, events, conversation := testChat(t, "s-1", assistant)

	if err := chat.SendChatMessage(ChatRequest{Conversation: conversation.ID, TurnID: "t1", Message: "  Why is it a regression?  ", Effort: review.EffortHigh}); err != nil {
		t.Fatal(err)
	}
	turn := events.ended(t)
	if turn.Status != ChatDone || turn.Answer == nil || turn.Answer.Text != "It holds." || turn.Answer.Restarted ||
		len(turn.Activity) != 1 || turn.Question == nil || !turn.Resumable {
		t.Fatalf("turn = %+v", turn)
	}
	task := assistant.task(0)
	if task.Session != "s-1" || task.Message != "Why is it a regression?" || task.Effort != "high" ||
		task.Dir != chat.conversations.folder(conversation.ID) {
		t.Fatalf("task = %+v", task)
	}
	if prompt, err := os.ReadFile(task.PromptPath); err != nil || !strings.Contains(string(prompt), "Review rules.") {
		t.Fatalf("prompt = %q, %v", prompt, err)
	}
	history, err := chat.ChatHistory(t.Context(), conversation.ID)
	if err != nil || len(history.Messages) != 2 || history.Messages[0].Role != "user" || history.Messages[1].Text != "It holds." ||
		!history.Resumable || history.Agent != "Claude Code" {
		t.Fatalf("history = %+v, %v", history, err)
	}
}

func TestChatStartsAgainFromTheReportWhenTheSessionIsGone(t *testing.T) {
	assistant := &chatAgent{answer: func(_ context.Context, task agent.ChatTask, _ agent.ChatObserver) (agent.ChatResult, error) {
		switch task.Session {
		case "s-1":
			return agent.ChatResult{}, agent.ErrSessionNotFound
		case "s-2":
			return agent.ChatResult{Session: "s-2", Text: "Still holds."}, nil
		}
		return agent.ChatResult{Session: "s-2", Text: "From the report: it holds."}, nil
	}}
	chat, events, conversation := testChat(t, "s-1", assistant)

	send(t, chat, conversation.ID, "t1", "Still true?")
	turn := events.ended(t)
	if turn.Status != ChatDone || !turn.Answer.Restarted {
		t.Fatalf("turn = %+v", turn)
	}
	seeded := assistant.task(1)
	if seeded.Session != "" || !strings.Contains(seeded.Message, `"summary":"One finding."`) || !strings.HasSuffix(seeded.Message, "Still true?") ||
		strings.Contains(seeded.Message, "As first written.") {
		t.Fatalf("seeded task = %+v", seeded)
	}
	// The new conversation is the one continued next.
	if saved, _ := chat.store.Conversation(t.Context(), conversation.ID); saved.Session != "s-2" {
		t.Fatalf("session = %q", saved.Session)
	}
	send(t, chat, conversation.ID, "t2", "And now?")
	// Without an effort, the answer is quick, as a check would be.
	if turn := events.ended(t); turn.Status != ChatDone || turn.Answer.Restarted || assistant.task(2).Session != "s-2" || assistant.task(2).Effort != "low" {
		t.Fatalf("second turn = %+v, task %+v", turn, assistant.task(2))
	}
}

func TestChatWithoutSessionStartsFromTheReportWithTheHistory(t *testing.T) {
	assistant := &chatAgent{answer: func(_ context.Context, task agent.ChatTask, _ agent.ChatObserver) (agent.ChatResult, error) {
		return agent.ChatResult{Session: "", Text: "Answer to " + task.Message[len(task.Message)-2:]}, nil
	}}
	chat, events, conversation := testChat(t, "", assistant)
	send(t, chat, conversation.ID, "t1", "Q1")
	// An answer without a saved conversation can't go on in a terminal.
	if turn := events.ended(t); turn.Status != ChatDone || turn.Resumable {
		t.Fatalf("turn = %+v", turn)
	}
	send(t, chat, conversation.ID, "t2", "Q2")
	events.ended(t)
	second := assistant.task(1)
	if second.Session != "" || !strings.Contains(second.Message, `{"role":"user","text":"Q1"}`) || strings.Contains(second.Message, `"text":"Q2"}`) {
		t.Fatalf("second task = %+v", second)
	}
}

func TestChatFailureGivesTheQuestionBack(t *testing.T) {
	assistant := &chatAgent{answer: func(context.Context, agent.ChatTask, agent.ChatObserver) (agent.ChatResult, error) {
		return agent.ChatResult{}, errors.New("Claude Code usage limit reached.")
	}}
	chat, events, conversation := testChat(t, "s-1", assistant)
	send(t, chat, conversation.ID, "t1", "Why?")
	turn := events.ended(t)
	if turn.Status != ChatError || turn.Error != "Claude Code usage limit reached." || turn.Unsent != "Why?" || turn.Question != nil {
		t.Fatalf("turn = %+v", turn)
	}
	if history, _ := chat.ChatHistory(t.Context(), conversation.ID); len(history.Messages) != 0 {
		t.Fatalf("messages = %+v", history.Messages)
	}
}

func TestChatAnswersOneMessageAtATimeAndKeepsAStoppedAnswer(t *testing.T) {
	started := make(chan struct{})
	assistant := &chatAgent{answer: func(ctx context.Context, _ agent.ChatTask, observer agent.ChatObserver) (agent.ChatResult, error) {
		observer.Text("Partial")
		close(started)
		<-ctx.Done()
		return agent.ChatResult{}, ctx.Err()
	}}
	chat, events, conversation := testChat(t, "s-1", assistant)
	send(t, chat, conversation.ID, "t1", "Long question")
	<-started
	if err := chat.SendChatMessage(ChatRequest{Conversation: conversation.ID, TurnID: "t2", Message: "Another"}); err == nil {
		t.Fatal("a second message started while the first was answered")
	}
	if !chat.conversations.isHeld(conversation.ID) {
		t.Fatal("the conversation isn't held while it is answered")
	}
	if _, err := chat.CancelChat(t.Context(), conversation.ID, "earlier"); err == nil {
		t.Fatal("a delayed stop was accepted for a different turn")
	}
	turn, err := chat.CancelChat(t.Context(), conversation.ID, "t1")
	if err != nil || turn.Status != ChatCancelled || turn.Answer == nil || !turn.Answer.Stopped || turn.Answer.Text != "Partial" {
		t.Fatalf("cancelled turn = %+v, %v", turn, err)
	}
	if ended := events.ended(t); ended.Status != ChatCancelled {
		t.Fatalf("event = %+v", ended)
	}
	if history, _ := chat.ChatHistory(t.Context(), conversation.ID); len(history.Messages) != 2 {
		t.Fatalf("messages = %+v", history.Messages)
	}
}

func TestChatAndUpdateExcludeEachOther(t *testing.T) {
	chat, events, conversation := testChat(t, "s-1", &chatAgent{})
	engine := &testInstaller{}
	updates := newUpdateService("1.0.0", chat.gate)
	updates.engine, updates.available = engine, "1.1.0"

	// A question waiting for a slot already counts as work in progress.
	chat.slots <- struct{}{}
	send(t, chat, conversation.ID, "t1", "Why?")
	if err := updates.InstallUpdate(t.Context(), "1.1.0"); err == nil || engine.downloads != 0 {
		t.Fatal("an update started during a chat")
	}
	if _, err := chat.CancelChat(t.Context(), conversation.ID, "t1"); err != nil {
		t.Fatal(err)
	}
	events.ended(t)
	if err := updates.InstallUpdate(t.Context(), "1.1.0"); err != nil || engine.restarts != 1 {
		t.Fatalf("update after Stop: %v, restarts = %d", err, engine.restarts)
	}
	if err := chat.SendChatMessage(ChatRequest{Conversation: conversation.ID, TurnID: "t2", Message: "Again?"}); err == nil {
		t.Fatal("a chat started during an update")
	}
}

func TestChatRefusesConversationsNoReportUses(t *testing.T) {
	chat, _, _ := testChat(t, "s-1", &chatAgent{})
	for _, id := range []string{"", "../x", strings.Repeat("a", 32)} {
		if err := chat.SendChatMessage(ChatRequest{Conversation: id, TurnID: "t", Message: "Hi"}); err == nil {
			t.Errorf("conversation %q accepted", id)
		}
	}
}

func TestTerminalCommandContinuesTheSession(t *testing.T) {
	chat, _, conversation := testChat(t, "s-1", &chatAgent{})
	keeper := chat.conversations
	keeper.scheduleIdle(conversation.ID)
	launch, err := chat.ContinueInTerminal(t.Context(), TerminalRequest{Conversation: conversation.ID, Effort: review.EffortMedium})
	folder := chat.conversations.folder(conversation.ID)
	if err != nil || launch.Opened || launch.Command != "cd '"+folder+"' && '/bin/claude' '--resume' 's-1' '--effort' 'medium'" {
		t.Fatalf("launch = %+v, %v", launch, err)
	}
	keeper.scheduleIdle(conversation.ID)
	if _, timer := keeper.nextIdle(); timer != nil {
		t.Fatal("scheduled cleanup while the terminal may be reading the code")
	}
	withoutSession, _, conversation := testChat(t, "", &chatAgent{})
	if _, err := withoutSession.ContinueInTerminal(t.Context(), TerminalRequest{Conversation: conversation.ID}); err == nil {
		t.Fatal("a conversation without session was continued in a terminal")
	}
}

func TestKeeperRemovesOnlyConversationsNoReportUses(t *testing.T) {
	reviews := testReviewService(t)
	keeper := reviews.conversations
	store := reviews.store
	ctx := t.Context()

	shown, err := keeper.create(ctx, agent.KindCodex)
	if err != nil {
		t.Fatal(err)
	}
	running, err := keeper.create(ctx, agent.KindCodex)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []storage.Conversation{shown, running} {
		if err := os.MkdirAll(filepath.Join(keeper.folder(c.ID), "project"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	draft := storage.Draft{Primary: chatDraft}
	generation, _ := store.BeginReview(ctx, draft)
	run, _ := json.Marshal(map[string]any{"report": review.Report{Conversation: shown.ID}})
	if ok, err := saveRun(store, draft, generation, shown.ID, run); !ok || err != nil {
		t.Fatalf("save: %v, %v", ok, err)
	}
	keeper.release(shown.ID)
	select {
	case <-keeper.sweeps:
	default:
		t.Fatal("letting go of a conversation asked for no sweep")
	}

	// Another process's recent conversation is left alone, an old one isn't.
	other := storage.Conversation{ID: strings.Repeat("b", 32), Agent: "codex", Folders: "[]", Created: time.Now().UnixMilli()}
	old := storage.Conversation{ID: strings.Repeat("c", 32), Agent: "codex", Folders: "[]", Created: time.Now().Add(-2 * conversationGrace).UnixMilli()}
	for _, c := range []storage.Conversation{other, old} {
		if err := store.SaveConversation(ctx, c); err != nil {
			t.Fatal(err)
		}
	}

	if err := keeper.sweep(ctx); err != nil {
		t.Fatal(err)
	}
	for id, kept := range map[string]bool{shown.ID: true, running.ID: true, other.ID: true, old.ID: false} {
		if _, err := store.Conversation(ctx, id); (err == nil) != kept {
			t.Errorf("conversation %s kept = %v, want %v", id, err == nil, kept)
		}
	}

	// Once the check is let go of and replaced, its conversation goes.
	keeper.release(running.ID)
	if err := keeper.sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(keeper.folder(running.ID)); !os.IsNotExist(err) {
		t.Fatalf("the folder of a removed conversation remains: %v", err)
	}
	if _, err := os.Stat(keeper.folder(shown.ID)); err != nil {
		t.Fatalf("the folder of the shown report was removed: %v", err)
	}
}

func TestKeeperTidiesWhatAnEarlierRunLeft(t *testing.T) {
	reviews := testReviewService(t)
	keeper := reviews.conversations
	ctx := t.Context()
	kept, err := keeper.create(ctx, agent.KindClaude)
	if err != nil {
		t.Fatal(err)
	}
	if err := keeper.finish(ctx, kept.ID, review.Session{ID: "s", Folders: []review.CodeFolder{{Folder: "project"}}}); err != nil {
		t.Fatal(err)
	}
	draft := storage.Draft{Primary: chatDraft}
	generation, _ := reviews.store.BeginReview(ctx, draft)
	run, _ := json.Marshal(map[string]any{"report": review.Report{Conversation: kept.ID}})
	if ok, err := saveRun(reviews.store, draft, generation, kept.ID, run); !ok || err != nil {
		t.Fatalf("save: %v, %v", ok, err)
	}
	keeper.release(kept.ID)
	folder := keeper.folder(kept.ID)
	for _, path := range []string{filepath.Join(folder, "project"), filepath.Join(folder, "project~restoring")} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(folder, "project.diff"), []byte("diff"), 0o600); err != nil {
		t.Fatal(err)
	}
	stray := keeper.folder(strings.Repeat("d", 32))
	if err := os.MkdirAll(stray, 0o700); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * conversationGrace)
	if err := os.Chtimes(stray, past, past); err != nil {
		t.Fatal(err)
	}

	// Another process may be answering: the code of a recent message stays.
	now := time.Now()
	if _, err := reviews.store.AddChatMessage(ctx, kept.ID, storage.ChatMessage{Role: "user", Text: "Why?", At: now.UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	if err := keeper.tidy(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(folder, "project")); err != nil {
		t.Fatalf("the code of a conversation in use was removed: %v", err)
	}
	// Another process answers before the first deadline. The running
	// sweeper must defer cleanup again without another app startup.
	if _, err := reviews.store.AddChatMessage(ctx, kept.ID, storage.ChatMessage{Role: "assistant", Text: "Because.", At: now.Add(5 * time.Minute).UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	expire := func(at time.Time) {
		t.Helper()
		keeper.now = func() time.Time { return at }
		id, timer := keeper.nextIdle()
		if id != kept.ID {
			t.Fatalf("next idle conversation = %q, want %q", id, kept.ID)
		}
		select {
		case <-timer:
			if err := keeper.pruneIdle(ctx, id); err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("idle cleanup did not fire")
		}
	}
	expire(now.Add(chatIdle))
	if _, err := os.Stat(filepath.Join(folder, "project")); err != nil {
		t.Fatalf("recent answer lost its source: %v", err)
	}
	keeper.hold(kept.ID)
	if _, timer := keeper.nextIdle(); timer != nil {
		t.Fatal("scheduled cleanup during an active chat")
	}
	keeper.release(kept.ID)
	expire(now.Add(chatIdle + 5*time.Minute))
	if _, timer := keeper.nextIdle(); timer != nil {
		t.Fatal("cleanup still scheduled after pruning")
	}
	for path, exists := range map[string]bool{
		filepath.Join(folder, "project"): false, filepath.Join(folder, "project~restoring"): false,
		filepath.Join(folder, "project.diff"): true, stray: false,
	} {
		if _, err := os.Stat(path); (err == nil) != exists {
			t.Errorf("%s exists = %v, want %v", path, err == nil, exists)
		}
	}
}

func TestReportStaysWhenItsConversationCantBeKept(t *testing.T) {
	reviews := testReviewService(t)
	keeper := reviews.conversations
	conversation, err := keeper.create(t.Context(), agent.KindClaude)
	if err != nil {
		t.Fatal(err)
	}
	result := review.Result{Report: review.Report{Summary: "Checked."}, Session: review.Session{ID: "s"}}
	if report := reviews.keepConversation(conversation.ID, result); report.Conversation != conversation.ID {
		t.Fatalf("report = %+v", report)
	}

	// The conversation was removed meanwhile, so it can't be recorded.
	lost, err := keeper.create(t.Context(), agent.KindClaude)
	if err != nil {
		t.Fatal(err)
	}
	if err := reviews.store.DeleteConversation(t.Context(), lost.ID); err != nil {
		t.Fatal(err)
	}
	report := reviews.keepConversation(lost.ID, result)
	if report.Summary != "Checked." || report.Conversation != "" || keeper.isHeld(lost.ID) {
		t.Fatalf("report = %+v, held = %v", report, keeper.isHeld(lost.ID))
	}
}
