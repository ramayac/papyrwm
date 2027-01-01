//go:build integration
// +build integration

package wm

import (
	"testing"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"
)

// TestIntegration_SaveSetOnWMExit verifies finding #7:
// Windows reparented into frames are added to the save-set so that if the WM
// exits/crashes, the X server restores them with parent == root rather than destroying them.
func TestIntegration_SaveSetOnWMExit(t *testing.T) {
	display, cleanup := startXvfb(t)
	defer cleanup()

	// Client connection
	clientConn, err := xgbutil.NewConnDisplay(display)
	if err != nil {
		t.Fatalf("client failed to connect to Xvfb: %v", err)
	}
	defer clientConn.Conn().Close()

	clientWin, err := xwindow.Create(clientConn, clientConn.RootWin())
	if err != nil {
		t.Fatalf("failed to create client window: %v", err)
	}
	_ = xproto.MapWindowChecked(clientConn.Conn(), clientWin.Id).Check()

	// WM connection
	wmConn, err := xgbutil.NewConnDisplay(display)
	if err != nil {
		t.Fatalf("WM failed to connect to Xvfb: %v", err)
	}

	wm := newWM(wmConn, DefaultConfig(), xvfbWidth, xvfbHeight)
	wm.internAtoms()

	frame, err := wm.createFrame(clientWin.Id, 10, 10, 400, 300, nil, true)
	if err != nil {
		t.Fatalf("failed to create frame: %v", err)
	}

	// Verify client parent is frame. Poll briefly to avoid cross-connection
	// timing flakes where the reparent request is still in flight.
	deadline := time.Now().Add(500 * time.Millisecond)
	for {
		tree, err := xproto.QueryTree(clientConn.Conn(), clientWin.Id).Reply()
		if err == nil && tree.Parent == frame.FrameID {
			break
		}
		if time.Now().After(deadline) {
			if err != nil {
				t.Fatalf("expected client parent to be frame %d, query failed: %v", frame.FrameID, err)
			}
			t.Fatalf("expected client parent to be frame %d, got %d", frame.FrameID, tree.Parent)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Simulate WM exit/crash by closing WM connection abruptly
	wmConn.Conn().Close()
	time.Sleep(150 * time.Millisecond)

	// Verify client window still exists and parent is now root
	treeAfter, err := xproto.QueryTree(clientConn.Conn(), clientWin.Id).Reply()
	if err != nil {
		t.Fatalf("client window was destroyed when WM disconnected (save-set missing): %v", err)
	}
	if treeAfter.Parent != clientConn.RootWin() {
		t.Errorf("expected client parent after WM exit to be root %d, got %d",
			clientConn.RootWin(), treeAfter.Parent)
	}
}

// TestIntegration_ARGB32BitFrame verifies finding #8:
// 32-bit (ARGB) clients have their frames created with CwBorderPixel so CreateWindow
// does not fail with BadMatch.
func TestIntegration_ARGB32BitFrame(t *testing.T) {
	display, cleanup := startXvfb(t)
	defer cleanup()

	X, err := xgbutil.NewConnDisplay(display)
	if err != nil {
		t.Fatalf("failed to connect to Xvfb: %v", err)
	}
	defer X.Conn().Close()

	wm := newWM(X, DefaultConfig(), xvfbWidth, xvfbHeight)
	wm.internAtoms()

	// Spawn a 32-bit mock client
	spawnMock(t, "argb-mock", "-depth", "32")
	time.Sleep(300 * time.Millisecond)

	tree, err := xproto.QueryTree(X.Conn(), X.RootWin()).Reply()
	if err != nil {
		t.Fatalf("QueryTree failed: %v", err)
	}

	var mockWin xproto.Window
	for _, child := range tree.Children {
		geom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(child)).Reply()
		if err == nil && geom.Depth == 32 {
			mockWin = child
			break
		}
	}

	if mockWin == 0 {
		t.Skip("32-bit visual not available in this Xvfb environment")
		return
	}

	frame, err := wm.createFrame(mockWin, 20, 20, 400, 300, nil, true)
	if err != nil {
		t.Fatalf("createFrame failed for 32-bit client: %v", err)
	}
	defer wm.destroyFrame(frame)

	wm.Windows = []xproto.Window{mockWin}
	wm.Frames[mockWin] = frame
	wm.frameToClient[frame.FrameID] = mockWin
	wm.FocusIdx = 0
	var errors []xgb.Error
	xevent.ErrorHandlerSet(X, func(err xgb.Error) { errors = append(errors, err) })
	wm.Relayout()
	themePump(t, X)
	wantFace := wm.decorationTheme().Palette.Face
	if got := pixelAt(t, X, xproto.Drawable(frame.FrameID), 2, 2); got>>24 != 0xff || got != wantFace {
		t.Fatalf("32-bit frame face is not opaque or mismatches theme face: got %08x, want %08x", got, wantFace)
	}
	if len(errors) > 0 {
		t.Fatalf("32-bit drawing errors: %v", errors)
	}

	fTree, err := xproto.QueryTree(X.Conn(), mockWin).Reply()
	if err != nil {
		t.Fatalf("QueryTree on client failed: %v", err)
	}
	if fTree.Parent != frame.FrameID {
		t.Errorf("expected 32-bit client parent to be frame %d, got %d", frame.FrameID, fTree.Parent)
	}
}
