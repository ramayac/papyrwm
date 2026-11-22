//go:build integration

package wm

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/icccm"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/mousebind"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"
)

func createColoredSquare(t *testing.T, client *xgbutil.XUtil, name string, fill uint32) xproto.Window {
	t.Helper()
	w, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatalf("create square %s: %v", name, err)
	}
	if err := xproto.ChangeWindowAttributesChecked(client.Conn(), w.Id, xproto.CwBackPixel, []uint32{fill}).Check(); err != nil {
		t.Fatalf("set fill for %s: %v", name, err)
	}
	if err := ewmh.WmNameSet(client, w.Id, name); err != nil {
		t.Fatalf("WmNameSet(%s): %v", name, err)
	}
	return w.Id
}

// assertSquareOracle verifies all four behavioral oracles after an X11 step:
//  1. Geometry oracle (assertLayoutClean: actual X rects == ComputeLayout)
//  2. Visibility oracle (active workspace frames viewable, inactive unmapped)
//  3. Framebuffer pixel oracle (center pixel of each on-screen square == client fill)
//  4. EWMH oracle (_NET_ACTIVE_WINDOW, _NET_CLIENT_LIST, _NET_CURRENT_DESKTOP, _NET_WM_DESKTOP)
func assertSquareOracle(t *testing.T, X *xgbutil.XUtil, wm *PapyrWM, step string, fills map[xproto.Window]uint32) {
	t.Helper()
	themePump(t, X)

	// 1. Geometry oracle.
	if wm.FullscreenWin == 0 {
		assertLayoutClean(t, X, wm)
	}

	// 2. Visibility + _NET_WM_DESKTOP oracle across all workspaces.
	for wsIdx, ws := range wm.Workspaces {
		for _, w := range ws.Windows {
			f := wm.Frames[w]
			if f == nil {
				t.Fatalf("[%s] window 0x%x missing frame", step, w)
			}
			wantMapped := wsIdx == wm.ActiveWS && (ws.FullscreenWin == 0 || ws.FullscreenWin == w)
			attrs, err := xproto.GetWindowAttributes(X.Conn(), f.FrameID).Reply()
			if err != nil {
				t.Fatalf("[%s] GetWindowAttributes(frame 0x%x): %v", step, f.FrameID, err)
			}
			if wantMapped && attrs.MapState != xproto.MapStateViewable {
				t.Errorf("[%s] ws %d frame 0x%x (client 0x%x) want MapStateViewable, got %d", step, wsIdx, f.FrameID, w, attrs.MapState)
			}
			if !wantMapped && attrs.MapState != xproto.MapStateUnmapped {
				t.Errorf("[%s] ws %d frame 0x%x (client 0x%x) want MapStateUnmapped, got %d", step, wsIdx, f.FrameID, w, attrs.MapState)
			}
			if desk := getCardinalProp(t, X, w, wm.netWMDesktopAtom); int(desk) != wsIdx {
				t.Errorf("[%s] client 0x%x _NET_WM_DESKTOP=%d, want %d", step, w, desk, wsIdx)
			}
		}
	}

	// 3. EWMH root oracle.
	if cur := getCardinalProp(t, X, X.RootWin(), wm.netCurrentDesktopAtom); int(cur) != wm.ActiveWS {
		t.Errorf("[%s] _NET_CURRENT_DESKTOP=%d, want %d", step, cur, wm.ActiveWS)
	}
	clientList, err := ewmh.ClientListGet(X)
	if err != nil {
		t.Fatalf("[%s] ClientListGet: %v", step, err)
	}
	wantAll := wm.allWindows()
	if len(clientList) != len(wantAll) {
		t.Errorf("[%s] _NET_CLIENT_LIST len=%d, want %d", step, len(clientList), len(wantAll))
	}
	activeWin, err := ewmh.ActiveWindowGet(X)
	if err != nil {
		t.Fatalf("[%s] ActiveWindowGet: %v", step, err)
	}
	var wantActive xproto.Window
	if len(wm.Windows) > 0 && wm.FocusIdx >= 0 && wm.FocusIdx < len(wm.Windows) {
		wantActive = wm.Windows[wm.FocusIdx]
	}
	if activeWin != wantActive {
		t.Errorf("[%s] _NET_ACTIVE_WINDOW=0x%x, want 0x%x", step, activeWin, wantActive)
	}

	// 4. Framebuffer pixel oracle: every visible non-minimized on-screen square
	// must render its own fill color at its center (no occlusion or clipping).
	img := captureRoot(t, X)
	placements := wm.activeWS().ComputeLayout(wm.layoutParams(), wm.cameraX())
	for _, pl := range placements {
		if !pl.Mapped || pl.Minimized {
			continue
		}
		cx := pl.X + pl.W/2
		cy := pl.Y + pl.H/2
		if cx < 0 || cx >= wm.ScreenWidth || cy < 0 || cy >= wm.ScreenHeight {
			continue
		}
		wantRGB := rgb(fills[pl.Client])
		c := img.RGBAAt(cx, cy)
		gotRGB := uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
		if gotRGB != wantRGB {
			t.Errorf("[%s] square 0x%x center (%d,%d) pixel=%06x, want %06x", step, pl.Client, cx, cy, gotRGB, wantRGB)
		}
	}
}

func TestIntegration_MovingSquares(t *testing.T) {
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
	wm.setupRootBackground()
	wm.setNumberOfDesktopsHint()
	wm.setCurrentDesktopHint()
	defer wm.releaseDecorationResources()

	fills := map[xproto.Window]uint32{}
	specs := []struct {
		name string
		fill uint32
	}{
		{"red", 0xffcc3333},
		{"green", 0xff33aa33},
		{"blue", 0xff3366cc},
		{"yellow", 0xffddaa22},
	}
	var wins []xproto.Window
	for _, s := range specs {
		w := createColoredSquare(t, client, s.name, s.fill)
		fills[w] = s.fill
		wins = append(wins, w)
	}
	client.Sync()

	// Step 1: map 4 colored squares onto ws 0.
	for _, w := range wins {
		wm.manageWindow(w, true)
	}
	assertSquareOracle(t, X, wm, "initial-4-squares", fills)

	// Step 2: scroll left and right.
	wm.ScrollLeft()
	assertSquareOracle(t, X, wm, "scroll-left", fills)
	wm.ScrollLeft()
	assertSquareOracle(t, X, wm, "scroll-left-2", fills)
	wm.ScrollRight()
	assertSquareOracle(t, X, wm, "scroll-right", fills)

	// Step 3: cycle width on focused square.
	wm.CycleWidth()
	assertSquareOracle(t, X, wm, "cycle-width", fills)

	// Step 4: minimize and unminimize focused square.
	focused := wm.Windows[wm.FocusIdx]
	wm.toggleMinimize(wm.Frames[focused])
	assertSquareOracle(t, X, wm, "minimize", fills)
	wm.toggleMinimize(wm.Frames[focused])
	assertSquareOracle(t, X, wm, "unminimize", fills)

	// Step 5: fullscreen on and off.
	wm.setFullscreen(focused, true)
	assertSquareOracle(t, X, wm, "fullscreen-on", fills)
	wm.setFullscreen(focused, false)
	assertSquareOracle(t, X, wm, "fullscreen-off", fills)

	// Step 6: move focused square to workspace 2 and switch there.
	wm.MoveFocusedToWorkspace(2)
	assertSquareOracle(t, X, wm, "move-to-ws-2", fills)
	wm.SwitchWorkspace(2)
	assertSquareOracle(t, X, wm, "switch-to-ws-2", fills)
	wm.CycleWidth()
	assertSquareOracle(t, X, wm, "cycle-width-ws-2", fills)

	// Step 7: switch back to ws 0 and hot-reload themes.
	wm.SwitchWorkspace(0)
	assertSquareOracle(t, X, wm, "switch-back-ws-0", fills)

	for _, themeName := range []string{"windowmaker", "motif"} {
		nextCfg := wm.Cfg
		nextCfg.Appearance.Theme = themeName
		if err := wm.applyConfig(nextCfg); err != nil {
			t.Fatalf("applyConfig(%s): %v", themeName, err)
		}
		assertSquareOracle(t, X, wm, "theme-"+themeName, fills)
	}

	// Step 8: close a square on active ws 0 and one on inactive ws 2 (simulating
	// real client destruction before unmanage).
	xproto.DestroyWindow(client.Conn(), wins[0])
	client.Sync()
	wm.unmanage(wins[0])
	assertSquareOracle(t, X, wm, "unmanage-active-ws", fills)

	xproto.DestroyWindow(client.Conn(), focused)
	client.Sync()
	wm.unmanage(focused)
	assertSquareOracle(t, X, wm, "unmanage-inactive-ws", fills)

	// Teardown remaining squares and verify clean WM state.
	for _, w := range wm.allWindows() {
		wm.unmanage(w)
	}
	wm.releaseDecorationResources()
	assertCleanWMState(t, wm)
}

func TestIntegration_FloatingOverrideRedirectAndTransient(t *testing.T) {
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

	// Normal managed parent window.
	parent := createColoredSquare(t, client, "parent", 0xff33aa33)

	// Override-redirect popup (e.g. dmenu/tooltip).
	orWin, err := xproto.NewWindowId(client.Conn())
	if err != nil {
		t.Fatal(err)
	}
	if err := xproto.CreateWindowChecked(client.Conn(), client.Screen().RootDepth,
		orWin, client.RootWin(), 50, 50, 200, 30, 0,
		xproto.WindowClassInputOutput, client.Screen().RootVisual,
		xproto.CwOverrideRedirect, []uint32{1}).Check(); err != nil {
		t.Fatal(err)
	}

	// Transient dialog (WM_TRANSIENT_FOR -> parent).
	dialog, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	if err := icccm.WmTransientForSet(client, dialog.Id, parent); err != nil {
		t.Fatal(err)
	}
	client.Sync()

	wm.manageWindow(parent, true)
	wm.manageWindow(orWin, true)
	wm.manageWindow(dialog.Id, true)
	X.Sync()

	if len(wm.Windows) != 1 || wm.Windows[0] != parent {
		t.Fatalf("expected only parent in wm.Windows, got %v", wm.Windows)
	}
	if wm.Frames[orWin] != nil || wm.Frames[dialog.Id] != nil {
		t.Fatal("override-redirect and transient dialog must not be framed")
	}

	// Both floating windows should be mapped on the X server.
	for name, id := range map[string]xproto.Window{"override-redirect": orWin, "transient-dialog": dialog.Id} {
		attrs, err := xproto.GetWindowAttributes(X.Conn(), id).Reply()
		if err != nil || attrs.MapState != xproto.MapStateViewable {
			t.Errorf("%s 0x%x should be viewable, err=%v state=%v", name, id, err, attrs)
		}
	}

	wm.unmanage(parent)
	wm.releaseDecorationResources()
	assertCleanWMState(t, wm)
}

func TestIntegration_NetWMStateFullscreenMessage(t *testing.T) {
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

	w1 := createColoredSquare(t, client, "one", 0xffcc3333)
	w2 := createColoredSquare(t, client, "two", 0xff33aa33)
	client.Sync()

	wm.manageWindow(w1, true)
	wm.manageWindow(w2, false)
	X.Sync()

	sendFS := func(win xproto.Window, action uint32) {
		wm.handleNetWMState(xevent.ClientMessageEvent{
			ClientMessageEvent: &xproto.ClientMessageEvent{
				Window: win,
				Type:   wm.netWMStateAtom,
				Data:   xproto.ClientMessageDataUnionData32New([]uint32{action, uint32(wm.netWMStateFullscreenAtom), 0, 0, 0}),
			},
		})
		X.Sync()
	}

	// _NET_WM_STATE_ADD (1)
	sendFS(w1, 1)
	if wm.FullscreenWin != w1 {
		t.Fatalf("expected FullscreenWin=0x%x after ADD, got 0x%x", w1, wm.FullscreenWin)
	}
	g, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(wm.Frames[w1].FrameID)).Reply()
	if err != nil || int(g.Width) != xvfbWidth || int(g.Height) != xvfbHeight {
		t.Fatalf("fullscreen frame geometry = %dx%d, want %dx%d", g.Width, g.Height, xvfbWidth, xvfbHeight)
	}
	attrs2, err := xproto.GetWindowAttributes(X.Conn(), wm.Frames[w2].FrameID).Reply()
	if err != nil || attrs2.MapState != xproto.MapStateUnmapped {
		t.Errorf("sibling w2 should be unmapped during fullscreen, got %v", attrs2)
	}

	// _NET_WM_STATE_TOGGLE (2) -> disables fullscreen
	sendFS(w1, 2)
	if wm.FullscreenWin != 0 {
		t.Fatalf("expected FullscreenWin=0 after TOGGLE off, got 0x%x", wm.FullscreenWin)
	}
	attrs2, err = xproto.GetWindowAttributes(X.Conn(), wm.Frames[w2].FrameID).Reply()
	if err != nil || attrs2.MapState != xproto.MapStateViewable {
		t.Errorf("sibling w2 should remap after fullscreen off, got %v", attrs2)
	}

	// _NET_WM_STATE_TOGGLE (2) -> enables, then _NET_WM_STATE_REMOVE (0) -> disables
	sendFS(w1, 2)
	if wm.FullscreenWin != w1 {
		t.Fatalf("expected FullscreenWin=0x%x after TOGGLE on", w1)
	}
	sendFS(w1, 0)
	if wm.FullscreenWin != 0 {
		t.Fatalf("expected FullscreenWin=0 after REMOVE")
	}

	wm.unmanage(w1)
	wm.unmanage(w2)
	wm.releaseDecorationResources()
	assertCleanWMState(t, wm)
}

func TestIntegration_WMDeleteWindowVsKillClient(t *testing.T) {
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("NewConnDisplay: %v", err)
	}
	defer X.Conn().Close()

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	wm := newWM(X, cfg, xvfbWidth, xvfbHeight)
	wm.internAtoms()
	wm.initStipple()
	defer wm.releaseDecorationResources()

	// Client 1 advertises WM_DELETE_WINDOW -> should receive ClientMessage, stay alive.
	c1, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatal(err)
	}
	defer c1.Conn().Close()
	w1, err := xwindow.Create(c1, c1.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	var protoBytes [4]byte
	binary.LittleEndian.PutUint32(protoBytes[:], uint32(wm.wmDeleteWindowAtom))
	if err := xproto.ChangePropertyChecked(c1.Conn(), xproto.PropModeReplace, w1.Id,
		wm.wmProtocolsAtom, xproto.AtomAtom, 32, 1, protoBytes[:]).Check(); err != nil {
		t.Fatal(err)
	}
	c1.Sync()

	wm.sendDeleteWindow(w1.Id)
	X.Sync()
	c1.Sync()

	gotDelete := false
	for {
		ev, _ := c1.Conn().PollForEvent()
		if ev == nil {
			break
		}
		if cm, ok := ev.(xproto.ClientMessageEvent); ok &&
			cm.Type == wm.wmProtocolsAtom &&
			xproto.Atom(cm.Data.Data32[0]) == wm.wmDeleteWindowAtom {
			gotDelete = true
		}
	}
	if !gotDelete {
		t.Fatal("client advertising WM_DELETE_WINDOW did not receive WM_DELETE_WINDOW ClientMessage")
	}

	// Client 2 does NOT advertise WM_DELETE_WINDOW -> KillClient disconnects it.
	c2, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Conn().Close()
	w2, err := xwindow.Create(c2, c2.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	c2.Sync()

	wm.sendDeleteWindow(w2.Id)
	X.Sync()

	// After KillClient, w2 must no longer exist on the X server.
	deadline := time.Now().Add(1 * time.Second)
	destroyed := false
	for time.Now().Before(deadline) {
		if _, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(w2.Id)).Reply(); err != nil {
			destroyed = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !destroyed {
		t.Fatal("client without WM_DELETE_WINDOW was not killed by KillClient fallback")
	}
}

func TestIntegration_RandRScreenResize(t *testing.T) {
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

	w1 := createColoredSquare(t, client, "one", 0xffcc3333)
	w2 := createColoredSquare(t, client, "two", 0xff33aa33)
	client.Sync()
	wm.manageWindow(w1, true)
	wm.manageWindow(w2, false)
	X.Sync()

	for _, sz := range [][2]int{{1024, 600}, {1440, 900}, {xvfbWidth, xvfbHeight}} {
		wm.ScreenWidth, wm.ScreenHeight = sz[0], sz[1]
		wm.Relayout()
		X.Sync()
		assertLayoutClean(t, X, wm)
	}

	wm.unmanage(w1)
	wm.unmanage(w2)
	wm.releaseDecorationResources()
	assertCleanWMState(t, wm)
}

func TestIntegration_MultiWindowPapyrwmCtlE2E(t *testing.T) {
	if _, err := exec.LookPath("socat"); err != nil {
		ncPath, ncErr := exec.LookPath("nc")
		if ncErr != nil {
			t.Skip("neither socat nor nc installed; skipping multi-window papyrwm-ctl E2E test")
		}
		helpOut, _ := exec.Command(ncPath, "-h").CombinedOutput()
		if !strings.Contains(string(helpOut), "-U") {
			t.Skip("installed nc does not support -U (Unix sockets); skipping multi-window papyrwm-ctl E2E test")
		}
	}

	disp, stop := startXvfb(t)
	defer stop()

	tmpDir := t.TempDir()
	wmBin := filepath.Join(tmpDir, "papyrwm")
	mockBin := filepath.Join(tmpDir, "papyr-mock")
	for bin, pkg := range map[string]string{wmBin: "./cmd/papyrwm", mockBin: "./cmd/papyr-mock"} {
		cmd := exec.Command("go", "build", "-o", bin, pkg)
		cmd.Dir = repoRoot()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", pkg, err, out)
		}
	}

	runDir := filepath.Join(tmpDir, "run")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(tmpDir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"animation_duration_ms":0,"workspaces":5}`), 0o600); err != nil {
		t.Fatal(err)
	}

	env := append(os.Environ(),
		"DISPLAY="+disp,
		"HOME="+tmpDir,
		"XDG_RUNTIME_DIR="+runDir,
		"PAPYRWM_CONFIG_PATH="+cfgPath,
	)

	wmCmd := exec.Command(wmBin)
	wmCmd.Env = env
	if err := wmCmd.Start(); err != nil {
		t.Fatalf("start papyrwm: %v", err)
	}
	defer func() {
		_ = wmCmd.Process.Kill()
		_ = wmCmd.Wait()
	}()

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

	// Launch 2 papyr-mock clients into the live WM.
	var mocks []*exec.Cmd
	for _, name := range []string{"red", "green"} {
		c := exec.Command(mockBin, "-name", name)
		c.Env = env
		if err := c.Start(); err != nil {
			t.Fatalf("start papyr-mock %s: %v", name, err)
		}
		mocks = append(mocks, c)
	}
	defer func() {
		for _, c := range mocks {
			_ = c.Process.Kill()
			_ = c.Wait()
		}
	}()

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

	type listResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Total           int `json:"total"`
			FocusedIdx      int `json:"focused_idx"`
			ActiveWorkspace int `json:"active_workspace"`
		} `json:"data"`
	}
	pollList := func(wantTotal int) listResp {
		t.Helper()
		dl := time.Now().Add(5 * time.Second)
		for time.Now().Before(dl) {
			raw := runCtl("list-windows")
			var r listResp
			if err := json.Unmarshal([]byte(raw), &r); err == nil && r.OK && r.Data.Total == wantTotal {
				return r
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for total=%d windows", wantTotal)
		return listResp{}
	}

	// Wait for both mock clients to be managed on workspace 1.
	r := pollList(2)
	if r.Data.ActiveWorkspace != 1 {
		t.Fatalf("expected active_workspace=1, got %d", r.Data.ActiveWorkspace)
	}

	// Focus navigation + get-focused + cycle-width.
	runCtl("focus-left")
	if got := pollList(2).Data.FocusedIdx; got != 0 {
		t.Fatalf("after focus-left, focused_idx=%d want 0", got)
	}
	runCtl("focus-right")
	if got := pollList(2).Data.FocusedIdx; got != 1 {
		t.Fatalf("after focus-right, focused_idx=%d want 1", got)
	}
	if out := runCtl("get-focused"); !strings.Contains(out, `"ok":true`) {
		t.Fatalf("get-focused unexpected output: %s", out)
	}
	runCtl("cycle-width")

	// Move focused window to workspace 2 and verify both workspaces.
	runCtl("move-to-workspace", "2")
	pollList(1)
	runCtl("workspace", "2")
	r2 := pollList(1)
	if r2.Data.ActiveWorkspace != 2 {
		t.Fatalf("expected active_workspace=2, got %d", r2.Data.ActiveWorkspace)
	}

	// Save v2 multi-workspace session and verify file on disk.
	runCtl("save-session")
	if _, err := os.Stat(filepath.Join(tmpDir, ".config", "papyrwm", "session.json")); err != nil {
		t.Fatalf("session.json not written by papyrwm-ctl save-session: %v", err)
	}

	// Close window on workspace 2 and quit cleanly.
	runCtl("close-window")
	pollList(0)
	runCtl("quit")

	done := make(chan error, 1)
	go func() { done <- wmCmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("papyrwm exited with error after papyrwm-ctl quit: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("papyrwm did not exit cleanly after papyrwm-ctl quit")
	}
}

// TestIntegration_EventLoopEndToEnd runs a full in-process WM event loop
// (initEWMH, connectRootEvents, initStartupTheme, adoptExistingWindows,
// StartIPC, xevent.Main) against Xvfb and drives every IPC command over a real
// Unix socket, plus window adoption, ConfigureRequest, DestroyNotify,
// _NET_WM_PID resolveExec, and clean Quit().
func TestIntegration_EventLoopEndToEnd(t *testing.T) {
	tmpHome := withTempHome(t)
	cfgPath := filepath.Join(tmpHome, ".config", "papyrwm", "config.json")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte(`{"animation_duration_ms":0,"workspaces":5}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PAPYRWM_CONFIG_PATH", cfgPath)

	disp, stop := startXvfb(t)
	defer stop()

	// Pre-create and map a viewable client BEFORE the WM starts so
	// adoptExistingWindows() exercises real adoption.
	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Conn().Close()

	preWin := createColoredSquare(t, client, "pre-existing", 0xffcc3333)
	if err := icccm.WmClassSet(client, preWin, &icccm.WmClass{Instance: "pre", Class: "PreApp"}); err != nil {
		t.Fatal(err)
	}
	if err := ewmh.WmPidSet(client, preWin, uint(os.Getpid())); err != nil {
		t.Fatal(err)
	}
	xproto.MapWindow(client.Conn(), preWin)
	client.Sync()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatal(err)
	}
	keybind.Initialize(X)
	mousebind.Initialize(X)

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	wm := newWM(X, cfg, xvfbWidth, xvfbHeight)
	wm.Exec = mockExecutor{}
	wm.internAtoms()
	wm.initEWMH()
	wm.connectRootEvents()
	wm.initStartupTheme()
	wm.initStipple()
	wm.setupRootBackground()
	wm.adoptExistingWindows()

	// Verify resolveExecArgs reads /proc/<pid>/cmdline via _NET_WM_PID.
	if cmdline, _ := resolveExecArgs(X, preWin, "PreApp"); cmdline == "" || cmdline == "preapp" {
		t.Errorf("expected resolveExecArgs via _NET_WM_PID to return test binary cmdline, got %q", cmdline)
	}

	sock := filepath.Join(t.TempDir(), "papyrwm-e2e.sock")
	srv, err := StartIPC(wm, sock)
	if err != nil {
		t.Fatalf("StartIPC: %v", err)
	}
	wm.ipcServer = srv
	defer srv.Stop()

	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		xevent.Main(X)
		wm.xDead.Store(true)
	}()

	// Open a persistent Unix socket connection and send newline-delimited JSON commands.
	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial IPC: %v", err)
	}
	defer conn.Close()
	reader := bufio.NewScanner(conn)
	sendIPC := func(payload string) ipcResponse {
		t.Helper()
		if _, err := conn.Write([]byte(payload + "\n")); err != nil {
			t.Fatalf("write IPC %s: %v", payload, err)
		}
		if !reader.Scan() {
			t.Fatalf("EOF reading IPC response for %s", payload)
		}
		var resp ipcResponse
		if err := json.Unmarshal(reader.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal IPC response %q: %v", reader.Text(), err)
		}
		return resp
	}

	// Verify preWin was adopted and visible via list-windows & get-focused.
	if r := sendIPC(`{"command":"list-windows"}`); !r.OK {
		t.Fatalf("list-windows failed: %+v", r)
	}
	if r := sendIPC(`{"command":"get-focused"}`); !r.OK {
		t.Fatalf("get-focused failed: %+v", r)
	}

	// Map a second window on its own X connection while event loop is live
	// (hits MapRequestFun) so KillClient on preWin doesn't sever w2's connection.
	client2, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatal(err)
	}
	defer client2.Conn().Close()
	w2 := createColoredSquare(t, client2, "second", 0xff33aa33)
	if err := icccm.WmClassSet(client2, w2, &icccm.WmClass{Instance: "two", Class: "TwoApp"}); err != nil {
		t.Fatal(err)
	}
	xproto.MapWindow(client2.Conn(), w2)
	// Also send a ConfigureRequest on managed w2 (hits ConfigureRequestFun -> sendSyntheticConfigure).
	xproto.ConfigureWindow(client2.Conn(), w2, xproto.ConfigWindowWidth, []uint32{222})
	client2.Sync()

	// Wait until list-windows reports 2 windows.
	dl := time.Now().Add(3 * time.Second)
	for time.Now().Before(dl) {
		r := sendIPC(`{"command":"list-windows"}`)
		if strings.Contains(string(r.Data), `"total":2`) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	// Drive every mutating IPC command through the live event loop.
	for _, cmd := range []string{
		`{"command":"focus-left"}`,
		`{"command":"focus-right"}`,
		`{"command":"cycle-width"}`,
		`{"command":"save-session"}`,
		`{"command":"reload"}`,
		`{"command":"move-to-workspace","arg":2}`,
		`{"command":"workspace","arg":2}`,
		`{"command":"workspace","arg":1}`,
		`{"command":"close-window"}`,
		`{"command":"clear-session"}`,
	} {
		if r := sendIPC(cmd); !r.OK {
			t.Errorf("IPC %s failed: %+v", cmd, r)
		}
	}
	if r := sendIPC(`{"command":"unknown-command"}`); r.OK {
		t.Error("expected unknown-command to fail")
	}

	// Destroy w2 on the client side to exercise DestroyNotifyFun -> handleDestroyNotify.
	xproto.DestroyWindow(client2.Conn(), w2)
	client2.Sync()

	// Send quit via IPC and verify xevent.Main exits cleanly.
	if r := sendIPC(`{"command":"quit"}`); !r.OK {
		t.Fatalf("IPC quit failed: %+v", r)
	}
	select {
	case <-loopDone:
	case <-time.After(4 * time.Second):
		t.Fatal("xevent.Main did not exit after IPC quit")
	}
	X.Conn().Close()
}

func TestIntegration_InitStartupThemeFallback(t *testing.T) {
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatal(err)
	}
	defer X.Conn().Close()

	cfg := DefaultConfig()
	wm := newWM(X, cfg, xvfbWidth, xvfbHeight)
	// Point to a non-existent font file with TrueType enabled -> initStartupTheme
	// must fall back to core fixed font and keep the theme usable.
	wm.Theme.Font = fontSpec{Enabled: true, Source: fontSourceFile, File: "/nonexistent/missing.ttf", SizePx: 13}
	wm.initStartupTheme()
	defer wm.releaseDecorationResources()

	if wm.titleFont == nil || wm.Theme.Font.Enabled {
		t.Fatalf("expected fallback to core fixed font, got titleFont=%v font=%+v", wm.titleFont, wm.Theme.Font)
	}
}

func TestIntegration_UnframedWorkspaceAndSyntheticConfigure(t *testing.T) {
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatal(err)
	}
	defer X.Conn().Close()

	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Conn().Close()

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	wm := newWM(X, cfg, xvfbWidth, xvfbHeight)
	wm.internAtoms()

	w := createColoredSquare(t, client, "unframed", 0xff33aa33)
	xproto.MapWindow(client.Conn(), w)
	client.Sync()

	// Insert unframed window directly into ws 0.
	wm.Insert(w, 0, defaultWidthRatioIdx)
	wm.sendSyntheticConfigure(w)
	wm.SwitchWorkspace(1)
	X.Sync()
	attrs, err := xproto.GetWindowAttributes(X.Conn(), w).Reply()
	if err != nil || attrs.MapState != xproto.MapStateUnmapped {
		t.Errorf("unframed window should be unmapped after SwitchWorkspace(1), err=%v state=%v", err, attrs)
	}
	wm.SwitchWorkspace(0)
	X.Sync()
	attrs, err = xproto.GetWindowAttributes(X.Conn(), w).Reply()
	if err != nil || attrs.MapState != xproto.MapStateViewable {
		t.Errorf("unframed window should remap after SwitchWorkspace(0), err=%v state=%v", err, attrs)
	}
}

// TestIntegration_RunInProcess runs the full in-process run("--debug")
// entrypoint against Xvfb, exercises IPC edge cases (empty get-focused,
// malformed JSON, out-of-range workspace args), and verifies clean shutdown.
func TestIntegration_RunInProcess(t *testing.T) {
	tmpHome := withTempHome(t)
	runtimeDir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	cfgPath := filepath.Join(tmpHome, ".config", "papyrwm", "config.json")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte(`{"animation_duration_ms":0,"workspaces":5}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PAPYRWM_CONFIG_PATH", cfgPath)

	disp, stop := startXvfb(t)
	defer stop()
	t.Setenv("DISPLAY", disp)

	runErr := make(chan error, 1)
	go func() {
		runErr <- run([]string{"--debug"}, "test", "deadbeef", "now")
	}()

	sock := ipcSocketPath()
	dl := time.Now().Add(5 * time.Second)
	for time.Now().Before(dl) {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial %s: %v", sock, err)
	}
	defer conn.Close()
	reader := bufio.NewScanner(conn)
	send := func(line string) ipcResponse {
		t.Helper()
		if _, err := conn.Write([]byte(line + "\n")); err != nil {
			t.Fatalf("write %q: %v", line, err)
		}
		if !reader.Scan() {
			t.Fatalf("EOF reading response for %q", line)
		}
		var r ipcResponse
		if err := json.Unmarshal(reader.Bytes(), &r); err != nil {
			t.Fatalf("unmarshal %q: %v", reader.Text(), err)
		}
		return r
	}

	// Empty-workspace get-focused + malformed JSON + out-of-range workspace args.
	if r := send(`{"command":"get-focused"}`); r.OK || r.Error != "no window focused" {
		t.Errorf("empty get-focused: got %+v, want error 'no window focused'", r)
	}
	if r := send(`{not-json`); r.OK {
		t.Error("expected malformed JSON to return error")
	}
	if r := send(`{"command":"workspace","arg":99}`); r.OK {
		t.Error("expected out-of-range workspace to fail")
	}
	if r := send(`{"command":"move-to-workspace","arg":0}`); r.OK {
		t.Error("expected out-of-range move-to-workspace to fail")
	}
	if r := send(`{"command":"quit"}`); !r.OK {
		t.Fatalf("quit failed: %+v", r)
	}

	select {
	case err := <-runErr:
		if err != nil {
			t.Fatalf("run() returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run() did not exit after IPC quit")
	}

	debugLog := filepath.Join(tmpHome, ".config", "papyrwm", "debug.log")
	if info, err := os.Stat(debugLog); err != nil || info.Size() == 0 {
		t.Errorf("expected non-empty debug.log, err=%v info=%v", err, info)
	}
}

// TestIntegration_RootEventsAndGracefulQuit drives root event handlers
// (background scroll, drag-to-reorder MotionNotify+ButtonRelease, RandR
// ConfigureNotify, unmanaged ConfigureRequest), normal DestroyNotify, and
// graceful Quit with a fullscreen WM_DELETE_WINDOW client.
func TestIntegration_RootEventsAndGracefulQuit(t *testing.T) {
	withTempHome(t)
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatal(err)
	}
	defer X.Conn().Close()
	keybind.Initialize(X)
	mousebind.Initialize(X)

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	wm := newWM(X, cfg, xvfbWidth, xvfbHeight)
	wm.internAtoms()
	wm.initEWMH()
	wm.connectRootEvents()
	wm.initStartupTheme()
	wm.initStipple()
	wm.setupRootBackground()

	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Conn().Close()

	// Create 3 windows: w1 & w2 for scroll/drag/destroy, w3 for graceful quit.
	w1 := createColoredSquare(t, client, "one", 0xffcc3333)
	w2 := createColoredSquare(t, client, "two", 0xff33aa33)
	w3 := createColoredSquare(t, client, "three", 0xff3366cc)
	// Give w3 WM_DELETE_WINDOW so Quit() sends WM_DELETE_WINDOW instead of KillClient.
	if err := icccm.WmProtocolsSet(client, w3, []string{"WM_DELETE_WINDOW"}); err != nil {
		t.Fatal(err)
	}
	// Also create an unmanaged window to trigger unmanaged ConfigureRequest.
	unmanaged := createColoredSquare(t, client, "unmanaged", 0xff999999)

	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		xevent.Main(X)
		wm.xDead.Store(true)
	}()

	for _, w := range []xproto.Window{w1, w2, w3} {
		xproto.MapWindow(client.Conn(), w)
	}
	xproto.ConfigureWindow(client.Conn(), unmanaged, xproto.ConfigWindowWidth, []uint32{150})
	client.Sync()

	// Wait until all 3 windows are managed via IPC snapshot.
	dl := time.Now().Add(3 * time.Second)
	for time.Now().Before(dl) {
		if snap := wm.ipcSnap.Load(); snap != nil && len(snap.Windows) == 3 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if snap := wm.ipcSnap.Load(); snap == nil || len(snap.Windows) != 3 {
		t.Fatalf("expected 3 managed windows, got %+v", snap)
	}

	// Dispatch root ButtonPress (scroll 4 & 5), MotionNotify (drag right & left),
	// ButtonRelease (drag end), and ConfigureNotify (RandR resize) through xevent.
	root := X.RootWin()
	sendEv := func(evBytes string, mask uint32) {
		xproto.SendEvent(client.Conn(), false, root, mask, evBytes)
		client.Sync()
	}
	sendEv(string(xproto.ButtonPressEvent{Detail: 4, Root: root, Event: root, Child: 0}.Bytes()), xproto.EventMaskButtonPress)
	sendEv(string(xproto.ButtonPressEvent{Detail: 5, Root: root, Event: root, Child: 0}.Bytes()), xproto.EventMaskButtonPress)
	sendEv(string(xproto.ConfigureNotifyEvent{Event: root, Window: root, Width: 1400, Height: 800}.Bytes()), xproto.EventMaskStructureNotify)
	sendEv(string(xproto.ButtonReleaseEvent{Detail: 1, Root: root, Event: root}.Bytes()), xproto.EventMaskButtonRelease)

	// Destroy w1 & w2 on the client side -> exercises handleDestroyNotify normal path.
	xproto.DestroyWindow(client.Conn(), w1)
	xproto.DestroyWindow(client.Conn(), w2)
	client.Sync()

	dl = time.Now().Add(3 * time.Second)
	for time.Now().Before(dl) {
		if snap := wm.ipcSnap.Load(); snap != nil && len(snap.Windows) == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	// Put w3 into fullscreen via _NET_WM_STATE ClientMessage, then request quit
	// via postIPCCommand("quit") (exercises postIPCCommand + Quit fullscreen exit
	// + WM_DELETE_WINDOW + handleDestroyNotify early finishQuit).
	if cm, err := xevent.NewClientMessage(32, w3, wm.netWMStateAtom, 1, int(wm.netWMStateFullscreenAtom), 0, 1, 0); err == nil {
		xproto.SendEvent(client.Conn(), false, root,
			xproto.EventMaskSubstructureRedirect|xproto.EventMaskSubstructureNotify,
			string(cm.Bytes()))
		client.Sync()
	}

	quitCh := make(chan bool, 1)
	go func() {
		ok, _ := wm.postIPCCommand("quit")
		quitCh <- ok
	}()
	if !<-quitCh {
		t.Fatal("postIPCCommand(quit) returned false")
	}
	// Close w3 promptly in response to WM_DELETE_WINDOW -> triggers finishQuit("all windows closed").
	xproto.DestroyWindow(client.Conn(), w3)
	client.Sync()

	select {
	case <-loopDone:
	case <-time.After(4 * time.Second):
		t.Fatal("xevent.Main did not exit after all windows closed during Quit")
	}
}
