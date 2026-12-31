package wm

import (
	"fmt"
	"log"
	"slices"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/xevent"
)

type themePicker struct {
	window            xproto.Window
	font              *titleFont
	gc                xproto.Gcontext
	names             []string
	selected          int
	first             int
	rows              int
	width             int
	height            int
	rowH              int
	err               string
	grabbed           bool
	drawnOnce         bool
	lastDrawnFirst    int
	lastDrawnSelected int
	lastDrawnErr      string
	lastDrawnTheme    string
}

func (wm *PapyrWM) openThemePicker() error {
	if wm.picker != nil {
		wm.refreshThemePicker()
		return nil
	}
	if wm.quitting || wm.X == nil || wm.xDead.Load() {
		return fmt.Errorf("window manager is not available")
	}
	wm.closeModalsExcept("theme_picker", false)
	names, err := availableThemes()
	if err != nil {
		return err
	}
	font, err := wm.openTextFont(wm.Theme.Font)
	if err != nil {
		return err
	}
	p := &themePicker{names: names}
	p.setFont(font)
	p.selected = max(0, slices.Index(names, wm.Theme.Name))
	wm.picker = p
	ok := false
	defer func() {
		if !ok {
			wm.closeThemePicker(true)
		}
	}()
	p.window, err = xproto.NewWindowId(wm.X.Conn())
	if err != nil {
		return err
	}
	// Use the root visual/depth rather than a managed client's potentially ARGB visual.
	if err := xproto.CreateWindowChecked(wm.X.Conn(), wm.X.Screen().RootDepth,
		p.window, wm.X.RootWin(), 0, 0, 1, 1, 0, xproto.WindowClassInputOutput,
		wm.X.Screen().RootVisual, xproto.CwOverrideRedirect|xproto.CwEventMask,
		[]uint32{1, xproto.EventMaskExposure | xproto.EventMaskKeyPress | xproto.EventMaskStructureNotify}).Check(); err != nil {
		p.window = 0
		return fmt.Errorf("create theme picker: %w", err)
	}
	p.gc, err = xproto.NewGcontextId(wm.X.Conn())
	if err != nil {
		return err
	}
	if err := xproto.CreateGCChecked(wm.X.Conn(), p.gc, xproto.Drawable(p.window), 0, nil).Check(); err != nil {
		p.gc = 0
		return fmt.Errorf("create theme picker GC: %w", err)
	}
	xevent.ExposeFun(func(_ *xgbutil.XUtil, e xevent.ExposeEvent) {
		if wm.picker == p && p.window != 0 && e.Count == 0 {
			// Expose may already be queued when another client destroys the popup.
			if _, err := xproto.GetWindowAttributes(wm.X.Conn(), p.window).Reply(); err != nil {
				log.Printf("Theme picker no longer available: %v", err)
				xevent.Detach(wm.X, p.window)
				p.window = 0
				wm.closeThemePicker(true)
				return
			}
			wm.drawThemePicker(true)
		}
	}).Connect(wm.X, p.window)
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
	xevent.DestroyNotifyFun(func(_ *xgbutil.XUtil, _ xevent.DestroyNotifyEvent) {
		if wm.picker == p {
			xevent.Detach(wm.X, p.window)
			p.window = 0
			wm.closeThemePicker(true)
		}
	}).Connect(wm.X, p.window)
	wm.positionThemePicker()
	if err := xproto.MapWindowChecked(wm.X.Conn(), p.window).Check(); err != nil {
		return fmt.Errorf("map theme picker: %w", err)
	}
	wm.cancelFramePress()
	wm.IsDragging = false
	if err := keybind.GrabKeyboard(wm.X, p.window); err != nil {
		return err
	}
	p.grabbed = true
	if err := xproto.SetInputFocusChecked(wm.X.Conn(), xproto.InputFocusPointerRoot, p.window, xproto.TimeCurrentTime).Check(); err != nil {
		return fmt.Errorf("focus theme picker: %w", err)
	}
	wm.raiseThemePicker()
	wm.drawThemePicker(true)
	ok = true
	return nil
}

func (p *themePicker) setFont(f *titleFont) {
	p.font = f
	p.rowH = f.height() + 8
}

func (p *themePicker) keepVisible() {
	if p.selected < p.first {
		p.first = p.selected
	}
	if p.selected >= p.first+p.rows {
		p.first = p.selected - p.rows + 1
	}
	p.first = max(0, min(p.first, len(p.names)-p.rows))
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
	p.width = max(1, min(480, wm.ScreenWidth))
	p.rows = max(1, min(10, len(p.names), (wm.ScreenHeight-5*p.rowH-8)/p.rowH))
	p.height = max(1, min(wm.ScreenHeight, (p.rows+5)*p.rowH+8))
	p.keepVisible()
	xproto.ConfigureWindow(wm.X.Conn(), p.window,
		xproto.ConfigWindowX|xproto.ConfigWindowY|xproto.ConfigWindowWidth|xproto.ConfigWindowHeight,
		[]uint32{uint32(max(0, (wm.ScreenWidth-p.width)/2)), uint32(max(0, (wm.ScreenHeight-p.height)/2)),
			uint32(p.width), uint32(p.height)})
}

func (wm *PapyrWM) raiseThemePicker() {
	if wm.picker == nil || wm.picker.window == 0 || wm.xDead.Load() {
		return
	}
	xproto.ConfigureWindow(wm.X.Conn(), wm.picker.window, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
}

func (wm *PapyrWM) refreshThemePicker() {
	if wm.picker == nil || wm.xDead.Load() {
		return
	}
	wm.positionThemePicker()
	wm.raiseThemePicker()
	if wm.picker.grabbed {
		if err := xproto.SetInputFocusChecked(wm.X.Conn(), xproto.InputFocusPointerRoot,
			wm.picker.window, xproto.TimeCurrentTime).Check(); err != nil {
			log.Printf("Keep theme picker focused: %v", err)
		}
	}
	wm.drawThemePicker(true)
}

func (wm *PapyrWM) drawThemePicker(forceFull bool) {
	p := wm.picker
	if p == nil || p.window == 0 || p.gc == 0 || wm.xDead.Load() {
		return
	}
	pal := wm.Theme.Palette
	drawable := xproto.Drawable(p.window)
	fill := func(x, y, w, h int, color uint32) {
		if w <= 0 || h <= 0 {
			return
		}
		xproto.ChangeGC(wm.X.Conn(), p.gc, xproto.GcForeground, []uint32{color})
		xproto.PolyFillRectangle(wm.X.Conn(), drawable, p.gc, []xproto.Rectangle{
			{X: int16(x), Y: int16(y), Width: uint16(w), Height: uint16(h)},
		})
	}
	target := wm.rootTextTarget(drawable)
	// inset is the row's left/right margin; text stays inside the bevel on tiny screens.
	text := func(s string, inset, y int, fg, bg uint32) {
		s = p.font.fit(normalizeTitle(s), max(0, p.width-24))
		r := frameRect{inset, y, max(0, p.width-2*inset), min(p.rowH, p.height-4-y)}
		wm.drawText(p.font, target, p.gc, r, 12, s, fg, bg)
	}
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
		fill(6, y, p.width-12, p.rowH, bg)
		marker := "  "
		if p.names[i] == wm.Theme.Name {
			marker = "* "
		}
		text(marker+p.names[i], 6, y, fg, bg)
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
			fill(4, y, p.width-8, p.rowH, pal.Face)
			text(fmt.Sprintf("%d/%d  Up/Down: apply + save", p.selected+1, len(p.names)), 4, y, pal.Outline, pal.Face)
			p.lastDrawnSelected = p.selected
		}
		return
	}

	fill(0, 0, p.width, p.height, pal.Face)
	fill(0, 0, p.width, 2, pal.Highlight)
	fill(0, 0, 2, p.height, pal.Highlight)
	fill(0, p.height-2, p.width, 2, pal.Shadow)
	fill(p.width-2, 0, 2, p.height, pal.Shadow)
	fill(4, 4, p.width-8, p.rowH, pal.TitleActive)
	text("Choose theme", 4, 4, pal.TextActive, pal.TitleActive)
	for row := 0; row < p.rows && p.first+row < len(p.names); row++ {
		drawRow(p.first + row)
	}
	y := 4 + (p.rows+1)*p.rowH
	text(fmt.Sprintf("%d/%d  Up/Down: apply + save", p.selected+1, len(p.names)), 4, y, pal.Outline, pal.Face)
	text("Enter/Esc: close   * active theme", 4, y+p.rowH, pal.Outline, pal.Face)
	if p.err != "" {
		text("Error: "+p.err, 4, y+2*p.rowH, pal.Outline, pal.Face)
		text("Previous theme kept. See WM log for details.", 4, y+3*p.rowH, pal.Outline, pal.Face)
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
	if wm.X == nil || wm.xDead.Load() {
		wm.closeTextFont(p.font)
		return
	}
	if p.grabbed {
		keybind.UngrabKeyboard(wm.X)
	}
	if p.window != 0 {
		xevent.Detach(wm.X, p.window)
		xproto.DestroyWindow(wm.X.Conn(), p.window)
	}
	if p.gc != 0 {
		xproto.FreeGC(wm.X.Conn(), p.gc)
	}
	wm.closeTextFont(p.font)
	if restoreFocus && !wm.quitting {
		wm.lastFocusedWindow = 0
		if wm.focusedDialog != 0 {
			if dlg, ok := wm.dialogs[wm.focusedDialog]; ok && dlg.Workspace == wm.ActiveWS && dlg.Mapped {
				wm.focusWindow(dlg.WinID)
				return
			}
			wm.focusedDialog = 0
		}
		if wm.FocusIdx >= 0 && wm.FocusIdx < len(wm.Windows) {
			wm.focusWindow(wm.Windows[wm.FocusIdx])
			wm.lastFocusedWindow = wm.Windows[wm.FocusIdx]
		} else {
			if err := xproto.SetInputFocusChecked(wm.X.Conn(), xproto.InputFocusPointerRoot, wm.X.RootWin(), xproto.TimeCurrentTime).Check(); err != nil {
				log.Printf("Restore focus after theme picker: %v", err)
			}
		}
	}
}
