//go:build darwin && arm64 && !ios && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

// The default AppKit material can look solid. Use the sidebar material for
// the blur Wails already installed, without dimming the web view above it.
static void obvizardStyleBackdrop(void *window) {
	NSWindow *native = (NSWindow *)window;
	dispatch_async(dispatch_get_main_queue(), ^{
		for (NSView *view in native.contentView.subviews) {
			if ([view isKindOfClass:[NSVisualEffectView class]]) {
				NSVisualEffectView *blur = (NSVisualEffectView *)view;
				blur.material = NSVisualEffectMaterialSidebar;
				break;
			}
		}
	});
}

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

func configureWindow(app *application.App, options application.WebviewWindowOptions) {
	// Leave the native canvas clear beneath the blur. The page draws the
	// draggable title bar underneath the inset window buttons.
	options.BackgroundColour = application.NewRGBA(0, 0, 0, 0)
	options.BackgroundType = application.BackgroundTypeTranslucent
	options.Mac = application.MacWindow{
		TitleBar: application.MacTitleBarHiddenInset,
		Backdrop: application.MacBackdropTranslucent,
	}
	window := app.Window.NewWithOptions(options)
	window.OnWindowEvent(events.Mac.WebViewDidCommitNavigation, func(*application.WindowEvent) {
		if native := window.NativeWindow(); native != nil {
			C.obvizardStyleBackdrop(native)
		}
	})
	hideToolbarInFullScreen(window)
}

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
