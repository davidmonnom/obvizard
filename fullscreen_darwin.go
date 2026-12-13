//go:build darwin && arm64 && !ios && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

// The window's NSToolbar only exists to inset the traffic lights. In full
// screen macOS reveals it on hover as a tall opaque band over the page, so it
// is hidden there: the reveal is then only the menu bar and the thin title bar.
static void obvizardShowToolbar(void *window, bool visible) {
	dispatch_async(dispatch_get_main_queue(), ^{
		NSToolbar *toolbar = [(NSWindow *)window toolbar];
		if (toolbar != nil) {
			[toolbar setVisible:visible];
		}
	});
}
*/
import "C"

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// hideToolbarInFullScreen hides the native toolbar while the window is in full
// screen, and brings it back as it leaves, before the window buttons move back.
// The page is told too (data-fullscreen on its root): without window buttons,
// it folds the empty band it keeps for them, so the logo moves to the top.
func hideToolbarInFullScreen(window *application.WebviewWindow) {
	set := func(fullScreen bool) func(*application.WindowEvent) {
		return func(*application.WindowEvent) {
			if native := window.NativeWindow(); native != nil {
				C.obvizardShowToolbar(native, C.bool(!fullScreen))
			}
			if fullScreen {
				window.ExecJS(`document.documentElement.dataset.fullscreen = "true"`)
			} else {
				window.ExecJS(`delete document.documentElement.dataset.fullscreen`)
			}
		}
	}
	window.OnWindowEvent(events.Mac.WindowWillEnterFullScreen, set(true))
	window.OnWindowEvent(events.Mac.WindowWillExitFullScreen, set(false))
}
