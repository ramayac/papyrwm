package wm

import "github.com/jezek/xgb/xproto"

// Workspace holds the pure, X11-free state of a single horizontal 1D ribbon.
// PapyrWM embeds the active *Workspace and keeps all workspaces in Workspaces.
type Workspace struct {
	Windows          []xproto.Window
	FocusIdx         int
	CameraDetached   bool // true when camera was panned independently of FocusIdx
	CameraIdx        int  // ribbon index centered by camera when CameraDetached is true
	widthRatioIdx    int  // default index into WidthRatios (default 2 = 50%)
	winWidthRatioIdx map[xproto.Window]int
	FullscreenWin    xproto.Window // window currently in fullscreen (0 if none)
}

func newWorkspace() *Workspace {
	return &Workspace{
		widthRatioIdx:    defaultWidthRatioIdx,
		winWidthRatioIdx: make(map[xproto.Window]int),
	}
}

// LayoutParams captures the immutable inputs needed to compute a ribbon layout
// without touching X11.
type LayoutParams struct {
	ScreenWidth  int
	ScreenHeight int
	Gap          int
	BorderWidth  int
	WidthRatios  []float64
	Theme        Theme
	Framed       func(xproto.Window) bool
	Minimized    func(xproto.Window) bool
}

func (p LayoutParams) ratios() []float64 {
	if len(p.WidthRatios) > 0 {
		return p.WidthRatios
	}
	return defaultWidthRatios
}

func (p LayoutParams) isFramed(w xproto.Window) bool {
	return p.Framed != nil && p.Framed(w)
}

func (p LayoutParams) isMinimized(w xproto.Window) bool {
	return p.Minimized != nil && p.Minimized(w)
}

// WindowPlacement is the pure computed geometry and visibility for one window.
type WindowPlacement struct {
	Client     xproto.Window
	X, Y       int
	W, H       int // outer frame size when Framed; client size when unframed
	ClientW    int // inner client width
	ClientH    int // inner client height
	Framed     bool
	Minimized  bool
	Mapped     bool // whether the window's frame (or unframed client) should be mapped
	Fullscreen bool
	Active     bool
}

func (ws *Workspace) ensureWinWidthMap() {
	if ws.winWidthRatioIdx == nil {
		ws.winWidthRatioIdx = make(map[xproto.Window]int)
	}
}

// RatioIdx returns the width ratio index for the window at idx, falling back
// to the workspace default ratio index.
func (ws *Workspace) RatioIdx(idx int) int {
	if idx < 0 || idx >= len(ws.Windows) {
		return ws.widthRatioIdx
	}
	winID := ws.Windows[idx]
	if ws.winWidthRatioIdx != nil {
		if r, ok := ws.winWidthRatioIdx[winID]; ok {
			return r
		}
	}
	return ws.widthRatioIdx
}

// WindowWidthRatio returns the resolved width ratio preset for window idx.
func (ws *Workspace) WindowWidthRatio(idx int, ratios []float64) float64 {
	if len(ratios) == 0 {
		ratios = defaultWidthRatios
	}
	return ratios[ws.RatioIdx(idx)%len(ratios)]
}

// WindowWidth returns the client pixel width for the window at ribbon index idx.
func (ws *Workspace) WindowWidth(idx int, p LayoutParams) int {
	if idx >= 0 && idx < len(ws.Windows) && p.isMinimized(ws.Windows[idx]) {
		return p.Theme.minWidth() - p.Theme.Extents.Left - p.Theme.Extents.Right
	}
	ratios := p.ratios()
	ratioIdx := ws.RatioIdx(idx) % len(ratios)
	return max(1, min(maxFrameSize-16, int(float64(p.ScreenWidth)*ratios[ratioIdx])-(p.Gap*2)))
}

// WindowOuterWidth returns the outer width (including theme frame or X border).
func (ws *Workspace) WindowOuterWidth(idx int, p LayoutParams) int {
	w := ws.WindowWidth(idx, p)
	if idx >= 0 && idx < len(ws.Windows) && p.isFramed(ws.Windows[idx]) {
		outer, _ := p.Theme.outerSize(w, 1)
		return outer
	}
	return w + (p.BorderWidth * 2)
}

// WindowStripWidth returns the ribbon slot width (outer width + gap).
func (ws *Workspace) WindowStripWidth(idx int, p LayoutParams) int {
	return ws.WindowOuterWidth(idx, p) + p.Gap
}

// RibbonX returns the cumulative X offset along the ribbon prior to window idx.
func (ws *Workspace) RibbonX(idx int, p LayoutParams) int {
	x := 0
	for i := 0; i < idx && i < len(ws.Windows); i++ {
		x += ws.WindowStripWidth(i, p)
	}
	return x
}

// CameraTarget returns the camera X offset that centers window idx on screen.
func (ws *Workspace) CameraTarget(idx int, p LayoutParams) int {
	return p.Gap + ws.RibbonX(idx, p) - (p.ScreenWidth/2 - ws.WindowOuterWidth(idx, p)/2)
}

// ClientHeight returns the client height for framed or unframed windows.
func (p LayoutParams) ClientHeight(framed bool) int {
	if framed {
		e := p.Theme.Extents
		return max(1, p.ScreenHeight-(p.Gap*2)-e.Top-e.Bottom)
	}
	return max(1, p.ScreenHeight-(p.Gap*2)-(p.BorderWidth*2))
}

// Insert places win at index at (clamped to [0, len(Windows)]) with ratioIdx.
// Returns the actual insertion index and false if win is already present.
func (ws *Workspace) Insert(win xproto.Window, at int, ratioIdx int) (int, bool) {
	for _, w := range ws.Windows {
		if w == win {
			return -1, false
		}
	}
	if at < 0 {
		at = 0
	}
	if at > len(ws.Windows) {
		at = len(ws.Windows)
	}
	ws.ensureWinWidthMap()
	ws.Windows = append(ws.Windows, 0)
	copy(ws.Windows[at+1:], ws.Windows[at:])
	ws.Windows[at] = win
	if len(ws.Windows) > 1 && at <= ws.FocusIdx {
		ws.FocusIdx++
	}
	if ws.CameraDetached && len(ws.Windows) > 1 && at <= ws.CameraIdx {
		ws.CameraIdx++
	}
	if ws.FocusIdx < 0 || ws.FocusIdx >= len(ws.Windows) {
		ws.FocusIdx = at
	}
	ws.winWidthRatioIdx[win] = ratioIdx
	return at, true
}

// Remove deletes win from the workspace, adjusting FocusIdx, CameraIdx, and FullscreenWin.
func (ws *Workspace) Remove(win xproto.Window) bool {
	if ws.FullscreenWin == win {
		ws.FullscreenWin = 0
	}
	if ws.winWidthRatioIdx != nil {
		delete(ws.winWidthRatioIdx, win)
	}
	for i, w := range ws.Windows {
		if w == win {
			ws.Windows = append(ws.Windows[:i], ws.Windows[i+1:]...)
			if i < ws.FocusIdx {
				ws.FocusIdx--
			} else if ws.FocusIdx >= len(ws.Windows) && ws.FocusIdx > 0 {
				ws.FocusIdx--
			}
			if len(ws.Windows) == 0 {
				ws.FocusIdx = 0
				ws.CameraIdx = 0
				ws.CameraDetached = false
			} else if ws.CameraDetached {
				if i < ws.CameraIdx {
					ws.CameraIdx--
				} else if ws.CameraIdx >= len(ws.Windows) && ws.CameraIdx > 0 {
					ws.CameraIdx--
				}
				ws.CameraDetached = ws.CameraIdx != ws.FocusIdx
			}
			return true
		}
	}
	return false
}

// EffectiveCameraIdx returns the ribbon index that the camera centers on.
// When CameraDetached is false (the default), this equals FocusIdx.
func (ws *Workspace) EffectiveCameraIdx() int {
	if len(ws.Windows) == 0 {
		return 0
	}
	idx := ws.FocusIdx
	if ws.CameraDetached {
		idx = ws.CameraIdx
	}
	return max(0, min(len(ws.Windows)-1, idx))
}

// AttachCamera re-couples the camera to FocusIdx.
func (ws *Workspace) AttachCamera() {
	ws.CameraDetached = false
	if len(ws.Windows) == 0 {
		ws.CameraIdx = 0
		return
	}
	ws.CameraIdx = max(0, min(len(ws.Windows)-1, ws.FocusIdx))
}

// PanLeft moves the camera one ribbon slot left without changing FocusIdx.
func (ws *Workspace) PanLeft() bool {
	if len(ws.Windows) == 0 {
		return false
	}
	cur := ws.EffectiveCameraIdx()
	if cur <= 0 {
		return false
	}
	ws.CameraIdx = cur - 1
	ws.CameraDetached = ws.CameraIdx != ws.FocusIdx
	return true
}

// PanRight moves the camera one ribbon slot right without changing FocusIdx.
func (ws *Workspace) PanRight() bool {
	if len(ws.Windows) == 0 {
		return false
	}
	cur := ws.EffectiveCameraIdx()
	if cur >= len(ws.Windows)-1 {
		return false
	}
	ws.CameraIdx = cur + 1
	ws.CameraDetached = ws.CameraIdx != ws.FocusIdx
	return true
}

// PanHome moves the camera to the start of the ribbon without changing FocusIdx.
func (ws *Workspace) PanHome() bool {
	if len(ws.Windows) == 0 {
		return false
	}
	if ws.EffectiveCameraIdx() == 0 {
		return false
	}
	ws.CameraIdx = 0
	ws.CameraDetached = ws.CameraIdx != ws.FocusIdx
	return true
}

// PanEnd moves the camera to the end of the ribbon without changing FocusIdx.
func (ws *Workspace) PanEnd() bool {
	if len(ws.Windows) == 0 {
		return false
	}
	last := len(ws.Windows) - 1
	if ws.EffectiveCameraIdx() == last {
		return false
	}
	ws.CameraIdx = last
	ws.CameraDetached = ws.CameraIdx != ws.FocusIdx
	return true
}

// Swap exchanges windows at indices i and j if both are in bounds.
func (ws *Workspace) Swap(i, j int) bool {
	if i < 0 || j < 0 || i >= len(ws.Windows) || j >= len(ws.Windows) || i == j {
		return false
	}
	ws.Windows[i], ws.Windows[j] = ws.Windows[j], ws.Windows[i]
	return true
}

// FocusLeft moves focus one slot to the left and re-attaches the camera.
func (ws *Workspace) FocusLeft() bool {
	if ws.FocusIdx > 0 {
		ws.FocusIdx--
		ws.AttachCamera()
		return true
	}
	return false
}

// FocusRight moves focus one slot to the right and re-attaches the camera.
func (ws *Workspace) FocusRight() bool {
	if ws.FocusIdx < len(ws.Windows)-1 {
		ws.FocusIdx++
		ws.AttachCamera()
		return true
	}
	return false
}

// CycleWidth advances the focused window's width ratio preset (or the default
// ratio when the workspace is empty).
func (ws *Workspace) CycleWidth(ratios []float64) {
	if len(ratios) == 0 {
		ratios = defaultWidthRatios
	}
	ws.ensureWinWidthMap()
	if len(ws.Windows) > 0 && ws.FocusIdx >= 0 && ws.FocusIdx < len(ws.Windows) {
		focusedWin := ws.Windows[ws.FocusIdx]
		nextIdx := (ws.RatioIdx(ws.FocusIdx) + 1) % len(ratios)
		ws.winWidthRatioIdx[focusedWin] = nextIdx
		ws.widthRatioIdx = nextIdx
	} else {
		ws.widthRatioIdx = (ws.widthRatioIdx + 1) % len(ratios)
	}
}

// ClampRatios ensures all stored width ratio indices are <= maxIdx.
func (ws *Workspace) ClampRatios(maxIdx int) {
	if maxIdx < 0 {
		return
	}
	for win, idx := range ws.winWidthRatioIdx {
		if idx > maxIdx {
			ws.winWidthRatioIdx[win] = maxIdx
		}
	}
	if ws.widthRatioIdx > maxIdx {
		ws.widthRatioIdx = maxIdx
	}
}

// IndexOf returns the ribbon index of win, or -1 if not in this workspace.
func (ws *Workspace) IndexOf(win xproto.Window) int {
	for i, w := range ws.Windows {
		if w == win {
			return i
		}
	}
	return -1
}

// ComputeLayout computes the desired screen geometry and visibility for every
// window in the workspace in a single O(N) pass.
func (ws *Workspace) ComputeLayout(p LayoutParams, camX int) []WindowPlacement {
	if len(ws.Windows) == 0 {
		return nil
	}
	out := make([]WindowPlacement, len(ws.Windows))
	rx := 0
	for i, win := range ws.Windows {
		framed := p.isFramed(win)
		minimized := p.isMinimized(win)
		clientW := ws.WindowWidth(i, p)
		clientH := p.ClientHeight(framed)
		outerW := clientW + p.BorderWidth*2
		outerH := clientH
		if framed {
			outerW, outerH = p.Theme.outerSize(clientW, clientH)
		}
		screenX := p.Gap + rx - camX
		rx += outerW + p.Gap

		fs := win == ws.FullscreenWin
		mapped := ws.FullscreenWin == 0 || fs
		pl := WindowPlacement{
			Client:     win,
			X:          screenX,
			Y:          p.Gap,
			W:          outerW,
			H:          outerH,
			ClientW:    clientW,
			ClientH:    clientH,
			Framed:     framed,
			Minimized:  minimized,
			Mapped:     mapped,
			Fullscreen: fs,
			Active:     i == ws.FocusIdx,
		}
		if fs {
			pl.X, pl.Y = 0, 0
			pl.W, pl.H = p.ScreenWidth, p.ScreenHeight
			pl.ClientW, pl.ClientH = p.ScreenWidth, p.ScreenHeight
		}
		out[i] = pl
	}
	return out
}
