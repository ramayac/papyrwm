//go:build integration

package wm

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"papyrwm/internal/mockcolors"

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

func (wm *PapyrWM) activeThemePicker() *themePicker {
	if tp := wm.themePickerPlugin(); tp != nil {
		return tp.picker
	}
	return nil
}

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
	wm := newIntegrationWMWith(X, cfg)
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
	themePumpPeers.Store(X, client)
	t.Cleanup(func() {
		for _, f := range wm.Frames {
			wm.destroyFrame(f)
		}
		wm.Windows = nil
		wm.Frames = make(map[xproto.Window]*Frame)
		themePump(t, X)
		themePumpPeers.Delete(X)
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
	if wm.activeThemePicker() == nil {
		t.Fatal("Super+T did not open picker")
	}
}

func pickerAssertTop(t *testing.T, wm *PapyrWM) {
	t.Helper()
	p := wm.activeThemePicker()
	if p == nil {
		t.Fatal("theme picker is not open")
	}
	tree, err := xproto.QueryTree(wm.X.Conn(), wm.X.RootWin()).Reply()
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Children) == 0 || tree.Children[len(tree.Children)-1] != p.window {
		t.Fatalf("picker is not topmost: %v", tree.Children)
	}
	focus, err := xproto.GetInputFocus(wm.X.Conn()).Reply()
	if err != nil || focus.Focus != p.window {
		t.Fatalf("picker lost focus: %+v %v", focus, err)
	}
}

// textPixels counts fg pixels and fg/bg blends (anything else) inside r of img.
// Core fonts draw only fg and bg; TrueType antialiasing must produce blends.
func textPixels(img *image.RGBA, r image.Rectangle, fg, bg uint32) (ink, blended int) {
	r = r.Intersect(img.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := img.RGBAAt(x, y)
			switch v := uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B); v {
			case rgb(fg):
				ink++
			case rgb(bg):
			default:
				blended++
			}
		}
	}
	return ink, blended
}

func assertTextBackend(t *testing.T, where string, img *image.RGBA, r image.Rectangle, fg, bg uint32, truetype bool) {
	t.Helper()
	ink, blended := textPixels(img, r, fg, bg)
	if ink == 0 && blended == 0 {
		t.Fatalf("%s: no text pixels in %v", where, r)
	}
	if truetype != (blended > 0) {
		t.Fatalf("%s: truetype=%v but ink=%d blended=%d", where, truetype, ink, blended)
	}
}

func TestIntegration_ThemePickerScreenshots(t *testing.T) {
	withUserThemes(t, nil)
	names, err := availableThemes()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		for _, truetype := range []bool{false, true} {
			mode := map[bool]string{false: "truetype-off", true: "truetype-on"}[truetype]
			t.Run(name+"/"+mode, func(t *testing.T) {
				themePickerScreenshot(t, name, truetype, "theme-picker-"+name+"-"+mode)
			})
		}
	}
}

func themePickerScreenshot(t *testing.T, name string, truetype bool, label string) {
	wm, client := pickerTestWM(t)
	cfg := wm.Cfg
	cfg.WidthRatios = []float64{0.25}
	cfg.Appearance.Theme = stylePapyr
	if name == stylePapyr {
		cfg.Appearance.Theme = styleWindowMaker
	}
	cfg.Appearance.Font = &ConfigFont{Enabled: ptr(truetype)}
	if err := wm.applyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	var fills []uint32
	for _, colorName := range []string{"red", "green", "blue"} {
		hex, ok := mockcolors.Lookup(colorName)
		if !ok {
			t.Fatalf("missing mock colour %s", colorName)
		}
		fill, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		win, err := xwindow.Create(client, client.RootWin())
		if err != nil {
			t.Fatal(err)
		}
		if err := xproto.ChangeWindowAttributesChecked(client.Conn(), win.Id,
			xproto.CwBackPixel, []uint32{uint32(fill)}).Check(); err != nil {
			t.Fatal(err)
		}
		if err := ewmh.WmNameSet(client, win.Id, colorName+" screenshot client"); err != nil {
			t.Fatal(err)
		}
		wm.manageWindow(win.Id, false)
		fills = append(fills, uint32(fill))
	}
	wm.FocusIdx = 1
	wm.Relayout()
	themePump(t, wm.X)
	order := slices.Clone(wm.Windows)
	pickerOpenShortcut(t, wm)
	p := wm.activeThemePicker()
	target := slices.Index(p.names, name)
	if target < 0 {
		t.Fatalf("missing theme %s", name)
	}
	for p.selected != target {
		key := "Down"
		if p.selected > target {
			key = "Up"
		}
		pickerTap(t, wm, key)
	}
	themePump(t, wm.X)
	saved, err := reloadConfig()
	if err != nil || saved.Appearance.Theme != name || wm.Theme.Name != name || p.err != "" {
		t.Fatalf("theme switch failed: active=%s saved=%s error=%q: %v",
			wm.Theme.Name, saved.Appearance.Theme, p.err, err)
	}
	pickerAssertTop(t, wm)
	geom, err := xproto.GetGeometry(wm.X.Conn(), xproto.Drawable(p.window)).Reply()
	if err != nil {
		t.Fatal(err)
	}
	if int(geom.X) != (wm.ScreenWidth-int(geom.Width))/2 ||
		int(geom.Y) != (wm.ScreenHeight-int(geom.Height))/2 ||
		geom.X < 0 || geom.Y < 0 || int(geom.Width) > wm.ScreenWidth || int(geom.Height) > wm.ScreenHeight {
		t.Fatalf("picker is not centered within screen: %+v", geom)
	}
	if !slices.Equal(order, wm.Windows) {
		t.Fatal("theme switch reordered clients")
	}
	assertLayoutClean(t, wm.X, wm)
	for i, win := range wm.Windows {
		if got := rgb(pixelAt(t, wm.X, xproto.Drawable(win), 8, 8)); got != fills[i] {
			t.Fatalf("client %d fill=%06x, want %06x", i, got, fills[i])
		}
	}
	if got := rgb(pixelAt(t, wm.X, xproto.Drawable(p.window), 8, 8)); got != rgb(wm.Theme.Palette.TitleActive) {
		t.Fatalf("popup palette=%06x, want %06x", got, rgb(wm.Theme.Palette.TitleActive))
	}
	if got := rgb(pixelAt(t, wm.X, xproto.Drawable(wm.X.RootWin()), 0, 0)); got != rgb(wm.Theme.Palette.Background) {
		t.Fatalf("desktop palette=%06x, want %06x", got, rgb(wm.Theme.Palette.Background))
	}
	if p.font.spec.Enabled != truetype || wm.Theme.Font.Enabled != truetype {
		t.Fatalf("picker font backend %s, want truetype=%v", p.font.spec.backend(), truetype)
	}
	img := captureRoot(t, wm.X)
	pal := wm.Theme.Palette
	header := image.Rect(int(geom.X)+4, int(geom.Y)+4, int(geom.X)+p.width-4, int(geom.Y)+4+p.rowH)
	assertTextBackend(t, "picker header", img, header, pal.TextActive, pal.TitleActive, truetype)
	if f := wm.frameForIndex(wm.FocusIdx); wm.Theme.Style != stylePapyr && f != nil {
		assertCaptionBackend(t, wm, f, img, truetype)
	}
	path, err := writeArtifactPNG(img, label+".png")
	if err != nil {
		t.Fatal(err)
	}
	metadata := collectLayoutMetadata(wm.X, wm, label, "screenshot", path)
	if _, err := writeLayoutMetadata(metadata, path); err != nil {
		t.Fatal(err)
	}
	t.Logf("screenshot saved: %s", path)
	pickerTap(t, wm, "Escape")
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
	p := wm.activeThemePicker()
	if p.names[p.selected] != defaultThemeName {
		t.Fatalf("did not select current theme: got %q, want %q", p.names[p.selected], defaultThemeName)
	}
	if _, err := os.Stat(configPath()); !os.IsNotExist(err) {
		t.Fatalf("opening picker wrote config: %v", err)
	}
	if err := wm.openThemePicker(); err != nil || wm.activeThemePicker() != p {
		t.Fatal("duplicate popup created")
	}
	attrs, err := xproto.GetWindowAttributes(wm.X.Conn(), p.window).Reply()
	if err != nil || !attrs.OverrideRedirect {
		t.Fatal("picker is not override-redirect")
	}
	pickerAssertTop(t, wm)
	// Exercise all styles repeatedly, including releasing the decoration font for papyr.
	for _, key := range []string{"Down", "Down", "Down", "Down", "Up", "Up"} {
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
		pixel := rgb(pixelAt(t, wm.X, xproto.Drawable(p.window), 8, 8))
		if pixel != wm.Theme.Palette.TitleActive&0xffffff {
			t.Fatalf("picker palette stale: %x", pixel)
		}
		if pixel := rgb(pixelAt(t, wm.X, xproto.Drawable(wm.X.RootWin()), 0, 0)); pixel != wm.Theme.Palette.Background&0xffffff {
			t.Fatalf("root background did not switch: %x", pixel)
		}
	}
	screenshotOnExit(t, wm.X, wm, "theme-picker")()
	if clients, err := ewmh.ClientListGet(wm.X); err != nil || !reflect.DeepEqual(clients, []xproto.Window{win.Id}) {
		t.Fatalf("picker entered client list: %v %v", clients, err)
	}
	active := wm.Theme.Name
	pickerTap(t, wm, "Escape")
	if wm.activeThemePicker() != nil || wm.Theme.Name != active {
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
	if wm.activeThemePicker() != nil || wm.Theme.Name != active {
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
	p := wm.activeThemePicker()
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
	if !wm.Frames[win.Id].Minimized || !reflect.DeepEqual(wm.Windows, oldOrder) || wm.activeThemePicker() != p {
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
	if pixel := rgb(pixelAt(t, wm.X, xproto.Drawable(p.window), 8, 8)); pixel != wm.Theme.Palette.TitleActive&0xffffff {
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
	if len(wm.Windows) != 0 || wm.activeThemePicker() != nil {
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
	xproto.DestroyWindow(wm.X.Conn(), wm.activeThemePicker().window)
	themePump(t, wm.X)
	if wm.activeThemePicker() != nil {
		t.Fatal("destroyed popup retained")
	}
}

func TestIntegration_ThemePickerErrors(t *testing.T) {
	wm, client := pickerTestWM(t)
	// Another X client owns the keyboard: no half-open popup/resources.
	if err := keybind.GrabKeyboard(client, client.RootWin()); err != nil {
		t.Fatal(err)
	}
	if err := wm.openThemePicker(); err == nil || wm.activeThemePicker() != nil {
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
	for wm.activeThemePicker().names[wm.activeThemePicker().selected] != styleWindowMaker {
		pickerTap(t, wm, "Down")
	}
	before, err := os.ReadFile(configPath())
	if err != nil {
		t.Fatal(err)
	}
	pickerTap(t, wm, "Down") // zz-broken
	after, err := os.ReadFile(configPath())
	if err != nil || string(after) != string(before) || wm.Theme.Name != "windowmaker" || wm.activeThemePicker().err == "" {
		t.Fatal("broken theme changed live or saved state without an error")
	}
	pickerTap(t, wm, "Down") // zz-custom
	if wm.Theme.Name != "zz-custom" || wm.activeThemePicker().err != "" || wm.Theme.Palette.Background&0xffffff != 0x123456 {
		t.Fatal("custom theme was not applied")
	}
	writeThemeTestFile(t, configPath(), "invalid config")
	pickerTap(t, wm, "Up") // broken theme fails
	pickerTap(t, wm, "Up") // valid theme but save fails
	if wm.Theme.Name != "zz-custom" || !strings.Contains(wm.activeThemePicker().err, "config") {
		t.Fatalf("save failure not visible/atomic: %s", wm.activeThemePicker().err)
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
	p2 := wm.activeThemePicker()
	target := slices.Index(p2.names, stylePapyr)
	if target < 0 {
		t.Fatal("missing papyr theme")
	}
	for p2.selected > target {
		pickerTap(t, wm, "Up")
	}
	if p2.names[p2.selected] != stylePapyr || wm.Theme.Name == stylePapyr || !strings.Contains(p2.err, "titlebar_height") {
		t.Fatal("incompatible theme did not show error")
	}
	screenshotOnExit(t, wm.X, wm, "theme-picker-error")()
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
	p := wm.activeThemePicker()
	assertVisible := func() {
		t.Helper()
		if p.rows != 10 || p.selected < p.first || p.selected >= p.first+p.rows || p.height > wm.ScreenHeight {
			t.Fatalf("unbounded/hidden selection: %+v", p)
		}
	}
	assertVisible()
	for i := 0; i <= len(p.names); i++ {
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
	for i := 0; i <= len(p.names); i++ {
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

func TestIntegration_TrueTypeLiveSwitch(t *testing.T) {
	wm, client := pickerTestWM(t)
	win, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	if err := ewmh.WmNameSet(client, win.Id, "Caf\u00e9 \u4e16\u754c TrueType caption"); err != nil {
		t.Fatal(err)
	}
	wm.manageWindow(win.Id, true)
	frame := wm.Frames[win.Id]
	pickerOpenShortcut(t, wm)
	p := wm.activeThemePicker()
	setFont := func(f *ConfigFont) error {
		cfg := wm.Cfg
		cfg.Appearance.Font = f
		err := wm.applyConfig(cfg)
		themePump(t, wm.X)
		return err
	}
	for i, enabled := range []bool{true, false, true} {
		oldCore := p.font.ID
		if err := setFont(&ConfigFont{Enabled: ptr(enabled)}); err != nil {
			t.Fatalf("switch %d: %v", i, err)
		}
		if wm.activeThemePicker() != p || p.font.spec.Enabled != enabled || wm.titleFont.spec.Enabled != enabled {
			t.Fatalf("switch %d: picker=%s caption=%s, want truetype=%v", i, p.font.spec.backend(), wm.titleFont.spec.backend(), enabled)
		}
		if p.rowH != p.font.height()+8 {
			t.Fatalf("switch %d: picker rows not recomputed", i)
		}
		if oldCore != 0 {
			if _, err := xproto.QueryFont(wm.X.Conn(), xproto.Fontable(oldCore)).Reply(); err == nil {
				t.Fatalf("switch %d: replaced core picker font not closed", i)
			}
		}
		pickerAssertTop(t, wm)
		img := captureRoot(t, wm.X)
		assertCaptionBackend(t, wm, frame, img, enabled)
	}
	if !strings.HasPrefix(frame.Title, "Caf\u00e9 \u4e16") {
		t.Fatalf("unicode title lost before rendering: %q", frame.Title)
	}
	// Failed preparation leaves live theme, fonts and the open picker untouched.
	theme, caption, pickerFont := wm.Theme, wm.titleFont, p.font
	for name, f := range map[string]*ConfigFont{
		"missing file": {Enabled: ptr(true), File: filepath.Join(t.TempDir(), "Missing.ttf")},
		"too large":    {Enabled: ptr(true), SizePx: ptr(30.0)},
	} {
		if err := setFont(f); err == nil {
			t.Fatalf("%s accepted", name)
		}
		if wm.Theme != theme || wm.titleFont != caption || p.font != pickerFont || caption.face == nil || pickerFont.face == nil {
			t.Fatalf("%s changed live font state", name)
		}
	}
	label := "theme-picker-truetype-live-switch"
	path, err := writeArtifactPNG(captureRoot(t, wm.X), label+".png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeLayoutMetadata(collectLayoutMetadata(wm.X, wm, label, "screenshot", path), path); err != nil {
		t.Fatal(err)
	}
	pickerTap(t, wm, "Escape")
	if wm.activeThemePicker() != nil || pickerFont.face != nil {
		t.Fatal("closing picker did not release its TrueType face")
	}
}

// assertCaptionBackend checks the focused caption's text band, skipping the
// caption's 1px bevel rows.
func assertCaptionBackend(t *testing.T, wm *PapyrWM, f *Frame, img *image.RGBA, truetype bool) {
	t.Helper()
	l := wm.Theme.layout(f.W, f.H, f.Minimized)
	pal := wm.Theme.Palette
	title := image.Rect(f.X+l.Title.X, f.Y+l.Title.Y+1, f.X+l.Title.X+l.Title.W, f.Y+l.Title.Y+l.Title.H-1)
	assertTextBackend(t, "focused caption", img, title, pal.TextActive, pal.TitleActive, truetype)
}
