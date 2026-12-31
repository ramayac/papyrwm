//go:build integration
// +build integration

package wm

import (
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/xwindow"
)

func sendPopupButton(t *testing.T, wm *PapyrWM, win xproto.Window, x, y int, press bool) {
	t.Helper()
	ev := xproto.ButtonPressEvent{
		Detail:     1,
		Root:       wm.X.RootWin(),
		Event:      win,
		EventX:     int16(x),
		EventY:     int16(y),
		SameScreen: true,
	}
	mask := uint32(xproto.EventMaskButtonPress)
	payload := string(ev.Bytes())
	if !press {
		rel := xproto.ButtonReleaseEvent(ev)
		mask = uint32(xproto.EventMaskButtonRelease)
		payload = string(rel.Bytes())
	}
	if err := xproto.SendEventChecked(wm.X.Conn(), false, win, mask, payload).Check(); err != nil {
		t.Fatalf("sendPopupButton(press=%v) at (%d,%d): %v", press, x, y, err)
	}
	themePump(t, wm.X)
}

func TestIntegration_FT2UIComponentTestBenchAndUpgradedOverlays(t *testing.T) {
	wm, client := pickerTestWM(t)
	wm.initEWMH()

	tr := true
	cfg := wm.Cfg
	cfg.Appearance.Theme = styleFastTracker
	cfg.Appearance.Font = &ConfigFont{Enabled: &tr}
	cfg.Plugins = map[string]PluginConfig{
		pluginIDUITestWindow: {Enabled: &tr},
	}
	if err := wm.applyConfig(cfg); err != nil {
		t.Fatalf("apply fasttracker config: %v", err)
	}

	w1 := createTitledClient(t, wm, client, "FT2 Pattern Editor [00:00]", 0xff1c2b4a)
	w2 := createTitledClient(t, wm, client, "Sample Editor - Kick909.wav", 0xff22382c)
	wm.MoveFocusedToWorkspace(2)
	w3 := createTitledClient(t, wm, client, "Instrument 01: Synth Lead.xi", 0xff243456)
	themePump(t, wm.X)

	mm := wm.plugins.byID[pluginIDMinimap].plugin.(*minimapPlugin)
	if err := mm.toggleOrFlash(wm); err != nil {
		t.Fatal(err)
	}
	themePump(t, wm.X)

	// 1. Open the FT2 UI Component Test Bench over FastTracker II + Minimap.
	uiPlug := wm.plugins.byID[pluginIDUITestWindow].plugin.(*uiTestWindowPlugin)
	if err := uiPlug.openPopup(wm); err != nil {
		t.Fatalf("open UI test window: %v", err)
	}
	themePump(t, wm.X)
	u := uiPlug.popup
	if u == nil {
		t.Fatal("expected UI test popup to be open")
	}

	// Verify active radio button (Pingpong, index 6) center LED renders radioLEDColor(theme).
	theme := wm.decorationTheme()
	pingRect := u.layout.controls[6]
	ry := pingRect.Y + max(0, (pingRect.H-uiRadioH)/2)
	wantLED := radioLEDColor(theme)
	if got := rgb(pixelAt(t, wm.X, xproto.Drawable(u.window), pingRect.X+2+5, ry+5)); got != rgb(wantLED) {
		t.Fatalf("checked FT2 diamond radio center LED = %06x, want %06x", got, rgb(wantLED))
	}
	saveIntegrationImageIfRequested(t, wm.X, wm, captureRoot(t, wm.X), "ft2-ui-component-test-bench")
	assertLayoutClean(t, wm.X, wm)

	// Press and hold checkbox 2 ("Auto-hide minimap", initially unchecked) -> capture pressed state, then release to check!
	cb2 := u.layout.controls[2]
	sendPopupButton(t, wm, u.window, cb2.X+8, cb2.Y+cb2.H/2, true)
	if u.pressedCtrl != 2 || !u.pressInside || u.checks[2] {
		t.Fatalf("expected checkbox 2 pressed before release, got pressed=%d inside=%v checked=%v", u.pressedCtrl, u.pressInside, u.checks[2])
	}
	saveIntegrationImageIfRequested(t, wm.X, wm, captureRoot(t, wm.X), "ft2-ui-component-test-pressed")
	sendPopupButton(t, wm, u.window, cb2.X+8, cb2.Y+cb2.H/2, false)
	if !u.checks[2] || u.checkMask() != 0x0f {
		t.Fatalf("releasing checkbox 2 did not toggle checked state: checks=%v", u.checks)
	}

	// Click "Forward" radio button (control 5) -> switches loopMode from 2 (Pingpong) to 1 (Forward).
	fwd := u.layout.controls[5]
	sendPopupButton(t, wm, u.window, fwd.X+8, fwd.Y+fwd.H/2, true)
	sendPopupButton(t, wm, u.window, fwd.X+8, fwd.Y+fwd.H/2, false)
	if u.loopMode != 1 {
		t.Fatalf("clicking Forward radio did not update loopMode: got %d, want 1", u.loopMode)
	}

	// Click "Clear" pushbutton (control 10) -> clears all 4 checkboxes.
	clearBtn := u.layout.controls[ctrlIdxClear]
	sendPopupButton(t, wm, u.window, clearBtn.X+clearBtn.W/2, clearBtn.Y+clearBtn.H/2, true)
	sendPopupButton(t, wm, u.window, clearBtn.X+clearBtn.W/2, clearBtn.Y+clearBtn.H/2, false)
	if u.checkMask() != 0 {
		t.Fatalf("Clear pushbutton did not uncheck all boxes: mask=%x", u.checkMask())
	}

	// Click BPM [▲] stepper, Wave button, and horizontal sample scrollbar [►].
	bpmUp := u.layout.controls[ctrlIdxBPMUp]
	sendPopupButton(t, wm, u.window, bpmUp.X+bpmUp.W/2, bpmUp.Y+bpmUp.H/2, true)
	sendPopupButton(t, wm, u.window, bpmUp.X+bpmUp.W/2, bpmUp.Y+bpmUp.H/2, false)
	waveBtn := u.layout.controls[ctrlIdxWave]
	sendPopupButton(t, wm, u.window, waveBtn.X+waveBtn.W/2, waveBtn.Y+waveBtn.H/2, true)
	sendPopupButton(t, wm, u.window, waveBtn.X+waveBtn.W/2, waveBtn.Y+waveBtn.H/2, false)
	scrR := u.layout.controls[ctrlIdxScrollR]
	sendPopupButton(t, wm, u.window, scrR.X+scrR.W/2, scrR.Y+scrR.H/2, true)
	sendPopupButton(t, wm, u.window, scrR.X+scrR.W/2, scrR.Y+scrR.H/2, false)
	if u.bpm != 128 || u.sampleIdx != 1 || u.scrollPerm != 200 {
		t.Fatalf("expected bpm=128 sampleIdx=1 scrollPerm=200, got bpm=%d sampleIdx=%d scroll=%d", u.bpm, u.sampleIdx, u.scrollPerm)
	}

	// 2. Open upgraded Plugins & Mods drawer (13x12 FT2 checkboxes + Toggle/Exit 3D pushbuttons).
	if err := wm.openPluginDrawer(); err != nil {
		t.Fatal(err)
	}
	themePump(t, wm.X)
	if uiPlug.popup != nil {
		t.Fatal("opening plugin drawer did not close UI test window")
	}
	saveIntegrationImageIfRequested(t, wm.X, wm, captureRoot(t, wm.X), "ft2-ui-plugins-drawer-checkboxes")
	assertLayoutClean(t, wm.X, wm)

	// 3. Open upgraded Choose theme picker (11x11 FT2 3D diamond radio buttons + Exit 3D pushbutton).
	if err := wm.openThemePicker(); err != nil {
		t.Fatal(err)
	}
	themePump(t, wm.X)
	saveIntegrationImageIfRequested(t, wm.X, wm, captureRoot(t, wm.X), "ft2-ui-theme-picker-radios")
	assertLayoutClean(t, wm.X, wm)

	// 4. Open upgraded Window Overview (11x11 FT2 3D diamond radio buttons + Jump/Exit 3D pushbuttons).
	ov := wm.plugins.byID[pluginIDWindowOverview].plugin.(*windowOverviewPlugin)
	if err := ov.openPopup(wm); err != nil {
		t.Fatal(err)
	}
	themePump(t, wm.X)
	saveIntegrationImageIfRequested(t, wm.X, wm, captureRoot(t, wm.X), "ft2-ui-window-overview-radios")
	assertLayoutClean(t, wm.X, wm)
	ov.closePopup(wm, true)
	themePump(t, wm.X)

	// 5. Switch to win31 and verify the FT2 UI Component Test Bench adapts cleanly to win31's palette.
	win31Cfg := wm.Cfg
	win31Cfg.Appearance.Theme = styleWin31
	if err := wm.applyConfig(win31Cfg); err != nil {
		t.Fatal(err)
	}
	if err := uiPlug.openPopup(wm); err != nil {
		t.Fatal(err)
	}
	themePump(t, wm.X)
	saveIntegrationImageIfRequested(t, wm.X, wm, captureRoot(t, wm.X), "win31-ui-component-test-bench")
	assertLayoutClean(t, wm.X, wm)
	// Click Exit pushbutton (control 12) to close cleanly via mouse.
	exitBtn := uiPlug.popup.layout.controls[12]
	sendPopupButton(t, wm, uiPlug.popup.window, exitBtn.X+exitBtn.W/2, exitBtn.Y+exitBtn.H/2, true)
	sendPopupButton(t, wm, uiPlug.popup.window, exitBtn.X+exitBtn.W/2, exitBtn.Y+exitBtn.H/2, false)
	if uiPlug.popup != nil {
		t.Fatal("clicking Exit pushbutton did not close UI test bench")
	}

	wm.SwitchWorkspace(2)
	themePump(t, wm.X)
	w2.Unmap()
	themePump(t, wm.X)
	w2.Destroy()
	themePump(t, wm.X)
	wm.SwitchWorkspace(0)
	themePump(t, wm.X)
	for _, w := range []*xwindow.Window{w1, w3} {
		w.Unmap()
		themePump(t, wm.X)
		w.Destroy()
		themePump(t, wm.X)
	}
	wm.releaseDecorationResources()
	assertCleanWMState(t, wm)
}
