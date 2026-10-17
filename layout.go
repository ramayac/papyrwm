package main

import (
	"github.com/jezek/xgb"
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
		return buttonSize * 2 // collapsed: just two buttons wide
	}
	ratios := wm.widthRatios()
	ratioIdx := wm.windowRatioIdx(idx) % len(ratios)
	return int(float64(wm.ScreenWidth)*ratios[ratioIdx]) - (wm.Cfg.Gap * 2)
}

// windowStripWidth returns the total on-screen width occupied by the window strip at idx,
// including gaps and borders on both sides.
func (wm *PapyrWM) windowStripWidth(idx int) int {
	return wm.windowWidth(idx) + (wm.Cfg.Gap * 2) + (wm.Cfg.BorderWidth * 2)
}

// ribbonX returns the cumulative X coordinate along the 1D ribbon prior to window idx.
func (wm *PapyrWM) ribbonX(idx int) int {
	x := 0
	for i := 0; i < idx && i < len(wm.Windows); i++ {
		x += wm.windowStripWidth(i)
	}
	return x
}

// computeWinWidth returns the window width based on the global active preset ratio.
func (wm *PapyrWM) computeWinWidth() int {
	ratios := wm.widthRatios()
	ratioIdx := wm.widthRatioIdx % len(ratios)
	return int(float64(wm.ScreenWidth)*ratios[ratioIdx]) - (wm.Cfg.Gap * 2)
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

	wm.WinWidth = wm.computeWinWidth()
	wm.animateTo(wm.FocusIdx)
}

// ToggleWider is retained for backward compatibility (config key
// "toggle_wider"). It delegates to CycleWidth.
func (wm *PapyrWM) ToggleWider() {
	wm.CycleWidth()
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

// stripWidth returns the total on-screen width occupied by one default window strip,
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
	if len(wm.Windows) == 0 {
		return 0
	}
	fw := wm.windowStripWidth(wm.FocusIdx)
	fx := wm.ribbonX(wm.FocusIdx)
	return fx - (wm.ScreenWidth/2 - fw/2)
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

// buttonBarHeight returns the height of one button row (top or bottom).
func (wm *PapyrWM) buttonBarHeight() int {
	return buttonSize
}

// windowHeight returns the available height for windows (screen minus
// vertical gaps, borders, and button bars).
func (wm *PapyrWM) windowHeight() int {
	return wm.ScreenHeight - (wm.Cfg.Gap * 2) - (wm.Cfg.BorderWidth * 2) - (wm.buttonBarHeight() * 2)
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
		w := wm.windowWidth(i)
		// Account for the frame border on both sides when a frame exists.
		// The frame extends buttonSize pixels beyond the client on each side.
		if f := wm.frameForIndex(i); f != nil && !f.Minimized {
			w += buttonSize * 2
		}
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
	if wm.X == nil {
		return
	}
	if hints, err := icccm.WmHintsGet(wm.X, winID); err == nil && hints != nil && hints.Flags&icccm.HintInput != 0 && hints.Input != 0 {
		xwindow.New(wm.X, winID).Focus()
	}

	if wm.wmTakeFocusAtom != 0 {
		cookie := xproto.GetProperty(wm.X.Conn(), false, winID, wm.wmProtocolsAtom, xproto.AtomAtom, 0, 1024)
		if reply, err := cookie.Reply(); err == nil && reply != nil && reply.Format == 32 {
			for i := 0; i+4 <= len(reply.Value); i += 4 {
				if xproto.Atom(xgb.Get32(reply.Value[i:])) != wm.wmTakeFocusAtom {
					continue
				}
				cm, err := xevent.NewClientMessage(32, winID, wm.wmProtocolsAtom, int(wm.wmTakeFocusAtom), int(xproto.TimeCurrentTime))
				if err == nil {
					_ = xproto.SendEvent(wm.X.Conn(), false, winID, xproto.EventMaskNoEvent, string(cm.Bytes()))
				}
				break
			}
		}
	}
}

// Relayout recalculates and applies positions, sizes, and borders for all
// windows asynchronously without blocking network roundtrips.
func (wm *PapyrWM) Relayout() {
	if wm.xDead.Load() || len(wm.Windows) == 0 || wm.X == nil {
		return
	}

	bbh := wm.buttonBarHeight()

	for i, clientID := range wm.Windows {
		// Fullscreen window: fill entire screen with no frame/gap/border.
		if clientID == wm.FullscreenWin {
			if f, ok := wm.Frames[clientID]; ok {
				wm.resizeFrameFullscreen(f, wm.ScreenWidth, wm.ScreenHeight)
				_ = xproto.ChangeWindowAttributes(wm.X.Conn(), f.FrameID,
					xproto.CwBackPixel, []uint32{wm.BgColor})
			} else {
				win := xwindow.New(wm.X, clientID)
				win.MoveResize(0, 0, wm.ScreenWidth, wm.ScreenHeight)
				_ = xproto.ConfigureWindow(wm.X.Conn(), clientID,
					xproto.ConfigWindowBorderWidth, []uint32{0})
			}
			continue
		}

		screenX := wm.windowScreenX(i)
		screenY := wm.windowScreenY()
		winW := wm.windowWidth(i)
		clientH := wm.windowHeight()

		frame, hasFrame := wm.Frames[clientID]
		if hasFrame {
			// Frame wraps 2×buttonSize on each axis (full surround).
			frameW := winW + bbh*2
			frameH := clientH + bbh*2
			wm.resizeFrame(frame, screenX, screenY, frameW, frameH)

			active := i == wm.FocusIdx
			if active {
				_ = xproto.ChangeWindowAttributes(wm.X.Conn(), frame.FrameID,
					xproto.CwBackPixel, []uint32{wm.BorderActive})
			} else {
				_ = xproto.ChangeWindowAttributes(wm.X.Conn(), frame.FrameID,
					xproto.CwBackPixel, []uint32{wm.BorderInactive})
			}
			wm.redrawFrame(frame, active, frameW, frameH)

			if frame.Minimized {
				frame.ignoreUnmap++
				_ = xproto.UnmapWindow(wm.X.Conn(), clientID)
			} else {
				_ = xproto.MapWindow(wm.X.Conn(), clientID)
			}
		} else {
			// Fallback (no frame) — use classic X11 border.
			bw := wm.Cfg.BorderWidth
			win := xwindow.New(wm.X, clientID)
			win.MoveResize(screenX, screenY, winW, clientH)
			_ = xproto.ConfigureWindow(wm.X.Conn(), clientID,
				xproto.ConfigWindowBorderWidth, []uint32{uint32(bw)})
			if i == wm.FocusIdx {
				_ = xproto.ChangeWindowAttributes(wm.X.Conn(), clientID,
					xproto.CwBorderPixel, []uint32{wm.BorderActive})
			} else {
				_ = xproto.ChangeWindowAttributes(wm.X.Conn(), clientID,
					xproto.CwBorderPixel, []uint32{wm.BorderInactive})
			}
		}
	}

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
}

// setEWMHDesktopHints updates _NET_DESKTOP_VIEWPORT, _NET_WORKAREA,
// and _NET_DESKTOP_GEOMETRY on the root window.
func (wm *PapyrWM) setEWMHDesktopHints() {
	if wm.xDead.Load() || wm.X == nil {
		return
	}
	// _NET_DESKTOP_VIEWPORT: current viewport (x, y) on desktop 0.
	if wm.netDesktopViewportAtom != 0 {
		vp := make([]byte, 8)
		_ = xproto.ChangeProperty(wm.X.Conn(), xproto.PropModeReplace, wm.X.RootWin(),
			wm.netDesktopViewportAtom, xproto.AtomCardinal, 32, 2, vp)
	}

	// _NET_WORKAREA: usable screen area (full screen for now — no panels).
	if wm.netWorkareaAtom != 0 {
		wa := []uint32{0, 0, uint32(wm.ScreenWidth), uint32(wm.ScreenHeight)}
		waBytes := make([]byte, 16)
		for i, v := range wa {
			waBytes[i*4] = byte(v)
			waBytes[i*4+1] = byte(v >> 8)
			waBytes[i*4+2] = byte(v >> 16)
			waBytes[i*4+3] = byte(v >> 24)
		}
		_ = xproto.ChangeProperty(wm.X.Conn(), xproto.PropModeReplace, wm.X.RootWin(),
			wm.netWorkareaAtom, xproto.AtomCardinal, 32, 4, waBytes)
	}

	// _NET_DESKTOP_GEOMETRY: total desktop geometry.
	if wm.netDesktopGeometryAtom != 0 {
		dg := []uint32{uint32(wm.ScreenWidth), uint32(wm.ScreenHeight)}
		dgBytes := make([]byte, 8)
		for i, v := range dg {
			dgBytes[i*4] = byte(v)
			dgBytes[i*4+1] = byte(v >> 8)
			dgBytes[i*4+2] = byte(v >> 16)
			dgBytes[i*4+3] = byte(v >> 24)
		}
		_ = xproto.ChangeProperty(wm.X.Conn(), xproto.PropModeReplace, wm.X.RootWin(),
			wm.netDesktopGeometryAtom, xproto.AtomCardinal, 32, 2, dgBytes)
	}
}
