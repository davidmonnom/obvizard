package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"obvizard/internal/agent"
	"obvizard/internal/claude"
	"obvizard/internal/review"
	"obvizard/internal/storage"
)

// conversationGrace protects the conversations of checks another Obvizard
// process may still be running or saving: a check lasts at most
// checkTimeout, and its report is saved right after.
const conversationGrace = checkTimeout + time.Hour

// SessionsRoot is the folder that holds the analysis folder of every check
// that can be continued.
func SessionsRoot() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "Obvizard", "sessions"), nil
}

// conversationKeeper keeps the conversations of finished checks, with their
// analysis folders, as long as a saved report refers to them.
type conversationKeeper struct {
	root  string
	store *storage.Store
	// now is the clock, replaced in tests.
	now func() time.Time

	mu sync.Mutex
	// held are conversations in use: a check that hasn't been saved yet, or
	// a message being answered. They are never removed.
	held map[string]int
	// mine are the conversations this process created, whose checks it
	// knows: they need no grace period.
	mine map[string]bool
	// Both restored chats and recent chats found at startup use the same
	// deadlines. A terminal may read the code until the next app launch.
	idle      map[string]time.Time
	terminals map[string]bool
	pruning   map[string]chan struct{}

	sweeps chan struct{}
}

func newConversationKeeper(root string, store *storage.Store) *conversationKeeper {
	return &conversationKeeper{
		root: root, store: store, now: time.Now,
		held: map[string]int{}, mine: map[string]bool{},
		idle: map[string]time.Time{}, terminals: map[string]bool{}, pruning: map[string]chan struct{}{},
		sweeps: make(chan struct{}, 1),
	}
}

// folder is the analysis folder of a conversation.
func (k *conversationKeeper) folder(id string) string {
	return filepath.Join(k.root, id)
}

// validConversationID accepts only the IDs create makes, so an ID never
// names another folder.
func validConversationID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

// create records a new conversation for a check that starts, and holds it.
func (k *conversationKeeper) create(ctx context.Context, kind agent.Kind) (storage.Conversation, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return storage.Conversation{}, err
	}
	conversation := storage.Conversation{
		ID: hex.EncodeToString(id[:]), Agent: string(assistantKind(kind)), Folders: "[]", Created: k.now().UnixMilli(),
	}
	k.hold(conversation.ID)
	k.mu.Lock()
	k.mine[conversation.ID] = true
	k.mu.Unlock()
	if err := k.store.SaveConversation(ctx, conversation); err != nil {
		k.release(conversation.ID)
		return storage.Conversation{}, err
	}
	return conversation, nil
}

// finish records what a check that ended well needs to be continued.
func (k *conversationKeeper) finish(ctx context.Context, id string, session review.Session) error {
	folders, err := json.Marshal(session.Folders)
	if err != nil {
		return err
	}
	return k.store.FinishConversation(ctx, id, session.ID, string(folders))
}

func (k *conversationKeeper) hold(id string) {
	k.mu.Lock()
	k.held[id]++
	done := k.pruning[id]
	k.mu.Unlock()
	// Never restore a folder while the previous copy is being removed.
	if done != nil {
		<-done
	}
}

// release lets go of a conversation, which the sweep it asks for removes if
// no saved report refers to it.
func (k *conversationKeeper) release(id string) {
	k.mu.Lock()
	if k.held[id] <= 1 {
		delete(k.held, id)
	} else {
		k.held[id]--
	}
	k.mu.Unlock()
	k.sweepSoon()
}

func (k *conversationKeeper) isHeld(id string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.held[id] > 0
}

// discard removes a conversation: the assistant's transcripts, its analysis
// folder and its messages. Claude Code's transcripts are found from the
// folder, so they go first.
func (k *conversationKeeper) discard(ctx context.Context, conversation storage.Conversation) error {
	if !validConversationID(conversation.ID) {
		return errors.New("invalid conversation")
	}
	folder := k.folder(conversation.ID)
	var errs []error
	if agent.Kind(conversation.Agent) == agent.KindClaude {
		errs = append(errs, claude.RemoveTranscripts(folder))
	}
	errs = append(errs, os.RemoveAll(folder), k.store.DeleteConversation(ctx, conversation.ID))
	k.mu.Lock()
	delete(k.mine, conversation.ID)
	delete(k.idle, conversation.ID)
	delete(k.terminals, conversation.ID)
	k.mu.Unlock()
	return errors.Join(errs...)
}

// scheduleIdle runs before release, which wakes the sweeper.
func (k *conversationKeeper) scheduleIdle(id string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.terminals[id] {
		k.idle[id] = k.now().Add(chatIdle)
	}
}

func (k *conversationKeeper) keepForTerminal(id string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.terminals[id] = true
	delete(k.idle, id)
}

func (k *conversationKeeper) nextIdle() (string, <-chan time.Time) {
	k.mu.Lock()
	defer k.mu.Unlock()
	var next string
	for id, deadline := range k.idle {
		if k.held[id] == 0 && (next == "" || deadline.Before(k.idle[next])) {
			next = id
		}
	}
	if next == "" {
		return "", nil
	}
	return next, time.After(k.idle[next].Sub(k.now()))
}

// pruneIdle rechecks the last message at expiry in case another process
// has continued this conversation since startup.
func (k *conversationKeeper) pruneIdle(ctx context.Context, id string) error {
	k.mu.Lock()
	if k.held[id] > 0 || k.terminals[id] || k.idle[id].After(k.now()) {
		k.mu.Unlock()
		return nil
	}
	delete(k.idle, id)
	done := make(chan struct{})
	k.pruning[id] = done
	k.mu.Unlock()
	defer func() {
		k.mu.Lock()
		delete(k.pruning, id)
		close(done)
		k.mu.Unlock()
	}()

	last, err := k.store.LastChatMessageAt(ctx, id)
	if err != nil {
		return err
	}
	if deadline := time.UnixMilli(last).Add(chatIdle); deadline.After(k.now()) {
		k.mu.Lock()
		k.idle[id] = deadline
		k.mu.Unlock()
		return nil
	}
	conversation, err := k.store.Conversation(ctx, id)
	if errors.Is(err, storage.ErrNoConversation) {
		return nil
	}
	if err != nil {
		return err
	}
	var folders []review.CodeFolder
	if err := json.Unmarshal([]byte(conversation.Folders), &folders); err != nil {
		return err
	}
	return review.Prune(k.folder(id), folders)
}

// sweep removes the conversations no saved report refers to, except those in
// use, and those another process may still be saving.
func (k *conversationKeeper) sweep(ctx context.Context) error {
	unreferenced, err := k.store.UnreferencedConversations(ctx)
	if err != nil {
		return err
	}
	cutoff := k.now().Add(-conversationGrace).UnixMilli()
	var errs []error
	for _, conversation := range unreferenced {
		k.mu.Lock()
		mine := k.mine[conversation.ID]
		k.mu.Unlock()
		if k.isHeld(conversation.ID) || (!mine && conversation.Created > cutoff) {
			continue
		}
		// A check releases its conversation only once its report is saved, so
		// a report saved since the list was read is found here.
		if _, err := k.store.ConversationRun(ctx, conversation.ID); !errors.Is(err, storage.ErrNoConversation) {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, k.discard(ctx, conversation))
	}
	// The skill documents the removed conversations alone linked to go too.
	errs = append(errs, review.PruneSkillStore(k.root))
	return errors.Join(errs...)
}

// sweepSoon asks the sweeper to run, without waiting for it.
func (k *conversationKeeper) sweepSoon() {
	select {
	case k.sweeps <- struct{}{}:
	default:
	}
}

// start tidies what an earlier run left, then sweeps whenever asked, until
// ctx ends.
func (k *conversationKeeper) start(ctx context.Context) {
	if err := k.tidy(ctx); err != nil {
		slog.Warn("could not tidy the saved conversations", "error", err)
	}
	go func() {
		for {
			id, idle := k.nextIdle()
			select {
			case <-idle:
				if err := k.pruneIdle(ctx, id); err != nil && ctx.Err() == nil {
					slog.Warn("could not remove the code of a quiet conversation", "conversation", id, "error", err)
				}
			case <-ctx.Done():
				return
			case <-k.sweeps:
				if err := k.sweep(ctx); err != nil && ctx.Err() == nil {
					slog.Warn("could not remove the conversations no check uses", "error", err)
				}
			}
		}
	}()
}

// tidy removes the code a previous run left in the analysis folders, and the
// folders no conversation owns, then sweeps. Another Obvizard process may be
// answering in a conversation with a recent message: its code stays.
func (k *conversationKeeper) tidy(ctx context.Context) error {
	conversations, err := k.store.Conversations(ctx)
	if err != nil {
		return err
	}
	known := make(map[string]bool, len(conversations))
	var errs []error
	for _, conversation := range conversations {
		known[conversation.ID] = true
		errs = append(errs, k.pruneIdle(ctx, conversation.ID))
	}
	entries, err := os.ReadDir(k.root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, err)
	}
	cutoff := k.now().Add(-conversationGrace)
	for _, entry := range entries {
		name := entry.Name()
		if known[name] || !entry.IsDir() || !validConversationID(name) {
			continue
		}
		// A folder without a conversation is a check that never finished,
		// unless another process just created it.
		if info, err := entry.Info(); err != nil || info.ModTime().After(cutoff) {
			continue
		}
		errs = append(errs, claude.RemoveTranscripts(k.folder(name)), os.RemoveAll(k.folder(name)))
	}
	return errors.Join(append(errs, k.sweep(ctx))...)
}
