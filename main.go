//go:build (darwin && arm64 && !ios) || (linux && amd64 && !android)

// Obvizard takes a first pass at GitHub pull requests with Claude Code or
// Codex and points out obvious bugs and clear points of attention.
package main

import (
	"context"
	"embed"
	"fmt"
	"log/slog"
	"os"
	"regexp"

	"github.com/wailsapp/wails/v3/pkg/application"

	"obvizard/internal/app"
	"obvizard/internal/archivecache"
	"obvizard/internal/formername"
	"obvizard/internal/gitrepo"
	"obvizard/internal/sandbox"
	"obvizard/internal/storage"
	"obvizard/internal/webkit"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/config.yml
var buildConfig string

// appVersion is the version under info: in build/config.yml. The page takes
// it from here, so the sidebar and the updater never disagree.
func appVersion() string {
	match := regexp.MustCompile(`(?ms)^info:.*?^  version: "([^"]+)"`).FindStringSubmatch(buildConfig)
	if len(match) != 2 {
		return ""
	}
	return match[1]
}

// icon is the window icon on Linux; macOS takes it from the app bundle.
//
//go:embed build/appicon.png
var icon []byte

// concurrentReviews is how many checks run at once, and concurrentChats how
// many answers about finished checks are written at once.
const (
	concurrentReviews = 2
	concurrentChats   = 2
)

func main() {
	// Obvizard also starts itself as the read-only sandbox helper on Linux.
	sandbox.RunIfRequested()
	// And as the tool server an assistant starts.
	app.RunToolsIfRequested()
	cacheRoot, err := archivecache.DefaultRoot()
	if err != nil {
		fatal(err)
	}
	databasePath, err := storage.DefaultPath()
	if err != nil {
		fatal(err)
	}
	sessionsRoot, err := app.SessionsRoot()
	if err != nil {
		fatal(err)
	}
	services := app.NewServices(app.Config{
		Version: appVersion(), DatabasePath: databasePath, SessionsRoot: sessionsRoot,
		Archives: archivecache.New(cacheRoot, archivecache.DefaultLimit), Repositories: repositories(),
		ConcurrentReviews: concurrentReviews, ConcurrentChats: concurrentChats,
	})

	obvizard := application.New(application.Options{
		Name:        "Obvizard",
		Description: "Catch the obvious before you review: a first pass on GitHub pull requests",
		Services: []application.Service{
			application.NewService(services.Workspace),
			// The storage service opens the database the next ones read at startup.
			application.NewService(services.Storage),
			application.NewService(services.CodeCache),
			application.NewService(services.Reviews),
			application.NewService(services.Chat),
			application.NewService(services.Updates),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	// application.New handles updater helpers before any user data is moved.
	moveFormerData()
	// WebKit aborts without an error when it can't start its sandbox, so say
	// why and how to fix it before opening the window.
	if err := webkit.Check(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	options := application.WebviewWindowOptions{
		Title:     "Obvizard",
		Width:     1520,
		Height:    850,
		MinWidth:  800,
		MinHeight: 600,
		URL:       "/",
		Linux:     application.LinuxWindow{Icon: icon},
	}
	configureWindow(obvizard, options)

	if err := obvizard.Run(); err != nil {
		fatal(err)
	}
}

// fatal reports why Obvizard can't start or go on, and stops it.
func fatal(err error) {
	slog.Error("Obvizard stopped", "error", err)
	os.Exit(1)
}

// moveFormerData moves what the app saved under its former name. If it can't,
// Obvizard starts afresh and the former data stays where it was.
func moveFormerData() {
	config, configErr := os.UserConfigDir()
	cache, cacheErr := os.UserCacheDir()
	if configErr != nil || cacheErr != nil {
		return
	}
	if err := formername.MoveData(config, cache); err != nil {
		slog.Warn("could not move the data saved under the former name", "error", err)
	}
}

// repositories are the Git clones checks read their code from, or nil when
// Git is missing: checks then download archives, without history.
func repositories() *gitrepo.Store {
	root, err := gitrepo.DefaultRoot()
	if err != nil {
		slog.Warn("checks will read archives without Git history", "error", err)
		return nil
	}
	git, err := gitrepo.Find(context.Background())
	if err != nil {
		slog.Warn("checks will read archives without Git history", "error", err)
		return nil
	}
	return gitrepo.New(root, git)
}
