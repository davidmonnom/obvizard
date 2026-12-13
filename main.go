//go:build (darwin && arm64 && !ios) || (linux && amd64 && !android)

// Obvizard takes a first pass at GitHub pull requests with Claude Code and
// points out obvious bugs and clear points of attention.
package main

import (
	"embed"
	"log"
	"os"
	"regexp"

	"github.com/wailsapp/wails/v3/pkg/application"

	"obvizard/internal/app"
	"obvizard/internal/formername"
	"obvizard/internal/sandbox"
	"obvizard/internal/sourcecache"
	"obvizard/internal/storage"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/config.yml
var buildConfig string

// Use the same version as the sidebar, including for local production builds.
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

// concurrentReviews is how many checks run at once.
const concurrentReviews = 2

func main() {
	// Obvizard also starts itself as the read-only sandbox helper on Linux.
	sandbox.RunIfRequested()
	cacheRoot, err := sourcecache.DefaultRoot()
	if err != nil {
		log.Fatal(err)
	}
	databasePath, err := storage.DefaultPath()
	if err != nil {
		log.Fatal(err)
	}
	cache := sourcecache.New(cacheRoot, sourcecache.DefaultLimit)
	saved := app.NewStorageService(databasePath)
	reviews := app.NewReviewService(cache, concurrentReviews, saved)

	obvizard := application.New(application.Options{
		Name:        "Obvizard",
		Description: "Catch the obvious before you review: a first pass on GitHub pull requests",
		Services: []application.Service{
			application.NewService(&app.WorkspaceService{}),
			application.NewService(saved),
			application.NewService(app.NewSourceCacheService(cache)),
			application.NewService(reviews),
			application.NewService(app.NewUpdateService(appVersion(), reviews)),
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
	window := obvizard.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Obvizard",
		Width:            1320,
		Height:           850,
		MinWidth:         800,
		MinHeight:        600,
		BackgroundColour: application.NewRGB(250, 248, 255),
		// On macOS the page draws its own 52 px bands under the native window
		// buttons and marks them draggable with --wails-draggable. Linux keeps
		// the native title bar, and the page folds those bands.
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarHiddenInset,
		},
		Linux: application.LinuxWindow{
			Icon: icon,
		},
		URL: "/",
	})
	hideToolbarInFullScreen(window)

	if err := obvizard.Run(); err != nil {
		log.Fatal(err)
	}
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
		log.Printf("could not move the data saved under the former name: %v", err)
	}
}
