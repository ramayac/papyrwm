package wm

import (
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/icccm"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"
)

// ---------------------------------------------------------------------------
// Window width calculation (cyclic ratios — PaperWM-style)
// ---------------------------------------------------------------------------

// Predefined width ratios for cyclic resizing.
// ¼ screen → ⅓ screen → ½ screen → ¾ screen → ¼ …
var defaultWidthRatios = []float64{0.25, 0.333, 0.50, 0.75}

const defaultWidthRatioIdx = 2 // start at 50%

// widthRatios returns the configured width ratio presets, falling back to default presets.

func (wm *PapyrWM) widthRatios() []float64 {
	if len(wm.Cfg.WidthRatios) > 0 {
		return wm.Cfg.WidthRatios
	}
	return defaultWidthRatios
}

// windowRatioIdx returns the width ratio index for the window at idx, falling back to
// the global default ratio index if unmapped or out of range.
func (wm *PapyrWM) windowRatioIdx(idx int) int {
	if idx < 0 || idx >= len(wm.Windows) {
		return wm.widthRatioIdx
	}
	winID := wm.Windows[idx]
	if wm.winWidthRatioIdx != nil {
		if ratioIdx, ok := wm.winWidthRatioIdx[winID]; ok {
			return ratioIdx
		}
	}
	return wm.widthRatioIdx
}

// windowWidth returns the calculated pixel width for the window at the given ribbon index.
func (wm *PapyrWM) windowWidth(idx int) int {
	if f := wm.frameForIndex(idx); f != nil && f.Minimized {
		t := wm.decorationTheme()
		return t.minWidth() - t.Extents.Left - t.Extents.Right
	}
	ratios := wm.widthRatios()
	ratioIdx := wm.windowRatioIdx(idx) % len(ratios)
	return max(1, min(maxFrameSize-16, int(float64(wm.ScreenWidth)*ratios[ratioIdx])-(wm.Cfg.Gap*2)))
}

// windowStripWidth returns the total on-screen width occupied by the window strip at idx,
// including gaps and borders on both sides.
func (wm *PapyrWM) windowStripWidth(idx int) int {
	return wm.windowOuterWidth(idx) + wm.Cfg.Gap
}

func (wm *PapyrWM) windowOuterWidth(idx int) int {
	w := wm.windowWidth(idx)
	if wm.frameForIndex(idx) != nil {
		outer, _ := wm.decorationTheme().outerSize(w, 1)
		return outer
	}
	return w + (wm.Cfg.BorderWidth * 2)
}

// ribbonX returns the cumulative X coordinate along the 1D ribbon prior to window idx.
func (wm *PapyrWM) ribbonX(idx int) int {
	x := 0
	for i := 0; i < idx && i < len(wm.Windows); i++ {
		x += wm.windowStripWidth(i)
	}
	return x
}

// CycleWidth advances through the preset width ratios for the focused window
// and animates the camera to keep the focused window centered.
func (wm *PapyrWM) CycleWidth() {
	if wm.winWidthRatioIdx == nil {
		wm.winWidthRatioIdx = make(map[xproto.Window]int)
	}

	ratios := wm.widthRatios()

	if len(wm.Windows) > 0 && wm.FocusIdx >= 0 && wm.FocusIdx < len(wm.Windows) {
		focusedWin := wm.Windows[wm.FocusIdx]
		currentIdx := wm.windowRatioIdx(wm.FocusIdx)
		nextIdx := (currentIdx + 1) % len(ratios)
		wm.winWidthRatioIdx[focusedWin] = nextIdx
		wm.widthRatioIdx = nextIdx
	} else {
		wm.widthRatioIdx = (wm.widthRatioIdx + 1) % len(ratios)
	}

	wm.animateTo(wm.FocusIdx)
}

// currentWidthRatio returns the ratio value for the focused window preset.
func (wm *PapyrWM) currentWidthRatio() float64 {
	ratios := wm.widthRatios()
	ratioIdx := wm.windowRatioIdx(wm.FocusIdx) % len(ratios)
	return ratios[ratioIdx]
}

// ---------------------------------------------------------------------------
// Layout (pure math helpers)
// ---------------------------------------------------------------------------

func (wm *PapyrWM) cameraTarget(idx int) int {
	return wm.Cfg.Gap + wm.ribbonX(idx) - (wm.ScreenWidth/2 - wm.windowOuterWidth(idx)/2)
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
	if len(wm.Windows) == 0 {
		return 0
	}
	return wm.cameraTarget(wm.FocusIdx)
}

// windowScreenX returns the on-screen X coordinate for the window at the
// given ribbon index.
func (wm *PapyrWM) windowScreenX(idx int) int {
	return wm.Cfg.Gap + wm.ribbonX(idx) - wm.cameraX()
}

// windowScreenY returns the on-screen Y coordinate (top gap).
func (wm *PapyrWM) windowScreenY() int {
	return wm.Cfg.Gap
}

// windowHeight returns the client height for a framed window: screen minus
// vertical gaps and theme decorations. Frames have no X border, so the outer
// frame leaves equal top and bottom gaps.
func (wm *PapyrWM) windowHeight() int {
	e := wm.decorationTheme().Extents
	return max(1, wm.ScreenHeight-(wm.Cfg.Gap*2)-e.Top-e.Bottom)
}

// windowClientHeight returns the client height for the window at idx.
// Unframed fallback windows use an X border instead of theme decorations.
func (wm *PapyrWM) windowClientHeight(idx int) int {
	if wm.frameForIndex(idx) != nil {
		return wm.windowHeight()
	}
	return max(1, wm.ScreenHeight-(wm.Cfg.Gap*2)-(wm.Cfg.BorderWidth*2))
}

// findWindowIndexAt returns the ribbon index of the window at rootX, or -1.
func (wm *PapyrWM) findWindowIndexAt(rootX int16) int {
	if len(wm.Windows) == 0 {
		return -1
	}
	// Capture the camera position once so all windows are tested against
	// a consistent coordinate system. Otherwise an animation goroutine
	// could shift cameraX between windowScreenX calls, causing the wrong
	// window to be matched.
	wmx := wm.cameraX()
	for i := range wm.Windows {
		screenX := wm.Cfg.Gap + wm.ribbonX(i) - wmx
		w := wm.windowOuterWidth(i)
		if int(rootX) >= screenX && int(rootX) <= screenX+w {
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
	if wm.picker != nil {
		return
	}
	if wm.X == nil {
		return
	}
	canInput := true
	wantsTakeFocus := false
	if f, ok := wm.Frames[winID]; ok {
		canInput = f.CanInput
		wantsTakeFocus = f.WantsTakeFocus
	} else {
		if hints, err := icccm.WmHintsGet(wm.X, winID); err == nil && hints != nil && hints.Flags&icccm.HintInput != 0 {
			canInput = hints.Input != 0
		}
		wantsTakeFocus = wm.supportsWMProtocol(winID, wm.wmTakeFocusAtom)
	}

	if canInput {
		xwindow.New(wm.X, winID).Focus()
	}

	if wm.wmTakeFocusAtom != 0 && wantsTakeFocus {
		cm, err := xevent.NewClientMessage(32, winID, wm.wmProtocolsAtom, int(wm.wmTakeFocusAtom), int(xproto.TimeCurrentTime))
		if err == nil {
			_ = xproto.SendEvent(wm.X.Conn(), false, winID, xproto.EventMaskNoEvent, string(cm.Bytes()))
		}
	}
}

// Relayout recalculates and applies positions, sizes, and borders for all
// windows asynchronously without blocking network roundtrips.
func (wm *PapyrWM) Relayout() {
	if wm.xDead.Load() || wm.X == nil {
		return
	}
	wm.applyGeometry(true)
	wm.applyState()
}

func (wm *PapyrWM) applyGeometry(redraw bool) {
	if len(wm.Windows) == 0 {
		return
	}

	// Snapshot the camera position once so every window in the frame uses
	// the same coordinate system (avoids O(N²) ribbonX + mid-frame tearing).
	cam := wm.cameraX()
	screenY := wm.windowScreenY()
	pal := wm.decorationTheme().Palette
	rx := 0

	for i, clientID := range wm.Windows {
		outerW := wm.windowOuterWidth(i)
		screenX := wm.Cfg.Gap + rx - cam
		rx += outerW + wm.Cfg.Gap

		// Fullscreen window: fill entire screen with no frame/gap/border.
		if clientID == wm.FullscreenWin {
			if f, ok := wm.Frames[clientID]; ok {
				wm.resizeFrameFullscreen(f, wm.ScreenWidth, wm.ScreenHeight)
				_ = xproto.ChangeWindowAttributes(wm.X.Conn(), f.FrameID,
					xproto.CwBackPixel, []uint32{pal.Background})
			} else {
				win := xwindow.New(wm.X, clientID)
				win.MoveResize(0, 0, wm.ScreenWidth, wm.ScreenHeight)
				_ = xproto.ConfigureWindow(wm.X.Conn(), clientID,
					xproto.ConfigWindowBorderWidth, []uint32{0})
			}
			continue
		}

		winW := wm.windowWidth(i)
		clientH := wm.windowClientHeight(i)

		frame, hasFrame := wm.Frames[clientID]
		if hasFrame {
			frameW, frameH := wm.decorationTheme().outerSize(winW, clientH)
			wm.resizeFrame(frame, screenX, screenY, frameW, frameH)

			if redraw {
				active := i == wm.FocusIdx
				_ = xproto.ChangeWindowAttributes(wm.X.Conn(), frame.FrameID,
					xproto.CwBackPixel, []uint32{wm.frameBackground(active)})
				wm.redrawFrame(frame, active, frameW, frameH)
			}

			wm.setClientMapped(frame, !frame.Minimized)
		} else {
			// Fallback (no frame) — use classic X11 border.
			bw := wm.Cfg.BorderWidth
			win := xwindow.New(wm.X, clientID)
			win.MoveResize(screenX, screenY, winW, clientH)
			_ = xproto.ConfigureWindow(wm.X.Conn(), clientID,
				xproto.ConfigWindowBorderWidth, []uint32{uint32(bw)})
			borderCol := pal.BorderInactive
			if i == wm.FocusIdx {
				borderCol = pal.BorderActive
			}
			_ = xproto.ChangeWindowAttributes(wm.X.Conn(), clientID,
				xproto.CwBorderPixel, []uint32{borderCol})
		}
	}

}

func (wm *PapyrWM) applyState() {
	_ = ewmh.ClientListSet(wm.X, wm.Windows)
	if wm.FocusIdx >= 0 && wm.FocusIdx < len(wm.Windows) {
		_ = ewmh.ActiveWindowSet(wm.X, wm.Windows[wm.FocusIdx])
		if wm.lastFocusedWindow != wm.Windows[wm.FocusIdx] {
			wm.focusWindow(wm.Windows[wm.FocusIdx])
			wm.lastFocusedWindow = wm.Windows[wm.FocusIdx]
		}
	} else {
		_ = ewmh.ActiveWindowSet(wm.X, 0)
		wm.lastFocusedWindow = 0
	}

	// Set EWMH desktop properties.
	wm.setEWMHDesktopHints()

	// Publish atomic IPC snapshot for concurrent queries.
	wm.publishIPCSnapshot()
	wm.refreshThemePicker()
}

// setEWMHDesktopHints updates _NET_DESKTOP_VIEWPORT, _NET_WORKAREA,
// and _NET_DESKTOP_GEOMETRY on the root window.
func (wm *PapyrWM) setEWMHDesktopHints() {
	if wm.xDead.Load() || wm.X == nil {
		return
	}
	// _NET_DESKTOP_VIEWPORT: current viewport (x, y) on desktop 0.
	_ = ewmh.DesktopViewportSet(wm.X, []ewmh.DesktopViewport{{X: 0, Y: 0}})
	_ = ewmh.WorkareaSet(wm.X, []ewmh.Workarea{{
		X:      0,
		Y:      0,
		Width:  uint(wm.ScreenWidth),
		Height: uint(wm.ScreenHeight),
	}})
	_ = ewmh.DesktopGeometrySet(wm.X, &ewmh.DesktopGeometry{
		Width:  wm.ScreenWidth,
		Height: wm.ScreenHeight,
	})
}
