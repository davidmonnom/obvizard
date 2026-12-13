//go:build (linux && amd64 && !android) || (darwin && arm64 && !ios && !cgo)

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// hideToolbarInFullScreen only matters for the macOS toolbar.
func hideToolbarInFullScreen(*application.WebviewWindow) {}
