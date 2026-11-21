//go:build integration

package wm

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/icccm"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"
)

func getCardinalProp(t *testing.T, X *xgbutil.XUtil, win xproto.Window, atom xproto.Atom) uint32 {
	t.Helper()
	r, err := xproto.GetProperty(X.Conn(), false, win, atom, xproto.AtomCardinal, 0, 1).Reply()
	if err != nil {
		t.Fatalf("GetProperty(0x%x, %d): %v", win, atom, err)
	}
	if len(r.Value) < 4 {
		t.Fatalf("GetProperty(0x%x, %d): expected 4 bytes, got %d", win, atom, len(r.Value))
	}
	return binary.LittleEndian.Uint32(r.Value)
}

func TestIntegration_WorkspaceSwitchAndMoveVisibility(t *testing.T) {
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("NewConnDisplay: %v", err)
	}
	defer X.Conn().Close()

	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("client NewConnDisplay: %v", err)
	}
	defer client.Conn().Close()

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	wm := newWM(X, cfg, xvfbWidth, xvfbHeight)
	wm.internAtoms()
	wm.initStipple()
	defer wm.releaseDecorationResources()

	w1, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	w2, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	client.Sync()

	wm.manageWindow(w1.Id, true)
	wm.manageWindow(w2.Id, true)
	X.Sync()

	f1 := wm.Frames[w1.Id]
	f2 := wm.Frames[w2.Id]
	if f1 == nil || f2 == nil {
		t.Fatal("expected both windows to be framed")
	}

	// Move focused window (w2) to workspace 2 (index 1).
	if !wm.MoveFocusedToWorkspace(1) {
		t.Fatal("MoveFocusedToWorkspace(1) failed")
	}
	X.Sync()

	// w2's frame should be unmapped on ws 0, and its _NET_WM_DESKTOP should be 1.
	attrs2, err := xproto.GetWindowAttributes(X.Conn(), f2.FrameID).Reply()
	if err != nil {
		t.Fatal(err)
	}
	if attrs2.MapState != xproto.MapStateUnmapped {
		t.Errorf("moved window frame should be unmapped on ws 0, got MapState=%d", attrs2.MapState)
	}
	if desk := getCardinalProp(t, X, w2.Id, wm.netWMDesktopAtom); desk != 1 {
		t.Errorf("_NET_WM_DESKTOP for w2 = %d, want 1", desk)
	}

	// Switch to workspace 2 (index 1): f1 unmapped, f2 viewable, _NET_CURRENT_DESKTOP = 1.
	if !wm.SwitchWorkspace(1) {
		t.Fatal("SwitchWorkspace(1) failed")
	}
	X.Sync()

	attrs1, err := xproto.GetWindowAttributes(X.Conn(), f1.FrameID).Reply()
	if err != nil {
		t.Fatal(err)
	}
	if attrs1.MapState != xproto.MapStateUnmapped {
		t.Errorf("ws 0 frame f1 should be unmapped after switching to ws 1, got %d", attrs1.MapState)
	}
	attrs2, err = xproto.GetWindowAttributes(X.Conn(), f2.FrameID).Reply()
	if err != nil {
		t.Fatal(err)
	}
	if attrs2.MapState != xproto.MapStateViewable {
		t.Errorf("ws 1 frame f2 should be viewable after switching to ws 1, got %d", attrs2.MapState)
	}
	if cur := getCardinalProp(t, X, X.RootWin(), wm.netCurrentDesktopAtom); cur != 1 {
		t.Errorf("_NET_CURRENT_DESKTOP = %d, want 1", cur)
	}

	// Unmanaging w1 while on ws 1 must still remove w1 cleanly from ws 0.
	wm.unmanage(w1.Id)
	if len(wm.Workspaces[0].Windows) != 0 {
		t.Errorf("expected ws 0 to be empty after unmanage(w1), got %v", wm.Workspaces[0].Windows)
	}
	wm.unmanage(w2.Id)
	wm.releaseDecorationResources()
	assertCleanWMState(t, wm)
}

func TestIntegration_FullscreenDoesNotSwallowUnmap(t *testing.T) {
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("NewConnDisplay: %v", err)
	}
	defer X.Conn().Close()

	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("client NewConnDisplay: %v", err)
	}
	defer client.Conn().Close()

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	wm := newWM(X, cfg, xvfbWidth, xvfbHeight)
	wm.internAtoms()
	wm.initStipple()
	defer wm.releaseDecorationResources()

	w1, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	w2, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	client.Sync()

	wm.manageWindow(w1.Id, true)
	wm.manageWindow(w2.Id, false)
	X.Sync()

	// Toggle fullscreen on w1 on and off — must NOT leak suppressUnmap for w2.
	wm.setFullscreen(w1.Id, true)
	wm.setFullscreen(w1.Id, false)
	X.Sync()

	if count := wm.suppressUnmap[w2.Id]; count != 0 {
		t.Fatalf("fullscreen toggle leaked suppressUnmap[%x]=%d", w2.Id, count)
	}

	// Real UnmapNotify on w2 must unmanage w2 immediately.
	wm.handleUnmapNotify(xevent.UnmapNotifyEvent{
		UnmapNotifyEvent: &xproto.UnmapNotifyEvent{Window: w2.Id},
	})
	if wm.IndexOf(w2.Id) != -1 {
		t.Fatal("w2 was swallowed after fullscreen toggle instead of being unmanaged")
	}
}

func TestIntegration_PanSkipsClientResizeAndExtents(t *testing.T) {
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("NewConnDisplay: %v", err)
	}
	defer X.Conn().Close()

	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("client NewConnDisplay: %v", err)
	}
	defer client.Conn().Close()

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	wm := newWM(X, cfg, xvfbWidth, xvfbHeight)
	wm.internAtoms()
	wm.initStipple()
	defer wm.releaseDecorationResources()

	w1, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	// Listen for PropertyNotify on client side to detect redundant _NET_FRAME_EXTENTS writes.
	if err := xproto.ChangeWindowAttributesChecked(client.Conn(), w1.Id, xproto.CwEventMask,
		[]uint32{xproto.EventMaskPropertyChange}).Check(); err != nil {
		t.Fatal(err)
	}
	client.Sync()

	wm.manageWindow(w1.Id, true)
	X.Sync()

	// Drain initial PropertyNotify events from createFrame / initial Relayout.
	client.Sync()
	for {
		ev, _ := client.Conn().PollForEvent()
		if ev == nil {
			break
		}
	}

	// Simulate a 5-frame horizontal camera pan (only X changes, size unchanged).
	wm.animMu.Lock()
	wm.animating = true
	wm.animMu.Unlock()
	for step := 1; step <= 5; step++ {
		wm.animMu.Lock()
		wm.animCameraX = float64(step * 40)
		wm.animMu.Unlock()
		wm.applyGeometry(false)
	}
	X.Sync()
	client.Sync()

	extentsEvents := 0
	for {
		ev, _ := client.Conn().PollForEvent()
		if ev == nil {
			break
		}
		if pn, ok := ev.(xproto.PropertyNotifyEvent); ok && pn.Atom == wm.netFrameExtentsAtom {
			extentsEvents++
		}
	}
	if extentsEvents != 0 {
		t.Fatalf("move-only camera pan emitted %d _NET_FRAME_EXTENTS PropertyNotify events, want 0", extentsEvents)
	}
}

func TestIntegration_PapyrwmCtlE2E(t *testing.T) {
	if _, err := exec.LookPath("socat"); err != nil {
		ncPath, ncErr := exec.LookPath("nc")
		if ncErr != nil {
			t.Skip("neither socat nor nc installed; skipping papyrwm-ctl E2E test")
		}
		// Alpine's BusyBox nc does not support Unix domain sockets (-U).
		helpOut, _ := exec.Command(ncPath, "-h").CombinedOutput()
		if !strings.Contains(string(helpOut), "-U") {
			t.Skip("installed nc does not support -U (Unix sockets); skipping papyrwm-ctl E2E test")
		}
	}

	disp, stop := startXvfb(t)
	defer stop()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "papyrwm")
	buildCmd := exec.Command("go", "build", "-o", binPath, "./cmd/papyrwm")
	buildCmd.Dir = repoRoot()
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build papyrwm: %v\n%s", err, out)
	}

	runDir := filepath.Join(tmpDir, "run")
	if err := os.MkdirAll(runDir, 0700); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(tmpDir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"animation_duration_ms":0,"workspaces":5}`), 0600); err != nil {
		t.Fatal(err)
	}

	env := append(os.Environ(),
		"DISPLAY="+disp,
		"HOME="+tmpDir,
		"XDG_RUNTIME_DIR="+runDir,
		"PAPYRWM_CONFIG_PATH="+cfgPath,
	)

	wmCmd := exec.Command(binPath)
	wmCmd.Env = env
	if err := wmCmd.Start(); err != nil {
		t.Fatalf("start papyrwm: %v", err)
	}
	defer func() {
		_ = wmCmd.Process.Kill()
		_ = wmCmd.Wait()
	}()

	// Wait for IPC socket to appear.
	dispNum := strings.TrimPrefix(disp, ":")
	sockPath := filepath.Join(runDir, "papyrwm-"+dispNum+".sock")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(sockPath); err == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if _, err := os.Stat(sockPath); err != nil {
		t.Fatalf("IPC socket %s did not appear: %v", sockPath, err)
	}

	ctl := repoRootPath(t, "papyrwm-ctl")
	runCtl := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(ctl, args...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("papyrwm-ctl %v failed: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	// Switch to workspace 2 and verify list-windows reflects it.
	runCtl("workspace", "2")
	out := runCtl("list-windows")
	var resp struct {
		OK   bool `json:"ok"`
		Data struct {
			ActiveWorkspace int `json:"active_workspace"`
			TotalWorkspaces int `json:"total_workspaces"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("unmarshal papyrwm-ctl list-windows %q: %v", out, err)
	}
	if !resp.OK || resp.Data.ActiveWorkspace != 2 || resp.Data.TotalWorkspaces != 5 {
		t.Fatalf("unexpected papyrwm-ctl response: %+v (raw=%s)", resp, out)
	}

	runCtl("cycle-width")
	runCtl("quit")

	done := make(chan error, 1)
	go func() { done <- wmCmd.Wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("papyrwm did not exit cleanly after papyrwm-ctl quit")
	}
}

func createClassClient(t *testing.T, client *xgbutil.XUtil, class string) xproto.Window {
	t.Helper()
	w, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatalf("create client %s: %v", class, err)
	}
	if err := icccm.WmClassSet(client, w.Id, &icccm.WmClass{Instance: strings.ToLower(class), Class: class}); err != nil {
		t.Fatalf("WmClassSet(%s): %v", class, err)
	}
	return w.Id
}

func TestIntegration_PerWorkspaceSessionRoundTrip(t *testing.T) {
	withTempHome(t)
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("NewConnDisplay: %v", err)
	}
	defer X.Conn().Close()

	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("client NewConnDisplay: %v", err)
	}
	defer client.Conn().Close()

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0

	// Phase 1: create windows on ws 0 (2 windows with distinct ratios, focus=1)
	// and ws 2 (1 window), leave active workspace on ws 2, and save session.
	wm1 := newWM(X, cfg, xvfbWidth, xvfbHeight)
	wm1.internAtoms()
	wm1.initStipple()

	wA := createClassClient(t, client, "AlphaApp")
	wB := createClassClient(t, client, "BetaApp")
	wC := createClassClient(t, client, "GammaApp")
	client.Sync()

	wm1.manageWindow(wA, true)
	wm1.CycleWidth() // ratio 2 -> 3 for wA
	wm1.manageWindow(wB, true)
	wm1.CycleWidth() // ratio 2 -> 3
	wm1.CycleWidth() // ratio 3 -> 0 for wB
	wm1.FocusIdx = 1

	wm1.SwitchWorkspace(2)
	wm1.manageWindow(wC, true)
	X.Sync()

	if err := wm1.SaveSession(); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}

	// Verify v2 JSON structure on disk.
	raw, err := os.ReadFile(filepath.Join(configDir(), "session.json"))
	if err != nil {
		t.Fatalf("read session.json: %v", err)
	}
	var saved SessionState
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatalf("unmarshal session.json: %v", err)
	}
	if saved.Version != 2 || saved.ActiveWorkspace != 2 || len(saved.Workspaces) != 2 {
		t.Fatalf("unexpected v2 session: %+v", saved)
	}

	wm1.unmanage(wA)
	wm1.unmanage(wB)
	wm1.unmanage(wC)
	wm1.releaseDecorationResources()
	assertCleanWMState(t, wm1)
	X.Sync()

	// Phase 2: fresh WM loads session and receives windows in reverse order.
	wm2 := newWM(X, cfg, xvfbWidth, xvfbHeight)
	wm2.Exec = mockExecutor{}
	wm2.internAtoms()
	wm2.initStipple()
	defer wm2.releaseDecorationResources()

	wm2.LoadSession()
	if wm2.ActiveWS != 2 {
		t.Fatalf("expected LoadSession to switch immediately to ActiveWS=2, got %d", wm2.ActiveWS)
	}

	rB := createClassClient(t, client, "BetaApp")
	rC := createClassClient(t, client, "GammaApp")
	rA := createClassClient(t, client, "AlphaApp")
	client.Sync()

	// Map out of order: Beta (ws 0, idx 1), Gamma (ws 2, idx 0), Alpha (ws 0, idx 0).
	wm2.manageWindow(rB, true)
	wm2.manageWindow(rC, true)
	wm2.manageWindow(rA, true)
	X.Sync()

	// Verify ws 2 (active): [rC], viewable, _NET_WM_DESKTOP=2.
	if len(wm2.Workspaces[2].Windows) != 1 || wm2.Workspaces[2].Windows[0] != rC {
		t.Fatalf("ws 2 windows = %v, want [%x]", wm2.Workspaces[2].Windows, rC)
	}
	attrsC, err := xproto.GetWindowAttributes(X.Conn(), wm2.Frames[rC].FrameID).Reply()
	if err != nil || attrsC.MapState != xproto.MapStateViewable {
		t.Fatalf("ws 2 restored window frame should be viewable, err=%v state=%v", err, attrsC)
	}
	if d := getCardinalProp(t, X, rC, wm2.netWMDesktopAtom); d != 2 {
		t.Errorf("rC _NET_WM_DESKTOP = %d, want 2", d)
	}

	// Verify ws 0 (inactive): [rA, rB] in restored order, unmapped, ratios & focus preserved.
	ws0 := wm2.Workspaces[0]
	if len(ws0.Windows) != 2 || ws0.Windows[0] != rA || ws0.Windows[1] != rB {
		t.Fatalf("ws 0 restored order = %v, want [%x %x]", ws0.Windows, rA, rB)
	}
	if ws0.FocusIdx != 1 {
		t.Errorf("ws 0 FocusIdx = %d, want 1", ws0.FocusIdx)
	}
	if ws0.RatioIdx(0) != 3 || ws0.RatioIdx(1) != 0 {
		t.Errorf("ws 0 ratios = (%d, %d), want (3, 0)", ws0.RatioIdx(0), ws0.RatioIdx(1))
	}
	for _, w := range []xproto.Window{rA, rB} {
		attrs, err := xproto.GetWindowAttributes(X.Conn(), wm2.Frames[w].FrameID).Reply()
		if err != nil || attrs.MapState != xproto.MapStateUnmapped {
			t.Errorf("inactive ws 0 restored window 0x%x should be unmapped, err=%v state=%v", w, err, attrs)
		}
		if d := getCardinalProp(t, X, w, wm2.netWMDesktopAtom); d != 0 {
			t.Errorf("0x%x _NET_WM_DESKTOP = %d, want 0", w, d)
		}
	}

	// Switching to ws 0 maps rA and rB cleanly.
	wm2.SwitchWorkspace(0)
	X.Sync()
	attrsA, err := xproto.GetWindowAttributes(X.Conn(), wm2.Frames[rA].FrameID).Reply()
	if err != nil || attrsA.MapState != xproto.MapStateViewable {
		t.Errorf("after SwitchWorkspace(0), rA should be viewable, err=%v state=%v", err, attrsA)
	}

	wm2.unmanage(rA)
	wm2.unmanage(rB)
	wm2.unmanage(rC)
	wm2.releaseDecorationResources()
	assertCleanWMState(t, wm2)
}

func TestIntegration_LegacyV1SessionRestore(t *testing.T) {
	withTempHome(t)
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("NewConnDisplay: %v", err)
	}
	defer X.Conn().Close()

	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("client NewConnDisplay: %v", err)
	}
	defer client.Conn().Close()

	v1 := `{"focused_idx":0,"windows":[{"class":"LegacyOne","exec":"one","index":0,"width_ratio_idx":1},{"class":"LegacyTwo","exec":"two","index":1,"width_ratio_idx":3}]}`
	if err := os.WriteFile(filepath.Join(configDir(), "session.json"), []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	wm := newWM(X, cfg, xvfbWidth, xvfbHeight)
	wm.Exec = mockExecutor{}
	wm.internAtoms()
	wm.initStipple()
	defer wm.releaseDecorationResources()

	wm.LoadSession()
	w2 := createClassClient(t, client, "LegacyTwo")
	w1 := createClassClient(t, client, "LegacyOne")
	client.Sync()

	wm.manageWindow(w2, true)
	wm.manageWindow(w1, true)
	X.Sync()

	if wm.ActiveWS != 0 || len(wm.Windows) != 2 || wm.Windows[0] != w1 || wm.Windows[1] != w2 {
		t.Fatalf("legacy v1 restore mismatch: activeWS=%d windows=%v", wm.ActiveWS, wm.Windows)
	}
	if wm.FocusIdx != 0 || wm.windowRatioIdx(0) != 1 || wm.windowRatioIdx(1) != 3 {
		t.Fatalf("legacy v1 focus/ratios mismatch: focus=%d ratios=(%d,%d)", wm.FocusIdx, wm.windowRatioIdx(0), wm.windowRatioIdx(1))
	}

	wm.unmanage(w1)
	wm.unmanage(w2)
	wm.releaseDecorationResources()
	assertCleanWMState(t, wm)
}
