//go:build integration

package wm

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/mousebind"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"
)

func pickerTestWM(t *testing.T) (*PapyrWM, *xgbutil.XUtil) {
	t.Helper()
	display, cleanup := startXvfb(t)
	t.Cleanup(cleanup)
	t.Setenv("PAPYRWM_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	X, err := xgbutil.NewConnDisplay(display)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { X.Conn().Close() })
	keybind.Initialize(X)
	mousebind.Initialize(X)
	if err := xtest.Init(X.Conn()); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	wm := newWM(X, cfg, 1280, 720)
	wm.internAtoms()
	wm.initStipple()
	wm.setupRootBackground()
	wm.registerBindings()
	var xErrors []string
	xevent.ErrorHandlerSet(X, func(err xgb.Error) { xErrors = append(xErrors, err.Error()) })
	t.Cleanup(func() {
		wm.releaseDecorationResources()
		themePump(t, X)
		if len(xErrors) > 0 {
			t.Errorf("X errors: %v", xErrors)
		}
	})
	client, err := xgbutil.NewConnDisplay(display)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, f := range wm.Frames {
			wm.destroyFrame(f)
		}
		wm.Windows = nil
		wm.Frames = make(map[xproto.Window]*Frame)
		themePump(t, X)
		client.Conn().Close()
	})
	return wm, client
}

func pickerKey(t *testing.T, wm *PapyrWM, name string, press bool) {
	t.Helper()
	codes := keybind.StrToKeycodes(wm.X, name)
	if len(codes) == 0 {
		t.Fatalf("missing key %q", name)
	}
	eventType := byte(xproto.KeyRelease)
	if press {
		eventType = xproto.KeyPress
	}
	if err := xtest.FakeInputChecked(wm.X.Conn(), eventType, byte(codes[0]), 0, wm.X.RootWin(), 0, 0, 0).Check(); err != nil {
		t.Fatal(err)
	}
	themePump(t, wm.X)
}

func pickerTap(t *testing.T, wm *PapyrWM, name string) {
	t.Helper()
	pickerKey(t, wm, name, true)
	pickerKey(t, wm, name, false)
}

func pickerOpenShortcut(t *testing.T, wm *PapyrWM) {
	t.Helper()
	pickerKey(t, wm, "Super_L", true)
	pickerKey(t, wm, "t", true)
	pickerKey(t, wm, "t", false)
	pickerKey(t, wm, "Super_L", false)
	if wm.picker == nil {
		t.Fatal("Super+T did not open picker")
	}
}

func pickerAssertTop(t *testing.T, wm *PapyrWM) {
	t.Helper()
	tree, err := xproto.QueryTree(wm.X.Conn(), wm.X.RootWin()).Reply()
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Children) == 0 || tree.Children[len(tree.Children)-1] != wm.picker.window {
		t.Fatalf("picker is not topmost: %v", tree.Children)
	}
	focus, err := xproto.GetInputFocus(wm.X.Conn()).Reply()
	if err != nil || focus.Focus != wm.picker.window {
		t.Fatalf("picker lost focus: %+v %v", focus, err)
	}
}

func TestIntegration_ThemePicker(t *testing.T) {
	wm, client := pickerTestWM(t)
	win, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	wm.manageWindow(win.Id, true)
	frame := wm.Frames[win.Id]
	originalFrame := frame.FrameID
	originalRatio := wm.windowRatioIdx(0)
	pickerOpenShortcut(t, wm)
	p := wm.picker
	if p.names[p.selected] != "win31" {
		t.Fatal("did not select current theme")
	}
	if _, err := os.Stat(configPath()); !os.IsNotExist(err) {
		t.Fatalf("opening picker wrote config: %v", err)
	}
	if err := wm.openThemePicker(); err != nil || wm.picker != p {
		t.Fatal("duplicate popup created")
	}
	attrs, err := xproto.GetWindowAttributes(wm.X.Conn(), p.window).Reply()
	if err != nil || !attrs.OverrideRedirect {
		t.Fatal("picker is not override-redirect")
	}
	pickerAssertTop(t, wm)
	// Exercise all styles repeatedly, including releasing the decoration font for papyr.
	for _, key := range []string{"Down", "Up", "Up", "Down", "Down", "Up"} {
		pickerTap(t, wm, key)
		cfg, err := reloadConfig()
		if err != nil || cfg.Appearance.Theme != wm.Theme.Name || p.err != "" {
			t.Fatalf("selection not persisted: %s %v %s", wm.Theme.Name, err, p.err)
		}
		if wm.Theme.Name != p.names[p.selected] {
			t.Fatal("selected and active theme differ")
		}
		if frame.FrameID != originalFrame || wm.Windows[0] != win.Id || wm.windowRatioIdx(0) != originalRatio {
			t.Fatal("theme change altered client state")
		}
		assertThemeExtents(t, wm, frame)
		pickerAssertTop(t, wm)
		// Check the popup paints using the live palette, not stale or hard-coded colours.
		pixel := themePixel(t, wm.X, &Frame{FrameID: p.window}, 8, 8) & 0xffffff
		if pixel != wm.Theme.Palette.TitleActive&0xffffff {
			t.Fatalf("picker palette stale: %x", pixel)
		}
		if pixel := themePixel(t, wm.X, &Frame{FrameID: wm.X.RootWin()}, 0, 0) & 0xffffff; pixel != wm.Theme.Palette.Background&0xffffff {
			t.Fatalf("root background did not switch: %x", pixel)
		}
	}
	screenshotOnExit(t, wm.X, "theme-picker")()
	if clients, err := ewmh.ClientListGet(wm.X); err != nil || !reflect.DeepEqual(clients, []xproto.Window{win.Id}) {
		t.Fatalf("picker entered client list: %v %v", clients, err)
	}
	active := wm.Theme.Name
	pickerTap(t, wm, "Escape")
	if wm.picker != nil || wm.Theme.Name != active {
		t.Fatal("Escape did not close while keeping selection")
	}
	focus, err := xproto.GetInputFocus(wm.X.Conn()).Reply()
	if err != nil || focus.Focus != win.Id {
		t.Fatalf("client focus not restored: %+v %v", focus, err)
	}
	pickerOpenShortcut(t, wm)
	pickerTap(t, wm, "Down")
	active = wm.Theme.Name
	pickerTap(t, wm, "Return")
	if wm.picker != nil || wm.Theme.Name != active {
		t.Fatal("Enter did not close while keeping selection")
	}
	cfg, err := reloadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if err := wm.applyConfig(cfg); err != nil || wm.Theme.Name != active {
		t.Fatalf("reload did not retain selected theme: %v", err)
	}
	// The grab is gone: the ordinary width shortcut works again.
	pickerKey(t, wm, "Super_L", true)
	pickerTap(t, wm, "w")
	pickerKey(t, wm, "Super_L", false)
	if wm.windowRatioIdx(0) == originalRatio {
		t.Fatal("normal shortcuts did not resume")
	}
}

func TestIntegration_ThemePickerLifecycle(t *testing.T) {
	wm, client := pickerTestWM(t)
	win, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	wm.manageWindow(win.Id, true)
	wm.setFullscreen(win.Id, true)
	pickerOpenShortcut(t, wm)
	p := wm.picker
	pickerTap(t, wm, "Down")
	if wm.FullscreenWin != win.Id {
		t.Fatal("theme selection left fullscreen")
	}
	pickerAssertTop(t, wm)
	second, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	wm.manageWindow(second.Id, true)
	pickerAssertTop(t, wm)
	wm.setFullscreen(win.Id, false)
	wm.toggleMinimize(wm.Frames[win.Id])
	oldOrder := slices.Clone(wm.Windows)
	cfg := wm.Cfg
	cfg.Appearance.Theme = "papyr"
	cfg.Keys.ThemePicker = "Mod4-Shift-t"
	if err := wm.applyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	themePump(t, wm.X)
	if !wm.Frames[win.Id].Minimized || !reflect.DeepEqual(wm.Windows, oldOrder) || wm.picker != p {
		t.Fatal("reload changed collapse/order/popup state")
	}
	pickerAssertTop(t, wm)
	wm.ScreenWidth, wm.ScreenHeight = 640, 480
	wm.Relayout()
	geom, err := xproto.GetGeometry(wm.X.Conn(), xproto.Drawable(p.window)).Reply()
	if err != nil || int(geom.X) != (640-int(geom.Width))/2 || int(geom.Y) != (480-int(geom.Height))/2 {
		t.Fatalf("picker not recentered: %+v %v", geom, err)
	}
	xproto.ClearArea(wm.X.Conn(), true, p.window, 0, 0, 0, 0)
	themePump(t, wm.X)
	if pixel := themePixel(t, wm.X, &Frame{FrameID: p.window}, 8, 8) & 0xffffff; pixel != wm.Theme.Palette.TitleActive&0xffffff {
		t.Fatal("Expose did not repaint popup")
	}
	second.Unmap()
	themePump(t, wm.X)
	wm.toggleMinimize(wm.Frames[win.Id])
	themePump(t, wm.X)
	win.Unmap()
	themePump(t, wm.X)
	second.Destroy()
	win.Destroy()
	pickerTap(t, wm, "Escape")
	if len(wm.Windows) != 0 || wm.picker != nil {
		t.Fatal("destroyed clients/picker retained")
	}
	focus, err := xproto.GetInputFocus(wm.X.Conn()).Reply()
	if err != nil || focus.Focus != wm.X.RootWin() {
		t.Fatalf("empty ribbon focus: %+v %v", focus, err)
	}
	// External popup destruction must also release the keyboard and resources.
	if err := wm.openThemePicker(); err != nil {
		t.Fatal(err)
	}
	xproto.DestroyWindow(wm.X.Conn(), wm.picker.window)
	themePump(t, wm.X)
	if wm.picker != nil {
		t.Fatal("destroyed popup retained")
	}
}

func TestIntegration_ThemePickerErrors(t *testing.T) {
	wm, client := pickerTestWM(t)
	// Another X client owns the keyboard: no half-open popup/resources.
	if err := keybind.GrabKeyboard(client, client.RootWin()); err != nil {
		t.Fatal(err)
	}
	if err := wm.openThemePicker(); err == nil || wm.picker != nil {
		t.Fatal("grab failure did not clean up")
	}
	keybind.UngrabKeyboard(client)
	if _, err := xproto.GetInputFocus(client.Conn()).Reply(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	old := userThemeDir
	userThemeDir = func() string { return dir }
	t.Cleanup(func() { userThemeDir = old })
	writeThemeTestFile(t, filepath.Join(dir, "zz-broken.json"), "not json")
	writeThemeTestFile(t, filepath.Join(dir, "zz-custom.json"), `{"style":"win31","colors":{"background":"123456"}}`)
	if err := wm.openThemePicker(); err != nil {
		t.Fatal(err)
	}
	pickerTap(t, wm, "Down") // windowmaker
	before, err := os.ReadFile(configPath())
	if err != nil {
		t.Fatal(err)
	}
	pickerTap(t, wm, "Down") // zz-broken
	after, err := os.ReadFile(configPath())
	if err != nil || string(after) != string(before) || wm.Theme.Name != "windowmaker" || wm.picker.err == "" {
		t.Fatal("broken theme changed live or saved state without an error")
	}
	pickerTap(t, wm, "Down") // zz-custom
	if wm.Theme.Name != "zz-custom" || wm.picker.err != "" || wm.BgColor&0xffffff != 0x123456 {
		t.Fatal("custom theme was not applied")
	}
	writeThemeTestFile(t, configPath(), "invalid config")
	pickerTap(t, wm, "Up") // broken theme fails
	pickerTap(t, wm, "Up") // valid theme but save fails
	if wm.Theme.Name != "zz-custom" || !strings.Contains(wm.picker.err, "config") {
		t.Fatalf("save failure not visible/atomic: %s", wm.picker.err)
	}
	pickerTap(t, wm, "Escape")
	// Incompatible explicit height is rejected without losing the live override.
	cfg := wm.Cfg
	height := 22
	cfg.Appearance.TitlebarHeight = &height
	if err := wm.applyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	writeThemeTestFile(t, configPath(), `{}`)
	if err := wm.openThemePicker(); err != nil {
		t.Fatal(err)
	}
	for wm.picker.selected > 0 {
		pickerTap(t, wm, "Up")
	}
	if wm.picker.names[0] != "papyr" || wm.Theme.Name == "papyr" || !strings.Contains(wm.picker.err, "titlebar_height") {
		t.Fatal("incompatible theme did not show error")
	}
	screenshotOnExit(t, wm.X, "theme-picker-error")()
}

func TestIntegration_ThemePickerScrolling(t *testing.T) {
	wm, _ := pickerTestWM(t)
	files := make(map[string]string)
	for i := 0; i < 25; i++ {
		files[fmt.Sprintf("custom-%02d.json", i)] = `{"style":"win31"}`
	}
	withUserThemes(t, files)
	if err := wm.openThemePicker(); err != nil {
		t.Fatal(err)
	}
	p := wm.picker
	assertVisible := func() {
		t.Helper()
		if p.rows != 10 || p.selected < p.first || p.selected >= p.first+p.rows || p.height > wm.ScreenHeight {
			t.Fatalf("unbounded/hidden selection: %+v", p)
		}
	}
	assertVisible()
	for i := 0; i < 28; i++ {
		pickerTap(t, wm, "Up")
		assertVisible()
	}
	if p.selected != 0 || p.first != 0 {
		t.Fatal("navigation did not clamp at first theme")
	}
	pickerTap(t, wm, "Up")
	if p.selected != 0 {
		t.Fatal("navigation wrapped")
	}
	for i := 0; i < 28; i++ {
		pickerTap(t, wm, "Down")
		assertVisible()
	}
	if p.selected != len(p.names)-1 {
		t.Fatal("navigation did not clamp at last theme")
	}
	wm.ScreenWidth, wm.ScreenHeight = 160, 100
	wm.Relayout()
	themePump(t, wm.X)
	if p.width > 160 || p.height > 100 || p.rows != 1 {
		t.Fatalf("popup escaped tiny screen: %+v", p)
	}
	pickerTap(t, wm, "Escape")
}
