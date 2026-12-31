package wm

import (
	"fmt"
	"log"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/icccm"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/xevent"
)

// overlaySurface owns the common X11 resources, focus hygiene, and theme-native
// drawing primitives shared by modal popups (Plugins drawer, Theme picker,
// Window overview) and passive HUD overlays (Minimap).
type overlaySurface struct {
	window  xproto.Window
	font    *titleFont
	gc      xproto.Gcontext
	x       int
	y       int
	width   int
	height  int
	rowH    int
	grabbed bool
	modal   bool
}

func (s *overlaySurface) setFont(f *titleFont) {
	s.font = f
	if f != nil {
		s.rowH = f.height() + 8
	} else {
		s.rowH = 20
	}
}

func (s *overlaySurface) open(wm *PapyrWM, title string, modal bool, extraMask uint32) error {
	if wm.quitting || wm.X == nil || wm.xDead.Load() {
		return fmt.Errorf("window manager is not available")
	}
	font, err := wm.openTextFont(wm.Theme.Font)
	if err != nil {
		return err
	}
	s.modal = modal
	s.setFont(font)

	ok := false
	defer func() {
		if !ok {
			s.close(wm, false)
		}
	}()

	s.window, err = xproto.NewWindowId(wm.X.Conn())
	if err != nil {
		return err
	}
	mask := uint32(xproto.EventMaskExposure | xproto.EventMaskStructureNotify | extraMask)
	if modal {
		mask |= xproto.EventMaskKeyPress
	}
	// Always use root depth/visual rather than inheriting a 32-bit client ARGB visual.
	if err := xproto.CreateWindowChecked(
		wm.X.Conn(),
		wm.X.Screen().RootDepth,
		s.window,
		wm.X.RootWin(),
		0, 0, 1, 1, 0,
		xproto.WindowClassInputOutput,
		wm.X.Screen().RootVisual,
		xproto.CwOverrideRedirect|xproto.CwEventMask,
		[]uint32{1, mask},
	).Check(); err != nil {
		s.window = 0
		return fmt.Errorf("create %s window: %w", title, err)
	}

	_ = icccm.WmClassSet(wm.X, s.window, &icccm.WmClass{Instance: "papyrwm", Class: "PapyrWM"})
	_ = icccm.WmNameSet(wm.X, s.window, title)
	_ = ewmh.WmNameSet(wm.X, s.window, title)

	s.gc, err = xproto.NewGcontextId(wm.X.Conn())
	if err != nil {
		return err
	}
	if err := xproto.CreateGCChecked(wm.X.Conn(), s.gc, xproto.Drawable(s.window), 0, nil).Check(); err != nil {
		s.gc = 0
		return fmt.Errorf("create %s GC: %w", title, err)
	}
	ok = true
	return nil
}

func (s *overlaySurface) connectExposeAndDestroy(
	wm *PapyrWM,
	label string,
	active func() bool,
	onExpose func(),
	onDestroyed func(),
) {
	win := s.window
	xevent.ExposeFun(func(_ *xgbutil.XUtil, e xevent.ExposeEvent) {
		if !active() || s.window != win || win == 0 || e.Count != 0 {
			return
		}
		if _, err := xproto.GetWindowAttributes(wm.X.Conn(), win).Reply(); err != nil {
			log.Printf("%s no longer available: %v", label, err)
			xevent.Detach(wm.X, win)
			s.window = 0
			onDestroyed()
			return
		}
		onExpose()
	}).Connect(wm.X, win)

	xevent.DestroyNotifyFun(func(_ *xgbutil.XUtil, _ xevent.DestroyNotifyEvent) {
		if active() && s.window == win {
			xevent.Detach(wm.X, win)
			s.window = 0
			onDestroyed()
		}
	}).Connect(wm.X, win)
}

func (s *overlaySurface) mapAndActivate(wm *PapyrWM, label string) error {
	if err := xproto.MapWindowChecked(wm.X.Conn(), s.window).Check(); err != nil {
		return fmt.Errorf("map %s: %w", label, err)
	}
	if s.modal {
		wm.cancelFramePress()
		wm.IsDragging = false
		if err := keybind.GrabKeyboard(wm.X, s.window); err != nil {
			return err
		}
		s.grabbed = true
		if err := xproto.SetInputFocusChecked(
			wm.X.Conn(), xproto.InputFocusPointerRoot, s.window, xproto.TimeCurrentTime,
		).Check(); err != nil {
			return fmt.Errorf("focus %s: %w", label, err)
		}
	}
	s.raise(wm)
	return nil
}

func (s *overlaySurface) configure(wm *PapyrWM, x, y, w, h int) {
	if s == nil || s.window == 0 || wm.X == nil || wm.xDead.Load() {
		return
	}
	s.x = x
	s.y = y
	s.width = max(1, w)
	s.height = max(1, h)
	xproto.ConfigureWindow(
		wm.X.Conn(),
		s.window,
		xproto.ConfigWindowX|xproto.ConfigWindowY|xproto.ConfigWindowWidth|xproto.ConfigWindowHeight,
		[]uint32{uint32(int32(s.x)), uint32(int32(s.y)), uint32(s.width), uint32(s.height)},
	)
}

// configureCentered sizes and centers a modal list popup with maxRows visible
// items and chromeRows header/footer lines, clamping to tiny screen sizes.
func (s *overlaySurface) configureCentered(wm *PapyrWM, maxW, maxRows, totalRows, chromeRows int) int {
	w := max(1, min(maxW, wm.ScreenWidth))
	rows := max(1, min(maxRows, max(1, totalRows), (wm.ScreenHeight-chromeRows*s.rowH-8)/s.rowH))
	h := max(1, min(wm.ScreenHeight, (rows+chromeRows)*s.rowH+8))
	x := max(0, (wm.ScreenWidth-w)/2)
	y := max(0, (wm.ScreenHeight-h)/2)
	s.configure(wm, x, y, w, h)
	return rows
}

func (s *overlaySurface) raise(wm *PapyrWM) {
	if s == nil || s.window == 0 || wm.X == nil || wm.xDead.Load() {
		return
	}
	xproto.ConfigureWindow(wm.X.Conn(), s.window, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
}

func (s *overlaySurface) refocusIfGrabbed(wm *PapyrWM, label string) {
	if s == nil || !s.grabbed || s.window == 0 || wm.X == nil || wm.xDead.Load() {
		return
	}
	if err := xproto.SetInputFocusChecked(
		wm.X.Conn(), xproto.InputFocusPointerRoot, s.window, xproto.TimeCurrentTime,
	).Check(); err != nil {
		log.Printf("Keep %s focused: %v", label, err)
	}
}

func (s *overlaySurface) fill(wm *PapyrWM, x, y, w, h int, color uint32) {
	if w <= 0 || h <= 0 || s.window == 0 || s.gc == 0 || wm.X == nil || wm.xDead.Load() {
		return
	}
	xproto.ChangeGC(wm.X.Conn(), s.gc, xproto.GcForeground, []uint32{color})
	xproto.PolyFillRectangle(wm.X.Conn(), xproto.Drawable(s.window), s.gc, []xproto.Rectangle{
		{X: int16(x), Y: int16(y), Width: uint16(w), Height: uint16(h)},
	})
}

func (s *overlaySurface) drawBevelPanel(wm *PapyrWM, header string) {
	pal := wm.Theme.Palette
	s.fill(wm, 0, 0, s.width, s.height, pal.Face)
	s.fill(wm, 0, 0, s.width, 2, pal.Highlight)
	s.fill(wm, 0, 0, 2, s.height, pal.Highlight)
	s.fill(wm, 0, s.height-2, s.width, 2, pal.Shadow)
	s.fill(wm, s.width-2, 0, 2, s.height, pal.Shadow)
	if header != "" {
		s.fill(wm, 4, 4, s.width-8, s.rowH, pal.TitleActive)
		s.drawLineText(wm, header, 4, 4, pal.TextActive, pal.TitleActive)
	}
}

func (s *overlaySurface) drawLineText(wm *PapyrWM, text string, inset, y int, fg, bg uint32) {
	if s.font == nil || s.window == 0 || s.gc == 0 || wm.X == nil || wm.xDead.Load() {
		return
	}
	fitted := s.font.fit(normalizeTitle(text), max(0, s.width-24))
	r := frameRect{inset, y, max(0, s.width-2*inset), min(s.rowH, s.height-4-y)}
	wm.drawText(s.font, wm.rootTextTarget(xproto.Drawable(s.window)), s.gc, r, 12, fitted, fg, bg)
}

func (s *overlaySurface) close(wm *PapyrWM, restoreFocus bool) {
	if s == nil {
		return
	}
	wasModal := s.modal
	wasGrabbed := s.grabbed
	win := s.window
	gc := s.gc
	font := s.font

	s.window = 0
	s.gc = 0
	s.font = nil
	s.grabbed = false

	if wm.X == nil || wm.xDead.Load() {
		wm.closeTextFont(font)
		return
	}
	if wasGrabbed {
		keybind.UngrabKeyboard(wm.X)
	}
	if win != 0 {
		xevent.Detach(wm.X, win)
		xproto.DestroyWindow(wm.X.Conn(), win)
	}
	if gc != 0 {
		xproto.FreeGC(wm.X.Conn(), gc)
	}
	wm.closeTextFont(font)
	if restoreFocus && wasModal && !wm.quitting {
		wm.restoreClientFocus()
	}
}

// keepScrollVisible clamps the scroll window [first, first+rows) so selected
// stays visible and first stays within [0, max(0, total-rows)].
func keepScrollVisible(selected, first, rows, total int) int {
	if rows <= 0 || total <= 0 {
		return 0
	}
	if selected < first {
		first = selected
	}
	if selected >= first+rows {
		first = selected - rows + 1
	}
	return max(0, min(first, max(0, total-rows)))
}

// restoreClientFocus hands X11 input focus back to the active workspace's
// focused floating dialog, focused ribbon window, or root window after a modal
// popup closes.
func (wm *PapyrWM) restoreClientFocus() {
	if wm.X == nil || wm.xDead.Load() || wm.quitting {
		return
	}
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
		return
	}
	if err := xproto.SetInputFocusChecked(
		wm.X.Conn(), xproto.InputFocusPointerRoot, wm.X.RootWin(), xproto.TimeCurrentTime,
	).Check(); err != nil {
		log.Printf("Restore root focus after modal close: %v", err)
	}
}

// ownsOverlayWindow reports whether win is an internal WM popup or HUD window
// that must never be framed or adopted as a client.
func (wm *PapyrWM) ownsOverlayWindow(win xproto.Window) bool {
	if win == 0 {
		return false
	}
	if wm.picker != nil && wm.picker.window == win {
		return true
	}
	if wm.drawer != nil && wm.drawer.window == win {
		return true
	}
	return wm.plugins != nil && wm.plugins.ownsWindow(win)
}

// hasModalOpen reports whether any keyboard-grabbing WM modal popup is active.
func (wm *PapyrWM) hasModalOpen() bool {
	if wm.picker != nil || wm.drawer != nil {
		return true
	}
	return wm.plugins != nil && wm.plugins.hasModalOpen()
}

// closeModalsExcept closes every open modal popup except keepID ("plugins",
// "theme_picker", or a plugin ID) so two modal popups never fight for the X11
// keyboard grab.
func (wm *PapyrWM) closeModalsExcept(keepID string, restoreFocus bool) {
	if keepID != "plugins" && wm.drawer != nil {
		wm.closePluginDrawer(restoreFocus)
	}
	if keepID != "theme_picker" && wm.picker != nil {
		wm.closeThemePicker(restoreFocus)
	}
	if wm.plugins != nil {
		wm.plugins.closeModalsExcept(wm, keepID, restoreFocus)
	}
}

// raiseOverlays maintains Z-order: passive HUD overlays stay above clients/dialogs
// (when not fullscreen), and active modal popups always stay at the very top.
func (wm *PapyrWM) raiseOverlays() {
	if wm.X == nil || wm.xDead.Load() {
		return
	}
	if wm.plugins != nil {
		wm.plugins.raiseOverlays(wm, false)
		wm.plugins.raiseOverlays(wm, true)
	}
	wm.raiseThemePicker()
	wm.raisePluginDrawer()
}

// refreshOverlays repositions and repaints active overlays after Relayout or
// screen/theme changes.
func (wm *PapyrWM) refreshOverlays() {
	if wm.plugins != nil {
		wm.plugins.emitRelayout(wm)
	}
	if wm.plugins == nil || !wm.plugins.hasPlugin(pluginIDThemePicker) {
		wm.refreshThemePicker()
	}
	wm.refreshPluginDrawer()
}
