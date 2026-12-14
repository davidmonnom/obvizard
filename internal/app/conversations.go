package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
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
// reviewTimeout, and its report is saved right after.
const conversationGrace = time.Hour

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
	saved *StorageService
	// now is the clock, replaced in tests.
	now func() time.Time

	mu sync.Mutex
	// held are conversations in use: a check that hasn't been saved yet, or
	// a message being answered. They are never removed.
	held map[string]int
	// mine are the conversations this process created, whose checks it
	// knows: they need no grace period.
	mine map[string]bool

	sweeps chan struct{}
}

func newConversationKeeper(root string, saved *StorageService) *conversationKeeper {
	return &conversationKeeper{
		root: root, saved: saved, now: time.Now,
		held: map[string]int{}, mine: map[string]bool{}, sweeps: make(chan struct{}, 1),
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
	if kind == "" {
		kind = agent.KindClaude
	}
	conversation := storage.Conversation{
		ID: hex.EncodeToString(id[:]), Agent: string(kind), Snapshots: "[]", Created: k.now().UnixMilli(),
	}
	k.hold(conversation.ID)
	k.mu.Lock()
	k.mine[conversation.ID] = true
	k.mu.Unlock()
	if err := k.saved.store.SaveConversation(ctx, conversation); err != nil {
		k.release(conversation.ID)
		return storage.Conversation{}, err
	}
	return conversation, nil
}

// finish records what a check that ended well needs to be continued.
func (k *conversationKeeper) finish(ctx context.Context, id string, session review.Session) error {
	snapshots, err := json.Marshal(session.Snapshots)
	if err != nil {
		return err
	}
	return k.saved.store.FinishConversation(ctx, id, session.ID, string(snapshots))
}

func (k *conversationKeeper) hold(id string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.held[id]++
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
	errs = append(errs, os.RemoveAll(folder), k.saved.store.DeleteConversation(ctx, conversation.ID))
	k.mu.Lock()
	delete(k.mine, conversation.ID)
	k.mu.Unlock()
	return errors.Join(errs...)
}

// recentlyUsed says whether a conversation had a message lately. A question is
// saved before its answer starts, and an answer lasts at most chatTimeout.
func (k *conversationKeeper) recentlyUsed(ctx context.Context, id string) bool {
	messages, err := k.saved.store.ChatMessages(ctx, id)
	if err != nil || len(messages) == 0 {
		return err != nil
	}
	return messages[len(messages)-1].At > k.now().Add(-chatIdle).UnixMilli()
}

// sweep removes the conversations no saved report refers to, except those in
// use, and those another process may still be saving.
func (k *conversationKeeper) sweep(ctx context.Context) error {
	unreferenced, err := k.saved.store.UnreferencedConversations(ctx)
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
		if _, err := k.saved.store.ConversationReport(ctx, conversation.ID); !errors.Is(err, storage.ErrNoConversation) {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, k.discard(ctx, conversation))
	}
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
		log.Printf("could not tidy the saved conversations: %v", err)
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-k.sweeps:
				if err := k.sweep(ctx); err != nil && ctx.Err() == nil {
					log.Printf("could not remove the conversations no check uses: %v", err)
				}
			}
		}
	}()
}

// tidy removes the code a previous run left in the analysis folders, and the
// folders no conversation owns, then sweeps. Another Obvizard process may be
// answering in a conversation with a recent message: its code stays.
func (k *conversationKeeper) tidy(ctx context.Context) error {
	conversations, err := k.saved.store.Conversations(ctx)
	if err != nil {
		return err
	}
	known := make(map[string]bool, len(conversations))
	var errs []error
	for _, conversation := range conversations {
		known[conversation.ID] = true
		if k.isHeld(conversation.ID) || k.recentlyUsed(ctx, conversation.ID) {
			continue
		}
		var snapshots []review.Snapshot
		if json.Unmarshal([]byte(conversation.Snapshots), &snapshots) == nil {
			errs = append(errs, review.Prune(k.folder(conversation.ID), snapshots))
		}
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
