package wm

import (
	"encoding/json"
	"fmt"
	"log"
	"sync/atomic"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/xevent"
)

const (
	pluginIDMinimap         = "minimap"
	minimapModeToggle       = "toggle"
	minimapModeAuto         = "auto"
	minimapModeAlways       = "always"
	minimapPosTopRight      = "top-right"
	minimapPosBottomRight   = "bottom-right"
	minimapPosTopLeft       = "top-left"
	minimapPosBottomLeft    = "bottom-left"
	defaultMinimapTimeoutMs = 1200
	minMinimapRadarInnerW   = 148
	minimapTrackHeight      = 14
)

type minimapCell struct {
	Workspace int // 0-based
	Rect      frameRect
	Active    bool
	Occupied  bool
}

type minimapStrip struct {
	WindowIdx int // 0-based index on active workspace
	Rect      frameRect
	Focused   bool
	Minimized bool
}

type minimapGeometry struct {
	X, Y, W, H int
	Cells      []minimapCell
	Track      frameRect
	Viewport   frameRect
	Strips     []minimapStrip
}

func (g minimapGeometry) hitWorkspace(x, y int) int {
	for _, c := range g.Cells {
		if c.Rect.contains(x, y) {
			return c.Workspace
		}
	}
	return -1
}

func (g minimapGeometry) hitStrip(x, y int) int {
	for _, s := range g.Strips {
		if s.Rect.contains(x, y) {
			return s.WindowIdx
		}
	}
	return -1
}

// computeMinimapGeometry calculates the HUD rectangle, workspace cells, and
// 1D active-ribbon radar track/strips/viewport without touching X11.
func computeMinimapGeometry(
	screenW, screenH, gap int,
	pos string,
	wsCount, activeWS int,
	occupied []bool,
	stripWidths []int,
	minimized []bool,
	focusIdx, cameraX, ribbonGap, fontH int,
) minimapGeometry {
	screenW = max(1, screenW)
	screenH = max(1, screenH)
	wsCount = max(1, wsCount)
	fontH = max(8, fontH)
	pad := 6
	cellGap := 4
	groupExtraGap := 4
	cellH := max(18, fontH+6)
	cellW := max(cellH, fontH+10)

	cells := make([]minimapCell, wsCount)
	curX := pad
	for i := 0; i < wsCount; i++ {
		if i > 0 {
			curX += cellGap
			if wsCount > 5 && i%3 == 0 {
				curX += groupExtraGap
			}
		}
		occ := i < len(occupied) && occupied[i]
		cells[i] = minimapCell{
			Workspace: i,
			Rect:      frameRect{curX, pad, cellW, cellH},
			Active:    i == activeWS,
			Occupied:  occ,
		}
		curX += cellW
	}
	cellsRowW := curX - pad
	innerW := max(minMinimapRadarInnerW, cellsRowW)

	trackY := pad + cellH + 6
	track := frameRect{pad, trackY, innerW, minimapTrackHeight}

	w := min(screenW, innerW+2*pad)
	h := min(screenH, trackY+minimapTrackHeight+pad)

	var x, y int
	switch pos {
	case minimapPosBottomRight:
		x = max(0, screenW-w-gap)
		y = max(0, screenH-h-gap)
	case minimapPosTopLeft:
		x = max(0, min(gap, screenW-w))
		y = max(0, min(gap, screenH-h))
	case minimapPosBottomLeft:
		x = max(0, min(gap, screenW-w))
		y = max(0, screenH-h-gap)
	default: // minimapPosTopRight
		x = max(0, screenW-w-gap)
		y = max(0, min(gap, screenH-h))
	}

	// Compute world coordinates of ribbon strips and active camera viewport.
	type worldSpan struct{ x0, x1 int }
	worldStrips := make([]worldSpan, len(stripWidths))
	wx := ribbonGap
	for i, sw := range stripWidths {
		sw = max(1, sw)
		worldStrips[i] = worldSpan{wx, wx + sw}
		wx += sw + ribbonGap
	}
	worldMin := min(0, cameraX)
	worldMax := max(cameraX+screenW, wx)
	if len(worldStrips) > 0 {
		worldMin = min(worldMin, worldStrips[0].x0)
		worldMax = max(worldMax, worldStrips[len(worldStrips)-1].x1)
	}
	worldRange := max(1, worldMax-worldMin)
	usableTrackW := max(1, track.W-4)
	trackLeft := track.X + 2

	mapSpan := func(x0, x1, minPx int) (int, int) {
		px0 := trackLeft + (x0-worldMin)*usableTrackW/worldRange
		px1 := trackLeft + (x1-worldMin)*usableTrackW/worldRange
		pw := max(minPx, px1-px0)
		if px0+pw > trackLeft+usableTrackW {
			px0 = max(trackLeft, trackLeft+usableTrackW-pw)
		}
		pw = min(pw, usableTrackW)
		return px0, pw
	}

	vx, vw := mapSpan(cameraX, cameraX+screenW, min(6, usableTrackW))
	viewport := frameRect{vx, track.Y + 1, vw, max(1, track.H-2)}

	strips := make([]minimapStrip, len(worldStrips))
	for i, ws := range worldStrips {
		sx, sw := mapSpan(ws.x0, ws.x1, min(3, usableTrackW))
		isMin := i < len(minimized) && minimized[i]
		sh := max(2, track.H-6)
		sy := track.Y + 3
		if isMin {
			sh = max(2, track.H-8)
			sy = track.Y + 4
		}
		strips[i] = minimapStrip{
			WindowIdx: i,
			Rect:      frameRect{sx, sy, sw, sh},
			Focused:   i == focusIdx,
			Minimized: isMin,
		}
	}

	return minimapGeometry{
		X:        x,
		Y:        y,
		W:        w,
		H:        h,
		Cells:    cells,
		Track:    track,
		Viewport: viewport,
		Strips:   strips,
	}
}

type minimapSettings struct {
	mode      string
	position  string
	timeoutMs int
}

func resolveMinimapSettings(pc PluginConfig) (minimapSettings, error) {
	s := minimapSettings{
		mode:      minimapModeToggle,
		position:  minimapPosTopRight,
		timeoutMs: defaultMinimapTimeoutMs,
	}
	if pc.Mode != "" {
		switch pc.Mode {
		case minimapModeToggle, minimapModeAuto, minimapModeAlways:
			s.mode = pc.Mode
		default:
			return s, fmt.Errorf("invalid mode %q (supported: toggle, auto, always)", pc.Mode)
		}
	}
	if pc.Position != "" {
		switch pc.Position {
		case minimapPosTopRight, minimapPosBottomRight, minimapPosTopLeft, minimapPosBottomLeft:
			s.position = pc.Position
		default:
			return s, fmt.Errorf("invalid position %q (supported: top-right, bottom-right, top-left, bottom-left)", pc.Position)
		}
	}
	if pc.TimeoutMs != nil {
		if *pc.TimeoutMs < 50 || *pc.TimeoutMs > 10000 {
			return s, fmt.Errorf("timeout_ms=%d out of range [50, 10000]", *pc.TimeoutMs)
		}
		s.timeoutMs = *pc.TimeoutMs
	}
	return s, nil
}

type minimapHUD struct {
	overlaySurface
	mapped    bool
	geom      minimapGeometry
	hideTimer *time.Timer
}

type minimapPlugin struct {
	hud         *minimapHUD
	lastMode    string
	wantVisible bool
	hideGen     atomic.Uint32
}

func newMinimapPlugin() Plugin { return &minimapPlugin{} }

func (p *minimapPlugin) ID() string           { return pluginIDMinimap }
func (p *minimapPlugin) Title() string        { return "Ribbon Minimap" }
func (p *minimapPlugin) Group() string        { return pluginGroupUI }
func (p *minimapPlugin) DefaultEnabled() bool { return true }

func (p *minimapPlugin) ValidateConfig(cfg PluginConfig) error {
	_, err := resolveMinimapSettings(cfg)
	return err
}

func (p *minimapPlugin) settings(wm *PapyrWM) minimapSettings {
	var pc PluginConfig
	if wm.Cfg.Plugins != nil {
		pc = wm.Cfg.Plugins[pluginIDMinimap]
	}
	s, err := resolveMinimapSettings(pc)
	if err != nil {
		return minimapSettings{mode: minimapModeToggle, position: minimapPosTopRight, timeoutMs: defaultMinimapTimeoutMs}
	}
	return s
}

func (p *minimapPlugin) stopHideTimer() {
	p.hideGen.Add(1)
	if p.hud != nil && p.hud.hideTimer != nil {
		p.hud.hideTimer.Stop()
		p.hud.hideTimer = nil
	}
}

// syncModeTransition reconciles visibility and timer state whenever minimap.mode
// changes on startup or live config reload.
func (p *minimapPlugin) syncModeTransition(s minimapSettings) {
	if s.mode == p.lastMode {
		if s.mode == minimapModeAlways {
			p.wantVisible = true
		}
		return
	}
	p.lastMode = s.mode
	p.stopHideTimer()
	p.wantVisible = s.mode == minimapModeAlways
}

func (p *minimapPlugin) OnEnable(wm *PapyrWM) error {
	s := p.settings(wm)
	p.lastMode = ""
	p.syncModeTransition(s)
	if p.wantVisible && wm.X != nil && !wm.xDead.Load() {
		_ = p.syncHUD(wm)
	}
	return nil
}

func (p *minimapPlugin) OnDisable(wm *PapyrWM) {
	p.lastMode = ""
	p.wantVisible = false
	p.destroyHUD(wm)
}

func (p *minimapPlugin) KeyBindings(wm *PapyrWM) []PluginKeyBinding {
	return []PluginKeyBinding{
		{
			Name: "Minimap",
			Key:  wm.Cfg.Keys.Minimap,
			Run: func() {
				if err := p.toggleOrFlash(wm); err != nil {
					log.Printf("Minimap: %v", err)
				}
			},
		},
	}
}

func (p *minimapPlugin) IPCCommands() []PluginIPCCommand {
	return []PluginIPCCommand{
		{
			Name:     "minimap",
			ReadOnly: false,
			Run: func(wm *PapyrWM, _ ipcRequest) (json.RawMessage, error) {
				if err := p.toggleOrFlash(wm); err != nil {
					return nil, err
				}
				return json.Marshal(map[string]bool{"visible": p.isShowing()})
			},
		},
	}
}

func (p *minimapPlugin) isShowing() bool {
	return p.hud != nil && p.hud.mapped
}

func (p *minimapPlugin) toggleOrFlash(wm *PapyrWM) error {
	s := p.settings(wm)
	p.syncModeTransition(s)
	switch s.mode {
	case minimapModeAuto:
		p.wantVisible = true
		if err := p.syncHUD(wm); err != nil {
			return err
		}
		p.scheduleAutoHide(wm, s.timeoutMs)
		return nil
	case minimapModeAlways:
		p.wantVisible = true
		return p.syncHUD(wm)
	default: // minimapModeToggle
		p.wantVisible = !p.wantVisible
		return p.syncHUD(wm)
	}
}

func (p *minimapPlugin) OnRelayout(wm *PapyrWM) {
	p.syncModeTransition(p.settings(wm))
	if p.wantVisible || p.hud != nil {
		_ = p.syncHUD(wm)
	}
}

func (p *minimapPlugin) OnWorkspaceChange(wm *PapyrWM, _, _ int) {
	s := p.settings(wm)
	p.syncModeTransition(s)
	if s.mode == minimapModeAuto {
		p.wantVisible = true
		if wm.X != nil && !wm.xDead.Load() {
			_ = p.syncHUD(wm)
			p.scheduleAutoHide(wm, s.timeoutMs)
		}
		return
	}
	if p.wantVisible || p.hud != nil {
		_ = p.syncHUD(wm)
	}
}

func (p *minimapPlugin) OnFullscreenChange(wm *PapyrWM, _ bool) {
	if p.wantVisible || p.hud != nil {
		_ = p.syncHUD(wm)
	}
}

func (p *minimapPlugin) HandleClientMessage(wm *PapyrWM, e xevent.ClientMessageEvent) bool {
	if wm.minimapHideAtom == 0 || e.Type != wm.minimapHideAtom {
		return false
	}
	if len(e.Data.Data32) > 0 && e.Data.Data32[0] == p.hideGen.Load() && p.settings(wm).mode == minimapModeAuto {
		p.wantVisible = false
		_ = p.syncHUD(wm)
	}
	return true
}

func (p *minimapPlugin) scheduleAutoHide(wm *PapyrWM, timeoutMs int) {
	if p.hud == nil || wm.X == nil || wm.xDead.Load() || wm.minimapHideAtom == 0 {
		return
	}
	if p.hud.hideTimer != nil {
		p.hud.hideTimer.Stop()
	}
	gen := p.hideGen.Add(1)
	p.hud.hideTimer = time.AfterFunc(time.Duration(timeoutMs)*time.Millisecond, func() {
		if wm.xDead.Load() || wm.X == nil || wm.minimapHideAtom == 0 {
			return
		}
		cm, err := xevent.NewClientMessage(32, wm.X.RootWin(), wm.minimapHideAtom, int(gen))
		if err != nil {
			return
		}
		xproto.SendEvent(wm.X.Conn(), false, wm.X.RootWin(),
			xproto.EventMaskSubstructureNotify|xproto.EventMaskSubstructureRedirect,
			string(cm.Bytes()))
	})
}

func (p *minimapPlugin) ensureHUD(wm *PapyrWM) error {
	if p.hud != nil {
		return nil
	}
	h := &minimapHUD{}
	if err := h.open(wm, "PapyrWM Minimap", false, xproto.EventMaskButtonPress); err != nil {
		return err
	}
	p.hud = h
	h.connectExposeAndDestroy(
		wm,
		"Minimap",
		func() bool { return p.hud == h },
		func() { p.drawHUD(wm) },
		func() {
			p.wantVisible = false
			p.destroyHUD(wm)
		},
	)
	xevent.ButtonPressFun(func(_ *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		if p.hud != h || e.Detail != 1 {
			return
		}
		if wsIdx := h.geom.hitWorkspace(int(e.EventX), int(e.EventY)); wsIdx >= 0 {
			if wm.workspacesEnabled() {
				wm.SwitchWorkspace(wsIdx)
			}
			return
		}
		if winIdx := h.geom.hitStrip(int(e.EventX), int(e.EventY)); winIdx >= 0 {
			wm.focusAndAnimate(winIdx)
		}
	}).Connect(wm.X, h.window)
	return nil
}

func (p *minimapPlugin) syncHUD(wm *PapyrWM) error {
	if wm.X == nil || wm.xDead.Load() || wm.quitting {
		return nil
	}
	shouldShow := p.wantVisible && wm.activeWS().FullscreenWin == 0
	if !shouldShow {
		if p.hud != nil && p.hud.mapped {
			xproto.UnmapWindow(wm.X.Conn(), p.hud.window)
			p.hud.mapped = false
		}
		return nil
	}
	if err := p.ensureHUD(wm); err != nil {
		return err
	}
	h := p.hud
	s := p.settings(wm)
	occupied := make([]bool, len(wm.Workspaces))
	for i, ws := range wm.Workspaces {
		occupied[i] = ws != nil && len(ws.Windows) > 0
	}
	ws := wm.activeWS()
	params := wm.layoutParams()
	widths := make([]int, len(ws.Windows))
	minimized := make([]bool, len(ws.Windows))
	for i, wid := range ws.Windows {
		widths[i] = ws.WindowOuterWidth(i, params)
		if f := wm.Frames[wid]; f != nil && f.Minimized {
			minimized[i] = true
		}
	}
	fontH := 13
	if h.font != nil {
		fontH = h.font.height()
	}
	h.geom = computeMinimapGeometry(
		wm.ScreenWidth, wm.ScreenHeight, wm.Cfg.Gap,
		s.position,
		len(wm.Workspaces), wm.ActiveWS,
		occupied, widths, minimized,
		ws.FocusIdx, wm.cameraX(), wm.Cfg.Gap, fontH,
	)
	h.configure(wm, h.geom.X, h.geom.Y, h.geom.W, h.geom.H)
	if !h.mapped {
		if err := xproto.MapWindowChecked(wm.X.Conn(), h.window).Check(); err != nil {
			return fmt.Errorf("map minimap: %w", err)
		}
		h.mapped = true
	}
	wm.raiseOverlays()
	p.drawHUD(wm)
	return nil
}

func (p *minimapPlugin) drawHUD(wm *PapyrWM) {
	h := p.hud
	if h == nil || !h.mapped || h.window == 0 || h.gc == 0 || wm.X == nil || wm.xDead.Load() {
		return
	}
	t := wm.decorationTheme()
	pal := t.Palette
	w, ht := h.geom.W, h.geom.H

	// Outer raised tracker/retro panel with 1px outline.
	h.fill(wm, 0, 0, w, ht, pal.Face)
	h.strokeRect(wm, frameRect{0, 0, w, ht}, 1, pal.Outline)
	if w > 4 && ht > 4 {
		h.bevelRect(wm, frameRect{1, 1, w - 2, ht - 2}, 1, pal.Highlight, pal.Shadow)
	}

	target := wm.rootTextTarget(xproto.Drawable(h.window))
	for _, cell := range h.geom.Cells {
		r := cell.Rect
		if cell.Active {
			// Keep (r.X+1, r.Y+1, r.W-2, r.H-2) strictly 2-colour TitleActive + TextActive
			// so pixel backend tests verify core vs TrueType rendering accurately.
			h.drawSunkenWell(wm, r, pal.TitleActive)
			if h.font != nil {
				label := fmt.Sprintf("%d", cell.Workspace+1)
				inner := frameRect{r.X + 1, r.Y + 1, max(0, r.W-2), max(0, r.H-2)}
				tx := r.X + max(2, (r.W-h.font.measure(label))/2)
				wm.drawText(h.font, target, h.gc, inner, tx, label, pal.TextActive, pal.TitleActive)
			}
			continue
		}
		if cell.Occupied {
			h.drawSunkenWell(wm, r, pal.TitleInactive)
			if h.font != nil {
				label := fmt.Sprintf("%d", cell.Workspace+1)
				inner := frameRect{r.X + 1, r.Y + 1, max(0, r.W-2), max(0, r.H-2)}
				tx := r.X + max(2, (r.W-h.font.measure(label))/2)
				wm.drawText(h.font, target, h.gc, inner, tx, label, pal.TextInactive, pal.TitleInactive)
			}
			continue
		}
		// Unoccupied workspace cells render as 3D FT2 bank buttons (01..05).
		h.drawPushButton(wm, r, fmt.Sprintf("%d", cell.Workspace+1), false, false)
	}

	// Sunken mini-ribbon radar track (pitch-black CRT track with yellow thumb bracket in FT2).
	tr := h.geom.Track
	trackBg := pal.Background
	bracketCol := pal.Highlight
	if t.Style == styleFastTracker {
		trackBg = pal.TitleActive
		bracketCol = pal.TextActive
	}
	h.drawSunkenWell(wm, tr, trackBg)

	for _, st := range h.geom.Strips {
		col := pal.TitleInactive
		if t.Style == styleFastTracker {
			col = pal.Face
		}
		if st.Focused {
			col = pal.TitleActive
			if t.Style == styleFastTracker {
				col = pal.Highlight
			}
		}
		h.fill(wm, st.Rect.X, st.Rect.Y, st.Rect.W, st.Rect.H, col)
		if st.Focused && st.Rect.W > 2 {
			h.fill(wm, st.Rect.X, st.Rect.Y, st.Rect.W, 1, pal.Highlight)
		}
	}

	// Hollow 1px camera viewport bracket.
	h.strokeRect(wm, h.geom.Viewport, 1, bracketCol)
}

func (p *minimapPlugin) OwnsWindow(win xproto.Window) bool {
	return p.hud != nil && p.hud.window == win
}
func (p *minimapPlugin) HasModalOpen() bool        { return false }
func (p *minimapPlugin) CloseModal(*PapyrWM, bool) {}
func (p *minimapPlugin) RaiseOverlay(wm *PapyrWM, modalTier bool) {
	if !modalTier && p.hud != nil && p.hud.mapped {
		p.hud.raise(wm)
	}
}
func (p *minimapPlugin) PrepareFont(wm *PapyrWM, spec fontSpec) (*titleFont, error) {
	if p.hud == nil {
		return nil, nil
	}
	return p.hud.prepareFont(wm, spec)
}
func (p *minimapPlugin) CommitFont(wm *PapyrWM, font *titleFont) {
	if p.hud == nil {
		wm.closeTextFont(font)
		return
	}
	p.hud.commitFont(wm, font)
}
func (p *minimapPlugin) ReleaseResources(wm *PapyrWM) {
	p.wantVisible = false
	p.destroyHUD(wm)
}
func (p *minimapPlugin) CleanErr() error {
	if p.hud != nil {
		return fmt.Errorf("minimap HUD still allocated")
	}
	return nil
}

func (p *minimapPlugin) destroyHUD(wm *PapyrWM) {
	h := p.hud
	if h == nil {
		return
	}
	p.hud = nil
	p.hideGen.Add(1)
	if h.hideTimer != nil {
		h.hideTimer.Stop()
		h.hideTimer = nil
	}
	h.mapped = false
	h.close(wm, false)
}
