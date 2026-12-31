package wm

import (
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/icccm"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"
)

const pluginIDWindowOverview = "window_overview"

type overviewRow struct {
	header    bool
	floating  bool
	active    bool
	label     string
	workspace int // 0-based
	winIdx    int // 0-based ribbon index on workspace (-1 when floating)
	winID     xproto.Window
}

type overviewFloating struct {
	WinID     xproto.Window
	Workspace int
}

type overviewHitKind uint8

const (
	overviewHitNone overviewHitKind = iota
	overviewHitRow
	overviewHitJumpBtn
	overviewHitCloseBtn
	overviewHitScrollUp
	overviewHitScrollDown
)

// buildOverviewRows constructs the pure cross-workspace window jump list filtered
// case-insensitively by query, returning display rows, selectable row indices,
// and the selectable position matching the currently focused window/dialog (or 0).
func buildOverviewRows(
	workspaces []*Workspace,
	activeWS int,
	titles map[xproto.Window]string,
	minimized map[xproto.Window]bool,
	floating []overviewFloating,
	focusedDialog xproto.Window,
	query string,
) ([]overviewRow, []int, int) {
	needle := strings.ToLower(strings.TrimSpace(query))
	var rows []overviewRow
	var selectable []int
	initialSel := 0

	floatByWS := make(map[int][]xproto.Window)
	for _, fl := range floating {
		if fl.Workspace >= 0 && fl.Workspace < len(workspaces) {
			floatByWS[fl.Workspace] = append(floatByWS[fl.Workspace], fl.WinID)
		}
	}

	for wsIdx, ws := range workspaces {
		if ws == nil || (len(ws.Windows) == 0 && len(floatByWS[wsIdx]) == 0) {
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
			isFocused := wsIdx == activeWS && focusedDialog == 0 && winIdx == ws.FocusIdx
			suffix := ""
			if minimized[winID] {
				suffix = " [collapsed]"
			}
			wsMatches = append(wsMatches, overviewRow{
				active:    isFocused,
				label:     fmt.Sprintf("[%d] %s%s", winIdx+1, title, suffix),
				workspace: wsIdx,
				winIdx:    winIdx,
				winID:     winID,
			})
		}
		for _, dlgID := range floatByWS[wsIdx] {
			title := strings.TrimSpace(titles[dlgID])
			if title == "" {
				title = fmt.Sprintf("Window 0x%x", dlgID)
			}
			if needle != "" &&
				!strings.Contains(strings.ToLower(title), needle) &&
				!strings.Contains("floating", needle) &&
				!strings.Contains(wsTag, needle) {
				continue
			}
			isFocused := wsIdx == activeWS && focusedDialog == dlgID
			wsMatches = append(wsMatches, overviewRow{
				floating:  true,
				active:    isFocused,
				label:     fmt.Sprintf("[F] %s [floating]", title),
				workspace: wsIdx,
				winIdx:    -1,
				winID:     dlgID,
			})
		}
		if len(wsMatches) == 0 {
			continue
		}
		hdr := fmt.Sprintf("Workspace %d", wsIdx+1)
		if wsIdx == activeWS {
			hdr = fmt.Sprintf("Workspace %d (active)", wsIdx+1)
		}
		rows = append(rows, overviewRow{header: true, label: hdr, workspace: wsIdx})
		for _, m := range wsMatches {
			if m.active {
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
	groupedListCursor
	filter      string
	rows        []overviewRow
	pressKind   overviewHitKind
	pressRowIdx int
	pressInside bool
}

func (o *windowOverviewPopup) isHeaderRow(idx int) bool {
	return idx >= 0 && idx < len(o.rows) && o.rows[idx].header
}

func (o *windowOverviewPopup) selectedRow() (overviewRow, bool) {
	idx, ok := o.selectedRowIdx()
	if !ok {
		return overviewRow{}, false
	}
	return o.rows[idx], true
}

func (o *windowOverviewPopup) footerButtonRects() (jumpBtn, closeBtn frameRect) {
	_, _, _, footer := o.listLayoutRects(o.visRows)
	btnH := min(max(18, o.rowH+2), max(14, footer.H-8))
	by := footer.Y + max(2, (footer.H-btnH)/2)
	closeW, jumpW := 62, 68
	closeBtn = frameRect{o.width - 8 - closeW, by, closeW, btnH}
	jumpBtn = frameRect{closeBtn.X - 6 - jumpW, by, jumpW, btnH}
	return jumpBtn, closeBtn
}

func (o *windowOverviewPopup) hitTest(x, y int) (overviewHitKind, int) {
	jumpBtn, closeBtn := o.footerButtonRects()
	if o.width >= 300 {
		if jumpBtn.contains(x, y) {
			return overviewHitJumpBtn, -1
		}
		if closeBtn.contains(x, y) {
			return overviewHitCloseBtn, -1
		}
	}
	_, _, sb, _ := o.listLayoutRects(o.visRows)
	switch hitVScrollBar(sb, x, y) {
	case scrollHitPrev:
		return overviewHitScrollUp, -1
	case scrollHitNext:
		return overviewHitScrollDown, -1
	}
	if idx := o.listRowAt(x, y, o.visRows, o.first, len(o.rows)); idx >= 0 && !o.rows[idx].header {
		return overviewHitRow, idx
	}
	return overviewHitNone, -1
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
	if p.popup == nil {
		return nil, nil
	}
	return p.popup.prepareFont(wm, spec)
}
func (p *windowOverviewPlugin) CommitFont(wm *PapyrWM, font *titleFont) {
	if p.popup == nil {
		wm.closeTextFont(font)
		return
	}
	p.popup.commitFont(wm, font)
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

func resolveDialogTitle(wm *PapyrWM, win xproto.Window) string {
	if wm.X == nil || wm.xDead.Load() {
		return fmt.Sprintf("Window 0x%x", win)
	}
	if name, err := ewmh.WmNameGet(wm.X, win); err == nil && strings.TrimSpace(name) != "" {
		return normalizeTitle(name)
	}
	if name, err := icccm.WmNameGet(wm.X, win); err == nil && strings.TrimSpace(name) != "" {
		return normalizeTitle(name)
	}
	if cls, err := icccm.WmClassGet(wm.X, win); err == nil && cls != nil {
		if strings.TrimSpace(cls.Class) != "" {
			return normalizeTitle(cls.Class)
		}
		if strings.TrimSpace(cls.Instance) != "" {
			return normalizeTitle(cls.Instance)
		}
	}
	return fmt.Sprintf("Window 0x%x", win)
}

func (p *windowOverviewPlugin) collectSnapshot(wm *PapyrWM) (map[xproto.Window]string, map[xproto.Window]bool, []overviewFloating) {
	titles := make(map[xproto.Window]string, len(wm.Frames)+len(wm.dialogs))
	minimized := make(map[xproto.Window]bool, len(wm.Frames))
	for id, f := range wm.Frames {
		if f != nil {
			titles[id] = f.Title
			if f.Minimized {
				minimized[id] = true
			}
		}
	}
	var floating []overviewFloating
	if len(wm.dialogs) > 0 {
		ids := make([]xproto.Window, 0, len(wm.dialogs))
		for id := range wm.dialogs {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			dlg := wm.dialogs[id]
			if dlg == nil {
				continue
			}
			titles[id] = resolveDialogTitle(wm, id)
			floating = append(floating, overviewFloating{WinID: id, Workspace: dlg.Workspace})
		}
	}
	return titles, minimized, floating
}

func (p *windowOverviewPlugin) rebuildRows(wm *PapyrWM, preserveWin xproto.Window, useInitialFocus bool) {
	o := p.popup
	if o == nil {
		return
	}
	titles, minimized, floating := p.collectSnapshot(wm)
	var initialSel int
	o.rows, o.selectable, initialSel = buildOverviewRows(
		wm.Workspaces, wm.ActiveWS, titles, minimized, floating, wm.focusedDialog, o.filter,
	)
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
	o.keepVisible(len(o.rows), o.isHeaderRow)
}

func (p *windowOverviewPlugin) openPopup(wm *PapyrWM) error {
	if p.popup != nil {
		p.refreshPopup(wm)
		return nil
	}
	if wm.quitting || wm.X == nil || wm.xDead.Load() {
		return fmt.Errorf("window manager is not available")
	}

	o := &windowOverviewPopup{pressRowIdx: -1}
	if err := o.open(wm, "PapyrWM Window Overview", true, 0); err != nil {
		return fmt.Errorf("create window overview: %w", err)
	}

	wm.closeModalsExcept(pluginIDWindowOverview, false)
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

	o.connectMousePressRelease(
		wm,
		func() bool { return p.popup == o },
		func(x, y int) {
			kind, idx := o.hitTest(x, y)
			if kind == overviewHitNone {
				return
			}
			o.pressKind = kind
			o.pressRowIdx = idx
			o.pressInside = true
			if kind == overviewHitRow {
				for pos, rIdx := range o.selectable {
					if rIdx == idx {
						o.selPos = pos
						break
					}
				}
			}
			p.drawPopup(wm)
		},
		func(x, y int) {
			if o.pressKind == overviewHitNone {
				return
			}
			kind, idx := o.hitTest(x, y)
			inside := kind == o.pressKind && idx == o.pressRowIdx
			if inside != o.pressInside {
				o.pressInside = inside
				p.drawPopup(wm)
			}
		},
		func(x, y int) {
			if o.pressKind == overviewHitNone {
				return
			}
			kind, idx := o.hitTest(x, y)
			inside := kind == o.pressKind && idx == o.pressRowIdx
			actKind := o.pressKind
			o.pressKind = overviewHitNone
			o.pressRowIdx = -1
			o.pressInside = false
			if !inside {
				p.drawPopup(wm)
				return
			}
			switch actKind {
			case overviewHitRow, overviewHitJumpBtn:
				p.activateSelection(wm)
			case overviewHitCloseBtn:
				p.closePopup(wm, true)
			case overviewHitScrollUp:
				o.move(-1, len(o.rows), o.isHeaderRow)
				p.drawPopup(wm)
			case overviewHitScrollDown:
				o.move(1, len(o.rows), o.isHeaderRow)
				p.drawPopup(wm)
			}
		},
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

func (p *windowOverviewPlugin) updateFilter(wm *PapyrWM, next string) {
	o := p.popup
	if o == nil || o.filter == next {
		return
	}
	var keepWin xproto.Window
	if r, ok := o.selectedRow(); ok {
		keepWin = r.winID
	}
	o.filter = next
	p.rebuildRows(wm, keepWin, false)
	p.positionPopup(wm)
	p.drawPopup(wm)
}

func (p *windowOverviewPlugin) handleKeyPress(wm *PapyrWM, e xevent.KeyPressEvent) {
	o := p.popup
	if o == nil {
		return
	}
	baseSym := keybind.LookupString(wm.X, 0, e.Detail)

	if e.State&xproto.ModMaskControl != 0 {
		switch strings.ToLower(baseSym) {
		case "c":
			p.closePopup(wm, true)
		case "u", "w":
			p.updateFilter(wm, "")
		}
		return
	}
	if e.State&(xproto.ModMask1|xproto.ModMask4) != 0 {
		if e.State&xproto.ModMask4 != 0 && strings.EqualFold(baseSym, "o") {
			p.closePopup(wm, true)
		}
		return
	}

	switch baseSym {
	case "Up", "KP_Up":
		if o.move(-1, len(o.rows), o.isHeaderRow) {
			p.drawPopup(wm)
		}
		return
	case "Down", "KP_Down":
		if o.move(1, len(o.rows), o.isHeaderRow) {
			p.drawPopup(wm)
		}
		return
	case "Home":
		if o.jump(0, len(o.rows), o.isHeaderRow) {
			p.drawPopup(wm)
		}
		return
	case "End":
		if len(o.selectable) > 0 && o.jump(len(o.selectable)-1, len(o.rows), o.isHeaderRow) {
			p.drawPopup(wm)
		}
		return
	case "BackSpace":
		if o.filter != "" {
			_, size := utf8.DecodeLastRuneInString(o.filter)
			p.updateFilter(wm, o.filter[:len(o.filter)-size])
		}
		return
	case "Return", "KP_Enter":
		p.activateSelection(wm)
		return
	case "Escape":
		p.closePopup(wm, true)
		return
	}

	// Printable ASCII characters (unmodified or Shift-modified only) update the live substring filter.
	shiftedSym := keybind.LookupString(wm.X, e.State&(xproto.ModMaskShift), e.Detail)
	if len(shiftedSym) == 1 && shiftedSym[0] >= 0x20 && shiftedSym[0] <= 0x7e && len(o.filter) < 64 {
		p.updateFilter(wm, o.filter+shiftedSym)
	}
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
	if target.floating {
		if dlg, exists := wm.dialogs[target.winID]; exists && dlg.Workspace == wm.ActiveWS {
			if wm.X != nil && !wm.xDead.Load() {
				if !dlg.Mapped && wm.activeWS().FullscreenWin == 0 {
					dlg.Mapped = true
					xwindow.New(wm.X, dlg.WinID).Map()
				}
				_ = xproto.ConfigureWindow(wm.X.Conn(), dlg.WinID,
					xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
			}
			dlg.PrevFocus = wm.currentFocusedManaged()
			wm.focusedDialog = dlg.WinID
			wm.focusWindow(dlg.WinID)
			wm.raiseOverlays()
			return
		}
	}
	ws := wm.activeWS()
	if idx := ws.IndexOf(target.winID); idx >= 0 {
		wm.focusedDialog = 0
		wm.lastFocusedWindow = 0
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
	o.visRows = o.configureCentered(wm, 560, 12, max(1, len(o.rows)), 3)
	o.keepVisible(len(o.rows), o.isHeaderRow)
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
	header := "Window Overview"
	if o.filter != "" {
		header = "Window Overview  Filter: " + o.filter
	}
	o.drawBevelPanel(wm, header)

	emptyMsg := "No managed windows open."
	if o.filter != "" {
		emptyMsg = "No windows matching \"" + o.filter + "\"."
	}
	o.drawGroupedRows(wm, len(o.rows), o.groupedListCursor, func(idx int) groupedDisplayRow {
		row := o.rows[idx]
		if row.header {
			return groupedDisplayRow{header: true, label: row.label}
		}
		return groupedDisplayRow{
			label:   row.label,
			control: rowControlRadio,
			checked: row.active,
			pressed: o.pressKind == overviewHitRow && o.pressInside && o.pressRowIdx == idx,
		}
	}, emptyMsg)

	_, _, sb, footer := o.listLayoutRects(o.visRows)
	if sb.W > 4 && sb.H > 12 && (o.pressKind == overviewHitScrollUp || o.pressKind == overviewHitScrollDown) {
		o.drawVScrollBar(wm, sb, o.first, o.visRows, len(o.rows),
			o.pressKind == overviewHitScrollUp && o.pressInside,
			o.pressKind == overviewHitScrollDown && o.pressInside)
	}
	jumpBtn, closeBtn := o.footerButtonRects()
	textRight := o.width - 8
	if o.width >= 300 {
		textRight = jumpBtn.X - 6
		o.drawPushButton(wm, jumpBtn, "Jump", o.pressKind == overviewHitJumpBtn && o.pressInside, false)
		o.drawPushButton(wm, closeBtn, "Exit", o.pressKind == overviewHitCloseBtn && o.pressInside, false)
	}
	r1 := frameRect{6, footer.Y + 2, max(0, textRight-6), o.rowH}
	r2 := frameRect{6, footer.Y + 1 + o.rowH, max(0, textRight-6), o.rowH}
	o.drawPanelTextAt(wm, o.countLabel()+"  Type: filter   Up/Down or Click: select", r1, 8)
	o.drawPanelTextAt(wm, "Enter: jump   Ctrl+U: clear   Esc: close", r2, 8)
}

func (p *windowOverviewPlugin) closePopup(wm *PapyrWM, restoreFocus bool) {
	o := p.popup
	if o == nil {
		return
	}
	p.popup = nil
	o.close(wm, restoreFocus)
}
