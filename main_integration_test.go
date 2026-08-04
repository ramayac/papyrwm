//go:build integration
// +build integration

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/xwindow"
)

// ---------------------------------------------------------------------------
// Xvfb integration tests — require Xvfb and xdotool installed.
// Run with: make test-integration
// ---------------------------------------------------------------------------

// startXvfb launches a virtual X server on the given display.
func startXvfb(t *testing.T, display string) func() {
	t.Helper()
	cmd := exec.Command("Xvfb", display, "-ac", "-screen", "0", "1280x720x24")
	cmd.Env = append(os.Environ(), "DISPLAY="+display)
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start Xvfb on %s: %v", display, err)
	}
	// Wait for Xvfb to be ready.
	time.Sleep(500 * time.Millisecond)

	return func() {
		cmd.Process.Kill()
		cmd.Wait()
	}
}

func TestIntegration_WMStartsAndStops(t *testing.T) {
	display := ":99"
	cleanup := startXvfb(t, display)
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

	wm := &PapyrWM{
		X:              X,
		Cfg:            DefaultConfig(),
		ScreenWidth:    1280,
		ScreenHeight:   720,
		BgColor:        0x000000,
		BorderActive:   0xFFD700,
		BorderInactive: 0x996515,
	}
	wm.WinWidth = (wm.ScreenWidth / 2) - (wm.Cfg.Gap * 2)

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
	display := ":98"
	cleanup := startXvfb(t, display)
	defer cleanup()

	X, err := xgbutil.NewConn()
	if err != nil {
		t.Fatalf("failed to connect to Xvfb: %v", err)
	}
	defer X.Conn().Close()

	// Save original HOME.
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	wm := &PapyrWM{
		X:            X,
		Cfg:          DefaultConfig(),
		ScreenWidth:  1280,
		ScreenHeight: 720,
		Spawn: func(name string, args ...string) error {
			// Mock spawning during tests to avoid executing real binaries.
			return nil
		},
	}
	wm.WinWidth = (wm.ScreenWidth / 2) - (wm.Cfg.Gap * 2)

	// Create two windows using xdotool (simple X clients).
	for i := 0; i < 2; i++ {
		cmd := exec.Command("xdotool", "search", "--onlyvisible", "--class", ".")
		// xdotool may not find anything — that's OK for this test.
		// We'll create windows directly via X.
		_ = cmd
	}

	// Directly create X windows.
	win1, _ := xwindow.Create(X, X.RootWin())
	win2, _ := xwindow.Create(X, X.RootWin())
	defer win1.Destroy()
	defer win2.Destroy()

	wm.Windows = []xproto.Window{win1.Id, win2.Id}
	wm.FocusIdx = 0

	// Test SaveSession.
	wm.SaveSession()

	// Verify session file was created.
	sessionPath := filepath.Join(configDir(), "session.json")
	if _, err := os.Stat(sessionPath); os.IsNotExist(err) {
		t.Error("session.json was not created")
	}

	// Test LoadSession (won't re-launch since spawn is mocked).
	// But we can verify the file is readable.
	wm2 := &PapyrWM{
		X:   X,
		Cfg: DefaultConfig(),
		Spawn: func(name string, args ...string) error {
			// Mock spawning during tests to avoid executing real binaries.
			return nil
		},
	}
	wm2.LoadSession()
	// LoadSession updates FocusIdx from the saved session.
	// (It won't re-launch since it tries to exec class names as binaries.)
}

func TestIntegration_RelayoutWithWindows(t *testing.T) {
	display := ":97"
	cleanup := startXvfb(t, display)
	defer cleanup()

	X, err := xgbutil.NewConn()
	if err != nil {
		t.Fatalf("failed to connect to Xvfb: %v", err)
	}
	defer X.Conn().Close()

	wm := &PapyrWM{
		X:              X,
		Cfg:            DefaultConfig(),
		ScreenWidth:    1280,
		ScreenHeight:   720,
		BgColor:        0x000000,
		BorderActive:   0xFFD700,
		BorderInactive: 0x996515,
	}
	wm.WinWidth = (wm.ScreenWidth / 2) - (wm.Cfg.Gap * 2)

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
		expectedH := wm.windowHeight()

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
	display := ":96"
	cleanup := startXvfb(t, display)
	defer cleanup()

	X, err := xgbutil.NewConn()
	if err != nil {
		t.Fatalf("failed to connect to Xvfb: %v", err)
	}
	defer X.Conn().Close()

	wm := &PapyrWM{
		X:              X,
		Cfg:            DefaultConfig(),
		ScreenWidth:    1280,
		ScreenHeight:   720,
		BgColor:        0x000000,
		BorderActive:   0xFFD700,
		BorderInactive: 0x996515,
	}
	wm.WinWidth = (wm.ScreenWidth / 2) - (wm.Cfg.Gap * 2)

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
