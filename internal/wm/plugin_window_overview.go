package wm

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"unicode/utf8"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/xevent"
)

const pluginIDWindowOverview = "window_overview"

type overviewRow struct {
	header    bool
	label     string
	workspace int // 0-based
	winIdx    int // 0-based ribbon index on workspace
	winID     xproto.Window
}

// buildOverviewRows constructs the pure cross-workspace window jump list filtered
// case-insensitively by query, returning display rows, selectable row indices,
// and the selectable position matching the currently focused window (or 0).
func buildOverviewRows(
	workspaces []*Workspace,
	activeWS int,
	titles map[xproto.Window]string,
	minimized map[xproto.Window]bool,
	query string,
) ([]overviewRow, []int, int) {
	needle := strings.ToLower(strings.TrimSpace(query))
	var rows []overviewRow
	var selectable []int
	initialSel := 0

	for wsIdx, ws := range workspaces {
		if ws == nil || len(ws.Windows) == 0 {
			continue
		}
		var wsMatches []overviewRow
		wsTag := fmt.Sprintf("ws %d workspace %d", wsIdx+1, wsIdx+1)
		for winIdx, winID := range ws.Windows {
			title := strings.TrimSpace(titles[winID])
			if title == "" {
				title = fmt.Sprintf("Window 0x%x", winID)
			}
			if needle != "" &&
				!strings.Contains(strings.ToLower(title), needle) &&
				!strings.Contains(wsTag, needle) {
				continue
			}
			isFocused := wsIdx == activeWS && winIdx == ws.FocusIdx
			prefix := "  "
			if isFocused {
				prefix = "* "
			} else if winIdx == ws.FocusIdx {
				prefix = "> "
			}
			suffix := ""
			if minimized[winID] {
				suffix = " [collapsed]"
			}
			wsMatches = append(wsMatches, overviewRow{
				label:     fmt.Sprintf("%s[%d] %s%s", prefix, winIdx+1, title, suffix),
				workspace: wsIdx,
				winIdx:    winIdx,
				winID:     winID,
			})
		}
		if len(wsMatches) == 0 {
			continue
		}
		hdr := fmt.Sprintf("-- Workspace %d --", wsIdx+1)
		if wsIdx == activeWS {
			hdr = fmt.Sprintf("-- Workspace %d (active) --", wsIdx+1)
		}
		rows = append(rows, overviewRow{header: true, label: hdr, workspace: wsIdx})
		for _, m := range wsMatches {
			if m.workspace == activeWS && m.winIdx == workspaces[activeWS].FocusIdx {
				initialSel = len(selectable)
			}
			selectable = append(selectable, len(rows))
			rows = append(rows, m)
		}
	}
	return rows, selectable, initialSel
}

type windowOverviewPopup struct {
	overlaySurface
	filter     string
	rows       []overviewRow
	selectable []int
	selPos     int
	first      int
	visRows    int
}

func (o *windowOverviewPopup) selectedRow() (overviewRow, bool) {
	if len(o.selectable) == 0 {
		return overviewRow{}, false
	}
	o.selPos = max(0, min(len(o.selectable)-1, o.selPos))
	return o.rows[o.selectable[o.selPos]], true
}

func (o *windowOverviewPopup) keepVisible() {
	if len(o.rows) == 0 || o.visRows <= 0 {
		o.first = 0
		return
	}
	if len(o.selectable) == 0 {
		o.first = 0
		return
	}
	rowIdx := o.selectable[max(0, min(len(o.selectable)-1, o.selPos))]
	anchor := rowIdx
	if anchor > 0 && o.rows[anchor-1].header {
		anchor--
	}
	if anchor < o.first {
		o.first = anchor
	}
	if rowIdx >= o.first+o.visRows {
		o.first = rowIdx - o.visRows + 1
	}
	o.first = max(0, min(o.first, max(0, len(o.rows)-o.visRows)))
}

type windowOverviewPlugin struct {
	popup *windowOverviewPopup
}

func newWindowOverviewPlugin() Plugin { return &windowOverviewPlugin{} }

func (p *windowOverviewPlugin) ID() string              { return pluginIDWindowOverview }
func (p *windowOverviewPlugin) Title() string           { return "Window Overview" }
func (p *windowOverviewPlugin) Group() string           { return pluginGroupNavigation }
func (p *windowOverviewPlugin) DefaultEnabled() bool    { return true }
func (p *windowOverviewPlugin) OnEnable(*PapyrWM) error { return nil }
func (p *windowOverviewPlugin) OnDisable(wm *PapyrWM)   { p.closePopup(wm, true) }

func (p *windowOverviewPlugin) KeyBindings(wm *PapyrWM) []PluginKeyBinding {
	return []PluginKeyBinding{
		{
			Name: "WindowOverview",
			Key:  wm.Cfg.Keys.WindowOverview,
			Run: func() {
				if err := p.openPopup(wm); err != nil {
					log.Printf("Window overview: %v", err)
				}
			},
		},
	}
}

func (p *windowOverviewPlugin) IPCCommands() []PluginIPCCommand {
	return []PluginIPCCommand{
		{
			Name:     "overview",
			ReadOnly: false,
			Run: func(wm *PapyrWM, _ ipcRequest) (json.RawMessage, error) {
				if err := p.openPopup(wm); err != nil {
					return nil, err
				}
				return nil, nil
			},
		},
	}
}

func (p *windowOverviewPlugin) OnRelayout(wm *PapyrWM) {
	if p.popup != nil {
		p.refreshPopup(wm)
	}
}
func (p *windowOverviewPlugin) OnWorkspaceChange(_ *PapyrWM, _, _ int) {}
func (p *windowOverviewPlugin) OnFullscreenChange(_ *PapyrWM, _ bool)  {}

func (p *windowOverviewPlugin) OwnsWindow(win xproto.Window) bool {
	return p.popup != nil && p.popup.window == win
}
func (p *windowOverviewPlugin) HasModalOpen() bool { return p.popup != nil }
func (p *windowOverviewPlugin) CloseModal(wm *PapyrWM, restoreFocus bool) {
	p.closePopup(wm, restoreFocus)
}
func (p *windowOverviewPlugin) RaiseOverlay(wm *PapyrWM, modalTier bool) {
	if modalTier && p.popup != nil {
		p.popup.raise(wm)
	}
}
func (p *windowOverviewPlugin) PrepareFont(wm *PapyrWM, spec fontSpec) (*titleFont, error) {
	if p.popup != nil && p.popup.font != nil && p.popup.font.spec != spec {
		return wm.openTextFont(spec)
	}
	return nil, nil
}
func (p *windowOverviewPlugin) CommitFont(wm *PapyrWM, font *titleFont) {
	if p.popup != nil && font != nil {
		wm.closeTextFont(p.popup.font)
		p.popup.setFont(font)
		return
	}
	wm.closeTextFont(font)
}
func (p *windowOverviewPlugin) ReleaseResources(wm *PapyrWM) {
	p.closePopup(wm, false)
}
func (p *windowOverviewPlugin) CleanErr() error {
	if p.popup != nil {
		return fmt.Errorf("window_overview popup still open")
	}
	return nil
}

func (p *windowOverviewPlugin) collectSnapshot(wm *PapyrWM) (map[xproto.Window]string, map[xproto.Window]bool) {
	titles := make(map[xproto.Window]string, len(wm.Frames))
	minimized := make(map[xproto.Window]bool, len(wm.Frames))
	for id, f := range wm.Frames {
		if f != nil {
			titles[id] = f.Title
			if f.Minimized {
				minimized[id] = true
			}
		}
	}
	return titles, minimized
}

func (p *windowOverviewPlugin) rebuildRows(wm *PapyrWM, preserveWin xproto.Window, useInitialFocus bool) {
	o := p.popup
	if o == nil {
		return
	}
	titles, minimized := p.collectSnapshot(wm)
	var initialSel int
	o.rows, o.selectable, initialSel = buildOverviewRows(wm.Workspaces, wm.ActiveWS, titles, minimized, o.filter)
	if useInitialFocus {
		o.selPos = initialSel
	} else if preserveWin != 0 {
		found := false
		for pos, idx := range o.selectable {
			if o.rows[idx].winID == preserveWin {
				o.selPos = pos
				found = true
				break
			}
		}
		if !found {
			o.selPos = 0
		}
	}
	if len(o.selectable) > 0 {
		o.selPos = max(0, min(len(o.selectable)-1, o.selPos))
	} else {
		o.selPos = 0
	}
	o.keepVisible()
}

func (p *windowOverviewPlugin) openPopup(wm *PapyrWM) error {
	if p.popup != nil {
		p.refreshPopup(wm)
		return nil
	}
	if wm.quitting || wm.X == nil || wm.xDead.Load() {
		return fmt.Errorf("window manager is not available")
	}
	wm.closeModalsExcept(pluginIDWindowOverview, false)

	o := &windowOverviewPopup{}
	if err := o.open(wm, "PapyrWM Window Overview", true, 0); err != nil {
		return fmt.Errorf("create window overview: %w", err)
	}
	p.popup = o
	ok := false
	defer func() {
		if !ok {
			p.closePopup(wm, true)
		}
	}()

	p.rebuildRows(wm, 0, true)

	o.connectExposeAndDestroy(
		wm,
		"Window overview",
		func() bool { return p.popup == o },
		func() { p.drawPopup(wm) },
		func() { p.closePopup(wm, true) },
	)

	xevent.KeyPressFun(func(_ *xgbutil.XUtil, e xevent.KeyPressEvent) {
		if p.popup != o {
			return
		}
		p.handleKeyPress(wm, e)
	}).Connect(wm.X, o.window)

	p.positionPopup(wm)
	if err := o.mapAndActivate(wm, "window overview"); err != nil {
		return err
	}
	p.drawPopup(wm)
	ok = true
	return nil
}

func (p *windowOverviewPlugin) handleKeyPress(wm *PapyrWM, e xevent.KeyPressEvent) {
	o := p.popup
	if o == nil {
		return
	}
	baseSym := keybind.LookupString(wm.X, 0, e.Detail)
	switch baseSym {
	case "Up", "KP_Up":
		p.moveSelection(wm, -1)
		return
	case "Down", "KP_Down":
		p.moveSelection(wm, 1)
		return
	case "Home":
		p.jumpSelection(wm, 0)
		return
	case "End":
		if len(o.selectable) > 0 {
			p.jumpSelection(wm, len(o.selectable)-1)
		}
		return
	case "BackSpace":
		if o.filter != "" {
			_, size := utf8.DecodeLastRuneInString(o.filter)
			o.filter = o.filter[:len(o.filter)-size]
			var keepWin xproto.Window
			if r, ok := o.selectedRow(); ok {
				keepWin = r.winID
			}
			p.rebuildRows(wm, keepWin, false)
			p.positionPopup(wm)
			p.drawPopup(wm)
		}
		return
	case "Return", "KP_Enter":
		p.activateSelection(wm)
		return
	case "Escape":
		p.closePopup(wm, true)
		return
	}

	// Printable ASCII characters update the live substring filter.
	shiftedSym := keybind.LookupString(wm.X, e.State&(xproto.ModMaskShift), e.Detail)
	if len(shiftedSym) == 1 && shiftedSym[0] >= 0x20 && shiftedSym[0] <= 0x7e && len(o.filter) < 64 {
		var keepWin xproto.Window
		if r, ok := o.selectedRow(); ok {
			keepWin = r.winID
		}
		o.filter += shiftedSym
		p.rebuildRows(wm, keepWin, false)
		p.positionPopup(wm)
		p.drawPopup(wm)
	}
}

func (p *windowOverviewPlugin) moveSelection(wm *PapyrWM, delta int) {
	o := p.popup
	if o == nil || len(o.selectable) == 0 {
		return
	}
	p.jumpSelection(wm, max(0, min(len(o.selectable)-1, o.selPos+delta)))
}

func (p *windowOverviewPlugin) jumpSelection(wm *PapyrWM, pos int) {
	o := p.popup
	if o == nil || len(o.selectable) == 0 {
		return
	}
	next := max(0, min(len(o.selectable)-1, pos))
	if next == o.selPos {
		return
	}
	o.selPos = next
	o.keepVisible()
	p.drawPopup(wm)
}

func (p *windowOverviewPlugin) activateSelection(wm *PapyrWM) {
	o := p.popup
	if o == nil {
		return
	}
	target, ok := o.selectedRow()
	if !ok {
		p.closePopup(wm, true)
		return
	}
	p.closePopup(wm, false)
	if target.workspace != wm.ActiveWS && wm.workspacesEnabled() {
		wm.SwitchWorkspace(target.workspace)
	}
	ws := wm.activeWS()
	if idx := ws.IndexOf(target.winID); idx >= 0 {
		wm.focusAndAnimate(idx)
		return
	}
	wm.restoreClientFocus()
}

func (p *windowOverviewPlugin) positionPopup(wm *PapyrWM) {
	o := p.popup
	if o == nil || o.window == 0 {
		return
	}
	o.visRows = o.configureCentered(wm, 560, 12, max(1, len(o.rows)), 4)
	o.keepVisible()
}

func (p *windowOverviewPlugin) refreshPopup(wm *PapyrWM) {
	o := p.popup
	if o == nil || wm.xDead.Load() {
		return
	}
	var keepWin xproto.Window
	if r, ok := o.selectedRow(); ok {
		keepWin = r.winID
	}
	p.rebuildRows(wm, keepWin, false)
	p.positionPopup(wm)
	o.raise(wm)
	o.refocusIfGrabbed(wm, "window overview")
	p.drawPopup(wm)
}

func (p *windowOverviewPlugin) drawPopup(wm *PapyrWM) {
	o := p.popup
	if o == nil || o.window == 0 || o.gc == 0 || wm.xDead.Load() {
		return
	}
	pal := wm.Theme.Palette
	header := "Window Overview"
	if o.filter != "" {
		header = "Window Overview  Filter: " + o.filter
	}
	o.drawBevelPanel(wm, header)

	if len(o.rows) == 0 {
		msg := "No managed windows open."
		if o.filter != "" {
			msg = "No windows matching \"" + o.filter + "\"."
		}
		o.drawLineText(wm, msg, 6, 4+o.rowH, pal.Outline, pal.Face)
	} else {
		selRowIdx := -1
		if len(o.selectable) > 0 {
			selRowIdx = o.selectable[max(0, min(len(o.selectable)-1, o.selPos))]
		}
		for vis := 0; vis < o.visRows && o.first+vis < len(o.rows); vis++ {
			idx := o.first + vis
			row := o.rows[idx]
			y := 4 + (vis+1)*o.rowH
			fg, bg := pal.Outline, pal.Face
			if row.header {
				fg, bg = pal.TextInactive, pal.TitleInactive
			} else if idx == selRowIdx {
				fg, bg = pal.TextActive, pal.TitleActive
			}
			o.fill(wm, 6, y, o.width-12, o.rowH, bg)
			o.drawLineText(wm, row.label, 6, y, fg, bg)
		}
	}

	y := 4 + (o.visRows+1)*o.rowH
	countLabel := "0/0"
	if len(o.selectable) > 0 {
		countLabel = fmt.Sprintf("%d/%d", o.selPos+1, len(o.selectable))
	}
	o.drawLineText(wm, countLabel+"  Type: filter   Up/Down: select", 4, y, pal.Outline, pal.Face)
	o.drawLineText(wm, "Enter: jump to window   Esc: close", 4, y+o.rowH, pal.Outline, pal.Face)
}

func (p *windowOverviewPlugin) closePopup(wm *PapyrWM, restoreFocus bool) {
	o := p.popup
	if o == nil {
		return
	}
	p.popup = nil
	o.close(wm, restoreFocus)
}
