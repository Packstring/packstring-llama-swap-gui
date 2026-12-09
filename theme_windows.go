package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

// systemDarkMode reports whether Windows apps are set to dark mode.
func systemDarkMode() bool { return w32.IsCurrentlyDarkMode() }

// setTitleBarDark switches the window's title bar between light and dark.
// It must run on the main thread.
func setTitleBarDark(w *application.WebviewWindow, dark bool) {
	hwnd := uintptr(w.NativeWindow())
	if hwnd == 0 || w32.IsCurrentlyHighContrastMode() {
		return
	}
	if dark && w32.AllowDarkModeForWindow != nil {
		w32.AllowDarkModeForWindow(hwnd, true)
	}
	w32.SetTheme(hwnd, dark)
}
