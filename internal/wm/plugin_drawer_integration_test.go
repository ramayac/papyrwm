//go:build integration
// +build integration

package wm

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/icccm"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/xwindow"
)

func createTitledClient(t *testing.T, wm *PapyrWM, client *xgbutil.XUtil, title string, fill uint32) *xwindow.Window {
	t.Helper()
	w, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	if err := xproto.ChangeWindowAttributesChecked(client.Conn(), w.Id, xproto.CwBackPixel, []uint32{fill}).Check(); err != nil {
		t.Fatal(err)
	}
	if err := ewmh.WmNameSet(client, w.Id, title); err != nil {
		t.Fatal(err)
	}
	client.Sync()
	wm.manageWindow(w.Id, true)
	return w
}

func overlayTapModifiedKey(t *testing.T, wm *PapyrWM, win xproto.Window, sym string, modState uint16) {
	t.Helper()
	var code xproto.Keycode
	for _, c := range keybind.StrToKeycodes(wm.X, sym) {
		if keybind.LookupString(wm.X, 0, c) == sym {
			code = c
			break
		}
	}
	if code == 0 {
		codes := keybind.StrToKeycodes(wm.X, sym)
		if len(codes) == 0 {
			t.Fatalf("no keycode for %q", sym)
		}
		code = codes[0]
	}
	for _, press := range []bool{true, false} {
		raw := xproto.KeyPressEvent{
			Detail:     code,
			State:      modState,
			Root:       wm.X.RootWin(),
			Event:      win,
			SameScreen: true,
		}
		var payload string
		if press {
			payload = string(raw.Bytes())
		} else {
			rel := xproto.KeyReleaseEvent(raw)
			payload = string(rel.Bytes())
		}
		if err := xproto.SendEventChecked(wm.X.Conn(), false, win, xproto.EventMaskKeyPress, payload).Check(); err != nil {
			t.Fatalf("send %s (state=0x%x press=%v): %v", sym, modState, press, err)
		}
	}
	themePump(t, wm.X)
}

func overlayTapKey(t *testing.T, wm *PapyrWM, win xproto.Window, sym string) {
	t.Helper()
	overlayTapModifiedKey(t, wm, win, sym, 0)
}

func TestIntegration_PluginDrawerLifecycleAndMutualExclusion(t *testing.T) {
	wm, client := pickerTestWM(t)
	pA := &stubPlugin{id: "nav_mod", title: "Nav Mod", group: pluginGroupNavigation, defEnabled: true}
	pB := &stubPlugin{id: "dbg_mod", title: "Debug Mod", group: pluginGroupDebug, defEnabled: false}
	wm.plugins = newPluginHost(newThemePickerPlugin(), pA, pB)
	if err := wm.plugins.SyncConfig(wm, wm.Cfg); err != nil {
		t.Fatal(err)
	}
	wm.publishIPCSnapshot()

	win := createTitledClient(t, wm, client, "Drawer Client", 0xff336699)
	themePump(t, wm.X)

	// Open theme picker first, then open plugin drawer: modal mutual exclusion closes picker cleanly.
	if err := wm.openThemePicker(); err != nil {
		t.Fatal(err)
	}
	if wm.activeThemePicker() == nil {
		t.Fatal("expected theme picker to open")
	}
	if err := wm.openPluginDrawer(); err != nil {
		t.Fatal(err)
	}
	if wm.activeThemePicker() != nil || wm.drawer == nil {
		t.Fatalf("expected drawer to replace picker cleanly: picker=%v drawer=%v", wm.activeThemePicker(), wm.drawer)
	}

	// Verify failed modal-to-modal handoff preserves the active modal and its X11 input focus.
	notADir := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(notADir, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	oldThemeDir := userThemeDir
	userThemeDir = func() string { return notADir }
	err := wm.openThemePicker()
	userThemeDir = oldThemeDir
	if err == nil {
		t.Fatal("expected openThemePicker error when userThemeDir is a regular file")
	}
	if wm.drawer == nil {
		t.Fatal("failed openThemePicker closed existing plugin drawer")
	}
	focusDuringErr, err := xproto.GetInputFocus(wm.X.Conn()).Reply()
	if err != nil || focusDuringErr.Focus != wm.drawer.window {
		t.Fatalf("failed modal handoff dropped drawer focus: got 0x%x want 0x%x (err=%v)", focusDuringErr.Focus, wm.drawer.window, err)
	}

	// Verify WM_CLASS tagging on drawer window.
	cls, err := icccm.WmClassGet(wm.X, wm.drawer.window)
	if err != nil || cls == nil || cls.Instance != "papyrwm" || cls.Class != "PapyrWM" {
		t.Fatalf("unexpected drawer WM_CLASS: %+v err=%v", cls, err)
	}

	// Navigate down past theme_picker + nav_mod to dbg_mod and press space to enable + persist.
	for wm.drawer.selectedPluginID() != "dbg_mod" {
		prev := wm.drawer.selectedPluginID()
		overlayTapKey(t, wm, wm.drawer.window, "Down")
		if wm.drawer.selectedPluginID() == prev {
			t.Fatalf("failed to reach dbg_mod; stuck on %q", prev)
		}
	}
	overlayTapKey(t, wm, wm.drawer.window, "space")
	if !wm.plugins.IsEnabled("dbg_mod") {
		t.Fatal("pressing space did not enable dbg_mod")
	}
	saved, err := os.ReadFile(configPath())
	if err != nil || !strings.Contains(string(saved), `"dbg_mod"`) || !strings.Contains(string(saved), `"enabled": true`) {
		t.Fatalf("config.json did not persist plugin toggle: err=%v body=%s", err, saved)
	}

	// Escape closes drawer and restores focus to managed client.
	overlayTapKey(t, wm, wm.drawer.window, "Escape")
	if wm.drawer != nil {
		t.Fatal("Escape did not close plugin drawer")
	}
	focus, err := xproto.GetInputFocus(wm.X.Conn()).Reply()
	if err != nil || focus.Focus != win.Id {
		t.Fatalf("focus not restored to client: got 0x%x want 0x%x (err=%v)", focus.Focus, win.Id, err)
	}

	// External DestroyWindow on drawer cleans up state without leaking grab.
	if err := wm.openPluginDrawer(); err != nil {
		t.Fatal(err)
	}
	xproto.DestroyWindow(wm.X.Conn(), wm.drawer.window)
	themePump(t, wm.X)
	if wm.drawer != nil {
		t.Fatal("destroyed drawer window retained")
	}

	// Teardown client and verify clean WM state.
	win.Unmap()
	themePump(t, wm.X)
	win.Destroy()
	themePump(t, wm.X)
	wm.releaseDecorationResources()
	assertCleanWMState(t, wm)
}

func TestIntegration_PluginDrawerTextBackends(t *testing.T) {
	for _, truetype := range []bool{false, true} {
		mode := "truetype-off"
		if truetype {
			mode = "truetype-on"
		}
		t.Run(mode, func(t *testing.T) {
			display, cleanup := startXvfb(t)
			defer cleanup()
			X, err := xgbutil.NewConnDisplay(display)
			if err != nil {
				t.Fatal(err)
			}
			defer X.Conn().Close()
			client, err := xgbutil.NewConnDisplay(display)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Conn().Close()

			t.Setenv("PAPYRWM_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
			cfg := DefaultConfig()
			cfg.AnimationDurationMs = 0
			cfg.Appearance.Font = &ConfigFont{Enabled: &truetype}
			wm := newWM(X, cfg, xvfbWidth, xvfbHeight)
			wm.plugins = newPluginHost(
				&stubPlugin{id: "workspaces", title: "Workspaces", group: pluginGroupNavigation, defEnabled: true},
				&stubPlugin{id: "minimap", title: "Ribbon Minimap", group: pluginGroupUI, defEnabled: true},
				&stubPlugin{id: "debug_session", title: "Debug Session", group: pluginGroupDebug, defEnabled: false},
			)
			if err := wm.plugins.SyncConfig(wm, wm.Cfg); err != nil {
				t.Fatal(err)
			}
			wm.internAtoms()
			wm.initStartupTheme()
			wm.initStipple()
			defer wm.releaseDecorationResources()
			wm.setupRootBackground()

			_ = createTitledClient(t, wm, client, "Drawer Preview Window", 0xff228844)
			if err := wm.openPluginDrawer(); err != nil {
				t.Fatal(err)
			}
			themePump(t, X)

			if wm.drawer == nil || wm.drawer.font == nil || wm.drawer.font.spec.Enabled != truetype {
				t.Fatalf("unexpected drawer font backend for truetype=%v", truetype)
			}
			pal := wm.decorationTheme().Palette
			if got := rgb(pixelAt(t, X, xproto.Drawable(wm.drawer.window), 8, 8)); got != rgb(pal.TitleActive) {
				t.Fatalf("drawer header pixel %06x, want %06x", got, rgb(pal.TitleActive))
			}
			geom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(wm.drawer.window)).Reply()
			if err != nil {
				t.Fatal(err)
			}

			img := captureRoot(t, X)
			headerRect := image.Rect(int(geom.X)+4, int(geom.Y)+4, int(geom.X)+wm.drawer.width-4, int(geom.Y)+4+wm.drawer.rowH)
			assertTextBackend(t, "drawer header", img, headerRect, pal.TextActive, pal.TitleActive, truetype)
			saveIntegrationImageIfRequested(t, X, wm, img, "plugin-drawer-"+mode)
			assertLayoutClean(t, X, wm)
		})
	}
}
