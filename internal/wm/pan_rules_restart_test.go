package wm

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/xevent"
)

func TestDecoupledPanning_PureAndLayout(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.Insert(10, 0, defaultWidthRatioIdx)
	wm.Insert(20, 1, defaultWidthRatioIdx)
	wm.Insert(30, 2, defaultWidthRatioIdx)
	wm.Insert(40, 3, defaultWidthRatioIdx)
	wm.FocusIdx = 1

	// Initially camera is coupled to FocusIdx (1).
	if wm.CameraDetached || wm.EffectiveCameraIdx() != 1 {
		t.Fatalf("expected attached camera at 1, got detached=%v idx=%d", wm.CameraDetached, wm.EffectiveCameraIdx())
	}
	if wm.cameraX() != wm.cameraTarget(1) {
		t.Fatalf("cameraX=%d != cameraTarget(1)=%d", wm.cameraX(), wm.cameraTarget(1))
	}

	// PanRight moves camera to 2 while keeping FocusIdx at 1.
	wm.PanRight()
	if wm.FocusIdx != 1 {
		t.Fatalf("PanRight changed FocusIdx to %d, want 1", wm.FocusIdx)
	}
	if !wm.CameraDetached || wm.EffectiveCameraIdx() != 2 {
		t.Fatalf("expected detached camera at 2, got detached=%v idx=%d", wm.CameraDetached, wm.EffectiveCameraIdx())
	}
	if wm.cameraX() != wm.cameraTarget(2) {
		t.Fatalf("cameraX=%d != cameraTarget(2)=%d", wm.cameraX(), wm.cameraTarget(2))
	}

	// PanEnd jumps to last window (3), FocusIdx stays 1.
	wm.PanEnd()
	if wm.FocusIdx != 1 || wm.EffectiveCameraIdx() != 3 || !wm.CameraDetached {
		t.Fatalf("PanEnd state mismatch: focus=%d cam=%d detached=%v", wm.FocusIdx, wm.EffectiveCameraIdx(), wm.CameraDetached)
	}

	// PanHome jumps to 0, FocusIdx stays 1.
	wm.PanHome()
	if wm.FocusIdx != 1 || wm.EffectiveCameraIdx() != 0 || !wm.CameraDetached {
		t.Fatalf("PanHome state mismatch: focus=%d cam=%d detached=%v", wm.FocusIdx, wm.EffectiveCameraIdx(), wm.CameraDetached)
	}

	// Panning right back onto FocusIdx (1) re-attaches automatically.
	wm.PanRight()
	if wm.FocusIdx != 1 || wm.EffectiveCameraIdx() != 1 || wm.CameraDetached {
		t.Fatalf("expected re-attached at 1, got focus=%d cam=%d detached=%v", wm.FocusIdx, wm.EffectiveCameraIdx(), wm.CameraDetached)
	}

	// Pan to 3, then remove window 20 (index 1, before camera) -> camera shifts to 2 cleanly.
	wm.PanEnd()
	wm.Remove(20)
	if wm.EffectiveCameraIdx() != 2 {
		t.Fatalf("after removing window before camera, expected cam=2, got %d", wm.EffectiveCameraIdx())
	}

	// Explicit focus change (focusAndAnimate) re-attaches camera.
	wm.focusAndAnimate(0)
	if wm.FocusIdx != 0 || wm.CameraDetached || wm.EffectiveCameraIdx() != 0 {
		t.Fatalf("focusAndAnimate did not re-attach: focus=%d cam=%d detached=%v", wm.FocusIdx, wm.EffectiveCameraIdx(), wm.CameraDetached)
	}
}

func TestDirectionalMoveAndWorkspaceRelative(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.Insert(10, 0, defaultWidthRatioIdx)
	wm.Insert(20, 1, defaultWidthRatioIdx)
	wm.Insert(30, 2, defaultWidthRatioIdx)
	wm.FocusIdx = 1

	wm.MoveFocusedRight()
	if !slices.Equal(wm.Windows, []xproto.Window{10, 30, 20}) || wm.FocusIdx != 2 {
		t.Fatalf("MoveFocusedRight: windows=%v focus=%d", wm.Windows, wm.FocusIdx)
	}
	wm.MoveFocusedLeft()
	if !slices.Equal(wm.Windows, []xproto.Window{10, 20, 30}) || wm.FocusIdx != 1 {
		t.Fatalf("MoveFocusedLeft: windows=%v focus=%d", wm.Windows, wm.FocusIdx)
	}

	// Move focused window (20) down to workspace 1 (index 1).
	if !wm.MoveFocusedToWorkspaceRelative(1) {
		t.Fatal("MoveFocusedToWorkspaceRelative(+1) returned false")
	}
	if !wm.SwitchWorkspaceRelative(1) || wm.ActiveWS != 1 {
		t.Fatalf("SwitchWorkspaceRelative(+1) failed: activeWS=%d", wm.ActiveWS)
	}
	if !slices.Equal(wm.Windows, []xproto.Window{20}) {
		t.Fatalf("ws 1 windows=%v, want [20]", wm.Windows)
	}
	// Moving back up returns to workspace 0.
	if !wm.MoveFocusedToWorkspaceRelative(-1) || !wm.SwitchWorkspaceRelative(-1) || wm.ActiveWS != 0 {
		t.Fatalf("moving back up failed: activeWS=%d", wm.ActiveWS)
	}
	// Out-of-bounds relative moves return false cleanly.
	if wm.SwitchWorkspaceRelative(-1) {
		t.Fatal("SwitchWorkspaceRelative(-1) from ws 0 should return false")
	}
}

func TestWindowRules_GlobMatchingAndValidation(t *testing.T) {
	rules := []WindowRule{
		{Class: "Google-chrome", Workspace: intPtr(1)},
		{Class: "Code", Workspace: intPtr(2), WidthRatio: floatPtr(0.75)},
		{Class: "steam*", Workspace: intPtr(3)},
		{Instance: "copyq", Float: true},
	}

	cases := []struct {
		class, instance string
		wantMatch       bool
		wantHasWS       bool
		wantWS          int
		wantFloat       bool
	}{
		{"google-chrome", "google-chrome", true, true, 0, false},
		{"Code", "code", true, true, 1, false},
		{"steam", "steam", true, true, 2, false},
		{"steamwebhelper", "steamwebhelper", true, true, 2, false},
		{"CopyQ", "copyq", true, false, 0, true},
		{"konsole", "konsole", false, false, 0, false},
	}
	for _, tc := range cases {
		got, ok := matchWindowRule(rules, tc.class, tc.instance, defaultWidthRatios, 5)
		if ok != tc.wantMatch || got.HasWorkspace != tc.wantHasWS || got.Workspace != tc.wantWS || got.Float != tc.wantFloat {
			t.Errorf("matchWindowRule(%q,%q) = (%+v, %v), want match=%v hasWS=%v ws=%d float=%v",
				tc.class, tc.instance, got, ok, tc.wantMatch, tc.wantHasWS, tc.wantWS, tc.wantFloat)
		}
	}

	if idx := nearestWidthRatioIdx(defaultWidthRatios, 0.75); idx != 3 {
		t.Errorf("nearestWidthRatioIdx(0.75) = %d, want 3", idx)
	}
	if idx := nearestWidthRatioIdx(defaultWidthRatios, 0.34); idx != 1 {
		t.Errorf("nearestWidthRatioIdx(0.34) = %d, want 1", idx)
	}

	// Config validation rejects malformed glob patterns consistently in parseConfig & prepareConfig.
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	badRules := [][]WindowRule{
		{{Class: "[invalid-glob", Workspace: intPtr(1)}},
		{{Instance: "[invalid-glob", Float: true}},
	}
	for i, br := range badRules {
		cfg := DefaultConfig()
		cfg.Rules = br
		raw, _ := json.Marshal(cfg)
		if _, err := parseConfig(raw); err == nil {
			t.Errorf("case %d: parseConfig accepted invalid glob rules %+v", i, br)
		}
		if _, err := wm.prepareConfig(cfg); err == nil {
			t.Errorf("case %d: prepareConfig accepted invalid glob rules %+v", i, br)
		}
	}
}

func TestPinnedGroupWorkspaceAffinity(t *testing.T) {
	t.Setenv("PAPYRWM_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	// Konsole on ws 0 is NOT rule-pinned.
	wm.Workspaces[0].Insert(100, 0, defaultWidthRatioIdx)
	wm.clientMeta[100] = clientAppMeta{Leader: 100, PID: 1111, RulePinned: false}

	// Steam on ws 2 IS rule-pinned.
	wm.Workspaces[2].Insert(200, 0, defaultWidthRatioIdx)
	wm.clientMeta[200] = clientAppMeta{Leader: 200, PID: 2222, RulePinned: true}

	// Non-pinned Konsole should NOT hijack new terminals onto ws 0.
	if ws := wm.findPinnedGroupWorkspace(100, 1111); ws != -1 {
		t.Errorf("non-pinned app returned ws=%d, want -1", ws)
	}
	// Rule-pinned Steam should route matching leader or PID onto ws 2.
	if ws := wm.findPinnedGroupWorkspace(200, 0); ws != 2 {
		t.Errorf("pinned leader returned ws=%d, want 2", ws)
	}
	if ws := wm.findPinnedGroupWorkspace(0, 2222); ws != 2 {
		t.Errorf("pinned PID returned ws=%d, want 2", ws)
	}
	// Disabling window_rules plugin disables pinned-group workspace affinity too.
	if _, err := wm.SetPluginEnabled(pluginIDWindowRules, false, false); err != nil {
		t.Fatal(err)
	}
	if ws := wm.findPinnedGroupWorkspace(200, 2222); ws != -1 {
		t.Errorf("disabled window_rules returned ws=%d, want -1", ws)
	}
}

func TestBuildRestartArgs_AndExecRestart(t *testing.T) {
	if got := buildRestartArgs([]string{"--debug"}); !slices.Equal(got, []string{"--debug", "--no-autostart"}) {
		t.Fatalf("buildRestartArgs([--debug]) = %v", got)
	}
	if got := buildRestartArgs([]string{"--debug", "--no-autostart"}); !slices.Equal(got, []string{"--debug", "--no-autostart"}) {
		t.Fatalf("buildRestartArgs dedup failed: %v", got)
	}

	wm := newWM(nil, DefaultConfig(), 1280, 720)
	var gotArgv []string
	wm.restartExec = func(argv0 string, argv, envv []string) error {
		gotArgv = append([]string(nil), argv...)
		return nil
	}
	if err := wm.execRestart([]string{"--debug"}); err != nil {
		t.Fatalf("execRestart: %v", err)
	}
	if len(gotArgv) < 3 || gotArgv[1] != "--debug" || gotArgv[2] != "--no-autostart" {
		t.Fatalf("unexpected restart argv: %v", gotArgv)
	}
}

func TestPanAndMoveIPCCommands(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.Insert(10, 0, defaultWidthRatioIdx)
	wm.Insert(20, 1, defaultWidthRatioIdx)
	wm.Insert(30, 2, defaultWidthRatioIdx)
	wm.FocusIdx = 0
	wm.publishIPCSnapshot()

	send := func(cmd string) ipcResult {
		t.Helper()
		reqID := wm.ipcNextID.Add(1)
		ch := make(chan ipcResult, 1)
		wm.ipcPending.Store(reqID, ipcCall{cmd: cmd, reply: ch})
		defer wm.ipcPending.Delete(reqID)
		ev := xevent.ClientMessageEvent{
			ClientMessageEvent: &xproto.ClientMessageEvent{
				Data: xproto.ClientMessageDataUnionData32New([]uint32{reqID, 0, 0, 0, 0}),
			},
		}
		wm.handleIPCCommand(ev)
		select {
		case res := <-ch:
			return res
		case <-time.After(500 * time.Millisecond):
			t.Fatalf("timeout waiting for %s", cmd)
			return ipcResult{}
		}
	}

	for _, cmd := range []string{"pan-right", "pan-end", "pan-left", "pan-home", "move-right", "move-left"} {
		if res := send(cmd); !res.ok {
			t.Fatalf("IPC %s failed: %s", cmd, res.err)
		}
	}
	if res := send("pan-end"); !res.ok {
		t.Fatalf("pan-end failed: %s", res.err)
	}
	wm.publishIPCSnapshot()
	srv := &IPCServer{wm: wm}
	raw := srv.dispatch([]byte(`{"command":"list-windows"}`))
	var resp struct {
		OK   bool `json:"ok"`
		Data struct {
			FocusedIdx     int  `json:"focused_idx"`
			CameraIdx      int  `json:"camera_idx"`
			CameraDetached bool `json:"camera_detached"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatalf("unmarshal list-windows: %v", err)
	}
	if !resp.OK || resp.Data.FocusedIdx != 0 || resp.Data.CameraIdx != 2 || !resp.Data.CameraDetached {
		t.Fatalf("unexpected list-windows detached state: %+v", resp)
	}
}
