//go:build (linux && amd64 && !android) || (darwin && arm64 && !ios && !cgo)

package main

import "github.com/wailsapp/wails/v3/pkg/application"

func configureWindow(app *application.App, options application.WebviewWindowOptions) {
	options.BackgroundColour = application.NewRGB(250, 248, 255)
	app.Window.NewWithOptions(options)
}
