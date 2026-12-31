//go:build integration
// +build integration

package wm

import (
	"image"
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/icccm"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"
)

func TestIntegration_WindowRulesRoutingAndFloat(t *testing.T) {
	wm, client := pickerTestWM(t)
	wm.initEWMH()

	cfg := wm.Cfg
	cfg.Rules = []WindowRule{
		{Class: "Firefox", Workspace: intPtr(3), WidthRatio: floatPtr(0.75)},
		{Class: "CopyQ", Float: true},
	}
	if err := wm.applyConfig(cfg); err != nil {
		t.Fatal(err)
	}

	// Keep an anchor window focused on active workspace 1 (index 0).
	anchor, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	_ = xproto.ChangeWindowAttributesChecked(client.Conn(), anchor.Id, xproto.CwBackPixel, []uint32{0xff336699}).Check()
	_ = icccm.WmClassSet(client, anchor.Id, &icccm.WmClass{Instance: "term", Class: "Alacritty"})
	wm.manageWindow(anchor.Id, true)
	themePump(t, wm.X)

	// Spawn a Firefox window: routed silently to workspace 3 (index 2) at ratio 0.75 (idx 3).
	ff, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	_ = xproto.ChangeWindowAttributesChecked(client.Conn(), ff.Id, xproto.CwBackPixel, []uint32{0xffcc5522}).Check()
	_ = icccm.WmClassSet(client, ff.Id, &icccm.WmClass{Instance: "Navigator", Class: "Firefox"})
	wm.manageWindow(ff.Id, true)
	themePump(t, wm.X)

	if wm.ActiveWS != 0 || len(wm.Workspaces[0].Windows) != 1 || len(wm.Workspaces[2].Windows) != 1 {
		t.Fatalf("Firefox routing failed: activeWS=%d ws0=%v ws2=%v", wm.ActiveWS, wm.Workspaces[0].Windows, wm.Workspaces[2].Windows)
	}
	if wm.Workspaces[2].RatioIdx(0) != 3 {
		t.Fatalf("Firefox ratioIdx=%d, want 3 (0.75)", wm.Workspaces[2].RatioIdx(0))
	}
	ffAttrs, err := xproto.GetWindowAttributes(wm.X.Conn(), wm.Frames[ff.Id].FrameID).Reply()
	if err != nil || ffAttrs.MapState != xproto.MapStateUnmapped {
		t.Fatalf("Firefox frame on inactive ws should be unmapped, got %+v err=%v", ffAttrs, err)
	}

	// Spawn a CopyQ window: routed to floating dialog layer (unframed, centered).
	cq, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	cq.Resize(240, 160)
	_ = xproto.ChangeWindowAttributesChecked(client.Conn(), cq.Id, xproto.CwBackPixel, []uint32{0xff44aa66}).Check()
	_ = icccm.WmClassSet(client, cq.Id, &icccm.WmClass{Instance: "copyq", Class: "CopyQ"})
	client.Sync()
	wm.manageWindow(cq.Id, true)
	themePump(t, wm.X)

	if wm.Frames[cq.Id] != nil || wm.dialogs[cq.Id] == nil {
		t.Fatalf("CopyQ expected floating dialog (unframed), got frame=%v dialog=%v", wm.Frames[cq.Id], wm.dialogs[cq.Id])
	}

	// Disable window_rules plugin: a new Firefox client lands normally on active workspace 1.
	if _, err := wm.SetPluginEnabled(pluginIDWindowRules, false, false); err != nil {
		t.Fatal(err)
	}
	ff2, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	_ = xproto.ChangeWindowAttributesChecked(client.Conn(), ff2.Id, xproto.CwBackPixel, []uint32{0xff8844cc}).Check()
	_ = icccm.WmClassSet(client, ff2.Id, &icccm.WmClass{Instance: "Navigator", Class: "Firefox"})
	wm.manageWindow(ff2.Id, true)
	themePump(t, wm.X)
	if len(wm.Workspaces[0].Windows) != 2 {
		t.Fatalf("expected second Firefox on ws 0 when window_rules disabled, got %v", wm.Workspaces[0].Windows)
	}

	// Switch to workspace 3 so ff is mapped before normal client close teardown.
	wm.SwitchWorkspace(2)
	themePump(t, wm.X)
	ff.Unmap()
	themePump(t, wm.X)
	ff.Destroy()
	themePump(t, wm.X)
	wm.SwitchWorkspace(0)
	themePump(t, wm.X)

	for _, w := range []*xwindow.Window{cq, ff2, anchor} {
		w.Unmap()
		themePump(t, wm.X)
		w.Destroy()
		themePump(t, wm.X)
	}
	wm.releaseDecorationResources()
	assertCleanWMState(t, wm)
}

func TestIntegration_WindowOverviewFilterJumpAndTextBackends(t *testing.T) {
	for _, truetype := range []bool{false, true} {
		mode := "truetype-off"
		if truetype {
			mode = "truetype-on"
		}
		t.Run(mode, func(t *testing.T) {
			wm, client := pickerTestWM(t)
			wm.initEWMH()
			cfg := wm.Cfg
			cfg.Appearance.Font = &ConfigFont{Enabled: &truetype}
			cfg.Rules = []WindowRule{{Class: "CopyQ", Workspace: intPtr(2), Float: true}}
			if err := wm.applyConfig(cfg); err != nil {
				t.Fatal(err)
			}
			X := wm.X

			w1 := createTitledClient(t, wm, client, "Alpha Editor", 0xffcc3333)
			w2 := createTitledClient(t, wm, client, "Kitty Shell", 0xff33aa44)
			wm.MoveFocusedToWorkspace(2)
			w3 := createTitledClient(t, wm, client, "Bravo Docs", 0xff3366cc)

			cq, err := xwindow.Create(client, client.RootWin())
			if err != nil {
				t.Fatal(err)
			}
			cq.Resize(220, 140)
			_ = xproto.ChangeWindowAttributesChecked(client.Conn(), cq.Id, xproto.CwBackPixel, []uint32{0xff44aa66}).Check()
			_ = icccm.WmClassSet(client, cq.Id, &icccm.WmClass{Instance: "copyq", Class: "CopyQ"})
			client.Sync()
			wm.manageWindow(cq.Id, true)
			themePump(t, X)

			entry := wm.plugins.byID[pluginIDWindowOverview]
			ov := entry.plugin.(*windowOverviewPlugin)
			if err := ov.openPopup(wm); err != nil {
				t.Fatal(err)
			}
			themePump(t, X)
			if ov.popup == nil || ov.popup.font.spec.Enabled != truetype {
				t.Fatalf("overview font backend mismatch for truetype=%v", truetype)
			}
			geom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(ov.popup.window)).Reply()
			if err != nil {
				t.Fatal(err)
			}
			pal := wm.decorationTheme().Palette
			img := captureRoot(t, X)
			headerRect := image.Rect(int(geom.X)+4, int(geom.Y)+4, int(geom.X)+ov.popup.width-4, int(geom.Y)+4+ov.popup.rowH)
			assertTextBackend(t, "overview header", img, headerRect, pal.TextActive, pal.TitleActive, truetype)
			saveIntegrationImageIfRequested(t, X, wm, img, "window-overview-"+mode)
			assertLayoutClean(t, X, wm)

			// Verify modified keys (Super+x, Alt+y) never type into the filter, Ctrl+u clears, and Super+o toggles closed.
			overlayTapKey(t, wm, ov.popup.window, "a")
			overlayTapModifiedKey(t, wm, ov.popup.window, "x", xproto.ModMask4)
			overlayTapModifiedKey(t, wm, ov.popup.window, "y", xproto.ModMask1)
			if ov.popup.filter != "a" {
				t.Fatalf("modified keys leaked into filter: got %q, want %q", ov.popup.filter, "a")
			}
			overlayTapModifiedKey(t, wm, ov.popup.window, "u", xproto.ModMaskControl)
			if ov.popup.filter != "" {
				t.Fatalf("Ctrl+u did not clear filter: got %q", ov.popup.filter)
			}
			overlayTapModifiedKey(t, wm, ov.popup.window, "o", xproto.ModMask4)
			if ov.popup != nil {
				t.Fatal("Mod4+o did not close open window overview")
			}

			// Re-open, filter for floating window "copyq" on workspace 2, and press Return to jump & focus it.
			if err := ov.openPopup(wm); err != nil {
				t.Fatal(err)
			}
			for _, ch := range []string{"c", "o", "p", "y"} {
				overlayTapKey(t, wm, ov.popup.window, ch)
			}
			overlayTapKey(t, wm, ov.popup.window, "Return")
			if wm.ActiveWS != 1 || wm.focusedDialog != cq.Id {
				t.Fatalf("overview Return did not jump to floating CopyQ on ws 1: activeWS=%d focusedDialog=0x%x want=0x%x",
					wm.ActiveWS, wm.focusedDialog, cq.Id)
			}

			// Re-open, verify Ctrl+c closes cleanly, then filter "kitty" and jump to workspace 3.
			if err := ov.openPopup(wm); err != nil {
				t.Fatal(err)
			}
			overlayTapModifiedKey(t, wm, ov.popup.window, "c", xproto.ModMaskControl)
			if ov.popup != nil {
				t.Fatal("Ctrl+c did not close window overview")
			}

			if err := ov.openPopup(wm); err != nil {
				t.Fatal(err)
			}
			for _, ch := range []string{"k", "i", "t", "t", "y"} {
				overlayTapKey(t, wm, ov.popup.window, ch)
			}
			if ov.popup.filter != "kitty" {
				t.Fatalf("expected filter=%q, got %q", "kitty", ov.popup.filter)
			}
			overlayTapKey(t, wm, ov.popup.window, "Return")
			if ov.popup != nil {
				t.Fatal("Return did not close window overview")
			}
			if wm.ActiveWS != 2 || wm.Windows[wm.FocusIdx] != w2.Id || wm.focusedDialog != 0 {
				t.Fatalf("overview Return did not jump to Kitty Shell on ws 2: activeWS=%d focused=0x%x dialog=0x%x",
					wm.ActiveWS, wm.Windows[wm.FocusIdx], wm.focusedDialog)
			}

			w2.Unmap()
			themePump(t, X)
			w2.Destroy()
			themePump(t, X)
			wm.SwitchWorkspace(1)
			themePump(t, X)
			cq.Unmap()
			themePump(t, X)
			cq.Destroy()
			themePump(t, X)
			wm.SwitchWorkspace(0)
			themePump(t, X)
			for _, w := range []*xwindow.Window{w1, w3} {
				w.Unmap()
				themePump(t, X)
				w.Destroy()
				themePump(t, X)
			}
			wm.releaseDecorationResources()
			assertCleanWMState(t, wm)
		})
	}
}

func TestIntegration_MinimapHUDClicksFullscreenAutoHideAndBackends(t *testing.T) {
	for _, truetype := range []bool{false, true} {
		mode := "truetype-off"
		if truetype {
			mode = "truetype-on"
		}
		t.Run(mode, func(t *testing.T) {
			wm, client := pickerTestWM(t)
			wm.initEWMH()

			cfg := wm.Cfg
			cfg.Appearance.Font = &ConfigFont{Enabled: &truetype}
			if err := wm.applyConfig(cfg); err != nil {
				t.Fatal(err)
			}

			w1 := createTitledClient(t, wm, client, "Left Ribbon", 0xffcc3333)
			w2 := createTitledClient(t, wm, client, "Right Ribbon", 0xff33aa44)
			themePump(t, wm.X)

			mm := wm.plugins.byID[pluginIDMinimap].plugin.(*minimapPlugin)
			if err := mm.toggleOrFlash(wm); err != nil {
				t.Fatal(err)
			}
			themePump(t, wm.X)
			if !mm.isShowing() || mm.hud.font.spec.Enabled != truetype {
				t.Fatalf("minimap not showing or wrong font backend (truetype=%v)", truetype)
			}

			// Non-intrusive invariant: client retains keyboard input focus while HUD is mapped!
			focus, err := xproto.GetInputFocus(wm.X.Conn()).Reply()
			if err != nil || focus.Focus != w2.Id {
				t.Fatalf("minimap stole input focus: got 0x%x want 0x%x", focus.Focus, w2.Id)
			}

			// Active workspace cell 1 renders TitleActive background and proves text backend via pixel analysis.
			c0 := mm.hud.geom.Cells[0].Rect
			pal := wm.decorationTheme().Palette
			if got := rgb(pixelAt(t, wm.X, xproto.Drawable(mm.hud.window), c0.X+2, c0.Y+2)); got != rgb(pal.TitleActive) {
				t.Fatalf("minimap active cell pixel %06x, want %06x", got, rgb(pal.TitleActive))
			}

			img := captureRoot(t, wm.X)
			cellRect := image.Rect(
				mm.hud.geom.X+c0.X+1,
				mm.hud.geom.Y+c0.Y+1,
				mm.hud.geom.X+c0.X+c0.W-1,
				mm.hud.geom.Y+c0.Y+c0.H-1,
			)
			assertTextBackend(t, "minimap cell 1", img, cellRect, pal.TextActive, pal.TitleActive, truetype)
			saveIntegrationImageIfRequested(t, wm.X, wm, img, "minimap-"+mode)
			assertLayoutClean(t, wm.X, wm)

			// Click strip 0 on the mini-ribbon radar -> focuses w1 (index 0)!
			st0 := mm.hud.geom.Strips[0].Rect
			clickEv := xproto.ButtonPressEvent{
				Detail:     1,
				Root:       wm.X.RootWin(),
				Event:      mm.hud.window,
				EventX:     int16(st0.X + st0.W/2),
				EventY:     int16(st0.Y + st0.H/2),
				SameScreen: true,
			}
			_ = xproto.SendEventChecked(wm.X.Conn(), false, mm.hud.window, xproto.EventMaskButtonPress, string(clickEv.Bytes())).Check()
			themePump(t, wm.X)
			if wm.FocusIdx != 0 {
				t.Fatalf("clicking minimap strip 0 did not focus idx 0 (got %d)", wm.FocusIdx)
			}

			// Click workspace cell 3 (index 2) -> switches workspace to 2!
			c2 := mm.hud.geom.Cells[2].Rect
			clickWS := xproto.ButtonPressEvent{
				Detail:     1,
				Root:       wm.X.RootWin(),
				Event:      mm.hud.window,
				EventX:     int16(c2.X + c2.W/2),
				EventY:     int16(c2.Y + c2.H/2),
				SameScreen: true,
			}
			_ = xproto.SendEventChecked(wm.X.Conn(), false, mm.hud.window, xproto.EventMaskButtonPress, string(clickWS.Bytes())).Check()
			themePump(t, wm.X)
			if wm.ActiveWS != 2 {
				t.Fatalf("clicking minimap cell 3 did not switch to ws 2 (got %d)", wm.ActiveWS)
			}
			wm.SwitchWorkspace(0)
			themePump(t, wm.X)

			// Fullscreen hides HUD; exiting fullscreen remaps HUD.
			wm.setFullscreen(w1.Id, true)
			themePump(t, wm.X)
			if mm.isShowing() {
				t.Fatal("minimap remained mapped during fullscreen")
			}
			wm.setFullscreen(w1.Id, false)
			themePump(t, wm.X)
			if !mm.isShowing() {
				t.Fatal("minimap did not remap after exiting fullscreen")
			}

			// Hot-reloading mode from "always" to "toggle" unlatches visibility cleanly.
			alwaysCfg := wm.Cfg
			alwaysCfg.Plugins = map[string]PluginConfig{
				pluginIDMinimap: {Mode: minimapModeAlways},
			}
			if err := wm.applyConfig(alwaysCfg); err != nil {
				t.Fatal(err)
			}
			themePump(t, wm.X)
			if !mm.isShowing() {
				t.Fatal("always minimap did not stay visible")
			}
			toggleCfg := wm.Cfg
			toggleCfg.Plugins = map[string]PluginConfig{
				pluginIDMinimap: {Mode: minimapModeToggle},
			}
			if err := wm.applyConfig(toggleCfg); err != nil {
				t.Fatal(err)
			}
			themePump(t, wm.X)
			if mm.isShowing() || mm.wantVisible {
				t.Fatalf("reloading minimap from always -> toggle left HUD latched: showing=%v wantVisible=%v", mm.isShowing(), mm.wantVisible)
			}

			// Auto mode + PAPYRWM_MINIMAP_HIDE ClientMessage generation safety.
			autoCfg := wm.Cfg
			timeout := 5000
			autoCfg.Plugins = map[string]PluginConfig{
				pluginIDMinimap: {Mode: minimapModeAuto, TimeoutMs: &timeout},
			}
			if err := wm.applyConfig(autoCfg); err != nil {
				t.Fatal(err)
			}
			wm.SwitchWorkspace(1)
			themePump(t, wm.X)
			if !mm.isShowing() {
				t.Fatal("auto minimap did not show on SwitchWorkspace")
			}
			curGen := mm.hideGen.Load()
			// Stale gen must be ignored.
			staleCM, _ := xevent.NewClientMessage(32, wm.X.RootWin(), wm.minimapHideAtom, int(curGen-1))
			mm.HandleClientMessage(wm, *staleCM)
			if !mm.isShowing() {
				t.Fatal("stale hide generation hid minimap prematurely")
			}
			// Matching gen hides cleanly.
			matchCM, _ := xevent.NewClientMessage(32, wm.X.RootWin(), wm.minimapHideAtom, int(curGen))
			mm.HandleClientMessage(wm, *matchCM)
			if mm.isShowing() {
				t.Fatal("matching hide generation did not hide minimap")
			}

			w1.Unmap()
			w2.Unmap()
			themePump(t, wm.X)
			w1.Destroy()
			w2.Destroy()
			themePump(t, wm.X)
			wm.releaseDecorationResources()
			assertCleanWMState(t, wm)
		})
	}
}
