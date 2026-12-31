package wm

import (
	"fmt"
	"log"

	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/xevent"
)

type drawerRow struct {
	header   bool
	label    string
	pluginID string
	enabled  bool
}

type drawerHitKind uint8

const (
	drawerHitNone drawerHitKind = iota
	drawerHitRow
	drawerHitToggleBtn
	drawerHitCloseBtn
	drawerHitScrollUp
	drawerHitScrollDown
)

type pluginDrawer struct {
	overlaySurface
	groupedListCursor
	rows        []drawerRow
	err         string
	pressKind   drawerHitKind
	pressRowIdx int
	pressInside bool
}

// buildDrawerRows constructs the grouped display rows and selectable row indices
// for the Mod4-p Plugins drawer, preserving group registration order.
func buildDrawerRows(infos []PluginInfo) ([]drawerRow, []int) {
	if len(infos) == 0 {
		return nil, nil
	}
	var groups []string
	byGroup := make(map[string][]PluginInfo)
	for _, info := range infos {
		g := info.Group
		if g == "" {
			g = "Plugins"
		}
		if _, seen := byGroup[g]; !seen {
			groups = append(groups, g)
		}
		byGroup[g] = append(byGroup[g], info)
	}

	var rows []drawerRow
	var selectable []int
	for _, g := range groups {
		rows = append(rows, drawerRow{
			header: true,
			label:  g,
		})
		for _, info := range byGroup[g] {
			selectable = append(selectable, len(rows))
			rows = append(rows, drawerRow{
				label:    info.Title + " (" + info.ID + ")",
				pluginID: info.ID,
				enabled:  info.Enabled,
			})
		}
	}
	return rows, selectable
}

func (d *pluginDrawer) isHeaderRow(idx int) bool {
	return idx >= 0 && idx < len(d.rows) && d.rows[idx].header
}

func (d *pluginDrawer) selectedPluginID() string {
	idx, ok := d.selectedRowIdx()
	if !ok {
		return ""
	}
	return d.rows[idx].pluginID
}

func (d *pluginDrawer) footerButtonRects() (toggleBtn, closeBtn frameRect) {
	_, _, _, footer := d.listLayoutRects(d.visRows)
	btnH := min(max(18, d.rowH+2), max(14, footer.H-8))
	by := footer.Y + max(2, (footer.H-btnH)/2)
	closeW, toggleW := 62, 74
	closeBtn = frameRect{d.width - 8 - closeW, by, closeW, btnH}
	toggleBtn = frameRect{closeBtn.X - 6 - toggleW, by, toggleW, btnH}
	return toggleBtn, closeBtn
}

func (d *pluginDrawer) hitTest(x, y int) (drawerHitKind, int) {
	toggleBtn, closeBtn := d.footerButtonRects()
	if d.width >= 300 {
		if toggleBtn.contains(x, y) {
			return drawerHitToggleBtn, -1
		}
		if closeBtn.contains(x, y) {
			return drawerHitCloseBtn, -1
		}
	}
	_, _, sb, _ := d.listLayoutRects(d.visRows)
	switch hitVScrollBar(sb, x, y) {
	case scrollHitPrev:
		return drawerHitScrollUp, -1
	case scrollHitNext:
		return drawerHitScrollDown, -1
	}
	if idx := d.listRowAt(x, y, d.visRows, d.first, len(d.rows)); idx >= 0 && !d.rows[idx].header {
		return drawerHitRow, idx
	}
	return drawerHitNone, -1
}

func (d *pluginDrawer) syncModel(infos []PluginInfo, preserveID string) {
	d.rows, d.selectable = buildDrawerRows(infos)
	if len(d.selectable) == 0 {
		d.selPos = 0
		d.first = 0
		return
	}
	if preserveID != "" {
		for pos, rowIdx := range d.selectable {
			if d.rows[rowIdx].pluginID == preserveID {
				d.selPos = pos
				break
			}
		}
	}
	d.selPos = max(0, min(len(d.selectable)-1, d.selPos))
	d.keepVisible(len(d.rows), d.isHeaderRow)
}

func (wm *PapyrWM) openPluginDrawer() error {
	if wm.drawer != nil {
		wm.refreshPluginDrawer()
		return nil
	}
	if wm.quitting || wm.X == nil || wm.xDead.Load() {
		return fmt.Errorf("window manager is not available")
	}

	d := &pluginDrawer{pressRowIdx: -1}
	if wm.plugins != nil {
		d.syncModel(wm.plugins.Infos(), "")
	}
	if err := d.open(wm, "PapyrWM Plugins", true, 0); err != nil {
		return fmt.Errorf("create plugin drawer: %w", err)
	}

	wm.closeModalsExcept("plugins", false)
	wm.drawer = d
	ok := false
	defer func() {
		if !ok {
			wm.closePluginDrawer(true)
		}
	}()

	d.connectExposeAndDestroy(
		wm,
		"Plugin drawer",
		func() bool { return wm.drawer == d },
		func() { wm.drawPluginDrawer() },
		func() { wm.closePluginDrawer(true) },
	)

	d.connectMousePressRelease(
		wm,
		func() bool { return wm.drawer == d },
		func(x, y int) {
			kind, idx := d.hitTest(x, y)
			if kind == drawerHitNone {
				return
			}
			d.pressKind = kind
			d.pressRowIdx = idx
			d.pressInside = true
			if kind == drawerHitRow {
				for pos, rIdx := range d.selectable {
					if rIdx == idx {
						d.selPos = pos
						break
					}
				}
			}
			wm.drawPluginDrawer()
		},
		func(x, y int) {
			if d.pressKind == drawerHitNone {
				return
			}
			kind, idx := d.hitTest(x, y)
			inside := kind == d.pressKind && idx == d.pressRowIdx
			if inside != d.pressInside {
				d.pressInside = inside
				wm.drawPluginDrawer()
			}
		},
		func(x, y int) {
			if d.pressKind == drawerHitNone {
				return
			}
			kind, idx := d.hitTest(x, y)
			inside := kind == d.pressKind && idx == d.pressRowIdx
			actKind := d.pressKind
			d.pressKind = drawerHitNone
			d.pressRowIdx = -1
			d.pressInside = false
			if !inside {
				wm.drawPluginDrawer()
				return
			}
			switch actKind {
			case drawerHitRow, drawerHitToggleBtn:
				wm.toggleSelectedDrawerPlugin()
			case drawerHitCloseBtn:
				wm.closePluginDrawer(true)
			case drawerHitScrollUp:
				d.move(-1, len(d.rows), d.isHeaderRow)
				wm.drawPluginDrawer()
			case drawerHitScrollDown:
				d.move(1, len(d.rows), d.isHeaderRow)
				wm.drawPluginDrawer()
			}
		},
	)

	xevent.KeyPressFun(func(_ *xgbutil.XUtil, e xevent.KeyPressEvent) {
		if wm.drawer != d {
			return
		}
		switch keybind.LookupString(wm.X, 0, e.Detail) {
		case "Up", "k":
			if d.move(-1, len(d.rows), d.isHeaderRow) {
				wm.drawPluginDrawer()
			}
		case "Down", "j":
			if d.move(1, len(d.rows), d.isHeaderRow) {
				wm.drawPluginDrawer()
			}
		case "Home":
			if d.jump(0, len(d.rows), d.isHeaderRow) {
				wm.drawPluginDrawer()
			}
		case "End":
			if len(d.selectable) > 0 && d.jump(len(d.selectable)-1, len(d.rows), d.isHeaderRow) {
				wm.drawPluginDrawer()
			}
		case " ", "space":
			wm.toggleSelectedDrawerPlugin()
		case "Return", "KP_Enter", "Escape":
			wm.closePluginDrawer(true)
		}
	}).Connect(wm.X, d.window)

	wm.positionPluginDrawer()
	if err := d.mapAndActivate(wm, "plugin drawer"); err != nil {
		return err
	}
	wm.drawPluginDrawer()
	ok = true
	return nil
}

func (wm *PapyrWM) positionPluginDrawer() {
	d := wm.drawer
	if d == nil || d.window == 0 {
		return
	}
	chromeRows := 3
	if d.err != "" {
		chromeRows = 4
	}
	d.visRows = d.configureCentered(wm, 540, 13, max(1, len(d.rows)), chromeRows)
	d.keepVisible(len(d.rows), d.isHeaderRow)
}

func (wm *PapyrWM) toggleSelectedDrawerPlugin() {
	d := wm.drawer
	if d == nil || len(d.selectable) == 0 {
		return
	}
	id := d.selectedPluginID()
	if id == "" {
		return
	}
	d.err = ""
	if _, err := wm.TogglePlugin(id, true); err != nil {
		d.err = err.Error()
		log.Printf("Toggle plugin %q: %v", id, err)
	}
	if wm.drawer != d {
		return
	}
	if wm.plugins != nil {
		d.syncModel(wm.plugins.Infos(), id)
	}
	wm.positionPluginDrawer()
	wm.drawPluginDrawer()
}

func (wm *PapyrWM) raisePluginDrawer() {
	if wm.drawer == nil {
		return
	}
	wm.drawer.raise(wm)
}

func (wm *PapyrWM) refreshPluginDrawer() {
	d := wm.drawer
	if d == nil || wm.xDead.Load() {
		return
	}
	if wm.plugins != nil {
		d.syncModel(wm.plugins.Infos(), d.selectedPluginID())
	}
	wm.positionPluginDrawer()
	d.raise(wm)
	d.refocusIfGrabbed(wm, "plugin drawer")
	wm.drawPluginDrawer()
}

func (wm *PapyrWM) drawPluginDrawer() {
	d := wm.drawer
	if d == nil || d.window == 0 || d.gc == 0 || wm.xDead.Load() {
		return
	}
	pal := wm.decorationTheme().Palette
	d.drawBevelPanel(wm, "Plugins & Mods")
	d.drawGroupedRows(wm, len(d.rows), d.groupedListCursor, func(idx int) groupedDisplayRow {
		row := d.rows[idx]
		if row.header {
			return groupedDisplayRow{header: true, label: row.label}
		}
		return groupedDisplayRow{
			label:   row.label,
			control: rowControlCheckbox,
			checked: row.enabled,
			pressed: d.pressKind == drawerHitRow && d.pressInside && d.pressRowIdx == idx,
		}
	}, "No plugins registered.")

	_, _, sb, footer := d.listLayoutRects(d.visRows)
	if sb.W > 4 && sb.H > 12 && (d.pressKind == drawerHitScrollUp || d.pressKind == drawerHitScrollDown) {
		d.drawVScrollBar(wm, sb, d.first, d.visRows, len(d.rows),
			d.pressKind == drawerHitScrollUp && d.pressInside,
			d.pressKind == drawerHitScrollDown && d.pressInside)
	}
	activeCount := 0
	for _, r := range d.rows {
		if !r.header && r.enabled {
			activeCount++
		}
	}
	toggleBtn, closeBtn := d.footerButtonRects()
	textRight := d.width - 8
	if d.width >= 300 {
		textRight = toggleBtn.X - 6
		d.drawPushButton(wm, toggleBtn, "Toggle", d.pressKind == drawerHitToggleBtn && d.pressInside, false)
		d.drawPushButton(wm, closeBtn, "Exit", d.pressKind == drawerHitCloseBtn && d.pressInside, false)
	}
	lineRect1 := frameRect{6, footer.Y + 2, max(0, textRight-6), d.rowH}
	lineRect2 := frameRect{6, footer.Y + 1 + d.rowH, max(0, textRight-6), d.rowH}
	status := fmt.Sprintf("%s  (%d ON)  Up/Down: select  Space: toggle", d.countLabel(), activeCount)
	d.drawPanelTextAt(wm, status, lineRect1, 8)
	d.drawPanelTextAt(wm, "Click checkbox or button   Enter/Esc: close", lineRect2, 8)
	if d.err != "" {
		d.drawLineText(wm, "Error: "+d.err, 4, footer.Y+2*d.rowH, pal.Outline, pal.Face)
	}
}

func (wm *PapyrWM) closePluginDrawer(restoreFocus bool) {
	d := wm.drawer
	if d == nil {
		return
	}
	wm.drawer = nil
	d.close(wm, restoreFocus)
}
