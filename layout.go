package main

import (
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/xwindow"
)

// ---------------------------------------------------------------------------
// Window width calculation (cyclic ratios — PaperWM-style)
// ---------------------------------------------------------------------------

// Predefined width ratios for cyclic resizing.
// ¼ screen → ⅓ screen → ½ screen → ¾ screen → ¼ …
var widthRatios = []float64{0.25, 0.333, 0.50, 0.75}

const defaultWidthRatioIdx = 2 // start at 50%

// computeWinWidth returns the window width based on the currently active
// preset ratio.
func (wm *PapyrWM) computeWinWidth() int {
	ratio := widthRatios[wm.widthRatioIdx]
	return int(float64(wm.ScreenWidth)*ratio) - (wm.Cfg.Gap * 2)
}

// CycleWidth advances through the preset width ratios and animates the
// camera to keep the focused window centered.
func (wm *PapyrWM) CycleWidth() {
	wm.widthRatioIdx = (wm.widthRatioIdx + 1) % len(widthRatios)
	wm.WinWidth = wm.computeWinWidth()
	wm.animateTo(wm.FocusIdx)
}

// ToggleWider is retained for backward compatibility (config key
// "toggle_wider"). It delegates to CycleWidth.
func (wm *PapyrWM) ToggleWider() {
	wm.CycleWidth()
}

// currentWidthRatio returns the ratio string for the active preset (used
// in logging / status displays).
func (wm *PapyrWM) currentWidthRatio() float64 {
	return widthRatios[wm.widthRatioIdx]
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

// windowExists returns true if the given window ID is still valid on the
// X server. This prevents BadWindow errors when apps destroy windows
// between MapRequest and Relayout (e.g. Steam splash screens).
func (wm *PapyrWM) windowExists(winID xproto.Window) bool {
	_, err := xproto.GetWindowAttributes(wm.X.Conn(), winID).Reply()
	return err == nil
}

// Relayout recalculates and applies positions, sizes, and borders for all
// windows. Windows that have been destroyed since the last layout pass are
// silently skipped and removed from the managed list.
func (wm *PapyrWM) Relayout() {
	if wm.xDead.Load() || len(wm.Windows) == 0 || wm.X == nil {
		return
	}

	bw := wm.Cfg.BorderWidth
	cleaned := wm.Windows[:0]
	prunedCount := 0

	for i, winID := range wm.Windows {
		if !wm.windowExists(winID) {
			wm.debugf("Relayout: pruning dead window=0x%x idx=%d", winID, i)
			prunedCount++
			continue
		}
		cleaned = append(cleaned, winID)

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

	if len(cleaned) != len(wm.Windows) {
		wm.debugf("Relayout: pruned %d dead windows (was %d, now %d)",
			prunedCount, len(wm.Windows), len(cleaned))
		wm.Windows = cleaned
		if wm.FocusIdx >= len(wm.Windows) && wm.FocusIdx > 0 {
			wm.FocusIdx = len(wm.Windows) - 1
		}
	}
}
