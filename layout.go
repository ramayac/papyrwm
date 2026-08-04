package main

import (
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/xevent"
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
	wm.animMu.Lock()
	defer wm.animMu.Unlock()
	return wm.cameraXLocked()
}

// cameraXLocked is the internal locked implementation of cameraX.
func (wm *PapyrWM) cameraXLocked() int {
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

// focusWindow sets input focus to winID, sending WM_TAKE_FOCUS if supported.
func (wm *PapyrWM) focusWindow(winID xproto.Window) {
	if wm.X == nil {
		return
	}
	win := xwindow.New(wm.X, winID)
	win.Focus()

	if wm.wmTakeFocusAtom != 0 {
		cm, err := xevent.NewClientMessage(32, winID, wm.wmProtocolsAtom, int(wm.wmTakeFocusAtom), int(xproto.TimeCurrentTime))
		if err == nil {
			_ = xproto.SendEvent(wm.X.Conn(), false, winID, xproto.EventMaskNoEvent, string(cm.Bytes()))
		}
	}
}

// Relayout recalculates and applies positions, sizes, and borders for all
// windows asynchronously without blocking network roundtrips.
func (wm *PapyrWM) Relayout() {
	if wm.xDead.Load() || len(wm.Windows) == 0 || wm.X == nil {
		return
	}

	bw := wm.Cfg.BorderWidth

	for i, winID := range wm.Windows {
		screenX := wm.windowScreenX(i)
		screenY := wm.windowScreenY()
		availHeight := wm.windowHeight()

		win := xwindow.New(wm.X, winID)
		win.MoveResize(screenX, screenY, wm.WinWidth, availHeight)
		_ = xproto.ConfigureWindow(wm.X.Conn(), winID,
			xproto.ConfigWindowBorderWidth,
			[]uint32{uint32(bw)})

		if i == wm.FocusIdx {
			_ = xproto.ChangeWindowAttributes(wm.X.Conn(), winID,
				xproto.CwBorderPixel, []uint32{wm.BorderActive})
			wm.focusWindow(winID)
		} else {
			_ = xproto.ChangeWindowAttributes(wm.X.Conn(), winID,
				xproto.CwBorderPixel, []uint32{wm.BorderInactive})
		}
	}

	_ = ewmh.ClientListSet(wm.X, wm.Windows)
	if wm.FocusIdx >= 0 && wm.FocusIdx < len(wm.Windows) {
		_ = ewmh.ActiveWindowSet(wm.X, wm.Windows[wm.FocusIdx])
	} else {
		_ = ewmh.ActiveWindowSet(wm.X, 0)
	}
}
