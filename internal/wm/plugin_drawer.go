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

type pluginDrawer struct {
	overlaySurface
	rows       []drawerRow
	selectable []int // indices into rows for selectable plugin items
	selPos     int   // index into selectable
	first      int   // first visible row index
	visRows    int   // number of visible rows
	err        string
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
			label:  "-- " + g + " --",
		})
		for _, info := range byGroup[g] {
			mark := "[ ] "
			if info.Enabled {
				mark = "[x] "
			}
			selectable = append(selectable, len(rows))
			rows = append(rows, drawerRow{
				label:    mark + info.Title + " (" + info.ID + ")",
				pluginID: info.ID,
				enabled:  info.Enabled,
			})
		}
	}
	return rows, selectable
}

func (d *pluginDrawer) selectedRowIdx() int {
	if len(d.selectable) == 0 {
		return 0
	}
	d.selPos = max(0, min(len(d.selectable)-1, d.selPos))
	return d.selectable[d.selPos]
}

func (d *pluginDrawer) selectedPluginID() string {
	if len(d.selectable) == 0 {
		return ""
	}
	return d.rows[d.selectedRowIdx()].pluginID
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
	d.keepSelectionVisible()
}

func (d *pluginDrawer) keepSelectionVisible() {
	if len(d.rows) == 0 || d.visRows <= 0 {
		d.first = 0
		return
	}
	rowIdx := d.selectedRowIdx()
	// Include the group header above the first plugin in a group when scrolling up.
	anchor := rowIdx
	if anchor > 0 && d.rows[anchor-1].header {
		anchor--
	}
	if anchor < d.first {
		d.first = anchor
	}
	if rowIdx >= d.first+d.visRows {
		d.first = rowIdx - d.visRows + 1
	}
	d.first = max(0, min(d.first, max(0, len(d.rows)-d.visRows)))
}

func (wm *PapyrWM) openPluginDrawer() error {
	if wm.drawer != nil {
		wm.refreshPluginDrawer()
		return nil
	}
	if wm.quitting || wm.X == nil || wm.xDead.Load() {
		return fmt.Errorf("window manager is not available")
	}
	wm.closeModalsExcept("plugins", false)

	d := &pluginDrawer{}
	if wm.plugins != nil {
		d.syncModel(wm.plugins.Infos(), "")
	}
	if err := d.open(wm, "PapyrWM Plugins", true, 0); err != nil {
		return fmt.Errorf("create plugin drawer: %w", err)
	}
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

	xevent.KeyPressFun(func(_ *xgbutil.XUtil, e xevent.KeyPressEvent) {
		if wm.drawer != d {
			return
		}
		switch keybind.LookupString(wm.X, 0, e.Detail) {
		case "Up", "k":
			wm.movePluginDrawer(-1)
		case "Down", "j":
			wm.movePluginDrawer(1)
		case "Home":
			wm.jumpPluginDrawer(0)
		case "End":
			if len(d.selectable) > 0 {
				wm.jumpPluginDrawer(len(d.selectable) - 1)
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
	d.visRows = d.configureCentered(wm, 520, 12, max(1, len(d.rows)), 5)
	d.keepSelectionVisible()
}

func (wm *PapyrWM) movePluginDrawer(delta int) {
	d := wm.drawer
	if d == nil || len(d.selectable) == 0 {
		return
	}
	wm.jumpPluginDrawer(max(0, min(len(d.selectable)-1, d.selPos+delta)))
}

func (wm *PapyrWM) jumpPluginDrawer(pos int) {
	d := wm.drawer
	if d == nil || len(d.selectable) == 0 {
		return
	}
	next := max(0, min(len(d.selectable)-1, pos))
	if next == d.selPos {
		return
	}
	d.selPos = next
	d.keepSelectionVisible()
	wm.drawPluginDrawer()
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
	pal := wm.Theme.Palette
	d.drawBevelPanel(wm, "Plugins & Mods")

	if len(d.rows) == 0 {
		d.drawLineText(wm, "No plugins registered.", 6, 4+d.rowH, pal.Outline, pal.Face)
	} else {
		selIdx := d.selectedRowIdx()
		for vis := 0; vis < d.visRows && d.first+vis < len(d.rows); vis++ {
			idx := d.first + vis
			row := d.rows[idx]
			y := 4 + (vis+1)*d.rowH
			fg, bg := pal.Outline, pal.Face
			if row.header {
				fg, bg = pal.TextInactive, pal.TitleInactive
			} else if idx == selIdx {
				fg, bg = pal.TextActive, pal.TitleActive
			}
			d.fill(wm, 6, y, d.width-12, d.rowH, bg)
			d.drawLineText(wm, row.label, 6, y, fg, bg)
		}
	}

	y := 4 + (d.visRows+1)*d.rowH
	countLabel := "0/0"
	if len(d.selectable) > 0 {
		countLabel = fmt.Sprintf("%d/%d", d.selPos+1, len(d.selectable))
	}
	d.drawLineText(wm, countLabel+"  Up/Down: select   Space: toggle + save", 4, y, pal.Outline, pal.Face)
	d.drawLineText(wm, "Enter/Esc: close   [x] active plugin", 4, y+d.rowH, pal.Outline, pal.Face)
	if d.err != "" {
		d.drawLineText(wm, "Error: "+d.err, 4, y+2*d.rowH, pal.Outline, pal.Face)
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
