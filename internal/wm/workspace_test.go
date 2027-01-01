package wm

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/xevent"
)

// assertWorkspaceInvariants checks core layout and ownership invariants on a
// single Workspace and its computed WindowPlacements.
func assertWorkspaceInvariants(t testing.TB, ws *Workspace, p LayoutParams, placements []WindowPlacement) {
	t.Helper()
	if len(ws.Windows) == 0 {
		if ws.FocusIdx != 0 {
			t.Fatalf("empty workspace must have FocusIdx=0, got %d", ws.FocusIdx)
		}
		if ws.CameraDetached || ws.CameraIdx != 0 {
			t.Fatalf("empty workspace must have attached camera at 0, got detached=%v idx=%d", ws.CameraDetached, ws.CameraIdx)
		}
		if ws.FullscreenWin != 0 {
			t.Fatalf("empty workspace must have FullscreenWin=0, got 0x%x", ws.FullscreenWin)
		}
		if len(placements) != 0 {
			t.Fatalf("empty workspace produced %d placements", len(placements))
		}
		return
	}

	if ws.FocusIdx < 0 || ws.FocusIdx >= len(ws.Windows) {
		t.Fatalf("FocusIdx=%d out of bounds [0, %d)", ws.FocusIdx, len(ws.Windows))
	}
	if camIdx := ws.EffectiveCameraIdx(); camIdx < 0 || camIdx >= len(ws.Windows) {
		t.Fatalf("EffectiveCameraIdx=%d out of bounds [0, %d)", camIdx, len(ws.Windows))
	}

	seen := make(map[xproto.Window]bool, len(ws.Windows))
	fsFound := ws.FullscreenWin == 0
	for _, w := range ws.Windows {
		if seen[w] {
			t.Fatalf("duplicate window 0x%x in workspace", w)
		}
		seen[w] = true
		if w == ws.FullscreenWin {
			fsFound = true
		}
	}
	if !fsFound {
		t.Fatalf("FullscreenWin 0x%x is not in workspace windows", ws.FullscreenWin)
	}

	if len(placements) != len(ws.Windows) {
		t.Fatalf("placements len=%d != windows len=%d", len(placements), len(ws.Windows))
	}

	activeCount := 0
	prevRight := 0
	havePrev := false
	for i, pl := range placements {
		if pl.Client != ws.Windows[i] {
			t.Fatalf("placement[%d].Client=0x%x != ws.Windows[%d]=0x%x", i, pl.Client, i, ws.Windows[i])
		}
		if pl.Active {
			activeCount++
			if i != ws.FocusIdx {
				t.Fatalf("placement[%d] marked Active, but FocusIdx=%d", i, ws.FocusIdx)
			}
		}
		if pl.W <= 0 || pl.H <= 0 || pl.ClientW <= 0 || pl.ClientH <= 0 {
			t.Fatalf("placement[%d] has non-positive size: %+v", i, pl)
		}
		if pl.Fullscreen {
			if pl.X != 0 || pl.Y != 0 || pl.W != p.ScreenWidth || pl.H != p.ScreenHeight {
				t.Fatalf("fullscreen placement[%d] mismatch: %+v", i, pl)
			}
			continue
		}
		if pl.Framed {
			if pl.Y != p.Gap {
				t.Fatalf("framed placement[%d] Y=%d != gap=%d", i, pl.Y, p.Gap)
			}
			if pl.Y+pl.H+p.Gap != p.ScreenHeight && p.ScreenHeight > p.Gap*2+p.Theme.Extents.Top+p.Theme.Extents.Bottom+1 {
				t.Fatalf("framed placement[%d] asymmetric vertical margins: Y=%d H=%d gap=%d screenH=%d",
					i, pl.Y, pl.H, p.Gap, p.ScreenHeight)
			}
		}
		if havePrev {
			if pl.X < prevRight+p.Gap {
				t.Fatalf("placements overlap: prevRight=%d gap=%d nextX=%d", prevRight, p.Gap, pl.X)
			}
		}
		prevRight = pl.X + pl.W
		havePrev = true
	}
	if activeCount != 1 {
		t.Fatalf("expected exactly 1 Active placement, got %d", activeCount)
	}
}

func assertMultiWorkspaceInvariants(t testing.TB, wm *PapyrWM) {
	t.Helper()
	if wm.ActiveWS < 0 || wm.ActiveWS >= len(wm.Workspaces) {
		t.Fatalf("ActiveWS=%d out of range [0, %d)", wm.ActiveWS, len(wm.Workspaces))
	}
	if wm.Workspace != wm.Workspaces[wm.ActiveWS] {
		t.Fatalf("wm.Workspace pointer does not match wm.Workspaces[%d]", wm.ActiveWS)
	}
	globalSeen := make(map[xproto.Window]int)
	p := wm.layoutParams()
	for wsIdx, ws := range wm.Workspaces {
		for _, w := range ws.Windows {
			if prev, dup := globalSeen[w]; dup {
				t.Fatalf("window 0x%x appears on both workspace %d and %d", w, prev, wsIdx)
			}
			globalSeen[w] = wsIdx
		}
		cam := 0
		if len(ws.Windows) > 0 {
			cam = ws.CameraTarget(ws.EffectiveCameraIdx(), p)
		}
		placements := ws.ComputeLayout(p, cam)
		assertWorkspaceInvariants(t, ws, p, placements)
	}
}

func runWorkspaceOps(t testing.TB, ops []byte) {
	t.Helper()
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	var nextWin xproto.Window = 100
	minimized := make(map[xproto.Window]bool)

	for i := 0; i < len(ops); i++ {
		op := ops[i] % 16
		arg := byte(0)
		if i+1 < len(ops) {
			arg = ops[i+1]
		}
		ws := wm.activeWS()
		switch op {
		case 0: // Insert window
			win := nextWin
			nextWin++
			at := 0
			if len(ws.Windows) > 0 {
				at = int(arg) % (len(ws.Windows) + 1)
			}
			ws.Insert(win, at, defaultWidthRatioIdx)
			wm.Frames[win] = &Frame{FrameID: win + 10000, ClientID: win}
			wm.frameToClient[win+10000] = win
		case 1: // Remove focused window
			if len(ws.Windows) > 0 {
				w := ws.Windows[ws.FocusIdx]
				delete(minimized, w)
				wm.unmanage(w)
			}
		case 2: // FocusLeft
			ws.FocusLeft()
		case 3: // FocusRight
			ws.FocusRight()
		case 4: // CycleWidth
			ws.CycleWidth(wm.widthRatios())
		case 5: // Swap with neighbor
			if len(ws.Windows) > 1 {
				j := (ws.FocusIdx + 1) % len(ws.Windows)
				ws.Swap(ws.FocusIdx, j)
				ws.FocusIdx = j
				ws.AttachCamera()
			}
		case 6: // Toggle minimize
			if len(ws.Windows) > 0 {
				w := ws.Windows[ws.FocusIdx]
				if f := wm.Frames[w]; f != nil {
					f.Minimized = !f.Minimized
					minimized[w] = f.Minimized
				}
			}
		case 7: // Toggle fullscreen
			if len(ws.Windows) > 0 {
				w := ws.Windows[ws.FocusIdx]
				switch ws.FullscreenWin {
				case w:
					ws.FullscreenWin = 0
				case 0:
					ws.FullscreenWin = w
				}
			}
		case 8: // SwitchWorkspace
			wm.SwitchWorkspace(int(arg) % len(wm.Workspaces))
		case 9: // MoveFocusedToWorkspace
			wm.MoveFocusedToWorkspace(int(arg) % len(wm.Workspaces))
		case 10: // ResizeWorkspaces
			wm.resizeWorkspaces(1 + int(arg)%maxWorkspaceCount)
		case 11: // PanLeft
			ws.PanLeft()
		case 12: // PanRight
			ws.PanRight()
		case 13: // PanHome
			ws.PanHome()
		case 14: // PanEnd
			ws.PanEnd()
		case 15: // AttachCamera
			ws.AttachCamera()
		}
		assertMultiWorkspaceInvariants(t, wm)
	}
}

func TestWorkspaceStateMachine(t *testing.T) {
	seeds := [][]byte{
		{0, 0, 0, 1, 0, 2, 4, 0, 3, 0, 8, 1, 0, 0, 9, 0, 8, 0, 7, 0, 1, 0},
		{0, 0, 0, 0, 6, 0, 5, 0, 9, 3, 10, 2, 8, 1, 1, 0, 1, 0},
		{8, 4, 0, 0, 0, 1, 9, 2, 10, 1, 10, 5, 2, 0, 3, 0, 4, 0},
	}
	for _, seed := range seeds {
		runWorkspaceOps(t, seed)
	}
}

func FuzzWorkspaceStateMachine(f *testing.F) {
	f.Add([]byte{0, 0, 0, 1, 4, 0, 8, 2, 9, 1, 7, 0, 6, 0, 1, 0})
	f.Add([]byte{0, 0, 9, 4, 10, 2, 8, 1, 5, 0, 2, 0, 3, 0})
	f.Fuzz(func(t *testing.T, ops []byte) {
		if len(ops) > 128 {
			ops = ops[:128]
		}
		runWorkspaceOps(t, ops)
	})
}

func TestWorkspaceSwitchAndMove(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	if len(wm.Workspaces) != defaultWorkspaceCount {
		t.Fatalf("expected %d default workspaces, got %d", defaultWorkspaceCount, len(wm.Workspaces))
	}

	wm.Insert(10, 0, 1)
	wm.Insert(20, 1, 3)
	wm.FocusIdx = 1

	// Move window 20 to workspace 2 (index 2).
	if !wm.MoveFocusedToWorkspace(2) {
		t.Fatal("MoveFocusedToWorkspace(2) returned false")
	}
	if len(wm.Windows) != 1 || wm.Windows[0] != 10 {
		t.Fatalf("ws 0 expected [10], got %v", wm.Windows)
	}
	if !wm.SwitchWorkspace(2) {
		t.Fatal("SwitchWorkspace(2) returned false")
	}
	if len(wm.Windows) != 1 || wm.Windows[0] != 20 {
		t.Fatalf("ws 2 expected [20], got %v", wm.Windows)
	}
	if got := wm.windowRatioIdx(0); got != 3 {
		t.Fatalf("moved window lost width ratio: got %d want 3", got)
	}
	assertMultiWorkspaceInvariants(t, wm)
}

func TestWorkspaceIPCCommands(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.Insert(10, 0, defaultWidthRatioIdx)
	wm.publishIPCSnapshot()

	send := func(cmd string, arg int) ipcResult {
		t.Helper()
		reqID := wm.ipcNextID.Add(1)
		ch := make(chan ipcResult, 1)
		wm.ipcPending.Store(reqID, ipcCall{cmd: cmd, arg: arg, reply: ch})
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

	if res := send("move-to-workspace", 3); !res.ok {
		t.Fatalf("move-to-workspace 3 failed: %s", res.err)
	}
	if res := send("workspace", 3); !res.ok {
		t.Fatalf("workspace 3 failed: %s", res.err)
	}
	if res := send("workspace", 99); res.ok {
		t.Fatal("workspace 99 should fail out-of-range")
	}

	wm.publishIPCSnapshot()
	srv := &IPCServer{wm: wm}
	raw := srv.dispatch([]byte(`{"command":"list-windows"}`))
	var resp struct {
		OK   bool `json:"ok"`
		Data struct {
			Total           int `json:"total"`
			ActiveWorkspace int `json:"active_workspace"`
			TotalWorkspaces int `json:"total_workspaces"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatalf("unmarshal list-windows: %v", err)
	}
	if !resp.OK || resp.Data.ActiveWorkspace != 3 || resp.Data.TotalWorkspaces != 5 || resp.Data.Total != 1 {
		t.Fatalf("unexpected list-windows payload: %+v", resp)
	}
}

func TestConfigWorkspacesValidation(t *testing.T) {
	if err := validateWorkspaces(0); err == nil {
		t.Error("expected workspaces=0 to fail validation")
	}
	if err := validateWorkspaces(11); err == nil {
		t.Error("expected workspaces=11 to fail validation")
	}
	for _, n := range []int{1, 5, 10} {
		if err := validateWorkspaces(n); err != nil {
			t.Errorf("expected workspaces=%d to be valid, got %v", n, err)
		}
	}
}

func TestWorkspaceEdgeCases(t *testing.T) {
	ws := newWorkspace()
	if ws.FocusRight() || ws.FocusLeft() {
		t.Error("empty workspace focus moves must return false")
	}
	if ws.Swap(0, 1) || ws.Swap(-1, 0) || ws.Swap(0, 0) {
		t.Error("invalid swaps must return false")
	}
	// Insert with negative and oversized indices clamps cleanly, duplicate rejected.
	if at, ok := ws.Insert(1, -5, 2); !ok || at != 0 {
		t.Fatalf("Insert(-5) = (%d, %v), want (0, true)", at, ok)
	}
	if _, ok := ws.Insert(1, 0, 2); ok {
		t.Error("duplicate Insert must return false")
	}
	if at, ok := ws.Insert(2, 99, 5); !ok || at != 1 {
		t.Fatalf("Insert(99) = (%d, %v), want (1, true)", at, ok)
	}
	ws.widthRatioIdx = 9
	ws.ClampRatios(2)
	if ws.widthRatioIdx != 2 || ws.winWidthRatioIdx[2] != 2 {
		t.Fatalf("ClampRatios(2) failed: default=%d win2=%d", ws.widthRatioIdx, ws.winWidthRatioIdx[2])
	}
	ws.ClampRatios(-1) // negative maxIdx is a safe no-op

	// defaultButtons covers windowmaker, fasttracker, and win31 styles.
	if b := defaultButtons(styleWindowMaker); len(b.TitleLeft) != 2 || len(b.BottomLeft) != 0 {
		t.Errorf("unexpected windowmaker default buttons: %+v", b)
	}
	if b := defaultButtons(styleFastTracker); len(b.TitleLeft) != 2 || len(b.BottomLeft) != 0 {
		t.Errorf("unexpected fasttracker default buttons: %+v", b)
	}
	if b := defaultButtons(styleWin31); len(b.TitleLeft) != 1 || len(b.BottomLeft) != 1 {
		t.Errorf("unexpected win31 default buttons: %+v", b)
	}
	if p := (LayoutParams{}); len(p.ratios()) != len(defaultWidthRatios) {
		t.Errorf("empty LayoutParams.ratios() len=%d, want %d", len(p.ratios()), len(defaultWidthRatios))
	}
}

func TestRunVersionAndEdgeCases(t *testing.T) {
	if err := run([]string{"--version"}, "1.2.3", "abc", "now"); err != nil {
		t.Fatalf("run(--version) failed: %v", err)
	}
	if err := run([]string{"--unknown-flag"}, "1.2.3", "abc", "now"); err == nil {
		t.Fatal("expected error for unknown flag")
	}

	// newWM falls back cleanly on invalid appearance config.
	badCfg := DefaultConfig()
	badCfg.Appearance.Theme = "no-such-theme-xyz"
	wm := newWM(nil, badCfg, 1280, 720)
	if wm.Theme.Name != defaultThemeName {
		t.Fatalf("expected fallback theme %q, got %q", defaultThemeName, wm.Theme.Name)
	}

	// CloseFocusedWindow on empty workspace is a safe no-op.
	wm.CloseFocusedWindow()

	// Quit & finishQuit idempotency without X.
	withTempHome(t)
	wm.Quit()
	wm.Quit() // second call hits already-quitting branch
	wm.finishQuit("second call")

	// prepareConfig validation errors.
	badAnim := DefaultConfig()
	badAnim.AnimationDurationMs = 9999
	if _, err := wm.prepareConfig(badAnim); err == nil {
		t.Error("expected error for animation_duration_ms > 5000")
	}
	badWS := DefaultConfig()
	badWS.Workspaces = 99
	if _, err := wm.prepareConfig(badWS); err == nil {
		t.Error("expected error for workspaces=99")
	}
	badTheme := DefaultConfig()
	badTheme.Appearance.Theme = "no-such-theme"
	if _, err := wm.prepareConfig(badTheme); err == nil {
		t.Error("expected error for unknown theme")
	}

	// ipcSocketPath fallback when XDG_RUNTIME_DIR and DISPLAY are unset.
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("DISPLAY", "")
	if p := ipcSocketPath(); p == "" {
		t.Error("expected non-empty ipcSocketPath fallback")
	}
}
