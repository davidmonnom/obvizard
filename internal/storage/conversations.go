package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"obvizard/internal/agent"
)

// Conversation is what is needed to continue talking about a finished check:
// the assistant that wrote its report, its conversation and its code.
type Conversation struct {
	ID string `json:"id"`
	// Agent is the kind of assistant: claude or codex.
	Agent string `json:"agent"`
	// Session names the assistant's conversation, or is "" when it has none.
	Session string `json:"session"`
	// Folders lists the code folders of the check (review.CodeFolder), as
	// JSON. The column keeps its former name, snapshots.
	Folders string `json:"snapshots"`
	// Created is in Unix milliseconds.
	Created int64 `json:"created"`
}

// ChatMessage is one message of a conversation, as the person saw it.
type ChatMessage struct {
	ID int64 `json:"id"`
	// Role is user or assistant.
	Role string `json:"role"`
	Text string `json:"text"`
	// At is in Unix milliseconds.
	At int64 `json:"at"`
	// Restarted marks the first answer of a conversation started again from
	// the report, because the assistant no longer had the previous one.
	Restarted bool `json:"restarted,omitempty"`
	// Stopped marks an answer the person stopped before its end.
	Stopped bool `json:"stopped,omitempty"`
	// Usage is what the assistant used to answer, when it is known.
	Usage *agent.Consumption `json:"usage,omitempty"`
}

// ErrNoConversation reports that a conversation was removed.
var ErrNoConversation = errors.New("This conversation is no longer available. Run the check again to start a new one.")

// conversationOfReport reads the conversation a saved check refers to. Saved
// checks are the frontend's runs: the report is inside, and older ones may
// not be JSON at all.
const conversationOfReport = `CASE WHEN json_valid(reviews.report)
	THEN json_extract(reviews.report, '$.report.conversation') END`

// SaveConversation records the conversation of a check that just finished.
func (s *Store) SaveConversation(ctx context.Context, c Conversation) error {
	if c.ID == "" || c.Agent == "" || !json.Valid([]byte(c.Folders)) {
		return errors.New("invalid conversation")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO conversations(id, agent, session, snapshots, created)
		VALUES (?, ?, ?, ?, ?)`, c.ID, c.Agent, c.Session, c.Folders, c.Created)
	return err
}

// Conversation returns a conversation, or ErrNoConversation.
func (s *Store) Conversation(ctx context.Context, id string) (Conversation, error) {
	c := Conversation{ID: id}
	err := s.db.QueryRowContext(ctx, `SELECT agent, session, snapshots, created FROM conversations WHERE id = ?`, id).
		Scan(&c.Agent, &c.Session, &c.Folders, &c.Created)
	if errors.Is(err, sql.ErrNoRows) {
		return Conversation{}, ErrNoConversation
	}
	return c, err
}

// Conversations lists every conversation.
func (s *Store) Conversations(ctx context.Context) ([]Conversation, error) {
	return s.conversations(ctx, `SELECT id, agent, session, snapshots, created FROM conversations ORDER BY created`)
}

// UnreferencedConversations lists the conversations no saved check refers to
// any more: their check was removed, or replaced by a newer report. A check
// that is still running, or whose report isn't saved yet, has one too.
func (s *Store) UnreferencedConversations(ctx context.Context) ([]Conversation, error) {
	return s.conversations(ctx, `SELECT id, agent, session, snapshots, created FROM conversations c
		WHERE NOT EXISTS (SELECT 1 FROM reviews WHERE `+conversationOfReport+` = c.id)
		ORDER BY created`)
}

func (s *Store) conversations(ctx context.Context, query string) ([]Conversation, error) {
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Conversation{}
	for rows.Next() {
		var c Conversation
		if err := rows.Scan(&c.ID, &c.Agent, &c.Session, &c.Folders, &c.Created); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// FinishConversation records the conversation and the code of a check that
// ended well.
func (s *Store) FinishConversation(ctx context.Context, id, session, folders string) error {
	if !json.Valid([]byte(folders)) {
		return errors.New("invalid conversation")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE conversations SET session = ?, snapshots = ? WHERE id = ?`, session, folders, id)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count == 0 {
		return errors.Join(err, ErrNoConversation)
	}
	return nil
}

// SetConversationSession records the assistant's conversation, when a new
// one replaced the previous.
func (s *Store) SetConversationSession(ctx context.Context, id, session string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE conversations SET session = ? WHERE id = ?`, session, id)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count == 0 {
		return errors.Join(err, ErrNoConversation)
	}
	return nil
}

// DeleteConversation removes a conversation and its messages.
func (s *Store) DeleteConversation(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM chat_messages WHERE conversation = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM conversations WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// ConversationReport returns the report of the saved check that refers to
// the conversation, as JSON.
func (s *Store) ConversationReport(ctx context.Context, id string) (json.RawMessage, error) {
	var report string
	err := s.db.QueryRowContext(ctx, `SELECT json_extract(reviews.report, '$.report') FROM reviews
		WHERE `+conversationOfReport+` = ? LIMIT 1`, id).Scan(&report)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoConversation
	}
	return json.RawMessage(report), err
}

// AddChatMessage saves a message at the end of a conversation that exists.
func (s *Store) AddChatMessage(ctx context.Context, conversation string, message ChatMessage) (ChatMessage, error) {
	if message.Role != "user" && message.Role != "assistant" {
		return ChatMessage{}, errors.New("invalid chat message")
	}
	usage := ""
	if message.Usage != nil {
		data, err := json.Marshal(message.Usage)
		if err != nil {
			return ChatMessage{}, err
		}
		usage = string(data)
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO chat_messages(conversation, role, text, at, restarted, stopped, usage)
		SELECT id, ?, ?, ?, ?, ?, ? FROM conversations WHERE id = ?`,
		message.Role, message.Text, message.At, message.Restarted, message.Stopped, usage, conversation)
	if err != nil {
		return ChatMessage{}, err
	}
	if count, err := result.RowsAffected(); err != nil || count == 0 {
		return ChatMessage{}, errors.Join(err, ErrNoConversation)
	}
	message.ID, err = result.LastInsertId()
	return message, err
}

// DeleteChatMessage removes a message, such as a question that got no answer.
func (s *Store) DeleteChatMessage(ctx context.Context, conversation string, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM chat_messages WHERE conversation = ? AND id = ?`, conversation, id)
	return err
}

// LastChatMessageAt reads just the timestamp needed for idle cleanup, or zero
// for a conversation with no messages.
func (s *Store) LastChatMessageAt(ctx context.Context, conversation string) (int64, error) {
	var at int64
	err := s.db.QueryRowContext(ctx, `SELECT at FROM chat_messages
		WHERE conversation = ? ORDER BY id DESC LIMIT 1`, conversation).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return at, err
}

// ChatMessages returns the messages of a conversation, oldest first.
func (s *Store) ChatMessages(ctx context.Context, conversation string) ([]ChatMessage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, role, text, at, restarted, stopped, usage FROM chat_messages
		WHERE conversation = ? ORDER BY id`, conversation)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages := []ChatMessage{}
	for rows.Next() {
		var m ChatMessage
		var usage string
		if err := rows.Scan(&m.ID, &m.Role, &m.Text, &m.At, &m.Restarted, &m.Stopped, &usage); err != nil {
			return nil, err
		}
		// A usage that can't be read is only left out.
		if usage != "" {
			var u agent.Consumption
			if json.Unmarshal([]byte(usage), &u) == nil {
				m.Usage = &u
			}
		}
		messages = append(messages, m)
	}
	return messages, rows.Err()
}
