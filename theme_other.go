//go:build !windows

package main

import "github.com/wailsapp/wails/v3/pkg/application"

func systemDarkMode() bool { return false }

func setTitleBarDark(*application.WebviewWindow, bool) {}
