package wm

import (
	"slices"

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

func (wm *PapyrWM) layoutParams() LayoutParams {
	return LayoutParams{
		ScreenWidth:  wm.ScreenWidth,
		ScreenHeight: wm.ScreenHeight,
		Gap:          wm.Cfg.Gap,
		BorderWidth:  wm.Cfg.BorderWidth,
		WidthRatios:  wm.widthRatios(),
		Theme:        wm.decorationTheme(),
		Framed: func(w xproto.Window) bool {
			return wm.Frames[w] != nil
		},
		Minimized: func(w xproto.Window) bool {
			f := wm.Frames[w]
			return f != nil && f.Minimized
		},
	}
}

// windowRatioIdx returns the width ratio index for the window at idx, falling back to
// the global default ratio index if unmapped or out of range.
func (wm *PapyrWM) windowRatioIdx(idx int) int {
	return wm.activeWS().RatioIdx(idx)
}

// windowWidth returns the calculated pixel width for the window at the given ribbon index.
func (wm *PapyrWM) windowWidth(idx int) int {
	return wm.activeWS().WindowWidth(idx, wm.layoutParams())
}

// windowStripWidth returns the total on-screen width occupied by the window strip at idx,
// including gaps and borders on both sides.
func (wm *PapyrWM) windowStripWidth(idx int) int {
	return wm.activeWS().WindowStripWidth(idx, wm.layoutParams())
}

func (wm *PapyrWM) windowOuterWidth(idx int) int {
	return wm.activeWS().WindowOuterWidth(idx, wm.layoutParams())
}

// ribbonX returns the cumulative X coordinate along the 1D ribbon prior to window idx.
func (wm *PapyrWM) ribbonX(idx int) int {
	return wm.activeWS().RibbonX(idx, wm.layoutParams())
}

// CycleWidth advances through the preset width ratios for the focused window
// and animates the camera to keep the focused window centered.
func (wm *PapyrWM) CycleWidth() {
	ws := wm.activeWS()
	ws.CycleWidth(wm.widthRatios())
	ws.AttachCamera()
	wm.animateTo(ws.FocusIdx)
}

// currentWidthRatio returns the ratio value for the focused window preset.
func (wm *PapyrWM) currentWidthRatio() float64 {
	return wm.activeWS().WindowWidthRatio(wm.FocusIdx, wm.widthRatios())
}

// ---------------------------------------------------------------------------
// Layout (pure math helpers)
// ---------------------------------------------------------------------------

func (wm *PapyrWM) cameraTarget(idx int) int {
	return wm.activeWS().CameraTarget(idx, wm.layoutParams())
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
	return wm.cameraTarget(wm.activeWS().EffectiveCameraIdx())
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

// findExactWindowIndexAt returns the ribbon index of the window whose outer
// horizontal bounds contain rootX, or -1 if rootX falls in a gap or outside
// all windows. Runs in O(N) with a single camera snapshot.
func (wm *PapyrWM) findExactWindowIndexAt(rootX int16) int {
	ws := wm.activeWS()
	if len(ws.Windows) == 0 {
		return -1
	}
	// Capture the camera position once so all windows are tested against
	// a consistent coordinate system.
	wmx := wm.cameraX()
	p := wm.layoutParams()
	rx := 0
	for i := range ws.Windows {
		screenX := p.Gap + rx - wmx
		w := ws.WindowOuterWidth(i, p)
		if int(rootX) >= screenX && int(rootX) <= screenX+w {
			return i
		}
		rx += w + p.Gap
	}
	return -1
}

// findWindowIndexAt returns the ribbon index of the window at rootX, falling
// back to wm.FocusIdx when rootX is in a gap (or -1 if the ribbon is empty).
func (wm *PapyrWM) findWindowIndexAt(rootX int16) int {
	if len(wm.Windows) == 0 {
		return -1
	}
	if idx := wm.findExactWindowIndexAt(rootX); idx != -1 {
		return idx
	}
	return wm.FocusIdx
}

// ---------------------------------------------------------------------------
// Layout (X-dependent)
// ---------------------------------------------------------------------------

// focusWindow sets input focus to winID, sending WM_TAKE_FOCUS if supported.
func (wm *PapyrWM) focusWindow(winID xproto.Window) {
	if wm.hasModalOpen() {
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
	ws := wm.activeWS()
	if len(ws.Windows) == 0 {
		return
	}
	placements := ws.ComputeLayout(wm.layoutParams(), wm.cameraX())
	wm.applyPlacements(placements, redraw)
}

// applyPlacements diffs desired WindowPlacements against cached Frame state
// and applies the minimal X11 updates required.
func (wm *PapyrWM) applyPlacements(placements []WindowPlacement, redraw bool) {
	t := wm.decorationTheme()
	pal := t.Palette
	for _, pl := range placements {
		frame, hasFrame := wm.Frames[pl.Client]

		if pl.Fullscreen {
			if hasFrame {
				wm.setFrameMapped(frame, true)
				wm.resizeFrameFullscreen(frame, pl.W, pl.H)
				_ = xproto.ChangeWindowAttributes(wm.X.Conn(), frame.FrameID,
					xproto.CwBackPixel, []uint32{pal.Background})
			} else {
				win := xwindow.New(wm.X, pl.Client)
				win.MoveResize(0, 0, pl.W, pl.H)
				_ = xproto.ConfigureWindow(wm.X.Conn(), pl.Client,
					xproto.ConfigWindowBorderWidth, []uint32{0})
			}
			continue
		}

		if hasFrame {
			wm.setFrameMapped(frame, pl.Mapped)
			if !pl.Mapped {
				continue
			}
			wm.resizeFrame(frame, pl.X, pl.Y, pl.W, pl.H)
			if redraw && frame.needsRedraw(pl.Active, pl.W, pl.H, t) {
				_ = xproto.ChangeWindowAttributes(wm.X.Conn(), frame.FrameID,
					xproto.CwBackPixel, []uint32{wm.frameBackground(pl.Active)})
				wm.redrawFrame(frame, pl.Active, pl.W, pl.H)
			}
			wm.setClientMapped(frame, !pl.Minimized)
		} else {
			if !pl.Mapped {
				continue
			}
			bw := wm.Cfg.BorderWidth
			win := xwindow.New(wm.X, pl.Client)
			win.MoveResize(pl.X, pl.Y, pl.ClientW, pl.ClientH)
			if redraw {
				_ = xproto.ConfigureWindow(wm.X.Conn(), pl.Client,
					xproto.ConfigWindowBorderWidth, []uint32{uint32(bw)})
				borderCol := pal.BorderInactive
				if pl.Active {
					borderCol = pal.BorderActive
				}
				_ = xproto.ChangeWindowAttributes(wm.X.Conn(), pl.Client,
					xproto.CwBorderPixel, []uint32{borderCol})
			}
		}
	}
}

func (wm *PapyrWM) applyState() {
	all := wm.allWindows()
	if !slices.Equal(wm.lastClientList, all) {
		_ = ewmh.ClientListSet(wm.X, all)
		wm.lastClientList = all
	}
	ws := wm.activeWS()
	var activeHint xproto.Window
	if ws.FocusIdx >= 0 && ws.FocusIdx < len(ws.Windows) {
		activeHint = ws.Windows[ws.FocusIdx]
		if wm.lastFocusedWindow != activeHint {
			wm.focusedDialog = 0
			wm.focusWindow(activeHint)
			wm.lastFocusedWindow = activeHint
		}
	} else {
		wm.lastFocusedWindow = 0
		if wm.focusedDialog != 0 {
			if dlg, ok := wm.dialogs[wm.focusedDialog]; ok && dlg.Workspace == wm.ActiveWS && dlg.Mapped {
				activeHint = wm.focusedDialog
			} else {
				wm.focusedDialog = 0
			}
		}
		if activeHint == 0 && !wm.hasModalOpen() {
			_ = xproto.SetInputFocus(wm.X.Conn(), xproto.InputFocusPointerRoot, wm.X.RootWin(), xproto.TimeCurrentTime)
		}
	}
	if !wm.hasActiveWinHint || wm.lastActiveWinHint != activeHint {
		_ = ewmh.ActiveWindowSet(wm.X, activeHint)
		wm.lastActiveWinHint = activeHint
		wm.hasActiveWinHint = true
	}

	// Publish atomic IPC snapshot for concurrent queries.
	wm.publishIPCSnapshot()
	wm.refreshOverlays()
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
