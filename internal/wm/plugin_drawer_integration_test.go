//go:build integration
// +build integration

package wm

import (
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

func overlayTapKey(t *testing.T, wm *PapyrWM, win xproto.Window, sym string) {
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
			t.Fatalf("send %s (press=%v): %v", sym, press, err)
		}
	}
	themePump(t, wm.X)
}

func TestIntegration_PluginDrawerLifecycleAndMutualExclusion(t *testing.T) {
	wm, client := pickerTestWM(t)
	pA := &stubPlugin{id: "nav_mod", title: "Nav Mod", group: pluginGroupNavigation, defEnabled: true}
	pB := &stubPlugin{id: "dbg_mod", title: "Debug Mod", group: pluginGroupDebug, defEnabled: false}
	wm.plugins = newPluginHost(pA, pB)
	if err := wm.plugins.SyncConfig(wm); err != nil {
		t.Fatal(err)
	}
	wm.publishIPCSnapshot()

	win, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	if err := xproto.ChangeWindowAttributesChecked(client.Conn(), win.Id, xproto.CwBackPixel, []uint32{0xff336699}).Check(); err != nil {
		t.Fatal(err)
	}
	wm.manageWindow(win.Id, true)
	themePump(t, wm.X)

	// Open theme picker first, then open plugin drawer: modal mutual exclusion closes picker cleanly.
	if err := wm.openThemePicker(); err != nil {
		t.Fatal(err)
	}
	if wm.picker == nil {
		t.Fatal("expected theme picker to open")
	}
	if err := wm.openPluginDrawer(); err != nil {
		t.Fatal(err)
	}
	if wm.picker != nil || wm.drawer == nil {
		t.Fatalf("expected drawer to replace picker cleanly: picker=%v drawer=%v", wm.picker, wm.drawer)
	}

	// Verify WM_CLASS tagging on drawer window.
	cls, err := icccm.WmClassGet(wm.X, wm.drawer.window)
	if err != nil || cls == nil || cls.Instance != "papyrwm" || cls.Class != "PapyrWM" {
		t.Fatalf("unexpected drawer WM_CLASS: %+v err=%v", cls, err)
	}

	// Navigate down to dbg_mod and press space to enable + persist to config.json.
	overlayTapKey(t, wm, wm.drawer.window, "Down")
	if wm.drawer.selectedPluginID() != "dbg_mod" {
		t.Fatalf("expected selection on dbg_mod, got %q", wm.drawer.selectedPluginID())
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
			if err := wm.plugins.SyncConfig(wm); err != nil {
				t.Fatal(err)
			}
			wm.internAtoms()
			wm.initStartupTheme()
			wm.initStipple()
			defer wm.releaseDecorationResources()
			wm.setupRootBackground()

			win, err := xwindow.Create(client, client.RootWin())
			if err != nil {
				t.Fatal(err)
			}
			if err := xproto.ChangeWindowAttributesChecked(client.Conn(), win.Id, xproto.CwBackPixel, []uint32{0xff228844}).Check(); err != nil {
				t.Fatal(err)
			}
			_ = ewmh.WmNameSet(client, win.Id, "Drawer Preview Window")
			wm.manageWindow(win.Id, true)
			if err := wm.openPluginDrawer(); err != nil {
				t.Fatal(err)
			}
			themePump(t, X)

			if wm.drawer == nil || wm.drawer.font == nil || wm.drawer.font.spec.Enabled != truetype {
				t.Fatalf("unexpected drawer font backend for truetype=%v", truetype)
			}
			pal := wm.Theme.Palette
			if got := rgb(pixelAt(t, X, xproto.Drawable(wm.drawer.window), 8, 8)); got != rgb(pal.TitleActive) {
				t.Fatalf("drawer header pixel %06x, want %06x", got, rgb(pal.TitleActive))
			}

			label := "plugin-drawer-" + mode
			img := captureRoot(t, X)
			path, err := writeArtifactPNG(img, label+".png")
			if err != nil {
				t.Fatal(err)
			}
			logLayoutMetadata(t, X, wm, label, "screenshot", path, nil)
			assertLayoutClean(t, X, wm)
		})
	}
}
