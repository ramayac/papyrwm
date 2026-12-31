//go:build integration
// +build integration

package wm

import (
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/xwindow"
)

func TestIntegration_WorkspacesAndThemePickerPluginToggles(t *testing.T) {
	wm, client := pickerTestWM(t)
	wm.initEWMH()

	w1, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	w2, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	_ = xproto.ChangeWindowAttributesChecked(client.Conn(), w1.Id, xproto.CwBackPixel, []uint32{0xffcc3333}).Check()
	_ = xproto.ChangeWindowAttributesChecked(client.Conn(), w2.Id, xproto.CwBackPixel, []uint32{0xff33aa33}).Check()

	wm.manageWindow(w1.Id, true)
	wm.manageWindow(w2.Id, true)
	themePump(t, wm.X)

	// Open theme picker, then disable theme_picker plugin live: picker closes immediately.
	if err := wm.openThemePicker(); err != nil || wm.activeThemePicker() == nil {
		t.Fatalf("openThemePicker: %v", err)
	}
	if _, err := wm.SetPluginEnabled(pluginIDThemePicker, false, true); err != nil {
		t.Fatal(err)
	}
	themePump(t, wm.X)
	if wm.activeThemePicker() != nil {
		t.Fatal("disabling theme_picker did not close active picker popup")
	}
	if err := wm.openThemePicker(); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("expected disabled error while theme_picker is off, got %v", err)
	}
	if _, err := wm.SetPluginEnabled(pluginIDThemePicker, true, true); err != nil {
		t.Fatal(err)
	}

	// Move w2 to workspace 3 (index 2) and switch to workspace 3.
	if !wm.MoveFocusedToWorkspace(2) || !wm.SwitchWorkspace(2) {
		t.Fatal("failed to move/switch to workspace 3")
	}
	themePump(t, wm.X)

	// Disable workspaces plugin live: consolidates w1 and w2 onto workspace 1 (index 0).
	if _, err := wm.SetPluginEnabled(pluginIDWorkspaces, false, true); err != nil {
		t.Fatal(err)
	}
	themePump(t, wm.X)

	if got := getCardinalProp(t, wm.X, wm.X.RootWin(), wm.netNumberOfDesktopsAtom); got != 1 {
		t.Fatalf("_NET_NUMBER_OF_DESKTOPS = %d, want 1", got)
	}
	if got := getCardinalProp(t, wm.X, wm.X.RootWin(), wm.netCurrentDesktopAtom); got != 0 {
		t.Fatalf("_NET_CURRENT_DESKTOP = %d, want 0", got)
	}
	for _, wid := range []xproto.Window{w1.Id, w2.Id} {
		f := wm.Frames[wid]
		attrs, err := xproto.GetWindowAttributes(wm.X.Conn(), f.FrameID).Reply()
		if err != nil || attrs.MapState != xproto.MapStateViewable {
			t.Fatalf("consolidated frame for 0x%x not viewable: err=%v attrs=%+v", wid, err, attrs)
		}
	}

	// Re-enable workspaces plugin: restores 5 desktops.
	if _, err := wm.SetPluginEnabled(pluginIDWorkspaces, true, true); err != nil {
		t.Fatal(err)
	}
	if got := getCardinalProp(t, wm.X, wm.X.RootWin(), wm.netNumberOfDesktopsAtom); got != 5 {
		t.Fatalf("_NET_NUMBER_OF_DESKTOPS = %d after re-enable, want 5", got)
	}

	w1.Unmap()
	w2.Unmap()
	themePump(t, wm.X)
	w1.Destroy()
	w2.Destroy()
	themePump(t, wm.X)
	wm.releaseDecorationResources()
	assertCleanWMState(t, wm)
}
