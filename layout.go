package main

import (
	"time"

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
	wm.showMinimapBriefly()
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
// Minimap (position bar)
// ---------------------------------------------------------------------------

// showMinimapBriefly displays the minimap position bar for the configured
// duration, giving the user spatial awareness of their position on the
// infinite ribbon.
func (wm *PapyrWM) showMinimapBriefly() {
	if wm.Cfg.MinimapDuration <= 0 {
		return
	}
	wm.showMinimap = true
	wm.Relayout()
	if wm.minimapTimer != nil {
		wm.minimapTimer.Stop()
	}
	wm.minimapTimer = time.AfterFunc(time.Duration(wm.Cfg.MinimapDuration)*time.Millisecond, func() {
		wm.showMinimap = false
		if wm.X != nil {
			wm.X.Sync()
		}
		wm.Relayout()
	})
}

// drawMinimap renders a thin bar at the bottom of the screen showing each
// window as a small coloured block. The focused window is highlighted with
// the active border colour.
func (wm *PapyrWM) drawMinimap() {
	if wm.X == nil || len(wm.Windows) == 0 {
		return
	}

	const barHeight = 4
	const barMargin = 8
	const blockGap = 2

	totalWins := len(wm.Windows)
	barWidth := wm.ScreenWidth - barMargin*2
	blockWidth := (barWidth - blockGap*(totalWins-1)) / totalWins
	if blockWidth < 1 {
		blockWidth = 1
	}
	barY := wm.ScreenHeight - barHeight - barMargin

	for i := range wm.Windows {
		colX := barMargin + i*(blockWidth+blockGap)
		var color uint32
		if i == wm.FocusIdx {
			color = wm.BorderActive
		} else {
			color = wm.BorderInactive
		}

		gc, _ := xproto.NewGcontextId(wm.X.Conn())
		xproto.CreateGC(wm.X.Conn(), gc, xproto.Drawable(wm.X.RootWin()),
			xproto.GcForeground|xproto.GcGraphicsExposures,
			[]uint32{color, 0})
		xproto.PolyFillRectangle(wm.X.Conn(), xproto.Drawable(wm.X.RootWin()), gc,
			[]xproto.Rectangle{{
				X:      int16(colX),
				Y:      int16(barY),
				Width:  uint16(blockWidth),
				Height: uint16(barHeight),
			}})
	}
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

	// Draw minimap overlay if active.
	if wm.showMinimap {
		wm.drawMinimap()
	}
}
