package wm

import (
	"fmt"
	"log"
	"slices"

	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/xevent"
)

type themePicker struct {
	overlaySurface
	names             []string
	selected          int
	first             int
	rows              int
	err               string
	drawnOnce         bool
	lastDrawnFirst    int
	lastDrawnSelected int
	lastDrawnErr      string
	lastDrawnTheme    string
}

func (wm *PapyrWM) themePickerEnabled() bool {
	return wm.plugins == nil || !wm.plugins.hasPlugin(pluginIDThemePicker) || wm.plugins.IsEnabled(pluginIDThemePicker)
}

func (wm *PapyrWM) openThemePicker() error {
	if !wm.themePickerEnabled() {
		return fmt.Errorf("plugin %q is disabled", pluginIDThemePicker)
	}
	if wm.picker != nil {
		wm.refreshThemePicker()
		return nil
	}
	if wm.quitting || wm.X == nil || wm.xDead.Load() {
		return fmt.Errorf("window manager is not available")
	}
	wm.closeModalsExcept(pluginIDThemePicker, false)
	names, err := availableThemes()
	if err != nil {
		return err
	}

	p := &themePicker{
		names:    names,
		selected: max(0, slices.Index(names, wm.Theme.Name)),
	}
	if err := p.open(wm, "Choose theme", true, 0); err != nil {
		return fmt.Errorf("create theme picker: %w", err)
	}
	wm.picker = p
	ok := false
	defer func() {
		if !ok {
			wm.closeThemePicker(true)
		}
	}()

	p.connectExposeAndDestroy(
		wm,
		"Theme picker",
		func() bool { return wm.picker == p },
		func() { wm.drawThemePicker(true) },
		func() { wm.closeThemePicker(true) },
	)
	xevent.KeyPressFun(func(_ *xgbutil.XUtil, e xevent.KeyPressEvent) {
		if wm.picker != p {
			return
		}
		switch keybind.LookupString(wm.X, 0, e.Detail) {
		case "Up":
			wm.moveThemePicker(-1)
		case "Down":
			wm.moveThemePicker(1)
		case "Return", "KP_Enter", "Escape":
			wm.closeThemePicker(true)
		}
	}).Connect(wm.X, p.window)

	wm.positionThemePicker()
	if err := p.mapAndActivate(wm, "theme picker"); err != nil {
		return err
	}
	wm.drawThemePicker(true)
	ok = true
	return nil
}

func (p *themePicker) keepVisible() {
	p.first = keepScrollVisible(p.selected, p.first, p.rows, len(p.names))
}

func (wm *PapyrWM) moveThemePicker(delta int) {
	p := wm.picker
	if p == nil || len(p.names) == 0 {
		return
	}
	next := max(0, min(len(p.names)-1, p.selected+delta))
	if next == p.selected {
		return
	}
	p.selected = next
	p.keepVisible()
	p.err = ""
	if name := p.names[next]; name != wm.Theme.Name {
		if err := wm.selectTheme(name); err != nil {
			p.err = err.Error()
			log.Printf("Select theme %q: %v", name, err)
		}
	}
	wm.drawThemePicker(false)
}

func (wm *PapyrWM) positionThemePicker() {
	p := wm.picker
	if p == nil || p.window == 0 {
		return
	}
	p.rows = p.configureCentered(wm, 480, 10, len(p.names), 5)
	p.keepVisible()
}

func (wm *PapyrWM) raiseThemePicker() {
	if wm.picker == nil {
		return
	}
	wm.picker.raise(wm)
}

func (wm *PapyrWM) refreshThemePicker() {
	p := wm.picker
	if p == nil || wm.xDead.Load() {
		return
	}
	wm.positionThemePicker()
	p.raise(wm)
	p.refocusIfGrabbed(wm, "theme picker")
	wm.drawThemePicker(true)
}

func (wm *PapyrWM) drawThemePicker(forceFull bool) {
	p := wm.picker
	if p == nil || p.window == 0 || p.gc == 0 || wm.xDead.Load() {
		return
	}
	pal := wm.Theme.Palette
	drawRow := func(i int) {
		if i < p.first || i >= p.first+p.rows || i < 0 || i >= len(p.names) {
			return
		}
		row := i - p.first
		fg, bg := pal.Outline, pal.Face
		if i == p.selected {
			fg, bg = pal.TextActive, pal.TitleActive
		}
		y := 4 + (row+1)*p.rowH
		p.fill(wm, 6, y, p.width-12, p.rowH, bg)
		marker := "  "
		if p.names[i] == wm.Theme.Name {
			marker = "* "
		}
		p.drawLineText(wm, marker+p.names[i], 6, y, fg, bg)
	}

	canPartial := !forceFull && p.drawnOnce &&
		p.first == p.lastDrawnFirst &&
		p.err == p.lastDrawnErr &&
		wm.Theme.Name == p.lastDrawnTheme
	if canPartial {
		if p.lastDrawnSelected != p.selected {
			drawRow(p.lastDrawnSelected)
			drawRow(p.selected)
			y := 4 + (p.rows+1)*p.rowH
			p.fill(wm, 4, y, p.width-8, p.rowH, pal.Face)
			p.drawLineText(wm, fmt.Sprintf("%d/%d  Up/Down: apply + save", p.selected+1, len(p.names)), 4, y, pal.Outline, pal.Face)
			p.lastDrawnSelected = p.selected
		}
		return
	}

	p.drawBevelPanel(wm, "Choose theme")
	for row := 0; row < p.rows && p.first+row < len(p.names); row++ {
		drawRow(p.first + row)
	}
	y := 4 + (p.rows+1)*p.rowH
	p.drawLineText(wm, fmt.Sprintf("%d/%d  Up/Down: apply + save", p.selected+1, len(p.names)), 4, y, pal.Outline, pal.Face)
	p.drawLineText(wm, "Enter/Esc: close   * active theme", 4, y+p.rowH, pal.Outline, pal.Face)
	if p.err != "" {
		p.drawLineText(wm, "Error: "+p.err, 4, y+2*p.rowH, pal.Outline, pal.Face)
		p.drawLineText(wm, "Previous theme kept. See WM log for details.", 4, y+3*p.rowH, pal.Outline, pal.Face)
	}
	p.drawnOnce = true
	p.lastDrawnFirst = p.first
	p.lastDrawnSelected = p.selected
	p.lastDrawnErr = p.err
	p.lastDrawnTheme = wm.Theme.Name
}

func (wm *PapyrWM) closeThemePicker(restoreFocus bool) {
	p := wm.picker
	if p == nil {
		return
	}
	wm.picker = nil
	p.close(wm, restoreFocus)
}
