//go:build integration
// +build integration

package wm

import (
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/ewmh"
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
			if err := wm.applyConfig(cfg); err != nil {
				t.Fatal(err)
			}
			X := wm.X

			createNamed := func(title string, fill uint32) *xwindow.Window {
				w, err := xwindow.Create(client, client.RootWin())
				if err != nil {
					t.Fatal(err)
				}
				_ = xproto.ChangeWindowAttributesChecked(client.Conn(), w.Id, xproto.CwBackPixel, []uint32{fill}).Check()
				_ = ewmh.WmNameSet(client, w.Id, title)
				client.Sync()
				wm.manageWindow(w.Id, true)
				return w
			}

			w1 := createNamed("Alpha Editor", 0xffcc3333)
			w2 := createNamed("Kitty Shell", 0xff33aa44)
			wm.MoveFocusedToWorkspace(2)
			w3 := createNamed("Bravo Docs", 0xff3366cc)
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

			label := "window-overview-" + mode
			img := captureRoot(t, X)
			path, err := writeArtifactPNG(img, label+".png")
			if err != nil {
				t.Fatal(err)
			}
			logLayoutMetadata(t, X, wm, label, "screenshot", path, nil)
			assertLayoutClean(t, X, wm)

			// Filter by typing "kitty" (verifying 'k' types into filter!) and press Return to jump to workspace 3.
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
			if wm.ActiveWS != 2 || wm.Windows[wm.FocusIdx] != w2.Id {
				t.Fatalf("overview Return did not jump to Kitty Shell on ws 2: activeWS=%d focused=0x%x want=0x%x",
					wm.ActiveWS, wm.Windows[wm.FocusIdx], w2.Id)
			}

			w2.Unmap()
			themePump(t, X)
			w2.Destroy()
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

			w1, err := xwindow.Create(client, client.RootWin())
			if err != nil {
				t.Fatal(err)
			}
			w2, err := xwindow.Create(client, client.RootWin())
			if err != nil {
				t.Fatal(err)
			}
			_ = xproto.ChangeWindowAttributesChecked(client.Conn(), w1.Id, xproto.CwBackPixel, []uint32{0xffcc3333}).Check()
			_ = xproto.ChangeWindowAttributesChecked(client.Conn(), w2.Id, xproto.CwBackPixel, []uint32{0xff33aa44}).Check()
			_ = ewmh.WmNameSet(client, w1.Id, "Left Ribbon")
			_ = ewmh.WmNameSet(client, w2.Id, "Right Ribbon")
			client.Sync()

			wm.manageWindow(w1.Id, true)
			wm.manageWindow(w2.Id, true)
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

			// Active workspace cell 1 renders TitleActive background at cell corner.
			c0 := mm.hud.geom.Cells[0].Rect
			pal := wm.Theme.Palette
			if got := rgb(pixelAt(t, wm.X, xproto.Drawable(mm.hud.window), c0.X+2, c0.Y+2)); got != rgb(pal.TitleActive) {
				t.Fatalf("minimap active cell pixel %06x, want %06x", got, rgb(pal.TitleActive))
			}

			label := "minimap-" + mode
			img := captureRoot(t, wm.X)
			path, err := writeArtifactPNG(img, label+".png")
			if err != nil {
				t.Fatal(err)
			}
			logLayoutMetadata(t, wm.X, wm, label, "screenshot", path, nil)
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
