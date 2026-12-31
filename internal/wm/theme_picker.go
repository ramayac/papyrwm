package wm

import (
	"fmt"
	"log"
	"slices"

	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/xevent"
)

type pickerHitKind uint8

const (
	pickerHitNone pickerHitKind = iota
	pickerHitRow
	pickerHitCloseBtn
)

type themePicker struct {
	overlaySurface
	names             []string
	selected          int
	first             int
	rows              int
	err               string
	pressKind         pickerHitKind
	pressRowIdx       int
	pressInside       bool
	drawnOnce         bool
	lastDrawnFirst    int
	lastDrawnSelected int
	lastDrawnErr      string
	lastDrawnTheme    string
}

func (wm *PapyrWM) themePickerPlugin() *themePickerPlugin {
	if wm == nil || wm.plugins == nil {
		return nil
	}
	e, ok := wm.plugins.byID[pluginIDThemePicker]
	if !ok {
		return nil
	}
	tp, _ := e.plugin.(*themePickerPlugin)
	return tp
}

func (wm *PapyrWM) openThemePicker() error {
	tp := wm.themePickerPlugin()
	if tp == nil || !wm.plugins.IsEnabled(pluginIDThemePicker) {
		return fmt.Errorf("plugin %q is disabled", pluginIDThemePicker)
	}
	return tp.openPopup(wm)
}

func (p *themePicker) closeButtonRect() frameRect {
	btnH := max(18, p.rowH+2)
	by := 4 + (p.rows+1)*p.rowH + max(4, (2*p.rowH-btnH)/2)
	btnW := 64
	return frameRect{p.width - 8 - btnW, by, btnW, btnH}
}

func (p *themePicker) hitTest(x, y int) (pickerHitKind, int) {
	if p.width >= 260 && p.closeButtonRect().contains(x, y) {
		return pickerHitCloseBtn, -1
	}
	if idx := p.listRowAt(x, y, p.rows, p.first, len(p.names)); idx >= 0 {
		return pickerHitRow, idx
	}
	return pickerHitNone, -1
}

func (tp *themePickerPlugin) openPopup(wm *PapyrWM) error {
	if tp.picker != nil {
		tp.refreshPopup(wm)
		return nil
	}
	if wm.quitting || wm.X == nil || wm.xDead.Load() {
		return fmt.Errorf("window manager is not available")
	}
	names, err := availableThemes()
	if err != nil {
		return err
	}

	p := &themePicker{
		names:       names,
		selected:    max(0, slices.Index(names, wm.decorationTheme().Name)),
		pressRowIdx: -1,
	}
	if err := p.open(wm, "Choose theme", true, 0); err != nil {
		return fmt.Errorf("create theme picker: %w", err)
	}

	wm.closeModalsExcept(pluginIDThemePicker, false)
	tp.picker = p
	ok := false
	defer func() {
		if !ok {
			tp.closePopup(wm, true)
		}
	}()

	p.connectExposeAndDestroy(
		wm,
		"Theme picker",
		func() bool { return tp.picker == p },
		func() { tp.drawPopup(wm, true) },
		func() { tp.closePopup(wm, true) },
	)
	p.connectMousePressRelease(
		wm,
		func() bool { return tp.picker == p },
		func(x, y int) {
			kind, idx := p.hitTest(x, y)
			if kind == pickerHitNone {
				return
			}
			p.pressKind = kind
			p.pressRowIdx = idx
			p.pressInside = true
			tp.drawPopup(wm, true)
		},
		func(x, y int) {
			if p.pressKind == pickerHitNone {
				return
			}
			kind, idx := p.hitTest(x, y)
			inside := kind == p.pressKind && idx == p.pressRowIdx
			if inside != p.pressInside {
				p.pressInside = inside
				tp.drawPopup(wm, true)
			}
		},
		func(x, y int) {
			if p.pressKind == pickerHitNone {
				return
			}
			kind, idx := p.hitTest(x, y)
			inside := kind == p.pressKind && idx == p.pressRowIdx
			actKind, actIdx := p.pressKind, p.pressRowIdx
			p.pressKind = pickerHitNone
			p.pressRowIdx = -1
			p.pressInside = false
			if !inside {
				tp.drawPopup(wm, true)
				return
			}
			switch actKind {
			case pickerHitRow:
				tp.selectIndex(wm, actIdx)
			case pickerHitCloseBtn:
				tp.closePopup(wm, true)
			}
		},
	)
	xevent.KeyPressFun(func(_ *xgbutil.XUtil, e xevent.KeyPressEvent) {
		if tp.picker != p {
			return
		}
		switch keybind.LookupString(wm.X, 0, e.Detail) {
		case "Up":
			tp.moveSelection(wm, -1)
		case "Down":
			tp.moveSelection(wm, 1)
		case "Return", "KP_Enter", "Escape":
			tp.closePopup(wm, true)
		}
	}).Connect(wm.X, p.window)

	tp.positionPopup(wm)
	if err := p.mapAndActivate(wm, "theme picker"); err != nil {
		return err
	}
	tp.drawPopup(wm, true)
	ok = true
	return nil
}

func (p *themePicker) keepVisible() {
	p.first = keepScrollVisible(p.selected, p.first, p.rows, len(p.names))
}

func (tp *themePickerPlugin) selectIndex(wm *PapyrWM, next int) {
	p := tp.picker
	if p == nil || len(p.names) == 0 {
		return
	}
	next = max(0, min(len(p.names)-1, next))
	if next == p.selected && p.names[next] == wm.decorationTheme().Name {
		tp.drawPopup(wm, false)
		return
	}
	p.selected = next
	p.keepVisible()
	hadErr := p.err != ""
	p.err = ""
	if name := p.names[next]; name != wm.decorationTheme().Name {
		if err := wm.selectTheme(name); err != nil {
			p.err = err.Error()
			log.Printf("Select theme %q: %v", name, err)
		}
	}
	if (p.err != "") != hadErr {
		tp.positionPopup(wm)
		tp.drawPopup(wm, true)
		return
	}
	tp.drawPopup(wm, false)
}

func (tp *themePickerPlugin) moveSelection(wm *PapyrWM, delta int) {
	p := tp.picker
	if p == nil || len(p.names) == 0 {
		return
	}
	next := max(0, min(len(p.names)-1, p.selected+delta))
	if next == p.selected {
		return
	}
	tp.selectIndex(wm, next)
}

func (tp *themePickerPlugin) positionPopup(wm *PapyrWM) {
	p := tp.picker
	if p == nil || p.window == 0 {
		return
	}
	chromeRows := 3
	if p.err != "" {
		chromeRows = 5
	}
	p.rows = p.configureCentered(wm, 480, 10, len(p.names), chromeRows)
	p.keepVisible()
}

func (tp *themePickerPlugin) refreshPopup(wm *PapyrWM) {
	p := tp.picker
	if p == nil || wm.xDead.Load() {
		return
	}
	tp.positionPopup(wm)
	p.raise(wm)
	p.refocusIfGrabbed(wm, "theme picker")
	tp.drawPopup(wm, true)
}

func (tp *themePickerPlugin) drawPopup(wm *PapyrWM, forceFull bool) {
	p := tp.picker
	if p == nil || p.window == 0 || p.gc == 0 || wm.xDead.Load() {
		return
	}
	t := wm.decorationTheme()
	pal := t.Palette
	rowW := max(0, p.width-12)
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
		p.fill(wm, 6, y, rowW, p.rowH, bg)
		if i == p.selected && rowW > 4 && p.rowH > 4 {
			p.bevelRect(wm, frameRect{6, y, rowW, p.rowH}, 1, pal.Shadow, pal.Highlight)
		} else {
			p.fill(wm, 6, y+p.rowH-1, rowW, 1, pal.Shadow)
		}
		ry := y + max(0, (p.rowH-uiRadioH)/2)
		isPressed := p.pressKind == pickerHitRow && p.pressInside && p.pressRowIdx == i
		p.drawRadioButton(wm, 13, ry, p.names[i] == t.Name, isPressed)
		textX := 13 + uiRadioW + 9
		r := frameRect{textX, y + 1, max(0, 6+rowW-textX-4), max(0, p.rowH-2)}
		p.drawTextAt(wm, p.names[i], r, textX, fg, bg)
	}

	canPartial := !forceFull && p.drawnOnce &&
		p.pressKind == pickerHitNone &&
		p.first == p.lastDrawnFirst &&
		p.err == p.lastDrawnErr &&
		t.Name == p.lastDrawnTheme
	if canPartial {
		if p.lastDrawnSelected != p.selected {
			drawRow(p.lastDrawnSelected)
			drawRow(p.selected)
			y := 4 + (p.rows+1)*p.rowH
			closeBtn := p.closeButtonRect()
			textW := p.width - 8
			if p.width >= 260 {
				textW = closeBtn.X - 10
			}
			p.fill(wm, 4, y+1, max(0, textW), p.rowH, pal.Face)
			r := frameRect{6, y + 1, max(0, textW-2), p.rowH}
			p.drawTextAt(wm, fmt.Sprintf("%d/%d  Up/Down or Click: apply + save", p.selected+1, len(p.names)), r, 8, pal.Outline, pal.Face)
			p.lastDrawnSelected = p.selected
		}
		return
	}

	p.drawBevelPanel(wm, "Choose theme")
	listTop := 4 + p.rowH
	listH := max(1, p.rows) * p.rowH
	if p.width > 12 && listTop+listH+1 < p.height {
		p.fill(wm, 5, listTop, 1, listH, pal.Shadow)
		p.fill(wm, p.width-6, listTop, 1, listH, pal.Highlight)
		p.fill(wm, 5, listTop+listH, p.width-10, 1, pal.Highlight)
	}
	for row := 0; row < p.rows; row++ {
		if p.first+row < len(p.names) {
			drawRow(p.first + row)
		} else {
			p.fill(wm, 6, listTop+row*p.rowH, rowW, p.rowH, pal.Face)
		}
	}
	y := 4 + (p.rows+1)*p.rowH
	closeBtn := p.closeButtonRect()
	textRight := p.width - 8
	if p.width >= 260 {
		textRight = closeBtn.X - 6
		p.drawPushButton(wm, closeBtn, "Exit", p.pressKind == pickerHitCloseBtn && p.pressInside, false)
	}
	r1 := frameRect{6, y + 1, max(0, textRight-6), p.rowH}
	r2 := frameRect{6, y + p.rowH, max(0, textRight-6), p.rowH}
	p.drawTextAt(wm, fmt.Sprintf("%d/%d  Up/Down or Click: apply + save", p.selected+1, len(p.names)), r1, 8, pal.Outline, pal.Face)
	p.drawTextAt(wm, "Enter/Esc: close   Diamond LED = active", r2, 8, pal.Outline, pal.Face)
	if p.err != "" {
		p.drawLineText(wm, "Error: "+p.err, 4, y+2*p.rowH, pal.Outline, pal.Face)
		p.drawLineText(wm, "Previous theme kept. See WM log for details.", 4, y+3*p.rowH, pal.Outline, pal.Face)
	}
	p.drawnOnce = true
	p.lastDrawnFirst = p.first
	p.lastDrawnSelected = p.selected
	p.lastDrawnErr = p.err
	p.lastDrawnTheme = t.Name
}

func (tp *themePickerPlugin) closePopup(wm *PapyrWM, restoreFocus bool) {
	p := tp.picker
	if p == nil {
		return
	}
	tp.picker = nil
	p.close(wm, restoreFocus)
}
