package wm

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
)

func TestWorkspacesPluginConsolidationAndRestore(t *testing.T) {
	t.Setenv("PAPYRWM_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))

	// Startup with workspaces explicitly disabled starts with 1 workspace.
	fVal := false
	disabledCfg := DefaultConfig()
	disabledCfg.Plugins = map[string]PluginConfig{
		pluginIDWorkspaces: {Enabled: &fVal},
	}
	wmStartupSingle := newWM(nil, disabledCfg, 1280, 720)
	if len(wmStartupSingle.Workspaces) != 1 {
		t.Fatalf("expected 1 workspace when disabled at startup, got %d", len(wmStartupSingle.Workspaces))
	}

	// Runtime toggle: distribute windows across workspaces 0, 2, 4, then disable.
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	if len(wm.Workspaces) != 5 || !wm.plugins.IsEnabled(pluginIDWorkspaces) {
		t.Fatalf("expected 5 workspaces enabled by default, got %d", len(wm.Workspaces))
	}
	wm.Workspaces[0].Insert(101, 0, 2)
	wm.Workspaces[2].Insert(202, 0, 1)
	wm.Workspaces[4].Insert(303, 0, 3)
	wm.SwitchWorkspace(2)
	if wm.ActiveWS != 2 {
		t.Fatalf("expected ActiveWS=2, got %d", wm.ActiveWS)
	}

	if _, err := wm.SetPluginEnabled(pluginIDWorkspaces, false, true); err != nil {
		t.Fatalf("disable workspaces: %v", err)
	}
	if len(wm.Workspaces) != 1 || wm.ActiveWS != 0 {
		t.Fatalf("expected consolidation to single workspace 0, got len=%d active=%d", len(wm.Workspaces), wm.ActiveWS)
	}
	if len(wm.Windows) != 3 || wm.Windows[0] != 101 || wm.Windows[1] != 202 || wm.Windows[2] != 303 {
		t.Fatalf("consolidated ribbon lost windows: %v", wm.Windows)
	}
	if wm.SwitchWorkspace(1) || wm.MoveFocusedToWorkspace(1) {
		t.Fatal("SwitchWorkspace/MoveFocusedToWorkspace must return false when workspaces plugin is disabled")
	}

	// Verify Mod4-1..0 bindings are omitted and IPC workspace commands reject cleanly.
	for _, kb := range wm.plugins.KeyBindings(wm) {
		if strings.HasPrefix(kb.Name, "SwitchWorkspace") || strings.HasPrefix(kb.Name, "MoveToWorkspace") {
			t.Fatalf("disabled workspaces plugin leaked keybinding %+v", kb)
		}
	}
	srv := &IPCServer{wm: wm}
	for _, raw := range []string{`{"command":"workspace","arg":2}`, `{"command":"move-to-workspace","arg":2}`} {
		resp := srv.dispatch([]byte(raw))
		if !strings.Contains(resp, `"ok":false`) || !strings.Contains(resp, "disabled") {
			t.Fatalf("expected disabled error for %s, got %s", raw, resp)
		}
	}

	// Re-enabling restores configured 5 workspaces and workspace bindings.
	if _, err := wm.SetPluginEnabled(pluginIDWorkspaces, true, true); err != nil {
		t.Fatalf("re-enable workspaces: %v", err)
	}
	if len(wm.Workspaces) != 5 {
		t.Fatalf("expected 5 workspaces restored, got %d", len(wm.Workspaces))
	}
	if !wm.MoveFocusedToWorkspace(3) || len(wm.Workspaces[3].Windows) != 1 {
		t.Fatalf("MoveFocusedToWorkspace failed after re-enable")
	}
}

func TestThemePickerPluginEnableDisableGating(t *testing.T) {
	t.Setenv("PAPYRWM_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.Windows = []xproto.Window{1}

	if !wm.plugins.IsEnabled(pluginIDThemePicker) {
		t.Fatal("expected theme_picker enabled by default")
	}
	if _, err := wm.SetPluginEnabled(pluginIDThemePicker, false, true); err != nil {
		t.Fatalf("disable theme_picker: %v", err)
	}
	if err := wm.openThemePicker(); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("expected openThemePicker disabled error, got %v", err)
	}
	for _, kb := range wm.plugins.KeyBindings(wm) {
		if kb.Name == "ThemePicker" {
			t.Fatalf("disabled theme_picker leaked shortcut %+v", kb)
		}
	}
	srv := &IPCServer{wm: wm}
	resp := srv.dispatch([]byte(`{"command":"theme-picker"}`))
	if !strings.Contains(resp, `"ok":false`) || !strings.Contains(resp, "disabled") {
		t.Fatalf("expected disabled error for IPC theme-picker, got %s", resp)
	}
}
