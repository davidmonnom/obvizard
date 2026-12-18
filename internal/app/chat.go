package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/application"

	"obvizard/internal/agent"
	"obvizard/internal/github"
	"obvizard/internal/review"
	"obvizard/internal/storage"
	"obvizard/internal/terminal"
	"obvizard/internal/tools"
)

const (
	// chatTimeout bounds one answer, the code restored included.
	chatTimeout = 10 * time.Minute
	// chatMaxTurns bounds the files the assistant reads for one answer.
	chatMaxTurns = 30
	// chatIdle is how long the restored code stays after the last answer.
	chatIdle = 30 * time.Minute
	// chatActivityLines is how many activity lines a turn keeps.
	chatActivityLines = 40
	// chatMessageLimit bounds a message, which goes into a prompt.
	chatMessageLimit = 20_000
	terminalTimeout  = 5 * time.Minute
)

// ChatStatus is where an answer stands.
type ChatStatus string

const (
	ChatPreparing ChatStatus = "preparing"
	ChatRunning   ChatStatus = "running"
	ChatDone      ChatStatus = "done"
	ChatError     ChatStatus = "error"
	ChatCancelled ChatStatus = "cancelled"
)

// ChatTurn is a message and its answer while it is written, sent to the page
// when it changes.
type ChatTurn struct {
	Conversation string     `json:"conversation"`
	TurnID       string     `json:"turnId"`
	Status       ChatStatus `json:"status"`
	// Question is the person's message, once saved.
	Question *storage.ChatMessage `json:"question,omitempty"`
	// Text is the answer so far.
	Text string `json:"text"`
	// Activity is what the assistant did, such as "Read · path".
	Activity []string `json:"activity"`
	// Answer is the saved answer, once the turn has ended with one.
	Answer *storage.ChatMessage `json:"answer,omitempty"`
	Error  string               `json:"error,omitempty"`
	// Unsent is a message that got no answer and wasn't kept, to write again.
	Unsent string `json:"unsent,omitempty"`
	// Resumable says, once the turn has ended, whether the assistant has a
	// conversation to continue in a terminal.
	Resumable bool `json:"resumable"`
}

func (turn ChatTurn) ended() bool {
	return turn.Status == ChatDone || turn.Status == ChatError || turn.Status == ChatCancelled
}

func (turn ChatTurn) copy() ChatTurn {
	turn.Activity = slices.Clone(turn.Activity)
	return turn
}

// ChatText is a piece of an answer being written.
type ChatText struct {
	Conversation string `json:"conversation"`
	TurnID       string `json:"turnId"`
	Delta        string `json:"delta"`
}

// ChatRequest sends a message about a finished check.
type ChatRequest struct {
	Conversation string `json:"conversation"`
	// TurnID tags the events of the answer.
	TurnID  string `json:"turnId"`
	Message string `json:"message"`
	// Workspace gives the paths to the assistants. The conversation always
	// continues with the assistant that wrote the report.
	Workspace WorkspaceConfig `json:"workspace"`
	// Effort is the effort configured in Settings, the one checks use too.
	Effort review.Effort `json:"effort,omitempty"`
}

// ChatHistory is a conversation as the page shows it.
type ChatHistory struct {
	// Agent is the assistant's program name, such as "Claude Code".
	Agent    string                `json:"agent"`
	Messages []storage.ChatMessage `json:"messages"`
	// Turn is the answer being written, or the last one that ended without a
	// saved answer.
	Turn *ChatTurn `json:"turn,omitempty"`
	// Resumable says whether the assistant has a conversation to continue in
	// a terminal.
	Resumable bool `json:"resumable"`
}

// TerminalRequest continues a conversation outside Obvizard.
type TerminalRequest struct {
	Conversation string          `json:"conversation"`
	Workspace    WorkspaceConfig `json:"workspace"`
	// Effort is the effort configured in Settings.
	Effort review.Effort `json:"effort,omitempty"`
	// Open starts a terminal; otherwise only the command is returned.
	Open bool `json:"open"`
}

// TerminalLaunch is the command that continues the conversation.
type TerminalLaunch struct {
	Command string `json:"command"`
	// Opened says whether a terminal runs it.
	Opened bool `json:"opened"`
}

// chatEntry is a turn with what stops it.
type chatEntry struct {
	turn   ChatTurn
	cancel context.CancelFunc
	done   chan struct{}
}

// ChatService answers questions about finished checks, with the assistant
// that wrote each report, still read-only.
type ChatService struct {
	store *storage.Store
	// gate counts each answer as work in progress.
	gate *activity
	// conversations keeps the analysis folders of the finished checks.
	conversations *conversationKeeper
	// code restores the code a check read.
	code codeSource
	// tools serves read-only tools to the assistants, or is nil.
	tools  *tools.Launcher
	events emitter
	ctx    context.Context
	slots  chan struct{}
	// assistant returns the assistant of a conversation, replaced in tests.
	assistant func(WorkspaceConfig) (agent.Agent, error)

	mu    sync.Mutex
	turns map[string]*chatEntry
}

// newChatService answers up to concurrent messages at once. Its slots are
// its own: an answer never waits for a long check.
func newChatService(store *storage.Store, gate *activity, conversations *conversationKeeper, code codeSource, launcher *tools.Launcher, concurrent int) *ChatService {
	return &ChatService{
		store: store, gate: gate, conversations: conversations, code: code, tools: launcher,
		ctx: context.Background(), slots: make(chan struct{}, concurrent), assistant: newAgent,
		turns: map[string]*chatEntry{},
	}
}

// ServiceStartup connects the service to the application's events.
func (s *ChatService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.events = application.Get().Event
	s.ctx = ctx
	return nil
}

// ChatHistory returns the messages of a conversation, and the answer being
// written if there is one.
func (s *ChatService) ChatHistory(ctx context.Context, conversationID string) (ChatHistory, error) {
	conversation, err := s.conversation(ctx, conversationID)
	if err != nil {
		return ChatHistory{}, err
	}
	messages, err := s.store.ChatMessages(ctx, conversationID)
	if err != nil {
		return ChatHistory{}, err
	}
	history := ChatHistory{
		Agent: agentName(agent.Kind(conversation.Agent)), Messages: messages, Resumable: conversation.Session != "",
	}
	s.mu.Lock()
	if entry, ok := s.turns[conversationID]; ok {
		turn := entry.turn.copy()
		history.Turn = &turn
	}
	s.mu.Unlock()
	return history, nil
}

// conversation returns a conversation that a saved report still refers to.
func (s *ChatService) conversation(ctx context.Context, id string) (storage.Conversation, error) {
	if !validConversationID(id) {
		return storage.Conversation{}, storage.ErrNoConversation
	}
	if _, err := s.store.ConversationRun(ctx, id); err != nil {
		return storage.Conversation{}, err
	}
	return s.store.Conversation(ctx, id)
}

// SendChatMessage saves the message and starts answering it, then returns:
// the answer arrives as events, tagged with request.TurnID.
func (s *ChatService) SendChatMessage(request ChatRequest) error {
	message := strings.TrimSpace(request.Message)
	switch {
	case request.TurnID == "":
		return errors.New("A message needs an identifier.")
	case message == "":
		return errors.New("Write a message first.")
	case utf8.RuneCountInString(message) > chatMessageLimit:
		return errors.New("This message is too long. Ask a shorter question.")
	}
	conversation, err := s.conversation(s.ctx, request.Conversation)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(s.ctx)
	entry := &chatEntry{
		turn:   ChatTurn{Conversation: conversation.ID, TurnID: request.TurnID, Status: ChatPreparing, Activity: []string{}},
		cancel: cancel, done: make(chan struct{}),
	}
	s.mu.Lock()
	if current, ok := s.turns[conversation.ID]; ok && !current.turn.ended() {
		s.mu.Unlock()
		cancel()
		return errors.New("Wait for the answer to the previous message.")
	}
	if !s.gate.begin() {
		s.mu.Unlock()
		cancel()
		return errors.New("Wait for Obvizard to finish updating before sending a message.")
	}
	s.turns[conversation.ID] = entry
	s.mu.Unlock()

	question, err := s.store.AddChatMessage(s.ctx, conversation.ID, storage.ChatMessage{Role: "user", Text: message, At: time.Now().UnixMilli()})
	if err != nil {
		s.mu.Lock()
		delete(s.turns, conversation.ID)
		s.mu.Unlock()
		s.gate.end()
		close(entry.done)
		cancel()
		return err
	}
	s.conversations.hold(conversation.ID)
	turn, _ := s.update(conversation.ID, request.TurnID, func(turn *ChatTurn) { turn.Question = &question })
	s.emitState(turn)
	go s.answer(ctx, cancel, entry, conversation, request.Workspace, effortOf(request.Effort), question)
	return nil
}

// A delayed Stop must never cancel the next turn in the same conversation.
func (s *ChatService) CancelChat(ctx context.Context, conversationID, turnID string) (ChatTurn, error) {
	s.mu.Lock()
	entry, ok := s.turns[conversationID]
	if !ok || entry.turn.TurnID != turnID {
		s.mu.Unlock()
		return ChatTurn{}, errors.New("This answer is no longer being written.")
	}
	s.mu.Unlock()
	entry.cancel()
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	select {
	case <-entry.done:
		s.mu.Lock()
		defer s.mu.Unlock()
		return entry.turn.copy(), nil
	case <-ctx.Done():
		return ChatTurn{}, ctx.Err()
	}
}

// update changes the turn of a conversation if it is still turnID, and
// returns a copy of it.
func (s *ChatService) update(conversationID, turnID string, change func(*ChatTurn)) (ChatTurn, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.turns[conversationID]
	if !ok || entry.turn.TurnID != turnID {
		return ChatTurn{}, false
	}
	change(&entry.turn)
	return entry.turn.copy(), true
}

func (s *ChatService) emitState(turn ChatTurn) {
	if s.events != nil && turn.TurnID != "" {
		s.events.Emit(EventChatState, turn)
	}
}

// answer writes the answer to question, then records how the turn ended.
func (s *ChatService) answer(ctx context.Context, cancel context.CancelFunc, entry *chatEntry, conversation storage.Conversation, workspace WorkspaceConfig, effort string, question storage.ChatMessage) {
	defer cancel()
	defer s.conversations.release(conversation.ID)
	turnID := entry.turn.TurnID
	observer := &chatObserver{service: s, ctx: ctx, conversation: conversation.ID, turnID: turnID, agent: assistantKind(agent.Kind(conversation.Agent))}
	result, restarted, err := s.write(ctx, conversation, workspace, effort, question, observer)
	// Stopped by the person, not by the app closing.
	stopped := ctx.Err() != nil && s.ctx.Err() == nil

	// The app context still works when the turn was stopped.
	var saved *storage.ChatMessage
	text := strings.TrimSpace(observer.text())
	switch {
	case err == nil:
		message, saveErr := s.store.AddChatMessage(s.ctx, conversation.ID, storage.ChatMessage{
			Role: "assistant", Text: result.Text, At: time.Now().UnixMilli(), Restarted: restarted, Usage: &result.Consumption,
		})
		if saveErr != nil {
			err = saveErr
		} else {
			saved = &message
		}
	case stopped && text != "":
		// What was written stays, marked as stopped.
		message, saveErr := s.store.AddChatMessage(s.ctx, conversation.ID, storage.ChatMessage{
			Role: "assistant", Text: text, At: time.Now().UnixMilli(), Restarted: restarted, Stopped: true,
		})
		if saveErr == nil {
			saved = &message
		}
	}
	// A question without any answer goes back to the composer, so it isn't
	// asked twice when the person tries again.
	unsent := ""
	if saved == nil {
		if deleteErr := s.store.DeleteChatMessage(s.ctx, conversation.ID, question.ID); deleteErr == nil {
			unsent = question.Text
		}
	}
	// The answer may have started a conversation, or not saved one.
	resumable := false
	if current, err := s.store.Conversation(s.ctx, conversation.ID); err == nil {
		resumable = current.Session != ""
	}
	turn, ok := s.update(conversation.ID, turnID, func(turn *ChatTurn) {
		turn.Answer = saved
		turn.Resumable = resumable
		turn.Unsent = unsent
		if unsent != "" {
			turn.Question = nil
		}
		switch {
		case saved != nil && err == nil:
			turn.Status, turn.Text = ChatDone, saved.Text
		case stopped:
			turn.Status = ChatCancelled
		default:
			turn.Status, turn.Error = ChatError, err.Error()
		}
	})
	s.gate.end()
	close(entry.done)
	s.conversations.scheduleIdle(conversation.ID)
	if ok {
		s.emitState(turn)
	}
}

// write restores the code, then continues the assistant's conversation, or
// starts a new one from the report when the assistant no longer has it.
func (s *ChatService) write(parent context.Context, conversation storage.Conversation, workspace WorkspaceConfig, effort string, question storage.ChatMessage, observer *chatObserver) (answer agent.ChatResult, restarted bool, err error) {
	ctx, stop := context.WithTimeout(parent, chatTimeout)
	defer stop()
	defer func() {
		if parent.Err() == nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = errors.New("The answer took longer than 10 minutes. Ask a narrower question.")
		}
	}()
	if !s.slot(ctx) {
		return agent.ChatResult{}, false, ctx.Err()
	}
	defer func() { <-s.slots }()

	assistant, dir, prompt, err := s.prepare(ctx, conversation, workspace, observer.Activity)
	if err != nil {
		return agent.ChatResult{}, false, err
	}
	turn, _ := s.update(conversation.ID, observer.turnID, func(turn *ChatTurn) { turn.Status = ChatRunning })
	s.emitState(turn)

	task := agent.ChatTask{Dir: dir, PromptPath: prompt, Session: conversation.Session, Message: question.Text, Effort: effort, MaxTurns: chatMaxTurns}
	if s.tools != nil {
		task.Tools = s.tools.Reopen(dir)
	}
	if conversation.Session != "" {
		result, err := assistant.Chat(ctx, task, observer)
		if err == nil {
			s.keepSession(conversation, result.Session)
			return result, false, nil
		}
		if !errors.Is(err, agent.ErrSessionNotFound) {
			return agent.ChatResult{}, false, err
		}
	}
	observer.Activity("Starting the conversation again from the report")
	task.Session = ""
	if task.Message, err = s.seed(ctx, conversation.ID, question); err != nil {
		return agent.ChatResult{}, false, err
	}
	result, err := assistant.Chat(ctx, task, observer)
	if err != nil {
		return agent.ChatResult{}, false, err
	}
	s.keepSession(conversation, result.Session)
	return result, true, nil
}

// effortOf is the effort to answer with: the one configured in Settings, or,
// as for a check, the lowest when none is given.
func effortOf(effort review.Effort) string {
	if !review.ValidEffort(string(effort)) {
		return string(review.EffortLow)
	}
	return string(effort)
}

// slot waits for a free slot, and reports false if ctx ended first.
func (s *ChatService) slot(ctx context.Context) bool {
	select {
	case s.slots <- struct{}{}:
		if ctx.Err() != nil {
			<-s.slots
			return false
		}
		return true
	case <-ctx.Done():
		return false
	}
}

// prepare finds the assistant that wrote the report, and restores the code
// it read. It returns the analysis folder and the conversation rules.
func (s *ChatService) prepare(ctx context.Context, conversation storage.Conversation, workspace WorkspaceConfig, progress func(string)) (agent.Agent, string, string, error) {
	workspace.Agent = agent.Kind(conversation.Agent)
	assistant, err := s.assistant(workspace)
	if err != nil {
		return nil, "", "", err
	}
	if err := assistant.CheckLogin(ctx); err != nil {
		return nil, "", "", err
	}
	var folders []review.CodeFolder
	if err := json.Unmarshal([]byte(conversation.Folders), &folders); err != nil {
		return nil, "", "", errors.New("The code of this check can't be found again.")
	}
	dir := s.conversations.folder(conversation.ID)
	token := github.Token(ctx)
	gh := github.NewClient(token, nil)
	report := func(message string) { progress("Preparing the code · " + message) }
	if err := review.Restore(ctx, s.code.reader(gh, token, nil), dir, folders, report); err != nil {
		return nil, "", "", err
	}
	prompt, err := review.WriteChatPrompt(dir)
	if err != nil {
		return nil, "", "", err
	}
	return assistant, dir, prompt, nil
}

// seed is the first message of a new conversation: the report, the messages
// before question, then question.
func (s *ChatService) seed(ctx context.Context, conversationID string, question storage.ChatMessage) (string, error) {
	saved, err := s.store.ConversationRun(ctx, conversationID)
	if err != nil {
		return "", err
	}
	run, ok := decodeRun(saved)
	if !ok {
		return "", errors.New("The report of this check can't be read again.")
	}
	report, err := json.Marshal(run.Report.WithoutRaw())
	if err != nil {
		return "", err
	}
	messages, err := s.store.ChatMessages(ctx, conversationID)
	if err != nil {
		return "", err
	}
	history := make([]review.Exchange, 0, len(messages))
	for _, message := range messages {
		if message.ID == question.ID {
			break
		}
		history = append(history, review.Exchange{Role: message.Role, Text: message.Text})
	}
	return review.SeedMessage(report, history, question.Text)
}

// keepSession records the assistant's conversation when it changed. The
// answer stands even if it can't be recorded: the next message starts again
// from the report.
func (s *ChatService) keepSession(conversation storage.Conversation, session string) {
	if session == conversation.Session {
		return
	}
	if err := s.store.SetConversationSession(s.ctx, conversation.ID, session); err != nil {
		slog.Warn("could not record the conversation of a check", "conversation", conversation.ID, "error", err)
	}
}

// ContinueInTerminal restores the code, then returns the command that
// continues the conversation, and opens it in a terminal when asked.
func (s *ChatService) ContinueInTerminal(ctx context.Context, request TerminalRequest) (TerminalLaunch, error) {
	ctx, stop := context.WithTimeout(ctx, terminalTimeout)
	defer stop()
	conversation, err := s.conversation(ctx, request.Conversation)
	if err != nil {
		return TerminalLaunch{}, err
	}
	if conversation.Session == "" {
		return TerminalLaunch{}, errors.New("Send a message here first: the assistant has no conversation to continue yet.")
	}
	s.conversations.hold(conversation.ID)
	defer s.conversations.release(conversation.ID)
	assistant, dir, _, err := s.prepare(ctx, conversation, request.Workspace, func(string) {})
	if err != nil {
		return TerminalLaunch{}, err
	}
	s.conversations.keepForTerminal(conversation.ID)
	argv := assistant.ResumeCommand(conversation.Session, effortOf(request.Effort))
	launch := TerminalLaunch{Command: terminal.Line(dir, argv)}
	if !request.Open {
		return launch, nil
	}
	if err := terminal.Open(ctx, dir, argv); err != nil {
		if errors.Is(err, terminal.ErrUnavailable) {
			return launch, nil
		}
		return TerminalLaunch{}, err
	}
	launch.Opened = true
	return launch, nil
}

// chatObserver keeps what the assistant writes and does, and sends it to the
// page while the turn runs.
type chatObserver struct {
	service      *ChatService
	ctx          context.Context
	conversation string
	turnID       string
	// agent is the assistant answering.
	agent agent.Kind
}

func (o *chatObserver) Activity(message string) {
	if o.ctx.Err() != nil {
		return
	}
	turn, ok := o.service.update(o.conversation, o.turnID, func(turn *ChatTurn) {
		turn.Activity = append(turn.Activity, message)
		if len(turn.Activity) > chatActivityLines {
			turn.Activity = slices.Delete(turn.Activity, 0, len(turn.Activity)-chatActivityLines)
		}
	})
	if ok {
		o.service.emitState(turn)
	}
}

func (o *chatObserver) Usage(usage agent.Usage) {
	if o.ctx.Err() == nil && o.service.events != nil {
		o.service.events.Emit(EventAssistantUsage, AssistantUsage{Agent: o.agent, Usage: usage})
	}
}

func (o *chatObserver) Text(delta string) {
	if o.ctx.Err() != nil {
		return
	}
	if _, ok := o.service.update(o.conversation, o.turnID, func(turn *ChatTurn) { turn.Text += delta }); ok && o.service.events != nil {
		o.service.events.Emit(EventChatText, ChatText{Conversation: o.conversation, TurnID: o.turnID, Delta: delta})
	}
}

// text is the answer written so far.
func (o *chatObserver) text() string {
	o.service.mu.Lock()
	defer o.service.mu.Unlock()
	if entry, ok := o.service.turns[o.conversation]; ok && entry.turn.TurnID == o.turnID {
		return entry.turn.Text
	}
	return ""
}
