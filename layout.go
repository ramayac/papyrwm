package main

import (
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/xwindow"
)

// ---------------------------------------------------------------------------
// Window width calculation
// ---------------------------------------------------------------------------

const (
	normalWinRatio = 0.5  // default: 50% of screen
	wideWinRatio   = 0.95 // wider: 95% of screen, edges peek
)

// computeWinWidth returns the window width based on the current mode.
func (wm *PapyrWM) computeWinWidth() int {
	ratio := normalWinRatio
	if wm.wideMode {
		ratio = wideWinRatio
	}
	return int(float64(wm.ScreenWidth)*ratio) - (wm.Cfg.Gap * 2)
}

// ToggleWider switches between normal (50%) and wide (95%) window width
// for the focused window.
func (wm *PapyrWM) ToggleWider() {
	wm.wideMode = !wm.wideMode
	wm.WinWidth = wm.computeWinWidth()
	wm.animateTo(wm.FocusIdx)
}

// ---------------------------------------------------------------------------
// Layout (pure math helpers)
// ---------------------------------------------------------------------------

// stripWidth returns the total on-screen width occupied by one window strip,
// including gaps and borders on both sides.
func (wm *PapyrWM) stripWidth() int {
	return wm.WinWidth + (wm.Cfg.Gap * 2) + (wm.Cfg.BorderWidth * 2)
}

// cameraX returns the pixel offset of the "camera" such that the focused
// window is centered on screen. During animation, the interpolated value
// is returned instead.
func (wm *PapyrWM) cameraX() int {
	if wm.animating {
		return int(wm.animCameraX)
	}
	return (wm.FocusIdx * wm.stripWidth()) - (wm.ScreenWidth/2 - wm.stripWidth()/2)
}

// windowScreenX returns the on-screen X coordinate for the window at the
// given ribbon index.
func (wm *PapyrWM) windowScreenX(idx int) int {
	return wm.Cfg.Gap + (idx * wm.stripWidth()) - wm.cameraX()
}

// windowScreenY returns the on-screen Y coordinate (top gap).
func (wm *PapyrWM) windowScreenY() int {
	return wm.Cfg.Gap
}

// windowHeight returns the available height for windows (screen minus
// vertical gaps and border).
func (wm *PapyrWM) windowHeight() int {
	return wm.ScreenHeight - (wm.Cfg.Gap * 2) - (wm.Cfg.BorderWidth * 2)
}

// findWindowIndexAt returns the ribbon index of the window at rootX, or -1.
func (wm *PapyrWM) findWindowIndexAt(rootX int16) int {
	if len(wm.Windows) == 0 {
		return -1
	}
	for i := range wm.Windows {
		screenX := wm.windowScreenX(i)
		if int(rootX) >= screenX && int(rootX) <= screenX+wm.WinWidth {
			return i
		}
	}
	return wm.FocusIdx
}

// ---------------------------------------------------------------------------
// Layout (X-dependent)
// ---------------------------------------------------------------------------

// Relayout recalculates and applies positions, sizes, and borders for all
// windows.
func (wm *PapyrWM) Relayout() {
	if len(wm.Windows) == 0 || wm.X == nil {
		return
	}

	bw := wm.Cfg.BorderWidth

	for i, winID := range wm.Windows {
		screenX := wm.windowScreenX(i)
		screenY := wm.windowScreenY()
		availHeight := wm.windowHeight()

		win := xwindow.New(wm.X, winID)
		win.MoveResize(screenX, screenY, wm.WinWidth, availHeight)
		xproto.ConfigureWindow(wm.X.Conn(), winID,
			xproto.ConfigWindowBorderWidth,
			[]uint32{uint32(bw)})

		if i == wm.FocusIdx {
			xproto.ChangeWindowAttributes(wm.X.Conn(), winID,
				xproto.CwBorderPixel, []uint32{wm.BorderActive})
			win.Focus()
		} else {
			xproto.ChangeWindowAttributes(wm.X.Conn(), winID,
				xproto.CwBorderPixel, []uint32{wm.BorderInactive})
		}
	}
}
