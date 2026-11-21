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
