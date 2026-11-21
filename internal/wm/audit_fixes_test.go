package wm

import (
	"testing"

	"github.com/jezek/xgb/xproto"
)

func TestFullscreenInactiveWorkspaceAndUnmanaged(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.Workspaces[0].Insert(101, 0, defaultWidthRatioIdx)
	wm.Workspaces[1].Insert(201, 0, defaultWidthRatioIdx)
	wm.Workspaces[1].Insert(202, 1, defaultWidthRatioIdx)

	// Unmanaged window must be ignored.
	wm.setFullscreen(999, true)
	if wm.FullscreenWin != 0 || wm.Workspaces[1].FullscreenWin != 0 {
		t.Fatalf("unmanaged fullscreen mutated state: ws0=%d ws1=%d", wm.FullscreenWin, wm.Workspaces[1].FullscreenWin)
	}

	// Inactive workspace window updates only its owning workspace.
	wm.setFullscreen(201, true)
	if wm.FullscreenWin != 0 {
		t.Fatalf("active ws0 FullscreenWin = %d, want 0", wm.FullscreenWin)
	}
	if wm.Workspaces[1].FullscreenWin != 201 {
		t.Fatalf("inactive ws1 FullscreenWin = %d, want 201", wm.Workspaces[1].FullscreenWin)
	}

	// Disabling fullscreen on inactive workspace clears only ws1.
	wm.setFullscreen(201, false)
	if wm.Workspaces[1].FullscreenWin != 0 {
		t.Fatalf("inactive ws1 FullscreenWin = %d, want 0 after disable", wm.Workspaces[1].FullscreenWin)
	}
}

func TestMoveFocusedToWorkspaceClearsDestinationFullscreen(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.Workspaces[0].Insert(101, 0, defaultWidthRatioIdx)
	wm.Workspaces[1].Insert(201, 0, defaultWidthRatioIdx)
	wm.Workspaces[1].FullscreenWin = 201

	if !wm.MoveFocusedToWorkspace(1) {
		t.Fatal("MoveFocusedToWorkspace(1) returned false")
	}
	if wm.Workspaces[1].FullscreenWin != 0 {
		t.Fatalf("dst FullscreenWin = %d, want 0", wm.Workspaces[1].FullscreenWin)
	}
	if got := wm.Workspaces[1].Windows[wm.Workspaces[1].FocusIdx]; got != 101 {
		t.Fatalf("dst focused window = %d, want 101", got)
	}
}

func TestResizeWorkspacesShrinkingClearsFullscreenAndMovesActive(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.Workspaces[1].Insert(101, 0, defaultWidthRatioIdx)
	wm.Workspaces[3].Insert(301, 0, defaultWidthRatioIdx)
	wm.Workspaces[3].FullscreenWin = 301
	wm.ActiveWS = 3
	wm.Workspace = wm.Workspaces[3]

	wm.resizeWorkspaces(2)
	if len(wm.Workspaces) != 2 {
		t.Fatalf("len(Workspaces) = %d, want 2", len(wm.Workspaces))
	}
	if wm.ActiveWS != 1 || wm.Workspace != wm.Workspaces[1] {
		t.Fatalf("ActiveWS = %d, want 1", wm.ActiveWS)
	}
	if wm.Workspaces[1].FullscreenWin != 0 {
		t.Fatalf("ws1 FullscreenWin = %d, want 0", wm.Workspaces[1].FullscreenWin)
	}
	if wm.Workspaces[1].IndexOf(301) < 0 {
		t.Fatal("migrated window 301 missing from ws1")
	}
}

func TestClearSessionResetsPendingRestoredWindows(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.pendingRestoredWindows = []SavedWindow{{Class: "App", Exec: "app", workspace: 1}}
	wm.restoreOrderByWin = map[xproto.Window]int{100: 0}
	wm.restoreFocusByWS = map[int]int{1: 0}
	wm.restoreFocusAppliedByWS = map[int]bool{0: true}

	wm.ClearSession()
	if len(wm.pendingRestoredWindows) != 0 {
		t.Fatalf("pendingRestoredWindows not cleared: %v", wm.pendingRestoredWindows)
	}
	if len(wm.restoreOrderByWin) != 0 || len(wm.restoreFocusByWS) != 0 || len(wm.restoreFocusAppliedByWS) != 0 {
		t.Fatal("restore tracking maps were not cleared by ClearSession")
	}
}

func TestFindExactWindowIndexAtVsFallback(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	if got := wm.findExactWindowIndexAt(100); got != -1 {
		t.Fatalf("empty ribbon findExactWindowIndexAt = %d, want -1", got)
	}
	wm.Windows = []xproto.Window{10, 20}
	wm.FocusIdx = 0

	// Window 0 is centered at 1280px screen with ~614px outer width: roughly [333, 947].
	if got := wm.findExactWindowIndexAt(640); got != 0 {
		t.Fatalf("center of win 0: got %d, want 0", got)
	}
	// Far left (x=10) is empty desktop before win 0.
	if got := wm.findExactWindowIndexAt(10); got != -1 {
		t.Fatalf("empty desktop findExactWindowIndexAt(10) = %d, want -1", got)
	}
	// findWindowIndexAt keeps the FocusIdx fallback for gap clicks.
	if got := wm.findWindowIndexAt(10); got != wm.FocusIdx {
		t.Fatalf("findWindowIndexAt(10) = %d, want FocusIdx (%d)", got, wm.FocusIdx)
	}
}

func TestFrameNeedsRedrawDiffing(t *testing.T) {
	theme := mustBuiltinTheme(defaultThemeName)
	f := &Frame{Title: "Term"}
	if !f.needsRedraw(true, 600, 688, theme) {
		t.Fatal("fresh frame should need redraw")
	}
	f.markDrawn(true, 600, 688, theme)
	if f.needsRedraw(true, 600, 688, theme) {
		t.Fatal("unchanged frame should not need redraw")
	}
	if !f.needsRedraw(false, 600, 688, theme) {
		t.Fatal("active state change should require redraw")
	}
	if !f.needsRedraw(true, 610, 688, theme) {
		t.Fatal("width change should require redraw")
	}
	f.Title = "Editor"
	if !f.needsRedraw(true, 600, 688, theme) {
		t.Fatal("title change should require redraw")
	}
	f.Title = "Term"
	f.Minimized = true
	if !f.needsRedraw(true, 600, 688, theme) {
		t.Fatal("minimized change should require redraw")
	}
}
