package app

import (
	"obvizard/internal/archivecache"
	"obvizard/internal/gitrepo"
	"obvizard/internal/storage"
)

// Config is what the services are built from.
type Config struct {
	// Version is the application's, shown by the page and compared with
	// the releases.
	Version string
	// DatabasePath is the SQLite file, opened when the services start.
	DatabasePath string
	// SessionsRoot holds the analysis folder of every check that can be
	// continued.
	SessionsRoot string
	// Archives are the code archives downloaded without Git.
	Archives *archivecache.Cache
	// Repositories are the Git clones checks read, or nil without Git.
	Repositories *gitrepo.Store
	// ConcurrentReviews is how many checks run at once, and ConcurrentChats
	// how many answers are written at once.
	ConcurrentReviews int
	ConcurrentChats   int
}

// Services are the Wails services, which main registers in this order: the
// storage service opens the database the next ones read at their own startup.
// Each one is given what it uses, here and nowhere else: none reaches into
// another.
type Services struct {
	Workspace *WorkspaceService
	Storage   *StorageService
	CodeCache *CodeCacheService
	Reviews   *ReviewService
	Chat      *ChatService
	Updates   *UpdateService

	// What the services share, kept for the tests.
	store         *storage.Store
	gate          *activity
	conversations *conversationKeeper
}

// NewServices builds the services. Nothing is opened or started before Wails
// starts them.
func NewServices(config Config) *Services {
	store := storage.New(config.DatabasePath)
	gate := &activity{}
	conversations := newConversationKeeper(config.SessionsRoot, store)
	code := codeSource{archives: config.Archives, repositories: config.Repositories}
	launcher := newLauncher(config.Repositories)
	return &Services{
		Workspace: &WorkspaceService{repositories: config.Repositories},
		// A queue that changes can leave a conversation without its report.
		Storage:   newStorageService(store, config.Version, conversations.sweepSoon),
		CodeCache: newCodeCacheService(config.Archives, config.Repositories),
		Reviews:   newReviewService(store, gate, conversations, code, launcher, config.ConcurrentReviews),
		Chat:      newChatService(store, gate, conversations, code, launcher, config.ConcurrentChats),
		Updates:   newUpdateService(config.Version, gate),
		store:     store, gate: gate, conversations: conversations,
	}
}
