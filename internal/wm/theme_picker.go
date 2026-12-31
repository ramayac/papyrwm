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
	pickerHitScrollUp
	pickerHitScrollDown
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
	_, _, _, footer := p.listLayoutRects(p.rows)
	btnH := min(max(18, p.rowH+2), max(14, footer.H-8))
	by := footer.Y + max(2, (footer.H-btnH)/2)
	btnW := 64
	return frameRect{p.width - 8 - btnW, by, btnW, btnH}
}

func (p *themePicker) hitTest(x, y int) (pickerHitKind, int) {
	if p.width >= 260 && p.closeButtonRect().contains(x, y) {
		return pickerHitCloseBtn, -1
	}
	_, _, sb, _ := p.listLayoutRects(p.rows)
	switch hitVScrollBar(sb, x, y) {
	case scrollHitPrev:
		return pickerHitScrollUp, -1
	case scrollHitNext:
		return pickerHitScrollDown, -1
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
			case pickerHitScrollUp:
				tp.moveSelection(wm, -1)
			case pickerHitScrollDown:
				tp.moveSelection(wm, 1)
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
	gutter, rowsBox, sb, footer := p.listLayoutRects(p.rows)
	rowX := rowsBox.X + 1
	rowW := max(0, rowsBox.W-2)
	drawRow := func(i int) {
		if i < p.first || i >= p.first+p.rows || i < 0 || i >= len(p.names) {
			return
		}
		row := i - p.first
		selected := i == p.selected
		y := rowsBox.Y + row*p.rowH
		if gutter.W > 4 {
			gr := frameRect{gutter.X + 1, y, gutter.W - 2, p.rowH}
			p.fill(wm, gr.X, gr.Y, gr.W, gr.H, pal.TitleActive)
			hexStr := fmt.Sprintf("%02X", i&0xff)
			gx := gr.X + max(2, (gr.W-p.font.measure(hexStr))/2)
			p.drawTextAt(wm, hexStr, gr, gx, pal.TextActive, pal.TitleActive)
		}
		if selected {
			p.drawSunkenWell(wm, frameRect{rowX, y, rowW, p.rowH}, pal.TitleActive)
		} else {
			p.fill(wm, rowX, y, rowW, p.rowH, pal.Face)
			p.fill(wm, rowX, y+p.rowH-1, rowW, 1, pal.Shadow)
		}
		ry := y + max(0, (p.rowH-uiRadioH)/2)
		isPressed := p.pressKind == pickerHitRow && p.pressInside && p.pressRowIdx == i
		p.drawRadioButton(wm, rowX+7, ry, p.names[i] == t.Name, isPressed)
		textX := rowX + 7 + uiRadioW + 8
		r := frameRect{textX, y + 1, max(0, rowX+rowW-textX-4), max(0, p.rowH-2)}
		if selected {
			p.drawTextAt(wm, p.names[i], r, textX, pal.TextActive, pal.TitleActive)
		} else {
			p.drawPanelTextAt(wm, p.names[i], r, textX)
		}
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
			closeBtn := p.closeButtonRect()
			textRight := p.width - 8
			if p.width >= 260 {
				textRight = closeBtn.X - 6
			}
			p.fill(wm, 4, footer.Y+2, max(0, textRight-4), p.rowH, pal.Face)
			r := frameRect{6, footer.Y + 2, max(0, textRight-6), p.rowH}
			p.drawPanelTextAt(wm, fmt.Sprintf("%d/%d  Up/Down or Click: apply + save", p.selected+1, len(p.names)), r, 8)
			p.lastDrawnSelected = p.selected
		}
		return
	}

	p.drawBevelPanel(wm, "Choose theme")
	if footer.W > 2 && footer.H > 2 {
		p.drawFramework(wm, footer)
	}
	if gutter.W > 2 && gutter.H > 2 {
		p.drawSunkenWell(wm, gutter, pal.TitleActive)
	}
	if rowsBox.W > 2 && rowsBox.H > 2 {
		p.drawFramework(wm, rowsBox)
	}
	if sb.W > 4 && sb.H > 12 {
		p.drawVScrollBar(wm, sb, p.first, p.rows, len(p.names),
			p.pressKind == pickerHitScrollUp && p.pressInside,
			p.pressKind == pickerHitScrollDown && p.pressInside)
	}
	for row := 0; row < p.rows; row++ {
		if p.first+row < len(p.names) {
			drawRow(p.first + row)
		} else {
			y := rowsBox.Y + row*p.rowH
			p.fill(wm, rowX, y, rowW, min(p.rowH, rowsBox.Y+rowsBox.H-y-1), pal.Face)
		}
	}
	closeBtn := p.closeButtonRect()
	textRight := p.width - 8
	if p.width >= 260 {
		textRight = closeBtn.X - 6
		p.drawPushButton(wm, closeBtn, "Exit", p.pressKind == pickerHitCloseBtn && p.pressInside, false)
	}
	r1 := frameRect{6, footer.Y + 2, max(0, textRight-6), p.rowH}
	r2 := frameRect{6, footer.Y + 1 + p.rowH, max(0, textRight-6), p.rowH}
	p.drawPanelTextAt(wm, fmt.Sprintf("%d/%d  Up/Down or Click: apply + save", p.selected+1, len(p.names)), r1, 8)
	p.drawPanelTextAt(wm, "Enter/Esc: close   Diamond LED = active", r2, 8)
	if p.err != "" {
		p.drawLineText(wm, "Error: "+p.err, 4, footer.Y+2*p.rowH, pal.Outline, pal.Face)
		p.drawLineText(wm, "Previous theme kept. See WM log for details.", 4, footer.Y+3*p.rowH, pal.Outline, pal.Face)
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
