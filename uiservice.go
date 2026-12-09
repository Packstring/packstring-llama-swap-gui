package main

import (
	"math"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Zoom limits: 50 % to 200 %, in 10 % steps.
const (
	minZoom  = 0.5
	maxZoom  = 2.0
	zoomStep = 0.1
)

// UIService holds window-level preferences, including the text size and README images.
// It uses WebView2's own zoom (like browser zoom), so everything scales
// together, the Monaco editor included.
type UIService struct {
	st     *settingsStore
	window *application.WebviewWindow // set by main once the window exists
}

// Version returns the Packstring version embedded in this build.
func (u *UIService) Version() string { return packstringVersion }

func clampZoom(z float64) float64 {
	if z <= 0 || math.IsNaN(z) {
		return 1
	}
	z = math.Round(z/zoomStep) * zoomStep
	return math.Max(minZoom, math.Min(maxZoom, z))
}

// Zoom returns the saved text size (1 = 100 %).
func (u *UIService) Zoom() float64 { return clampZoom(u.st.get().Zoom) }

// setZoom applies and saves a text size; it returns the value used.
func (u *UIService) setZoom(z float64) (float64, error) {
	z = clampZoom(z)
	if u.window != nil {
		u.window.SetZoom(z)
	}
	if u.st.get().Zoom == z {
		return z, nil
	}
	_, err := u.st.update(func(set *Settings) { set.Zoom = z })
	return z, err
}

// ZoomBy changes the text size by steps (+1 bigger, -1 smaller, 0 reset).
func (u *UIService) ZoomBy(steps int) (float64, error) {
	if steps == 0 {
		return u.setZoom(1)
	}
	return u.setZoom(u.Zoom() + float64(steps)*zoomStep)
}

// Appearance choices. The saved value for themeSystem is "", so older
// settings files keep following Windows.
const (
	themeSystem = "system"
	themeLight  = "light"
	themeDark   = "dark"
)

func normalizeTheme(t string) string {
	switch t {
	case themeLight, themeDark:
		return t
	}
	return themeSystem
}

// Theme returns the saved appearance: "system", "light" or "dark".
func (u *UIService) Theme() string { return normalizeTheme(u.st.get().Theme) }

// SetTheme saves the appearance and updates the window title bar; it returns
// the value used. The page applies its own colours.
func (u *UIService) SetTheme(theme string) (string, error) {
	theme = normalizeTheme(theme)
	if theme != u.Theme() {
		saved := theme
		if saved == themeSystem {
			saved = ""
		}
		if _, err := u.st.update(func(set *Settings) { set.Theme = saved }); err != nil {
			return u.Theme(), err
		}
	}
	u.applyTitleBar()
	return theme, nil
}

// darkNow reports whether the saved appearance currently means dark.
func (u *UIService) darkNow() bool {
	switch u.Theme() {
	case themeDark:
		return true
	case themeLight:
		return false
	}
	return systemDarkMode()
}

// windowBackground is the colour shown before the page paints, so a light
// theme doesn't open with a dark flash (or the other way round).
func (u *UIService) windowBackground() application.RGBA {
	if u.darkNow() {
		return application.NewRGB(15, 17, 21) // --bg, dark
	}
	return application.NewRGB(244, 246, 248) // --bg, light
}

// windowTheme fixes the title bar to the current appearance. Packstring
// tracks Windows itself (see applyTitleBar), so Wails never has to.
func (u *UIService) windowTheme() application.Theme {
	if u.darkNow() {
		return application.Dark
	}
	return application.Light
}

// applyTitleBar matches the title bar to the appearance. Call it after a
// change and when Windows switches between light and dark.
func (u *UIService) applyTitleBar() {
	if u.window == nil {
		return
	}
	dark := u.darkNow()
	w := u.window
	application.InvokeAsync(func() { setTitleBarDark(w, dark) })
}

// ReadmeImages reports whether README images should be loaded.
func (u *UIService) ReadmeImages() bool { return !u.st.get().HideReadmeImages }

// SetReadmeImages saves whether README images should be loaded; it returns the value used.
func (u *UIService) SetReadmeImages(load bool) (bool, error) {
	if u.ReadmeImages() == load {
		return load, nil
	}
	_, err := u.st.update(func(set *Settings) { set.HideReadmeImages = !load })
	return load, err
}
