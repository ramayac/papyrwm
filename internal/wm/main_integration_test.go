//go:build integration
// +build integration

package wm

import (
	"bufio"
	"fmt"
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

// ---------------------------------------------------------------------------
// Xvfb integration tests — require Xvfb installed.
// Run with: make test-integration
// ---------------------------------------------------------------------------

// Xvfb screen size used by every integration test; WMs must match it.
const (
	xvfbWidth  = 1280
	xvfbHeight = 720
)

// startXvfb launches a virtual X server using -displayfd and returns
// the allocated display (e.g. ":1") and cleanup function.
func startXvfb(t *testing.T) (string, func()) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("failed to create displayfd pipe: %v", err)
	}
	cmd := exec.Command("Xvfb", "-displayfd", "3", "-ac", "-screen", "0", fmt.Sprintf("%dx%dx24", xvfbWidth, xvfbHeight))
	cmd.ExtraFiles = []*os.File{w}
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start Xvfb: %v", err)
	}
	_ = w.Close()
	scanner := bufio.NewScanner(r)
	if !scanner.Scan() {
		t.Fatalf("failed to read Xvfb displayfd output")
	}
	display := ":" + strings.TrimSpace(scanner.Text())
	_ = r.Close()

	origDisplay := os.Getenv("DISPLAY")
	os.Setenv("DISPLAY", display)

	return display, func() {
		os.Setenv("DISPLAY", origDisplay)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
}

func newIntegrationWM(X *xgbutil.XUtil) *PapyrWM {
	return newIntegrationWMWith(X, DefaultConfig())
}

func newIntegrationWMWith(X *xgbutil.XUtil, cfg Config) *PapyrWM {
	wm := newWM(X, cfg, xvfbWidth, xvfbHeight)
	wm.internAtoms()
	return wm
}

// startMockDesktop starts Xvfb, connects and returns a WM with the themed
// desktop background, ready for papyr-mock clients and screenshots.
func startMockDesktop(t *testing.T, cfg Config) (*xgbutil.XUtil, *PapyrWM) {
	t.Helper()
	display, cleanup := startXvfb(t)
	t.Cleanup(cleanup)
	X, err := xgbutil.NewConnDisplay(display)
	if err != nil {
		t.Fatalf("connect display %s: %v", display, err)
	}
	t.Cleanup(func() { X.Conn().Close() })
	wm := newIntegrationWMWith(X, cfg)
	wm.setupRootBackground()
	return X, wm
}

func runEventLoop(t *testing.T, X *xgbutil.XUtil) func() {
	t.Helper()
	done := make(chan struct{})
	go func() {
		xevent.Main(X)
		close(done)
	}()
	return func() {
		X.Conn().Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("event loop did not stop after closing X connection")
		}
	}
}

func TestIntegration_WMStartsAndStops(t *testing.T) {
	display, cleanup := startXvfb(t)
	defer cleanup()

	X, err := xgbutil.NewConn()
	if err != nil {
		t.Fatalf("failed to connect to Xvfb %s: %v", display, err)
	}
	defer X.Conn().Close()

	// Spawn a dummy window and verify the WM can manage it.
	// (We can't run the full main() loop in a test, but we can test
	//  individual components with a live X connection.)
	win, err := xwindow.Create(X, X.RootWin())
	if err != nil {
		t.Fatalf("failed to create window: %v", err)
	}

	wm := newIntegrationWM(X)

	// Add window and relayout — should not panic.
	wm.Windows = append(wm.Windows, win.Id)
	wm.Relayout()

	if len(wm.Windows) != 1 {
		t.Errorf("expected 1 window, got %d", len(wm.Windows))
	}

	// Setup root background — should not panic.
	wm.setupRootBackground()

	// Remove window.
	wm.removeWindow(win.Id)
	if len(wm.Windows) != 0 {
		t.Errorf("expected 0 windows after removal, got %d", len(wm.Windows))
	}

	win.Destroy()
}

func TestIntegration_SessionRoundTrip(t *testing.T) {
	_, cleanup := startXvfb(t)
	defer cleanup()

	X, err := xgbutil.NewConn()
	if err != nil {
		t.Fatalf("failed to connect to Xvfb: %v", err)
	}
	defer X.Conn().Close()

	withTempHome(t)

	wm := newIntegrationWM(X)
	wm.Exec = mockExecutor{}

	// Directly create X windows.
	win1, _ := xwindow.Create(X, X.RootWin())
	win2, _ := xwindow.Create(X, X.RootWin())
	defer win1.Destroy()
	defer win2.Destroy()

	wm.Windows = []xproto.Window{win1.Id, win2.Id}
	wm.FocusIdx = 0

	// Test SaveSession.
	if err := wm.SaveSession(); err != nil {
		t.Fatalf("SaveSession failed: %v", err)
	}

	// Verify session file was created.
	sessionPath := filepath.Join(configDir(), "session.json")
	if _, err := os.Stat(sessionPath); os.IsNotExist(err) {
		t.Error("session.json was not created")
	}

	// Test LoadSession (won't re-launch since spawn is mocked).
	// But we can verify the file is readable.
	wm2 := &PapyrWM{
		X:    X,
		Cfg:  DefaultConfig(),
		Exec: mockExecutor{},
	}
	wm2.LoadSession()
	// LoadSession updates FocusIdx from the saved session.
	// (It won't re-launch since it tries to exec class names as binaries.)
}

func TestIntegration_RelayoutWithWindows(t *testing.T) {
	_, cleanup := startXvfb(t)
	defer cleanup()

	X, err := xgbutil.NewConn()
	if err != nil {
		t.Fatalf("failed to connect to Xvfb: %v", err)
	}
	defer X.Conn().Close()

	wm := newIntegrationWM(X)

	// Create 5 windows.
	var wins []*xwindow.Window
	for i := 0; i < 5; i++ {
		win, err := xwindow.Create(X, X.RootWin())
		if err != nil {
			t.Fatalf("failed to create window %d: %v", i, err)
		}
		defer win.Destroy()
		wins = append(wins, win)
		wm.Windows = append(wm.Windows, win.Id)
	}

	// Relayout — should position all 5 windows without panic.
	wm.Relayout()

	// Assert geometries are correct!
	for i, winID := range wm.Windows {
		geom, err := xwindow.New(X, winID).Geometry()
		if err != nil {
			t.Fatalf("failed to get geometry for window %d: %v", i, err)
		}
		expectedX := wm.windowScreenX(i)
		expectedY := wm.windowScreenY()
		expectedW := wm.windowWidth(i)
		expectedH := wm.windowClientHeight(i)

		if geom.X() != expectedX {
			t.Errorf("window %d: expected X=%d, got %d", i, expectedX, geom.X())
		}
		if geom.Y() != expectedY {
			t.Errorf("window %d: expected Y=%d, got %d", i, expectedY, geom.Y())
		}
		if geom.Width() != expectedW {
			t.Errorf("window %d: expected Width=%d, got %d", i, expectedW, geom.Width())
		}
		if geom.Height() != expectedH {
			t.Errorf("window %d: expected Height=%d, got %d", i, expectedH, geom.Height())
		}
	}

	// Scroll through all windows.
	for i := 0; i < 5; i++ {
		wm.ScrollRight()
		wm.Relayout()
	}

	// Scroll back.
	for i := 0; i < 5; i++ {
		wm.ScrollLeft()
		wm.Relayout()
	}

	if len(wm.Windows) != 5 {
		t.Errorf("expected 5 windows, got %d", len(wm.Windows))
	}
}

func TestIntegration_MultiWindowPanning(t *testing.T) {
	_, cleanup := startXvfb(t)
	defer cleanup()

	X, err := xgbutil.NewConn()
	if err != nil {
		t.Fatalf("failed to connect to Xvfb: %v", err)
	}
	defer X.Conn().Close()

	wm := newIntegrationWM(X)

	// Create 10 windows.
	for i := 0; i < 10; i++ {
		win, err := xwindow.Create(X, X.RootWin())
		if err != nil {
			t.Fatalf("failed to create window %d: %v", i, err)
		}
		defer win.Destroy()
		wm.Windows = append(wm.Windows, win.Id)
	}

	// Pan to the end (direct — bypass animation for fast test).
	for wm.FocusIdx < len(wm.Windows)-1 {
		wm.FocusIdx++
	}
	wm.Relayout()
	if wm.FocusIdx != 9 {
		t.Errorf("expected focus at 9, got %d", wm.FocusIdx)
	}

	// Pan back to the start.
	for wm.FocusIdx > 0 {
		wm.FocusIdx--
	}
	wm.Relayout()
	if wm.FocusIdx != 0 {
		t.Errorf("expected focus at 0, got %d", wm.FocusIdx)
	}

	// Wait for any stray animation to finish.
	time.Sleep(300 * time.Millisecond)

	// Verify cameraX is computed correctly (first window should be off-screen left).
	cx := wm.cameraX()
	if cx >= 0 {
		t.Errorf("cameraX should be negative when focused on first window, got %d", cx)
	}
}

func TestIntegration_FrameCreation(t *testing.T) {
	_, cleanup := startXvfb(t)
	defer cleanup()

	X, err := xgbutil.NewConn()
	if err != nil {
		t.Fatalf("failed to connect to Xvfb: %v", err)
	}
	defer X.Conn().Close()

	wm := newIntegrationWM(X)

	clientWin, err := xwindow.Create(X, X.RootWin())
	if err != nil {
		t.Fatalf("failed to create client window: %v", err)
	}
	defer clientWin.Destroy()

	wm.Windows = append(wm.Windows, clientWin.Id)

	frame, err := wm.createFrame(clientWin.Id, 10, 20, 400, 300, nil, true)
	if err != nil {
		t.Fatalf("failed to create frame: %v", err)
	}
	wm.Frames[clientWin.Id] = frame
	wm.frameToClient[frame.FrameID] = clientWin.Id

	if frame.ClientID != clientWin.Id {
		t.Errorf("expected ClientID %d, got %d", clientWin.Id, frame.ClientID)
	}

	// Verify the client's parent is now the frame ID
	tree, err := xproto.QueryTree(X.Conn(), clientWin.Id).Reply()
	if err != nil {
		t.Fatalf("failed to query tree: %v", err)
	}
	if tree.Parent != frame.FrameID {
		t.Errorf("expected parent to be frame ID %d, got %d", frame.FrameID, tree.Parent)
	}

	// Clean up frame
	wm.destroyFrame(frame)
	delete(wm.Frames, clientWin.Id)
	delete(wm.frameToClient, frame.FrameID)

	// Verify the client is reparented back to root
	tree2, err := xproto.QueryTree(X.Conn(), clientWin.Id).Reply()
	if err != nil {
		t.Fatalf("failed to query tree after destruction: %v", err)
	}
	if tree2.Parent != X.RootWin() {
		t.Errorf("expected parent to be root %d, got %d", X.RootWin(), tree2.Parent)
	}
}

func TestIntegration_FrameResize(t *testing.T) {
	_, cleanup := startXvfb(t)
	defer cleanup()

	X, err := xgbutil.NewConn()
	if err != nil {
		t.Fatalf("failed to connect to Xvfb: %v", err)
	}
	defer X.Conn().Close()

	wm := newIntegrationWM(X)

	clientWin, err := xwindow.Create(X, X.RootWin())
	if err != nil {
		t.Fatalf("failed to create client window: %v", err)
	}
	defer clientWin.Destroy()

	wm.Windows = append(wm.Windows, clientWin.Id)

	frame, err := wm.createFrame(clientWin.Id, 10, 20, 400, 300, nil, true)
	if err != nil {
		t.Fatalf("failed to create frame: %v", err)
	}
	wm.Frames[clientWin.Id] = frame
	wm.frameToClient[frame.FrameID] = clientWin.Id

	// Resize using the selected theme's asymmetric extents.
	e := wm.decorationTheme().Extents
	wm.resizeFrame(frame, 50, 60, 500, 400)

	// Verify frame geometry.
	fGeom, err := xwindow.New(X, frame.FrameID).Geometry()
	if err != nil {
		t.Fatalf("failed to get frame geometry: %v", err)
	}
	if fGeom.X() != 50 || fGeom.Y() != 60 || fGeom.Width() != 500 || fGeom.Height() != 400 {
		t.Errorf("unexpected frame geometry: x=%d, y=%d, w=%d, h=%d",
			fGeom.X(), fGeom.Y(), fGeom.Width(), fGeom.Height())
	}

	// Verify client is positioned at (bs, bs) within frame.
	cGeom, err := xwindow.New(X, frame.ClientID).Geometry()
	if err != nil {
		t.Fatalf("failed to get client geometry: %v", err)
	}
	expectedClientW := 500 - e.Left - e.Right
	expectedClientH := 400 - e.Top - e.Bottom
	if cGeom.X() != e.Left || cGeom.Y() != e.Top ||
		cGeom.Width() != expectedClientW || cGeom.Height() != expectedClientH {
		t.Errorf("unexpected client geometry: x=%d, y=%d, w=%d, h=%d (want x=%d, y=%d, w=%d, h=%d)",
			cGeom.X(), cGeom.Y(), cGeom.Width(), cGeom.Height(),
			e.Left, e.Top, expectedClientW, expectedClientH)
	}

	// Clean up
	wm.destroyFrame(frame)
}
