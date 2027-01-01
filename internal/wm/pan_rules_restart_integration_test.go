//go:build integration

package wm

import (
	"encoding/binary"
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/icccm"
	"github.com/jezek/xgbutil/xwindow"
)

func TestIntegration_DecoupledPanningKeepsX11Focus(t *testing.T) {
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("NewConnDisplay: %v", err)
	}
	defer X.Conn().Close()

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	wm := newIntegrationWMWith(X, cfg)
	wm.internAtoms()
	wm.initStartupTheme()
	wm.initStipple()
	wm.setupRootBackground()
	defer func() {
		for _, w := range append([]xproto.Window(nil), wm.allWindows()...) {
			wm.unmanage(w)
		}
		wm.releaseDecorationResources()
		assertCleanWMState(t, wm)
	}()

	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("client conn: %v", err)
	}
	defer client.Conn().Close()

	var wins []xproto.Window
	for i := 0; i < 3; i++ {
		w, err := xwindow.Create(client, X.RootWin())
		if err != nil {
			t.Fatalf("create window %d: %v", i, err)
		}
		w.Resize(400, 400)
		w.Map()
		wins = append(wins, w.Id)
	}
	client.Sync()

	for _, id := range wins {
		wm.manageWindow(id, true)
	}
	wm.focusAndAnimate(0)
	X.Sync()

	focusedBefore, err := xproto.GetInputFocus(X.Conn()).Reply()
	if err != nil || focusedBefore.Focus != wins[0] {
		t.Fatalf("expected initial X11 focus on wins[0]=0x%x, got 0x%x (err=%v)", wins[0], focusedBefore.Focus, err)
	}

	// Pan right & to end: camera moves to wins[2], but X11 focus MUST stay on wins[0].
	wm.PanRight()
	wm.PanEnd()
	X.Sync()

	if wm.FocusIdx != 0 {
		t.Fatalf("PanEnd altered FocusIdx to %d, want 0", wm.FocusIdx)
	}
	if wm.EffectiveCameraIdx() != 2 || !wm.CameraDetached {
		t.Fatalf("expected detached camera at 2, got idx=%d detached=%v", wm.EffectiveCameraIdx(), wm.CameraDetached)
	}
	focusedAfter, err := xproto.GetInputFocus(X.Conn()).Reply()
	if err != nil || focusedAfter.Focus != wins[0] {
		t.Fatalf("PanEnd stole X11 focus: got 0x%x, want wins[0]=0x%x (err=%v)", focusedAfter.Focus, wins[0], err)
	}
	if wm.Frames[wins[2]].X != (wm.ScreenWidth-wm.Frames[wins[2]].W)/2 {
		t.Errorf("wins[2] not centered after PanEnd: frame.X=%d want=%d",
			wm.Frames[wins[2]].X, (wm.ScreenWidth-wm.Frames[wins[2]].W)/2)
	}

	// PanHome centers wins[0] while keeping focus on wins[0].
	wm.PanHome()
	X.Sync()
	if wm.CameraDetached || wm.Frames[wins[0]].X != (wm.ScreenWidth-wm.Frames[wins[0]].W)/2 {
		t.Errorf("PanHome failed to re-center wins[0]: detached=%v X=%d", wm.CameraDetached, wm.Frames[wins[0]].X)
	}
}

func TestIntegration_WindowRulesAndSteamGroupAffinity(t *testing.T) {
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("NewConnDisplay: %v", err)
	}
	defer X.Conn().Close()

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	cfg.Workspaces = 3
	cfg.Rules = []WindowRule{
		{Class: "Google-chrome", Workspace: intPtr(1)},
		{Class: "Code", Workspace: intPtr(2), WidthRatio: floatPtr(0.75)},
		{Class: "steam*", Workspace: intPtr(3)},
	}
	wm := newIntegrationWMWith(X, cfg)
	wm.internAtoms()
	wm.initStartupTheme()
	wm.initStipple()
	wm.setupRootBackground()
	defer func() {
		for _, w := range append([]xproto.Window(nil), wm.allWindows()...) {
			wm.unmanage(w)
		}
		wm.releaseDecorationResources()
		assertCleanWMState(t, wm)
	}()

	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("client conn: %v", err)
	}
	defer client.Conn().Close()

	makeWin := func(class, instance string, leader xproto.Window, pid uint, dialog bool) xproto.Window {
		w, err := xwindow.Create(client, X.RootWin())
		if err != nil {
			t.Fatalf("create %s: %v", class, err)
		}
		w.Resize(320, 240)
		_ = icccm.WmClassSet(client, w.Id, &icccm.WmClass{Instance: instance, Class: class})
		if leader != 0 {
			var buf [4]byte
			binary.LittleEndian.PutUint32(buf[:], uint32(leader))
			_ = xproto.ChangeProperty(client.Conn(), xproto.PropModeReplace, w.Id,
				wm.wmClientLeaderAtom, xproto.AtomWindow, 32, 1, buf[:])
		}
		if pid > 0 {
			_ = ewmh.WmPidSet(client, w.Id, pid)
		}
		if dialog {
			_ = ewmh.WmWindowTypeSet(client, w.Id, []string{"_NET_WM_WINDOW_TYPE_DIALOG"})
		}
		return w.Id
	}

	chrome := makeWin("Google-chrome", "google-chrome", 0, 1001, false)
	vscode := makeWin("Code", "code", 0, 2002, false)
	steamMain := makeWin("steam", "steam", 0, 3003, false)
	// Set Steam's WM_CLIENT_LEADER to steamMain on both steamMain and its child chat windows.
	var leaderBuf [4]byte
	binary.LittleEndian.PutUint32(leaderBuf[:], uint32(steamMain))
	_ = xproto.ChangeProperty(client.Conn(), xproto.PropModeReplace, steamMain,
		wm.wmClientLeaderAtom, xproto.AtomWindow, 32, 1, leaderBuf[:])
	steamWebChat := makeWin("steamwebhelper", "steamwebhelper", steamMain, 3004, false)
	steamAltChat := makeWin("SteamFriendsChat", "chat", steamMain, 3003, false)
	steamDialog := makeWin("SteamDialog", "dialog", steamMain, 3003, true)
	konsole := makeWin("konsole", "konsole", 0, 4004, false)
	client.Sync()

	// Active workspace is 0 (WS 1 = Chrome). Manage all windows while staying on WS 1.
	wm.manageWindow(chrome, true)
	wm.manageWindow(vscode, true)
	wm.manageWindow(steamMain, true)
	wm.manageWindow(steamWebChat, true)
	wm.manageWindow(steamAltChat, true)
	wm.manageWindow(steamDialog, true)
	wm.manageWindow(konsole, true)
	X.Sync()

	if wm.ActiveWS != 0 {
		t.Fatalf("expected active workspace to remain 0, got %d", wm.ActiveWS)
	}
	if gotWS, _ := wm.findWorkspaceOf(chrome); gotWS != 0 {
		t.Errorf("chrome on ws %d, want 0", gotWS)
	}
	if gotWS, _ := wm.findWorkspaceOf(konsole); gotWS != 0 {
		t.Errorf("konsole on ws %d, want 0 (active ws)", gotWS)
	}
	if gotWS, ws := wm.findWorkspaceOf(vscode); gotWS != 1 {
		t.Errorf("vscode on ws %d, want 1", gotWS)
	} else if ws.RatioIdx(0) != 3 {
		t.Errorf("vscode width ratio idx=%d, want 3 (0.75)", ws.RatioIdx(0))
	}
	for name, id := range map[string]xproto.Window{
		"steamMain":    steamMain,
		"steamWebChat": steamWebChat,
		"steamAltChat": steamAltChat,
	} {
		if gotWS, _ := wm.findWorkspaceOf(id); gotWS != 2 {
			t.Errorf("%s on ws %d, want 2 (WS 3)", name, gotWS)
		}
	}
	dlg, ok := wm.dialogs[steamDialog]
	if !ok || dlg.Workspace != 2 || dlg.Mapped {
		t.Errorf("steamDialog = %+v (ok=%v), want workspace=2 mapped=false while on ws 0", dlg, ok)
	}

	// Switch to WS 3 (index 2): Steam dialog maps automatically!
	wm.SwitchWorkspace(2)
	X.Sync()
	if !wm.dialogs[steamDialog].Mapped {
		t.Errorf("expected steamDialog to map when switching to WS 3")
	}
}

func TestIntegration_RestartHandoffAndAdoption(t *testing.T) {
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("NewConnDisplay: %v", err)
	}
	defer X.Conn().Close()

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	cfg.Workspaces = 3

	wm1 := newIntegrationWMWith(X, cfg)
	wm1.internAtoms()
	wm1.initStartupTheme()
	wm1.initStipple()
	wm1.setupRootBackground()

	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("client conn: %v", err)
	}
	defer client.Conn().Close()

	wA, err := xwindow.Create(client, X.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	wA.Resize(300, 300)
	wA.Map()
	wB, err := xwindow.Create(client, X.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	wB.Resize(300, 300)
	wB.Map()
	client.Sync()

	wm1.manageWindow(wA.Id, true)
	wm1.SwitchWorkspace(2)
	wm1.manageWindow(wB.Id, true)
	X.Sync()

	// Trigger in-place restart handoff on wm1.
	wm1.Restart()
	if !wm1.restartRequested {
		t.Fatal("expected restartRequested=true")
	}
	assertCleanWMState(t, wm1)

	// Simulate the newly exec'd PapyrWM process connecting and adopting windows.
	X2, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("second X conn: %v", err)
	}
	defer X2.Conn().Close()

	wm2 := newWM(X2, cfg, xvfbWidth, xvfbHeight)
	wm2.internAtoms()
	wm2.restoreCurrentDesktopFromRoot()
	wm2.initEWMH()
	wm2.initStartupTheme()
	wm2.initStipple()
	wm2.setupRootBackground()
	wm2.adoptExistingWindows()
	wm2.Relayout()
	X2.Sync()
	defer func() {
		for _, w := range append([]xproto.Window(nil), wm2.allWindows()...) {
			wm2.unmanage(w)
		}
		wm2.releaseDecorationResources()
		assertCleanWMState(t, wm2)
	}()

	if wm2.ActiveWS != 2 {
		t.Fatalf("wm2.ActiveWS = %d, want 2 (preserved from _NET_CURRENT_DESKTOP)", wm2.ActiveWS)
	}
	if wsA, _ := wm2.findWorkspaceOf(wA.Id); wsA != 0 {
		t.Errorf("adopted wA on ws %d, want 0", wsA)
	}
	if wsB, _ := wm2.findWorkspaceOf(wB.Id); wsB != 2 {
		t.Errorf("adopted wB on ws %d, want 2", wsB)
	}
	if wm2.Frames[wA.Id] == nil || wm2.Frames[wA.Id].frameMapped {
		t.Errorf("expected wA framed & unmapped while ws 2 is active: %+v", wm2.Frames[wA.Id])
	}
	if wm2.Frames[wB.Id] == nil || !wm2.Frames[wB.Id].frameMapped {
		t.Errorf("expected wB framed & mapped on active ws 2: %+v", wm2.Frames[wB.Id])
	}
}

func TestIntegration_FramedClientConfigureRequestBlocked(t *testing.T) {
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("NewConnDisplay: %v", err)
	}
	defer X.Conn().Close()

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	wm := newIntegrationWMWith(X, cfg)
	wm.internAtoms()
	wm.initStartupTheme()
	wm.initStipple()
	wm.setupRootBackground()
	defer func() {
		for _, w := range append([]xproto.Window(nil), wm.allWindows()...) {
			wm.unmanage(w)
		}
		wm.releaseDecorationResources()
		assertCleanWMState(t, wm)
	}()

	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("client conn: %v", err)
	}
	defer client.Conn().Close()

	w, err := xwindow.Create(client, X.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	w.Resize(400, 400)
	w.Map()
	client.Sync()

	wm.manageWindow(w.Id, true)
	themePump(t, X)

	f := wm.Frames[w.Id]
	if f == nil {
		t.Fatal("expected client to be framed")
	}
	wantRect := wm.decorationTheme().layout(f.W, f.H, false).Client

	// Simulate Steam Friends / KCalc attempting to move/resize itself inside its
	// frame after reparenting (e.g. saved window position (69, 0) and smaller size).
	w.MoveResize(69, 0, 250, 300)
	client.Sync()
	themePump(t, X)

	geom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(w.Id)).Reply()
	if err != nil {
		t.Fatalf("GetGeometry: %v", err)
	}
	if int(geom.X) != wantRect.X || int(geom.Y) != wantRect.Y ||
		int(geom.Width) != wantRect.W || int(geom.Height) != wantRect.H {
		t.Fatalf("framed client escaped frame bounds: got (%d,%d %dx%d), want (%d,%d %dx%d)",
			geom.X, geom.Y, geom.Width, geom.Height,
			wantRect.X, wantRect.Y, wantRect.W, wantRect.H)
	}
}
