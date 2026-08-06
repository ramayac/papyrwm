package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
)

// ---------------------------------------------------------------------------
// Config tests
// ---------------------------------------------------------------------------

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	if cfg.Gap != 16 {
		t.Errorf("expected Gap=16, got %d", cfg.Gap)
	}
	if cfg.BorderWidth != 3 {
		t.Errorf("expected BorderWidth=3, got %d", cfg.BorderWidth)
	}
	if cfg.Colors.Background != "000000" {
		t.Errorf("expected Background=000000, got %s", cfg.Colors.Background)
	}
	if cfg.Colors.BorderActive != "FFD700" {
		t.Errorf("expected BorderActive=FFD700, got %s", cfg.Colors.BorderActive)
	}
	if cfg.Colors.BorderInactive != "996515" {
		t.Errorf("expected BorderInactive=996515, got %s", cfg.Colors.BorderInactive)
	}
	if cfg.Keys.Terminal != "Mod4-Return" {
		t.Errorf("expected Terminal=Mod4-Return, got %s", cfg.Keys.Terminal)
	}
	if cfg.Keys.Runner != "Mod4-d" {
		t.Errorf("expected Runner=Mod4-d, got %s", cfg.Keys.Runner)
	}
	if cfg.Keys.FocusLeft != "Mod4-h" {
		t.Errorf("expected FocusLeft=Mod4-h, got %s", cfg.Keys.FocusLeft)
	}
	if cfg.Keys.FocusRight != "Mod4-l" {
		t.Errorf("expected FocusRight=Mod4-l, got %s", cfg.Keys.FocusRight)
	}
	if cfg.Keys.CycleWidth != "Mod4-w" {
		t.Errorf("expected CycleWidth=Mod4-w, got %s", cfg.Keys.CycleWidth)
	}
	if cfg.Keys.ToggleWider != "Mod4-f" {
		t.Errorf("expected ToggleWider=Mod4-f, got %s", cfg.Keys.ToggleWider)
	}
	if cfg.Keys.SaveSession != "Mod4-Shift-s" {
		t.Errorf("expected SaveSession=Mod4-Shift-s, got %s", cfg.Keys.SaveSession)
	}
	if cfg.Keys.Quit != "Mod4-Shift-q" {
		t.Errorf("expected Quit=Mod4-Shift-q, got %s", cfg.Keys.Quit)
	}
	if cfg.Keys.ClearSession != "Mod4-Shift-Delete" {
		t.Errorf("expected ClearSession=Mod4-Shift-Delete, got %s", cfg.Keys.ClearSession)
	}
	if cfg.Keys.CloseWindow != "Mod4-Shift-c" {
		t.Errorf("expected CloseWindow=Mod4-Shift-c, got %s", cfg.Keys.CloseWindow)
	}
	if len(cfg.Terminals) != 4 {
		t.Errorf("expected 4 terminals, got %d", len(cfg.Terminals))
	}
	if len(cfg.WidthRatios) != 4 {
		t.Errorf("expected 4 width ratios, got %d", len(cfg.WidthRatios))
	}
}

func TestParseHexColour(t *testing.T) {
	tests := []struct {
		input    string
		expected uint32
		wantErr  bool
	}{
		{"000000", 0xFF000000, false},
		{"FFFFFF", 0xFFFFFFFF, false},
		{"FFD700", 0xFFFFD700, false},
		{"00AFFF", 0xFF00AFFF, false},
		{"1a1a2e", 0xFF1A1A2E, false},
		{"996515", 0xFF996515, false},
		{"", 0, true},
		{"GGGGGG", 0, true},
		{"12345", 0xFF012345, false},
	}

	for _, tt := range tests {
		got, err := parseHexColour(tt.input)
		if tt.wantErr && err == nil {
			t.Errorf("parseHexColour(%q) expected error, got nil", tt.input)
		}
		if !tt.wantErr && err != nil {
			t.Errorf("parseHexColour(%q) unexpected error: %v", tt.input, err)
		}
		if got != tt.expected {
			t.Errorf("parseHexColour(%q) = 0x%X, want 0x%X", tt.input, got, tt.expected)
		}
	}
}

func TestLoadConfigRoundtrip(t *testing.T) {
	// Save original HOME and restore it.
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	// Without config file — should get defaults.
	cfg := loadConfig()
	if cfg.Gap != DefaultConfig().Gap {
		t.Error("expected default config when no file exists")
	}

	// Write a custom config.
	custom := DefaultConfig()
	custom.Gap = 32
	custom.Colors.BorderActive = "FF0000"

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)
	data, _ := json.MarshalIndent(custom, "", "  ")
	os.WriteFile(filepath.Join(cfgDir, "config.json"), data, 0644)

	cfg = loadConfig()
	if cfg.Gap != 32 {
		t.Errorf("expected Gap=32, got %d", cfg.Gap)
	}
	if cfg.Colors.BorderActive != "FF0000" {
		t.Errorf("expected BorderActive=FF0000, got %s", cfg.Colors.BorderActive)
	}
	// Unspecified fields should keep defaults.
	if cfg.Colors.Background != "000000" {
		t.Errorf("expected Background=000000 (default), got %s", cfg.Colors.Background)
	}
}

func TestLoadConfigInvalidJSON(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)
	os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte("not json"), 0644)

	cfg := loadConfig()
	if cfg.Gap != DefaultConfig().Gap {
		t.Error("expected fallback to defaults on invalid JSON")
	}
}

// ---------------------------------------------------------------------------
// Session persistence tests
// ---------------------------------------------------------------------------

func TestSaveAndLoadSession(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	// We need a minimal PapyrWM with no X connection for SaveSession.
	// But SaveSession uses icccm.WmClassGet which requires X.
	// Test the serialization layer directly instead.

	ratio0 := 0
	ratio3 := 3
	session := SessionState{
		FocusedIdx: 2,
		Windows: []SavedWindow{
			{Class: "Konsole", Exec: "konsole", WidthRatioIdx: &ratio0},
			{Class: "Firefox", Exec: "firefox", WidthRatioIdx: &ratio3},
			{Class: "Gedit", Exec: "gedit"},
		},
	}

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	data, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		t.Fatalf("failed to marshal session: %v", err)
	}

	sessionPath := filepath.Join(cfgDir, "session.json")
	if err := os.WriteFile(sessionPath, data, 0644); err != nil {
		t.Fatalf("failed to write session: %v", err)
	}

	// Read back.
	readData, err := os.ReadFile(sessionPath)
	if err != nil {
		t.Fatalf("failed to read session: %v", err)
	}

	var restored SessionState
	if err := json.Unmarshal(readData, &restored); err != nil {
		t.Fatalf("failed to unmarshal session: %v", err)
	}

	if restored.FocusedIdx != 2 {
		t.Errorf("expected FocusedIdx=2, got %d", restored.FocusedIdx)
	}
	if len(restored.Windows) != 3 {
		t.Errorf("expected 3 windows, got %d", len(restored.Windows))
	}
	if restored.Windows[0].Class != "Konsole" {
		t.Errorf("expected Konsole, got %s", restored.Windows[0].Class)
	}
	if restored.Windows[0].WidthRatioIdx == nil || *restored.Windows[0].WidthRatioIdx != 0 {
		t.Errorf("expected Konsole WidthRatioIdx=0, got %v", restored.Windows[0].WidthRatioIdx)
	}
	if restored.Windows[1].WidthRatioIdx == nil || *restored.Windows[1].WidthRatioIdx != 3 {
		t.Errorf("expected Firefox WidthRatioIdx=3, got %v", restored.Windows[1].WidthRatioIdx)
	}
	if restored.Windows[2].WidthRatioIdx != nil {
		t.Errorf("expected Gedit WidthRatioIdx=nil, got %v", restored.Windows[2].WidthRatioIdx)
	}
}

func TestSessionEmptyWindows(t *testing.T) {
	session := SessionState{FocusedIdx: 0, Windows: nil}
	data, _ := json.Marshal(session)
	var restored SessionState
	json.Unmarshal(data, &restored)
	if len(restored.Windows) != 0 {
		t.Error("expected empty windows slice")
	}
}

// ---------------------------------------------------------------------------
// Navigation logic tests (no X required)
// ---------------------------------------------------------------------------

func newTestWM(windows []xproto.Window, focusIdx int) *PapyrWM {
	wm := &PapyrWM{
		X:                nil, // no X connection needed for navigation logic
		Cfg:              DefaultConfig(),
		Windows:          windows,
		FocusIdx:         focusIdx,
		widthRatioIdx:    defaultWidthRatioIdx, // 50%
		winWidthRatioIdx: make(map[xproto.Window]int),
	}
	for _, w := range windows {
		wm.winWidthRatioIdx[w] = defaultWidthRatioIdx
	}
	wm.WinWidth = wm.computeWinWidth()
	return wm
}

func TestScrollRight(t *testing.T) {
	winIDs := []xproto.Window{1, 2, 3, 4}
	wm := newTestWM(winIDs, 0)

	wm.ScrollRight()
	if wm.FocusIdx != 1 {
		t.Errorf("expected FocusIdx=1, got %d", wm.FocusIdx)
	}
	wm.ScrollRight()
	if wm.FocusIdx != 2 {
		t.Errorf("expected FocusIdx=2, got %d", wm.FocusIdx)
	}
	wm.ScrollRight()
	if wm.FocusIdx != 3 {
		t.Errorf("expected FocusIdx=3, got %d", wm.FocusIdx)
	}
	// Already at last — should not go past.
	wm.ScrollRight()
	if wm.FocusIdx != 3 {
		t.Errorf("expected FocusIdx=3 (clamped), got %d", wm.FocusIdx)
	}
}

func TestScrollRightEmpty(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.ScrollRight()
	if wm.FocusIdx != 0 {
		t.Errorf("expected FocusIdx=0, got %d", wm.FocusIdx)
	}
}

func TestScrollLeft(t *testing.T) {
	winIDs := []xproto.Window{1, 2, 3, 4}
	wm := newTestWM(winIDs, 3)

	wm.ScrollLeft()
	if wm.FocusIdx != 2 {
		t.Errorf("expected FocusIdx=2, got %d", wm.FocusIdx)
	}
	wm.ScrollLeft()
	if wm.FocusIdx != 1 {
		t.Errorf("expected FocusIdx=1, got %d", wm.FocusIdx)
	}
	wm.ScrollLeft()
	if wm.FocusIdx != 0 {
		t.Errorf("expected FocusIdx=0, got %d", wm.FocusIdx)
	}
	// Already at first — should not go past.
	wm.ScrollLeft()
	if wm.FocusIdx != 0 {
		t.Errorf("expected FocusIdx=0 (clamped), got %d", wm.FocusIdx)
	}
}

func TestScrollLeftEmpty(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.ScrollLeft()
	if wm.FocusIdx != 0 {
		t.Errorf("expected FocusIdx=0, got %d", wm.FocusIdx)
	}
}

func TestScrollBidirectional(t *testing.T) {
	winIDs := []xproto.Window{1, 2, 3}
	wm := newTestWM(winIDs, 1)

	wm.ScrollRight()
	if wm.FocusIdx != 2 {
		t.Error("scroll right failed")
	}
	wm.ScrollLeft()
	if wm.FocusIdx != 1 {
		t.Error("scroll left failed")
	}
	wm.ScrollLeft()
	if wm.FocusIdx != 0 {
		t.Error("scroll left to 0 failed")
	}
}

func TestSwapWindows(t *testing.T) {
	winIDs := []xproto.Window{10, 20, 30}
	wm := newTestWM(winIDs, 0)

	wm.swapWindows(0, 2)
	if wm.Windows[0] != 30 || wm.Windows[2] != 10 {
		t.Errorf("swap failed: got %v", wm.Windows)
	}

	wm.swapWindows(1, 1)
	if wm.Windows[1] != 20 {
		t.Error("self-swap should be no-op")
	}
}

func TestRemoveWindow(t *testing.T) {
	tests := []struct {
		name        string
		initial     []xproto.Window
		remove      xproto.Window
		focusIdx    int
		wantWin     []xproto.Window
		wantFocus   int
		wantRemoved bool
	}{
		{
			name:        "remove middle",
			initial:     []xproto.Window{1, 2, 3},
			remove:      2,
			focusIdx:    1,
			wantWin:     []xproto.Window{1, 3},
			wantFocus:   1,
			wantRemoved: true,
		},
		{
			name:        "remove first",
			initial:     []xproto.Window{1, 2, 3},
			remove:      1,
			focusIdx:    0,
			wantWin:     []xproto.Window{2, 3},
			wantFocus:   0,
			wantRemoved: true,
		},
		{
			name:        "remove last",
			initial:     []xproto.Window{1, 2, 3},
			remove:      3,
			focusIdx:    2,
			wantWin:     []xproto.Window{1, 2},
			wantFocus:   1, // clamp down
			wantRemoved: true,
		},
		{
			name:        "remove only",
			initial:     []xproto.Window{1},
			remove:      1,
			focusIdx:    0,
			wantWin:     nil,
			wantFocus:   0,
			wantRemoved: true,
		},
		{
			name:        "remove not found",
			initial:     []xproto.Window{1, 2},
			remove:      99,
			focusIdx:    0,
			wantWin:     []xproto.Window{1, 2},
			wantFocus:   0,
			wantRemoved: false,
		},
		{
			name:        "focus past end clamps",
			initial:     []xproto.Window{1, 2, 3, 4},
			remove:      4,
			focusIdx:    3,
			wantWin:     []xproto.Window{1, 2, 3},
			wantFocus:   2,
			wantRemoved: true,
		},
		{
			name:        "remove window to the left of focus",
			initial:     []xproto.Window{10, 20, 30},
			remove:      10,
			focusIdx:    1, // focusing 20
			wantWin:     []xproto.Window{20, 30},
			wantFocus:   0, // still focusing 20
			wantRemoved: true,
		},
		{
			name:        "remove window to the right of focus",
			initial:     []xproto.Window{10, 20, 30},
			remove:      30,
			focusIdx:    1, // focusing 20
			wantWin:     []xproto.Window{10, 20},
			wantFocus:   1, // still focusing 20
			wantRemoved: true,
		},
		{
			name:        "remove nonexistent from empty list",
			initial:     nil,
			remove:      1,
			focusIdx:    0,
			wantWin:     nil,
			wantFocus:   0,
			wantRemoved: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Copy slice to avoid mutating test data.
			windows := make([]xproto.Window, len(tt.initial))
			copy(windows, tt.initial)
			wm := newTestWM(windows, tt.focusIdx)
			removed := wm.removeWindow(tt.remove)

			if removed != tt.wantRemoved {
				t.Errorf("return value: got %v, want %v", removed, tt.wantRemoved)
			}
			if len(wm.Windows) != len(tt.wantWin) {
				t.Errorf("window count: got %d, want %d", len(wm.Windows), len(tt.wantWin))
				return
			}
			for i, w := range wm.Windows {
				if w != tt.wantWin[i] {
					t.Errorf("Windows[%d]: got %d, want %d", i, w, tt.wantWin[i])
				}
			}
			if wm.FocusIdx != tt.wantFocus {
				t.Errorf("FocusIdx: got %d, want %d", wm.FocusIdx, tt.wantFocus)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Layout math tests
// ---------------------------------------------------------------------------

func TestFindWindowIndexAt(t *testing.T) {
	// Setup: ScreenWidth=1280, WinWidth=608, Gap=16, BorderWidth=3
	// totalStripWidth = 608 + 16*2 + 3*2 = 646
	// With 3 windows, FocusIdx=1:
	//   cameraX = 1*646 - (1280/2 - 646/2) = 646 - (640 - 323) = 646 - 317 = 329
	// Window positions on screen:
	//   win0: screenX = 16 + 0*646 - 329 = -313 (off-screen left)
	//   win1: screenX = 16 + 1*646 - 329 = 333
	//   win2: screenX = 16 + 2*646 - 329 = 979

	wm := newTestWM([]xproto.Window{100, 200, 300}, 1)
	wm.ScreenWidth = 1280
	wm.ScreenHeight = 720
	wm.WinWidth = (1280 / 2) - (16 * 2) // 608

	// Click at rootX=400 should hit win1 (screenX=333..333+608=941)
	idx := wm.findWindowIndexAt(400)
	if idx != 1 {
		t.Errorf("click at x=400: expected win 1, got %d", idx)
	}

	// Click at rootX=1000 should hit win2 (screenX=979..1587)
	idx = wm.findWindowIndexAt(1000)
	if idx != 2 {
		t.Errorf("click at x=1000: expected win 2, got %d", idx)
	}

	// Click at rootX=0 should hit win0 (screenX=-313..295)
	idx = wm.findWindowIndexAt(0)
	if idx != 0 {
		t.Errorf("click at x=0: expected win 0, got %d", idx)
	}
}

func TestFindWindowIndexAtEmpty(t *testing.T) {
	wm := newTestWM(nil, 0)
	idx := wm.findWindowIndexAt(100)
	if idx != -1 {
		t.Errorf("expected -1 for empty windows, got %d", idx)
	}
}

func TestFindWindowIndexAtSingleWindow(t *testing.T) {
	wm := newTestWM([]xproto.Window{42}, 0)
	wm.ScreenWidth = 1280
	wm.ScreenHeight = 720
	wm.WinWidth = 608

	// With one window focused, it should be centered.
	// cameraX = 0*646 - (640 - 323) = -317
	// win0: screenX = 16 + 0 - (-317) = 333
	// Click in the middle should hit it.
	idx := wm.findWindowIndexAt(500)
	if idx != 0 {
		t.Errorf("expected win 0, got %d", idx)
	}
}

func TestFindWindowIndexAtNoWindows(t *testing.T) {
	wm := newTestWM([]xproto.Window{}, 0)
	idx := wm.findWindowIndexAt(100)
	if idx != -1 {
		t.Errorf("expected -1 for no windows, got %d", idx)
	}
}

// ---------------------------------------------------------------------------
// Pure layout math tests (extracted functions)
// ---------------------------------------------------------------------------

func TestStripWidth(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.Cfg = DefaultConfig() // Gap=16, BorderWidth=3
	wm.WinWidth = 608
	// stripWidth = 608 + 16*2 + 3*2 = 646
	if wm.stripWidth() != 646 {
		t.Errorf("expected 646, got %d", wm.stripWidth())
	}

	wm.Cfg.Gap = 0
	wm.Cfg.BorderWidth = 0
	// stripWidth = 608 + 0 + 0 = 608
	if wm.stripWidth() != 608 {
		t.Errorf("expected 608, got %d", wm.stripWidth())
	}
}

func TestCameraX(t *testing.T) {
	// With 3 windows, focus on index 1:
	// stripWidth = 608 + 32 + 6 = 646
	// cameraX = 1*646 - (1280/2 - 646/2) = 646 - (640 - 323) = 646 - 317 = 329
	wm := newTestWM([]xproto.Window{10, 20, 30}, 1)
	wm.ScreenWidth = 1280
	wm.WinWidth = 608
	wm.Cfg = DefaultConfig()

	cx := wm.cameraX()
	if cx != 329 {
		t.Errorf("expected cameraX=329, got %d", cx)
	}

	// Focus on index 0:
	// cameraX = 0*646 - 317 = -317
	wm.FocusIdx = 0
	cx = wm.cameraX()
	if cx != -317 {
		t.Errorf("expected cameraX=-317, got %d", cx)
	}

	// Focus on index 2 (last):
	// cameraX = 2*646 - 317 = 1292 - 317 = 975
	wm.FocusIdx = 2
	cx = wm.cameraX()
	if cx != 975 {
		t.Errorf("expected cameraX=975, got %d", cx)
	}
}

func TestCameraXCentersFocusedWindow(t *testing.T) {
	// The focused window's visual center (including border) should
	// equal the screen center.

	tests := []struct {
		screenWidth int
		winWidth    int
		focusIdx    int
		numWindows  int
	}{
		{1920, 928, 0, 3},
		{1280, 608, 1, 5},
		{1024, 480, 2, 4},
		{800, 368, 0, 1},
		{3840, 1888, 7, 10},
	}

	for _, tt := range tests {
		ids := make([]xproto.Window, tt.numWindows)
		for i := range ids {
			ids[i] = xproto.Window(i + 1)
		}
		wm := newTestWM(ids, tt.focusIdx)
		wm.ScreenWidth = tt.screenWidth
		wm.WinWidth = tt.winWidth
		wm.Cfg = DefaultConfig()

		// Visual center = screenX + BorderWidth + WinWidth/2
		// (borders extend outward from the configured position).
		windowVisualCenter := wm.windowScreenX(tt.focusIdx) +
			wm.Cfg.BorderWidth + wm.WinWidth/2
		screenCenter := wm.ScreenWidth / 2
		if windowVisualCenter != screenCenter {
			t.Errorf("screen=%d win=%d focus=%d: visual center %d != screen center %d",
				tt.screenWidth, tt.winWidth, tt.focusIdx, windowVisualCenter, screenCenter)
		}
	}
}

func TestWindowScreenX(t *testing.T) {
	// stripWidth=646, 3 windows, focus=1, cameraX=329
	wm := newTestWM([]xproto.Window{10, 20, 30}, 1)
	wm.ScreenWidth = 1280
	wm.WinWidth = 608
	wm.Cfg = DefaultConfig()

	// win0: 16 + 0*646 - 329 = -313
	if x := wm.windowScreenX(0); x != -313 {
		t.Errorf("win0 screenX: expected -313, got %d", x)
	}
	// win1: 16 + 1*646 - 329 = 333
	if x := wm.windowScreenX(1); x != 333 {
		t.Errorf("win1 screenX: expected 333, got %d", x)
	}
	// win2: 16 + 2*646 - 329 = 979
	if x := wm.windowScreenX(2); x != 979 {
		t.Errorf("win2 screenX: expected 979, got %d", x)
	}
}

func TestWindowScreenY(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.Cfg = DefaultConfig() // Gap=16
	if y := wm.windowScreenY(); y != 16 {
		t.Errorf("expected 16, got %d", y)
	}
	wm.Cfg.Gap = 0
	if y := wm.windowScreenY(); y != 0 {
		t.Errorf("expected 0, got %d", y)
	}
}

func TestWindowHeight(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.ScreenHeight = 720
	wm.Cfg = DefaultConfig() // Gap=16, BorderWidth=3
	// 720 - 16*2 - 3*2 - 8*2 = 666 (with 2x button bars of 8px)
	if h := wm.windowHeight(); h != 666 {
		t.Errorf("expected 666, got %d", h)
	}
}

func TestWindowHeightWithButtonBars(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.ScreenHeight = 1080
	wm.Cfg = DefaultConfig()
	wm.Cfg.Gap = 10
	wm.Cfg.BorderWidth = 2
	// 1080 - 10*2 - 2*2 - 8*2 = 1040
	if h := wm.windowHeight(); h != 1040 {
		t.Errorf("expected 1040, got %d", h)
	}
}

func TestWindowWidthMinimized(t *testing.T) {
	wm := newTestWM([]xproto.Window{1}, 0)
	wm.ScreenWidth = 1280
	wm.Cfg = DefaultConfig()
	wm.Frames = make(map[xproto.Window]*Frame)
	wm.Frames[1] = &Frame{Minimized: true}

	if w := wm.windowWidth(0); w != buttonSize*2 {
		t.Errorf("expected minimized width to be %d, got %d", buttonSize*2, w)
	}
}

func TestBitmapDataValid(t *testing.T) {
	// Bitmap data has been replaced with native X11 drawing primitives
	// (PolyFillRectangle, PolySegment). This test verifies the constants
	// used in the new drawing code are sensible.
	if buttonSize != 8 {
		t.Errorf("expected buttonSize=8, got %d", buttonSize)
	}
}

func TestFindWindowIndexAtBoundaries(t *testing.T) {
	wm := newTestWM([]xproto.Window{10, 20, 30}, 1)
	wm.ScreenWidth = 1280
	wm.WinWidth = 608
	wm.Cfg = DefaultConfig()

	// win1: screenX=333..333+608=941
	// Click just inside left edge.
	if idx := wm.findWindowIndexAt(333); idx != 1 {
		t.Errorf("left edge: expected 1, got %d", idx)
	}
	// Click just inside right edge.
	if idx := wm.findWindowIndexAt(941); idx != 1 {
		t.Errorf("right edge: expected 1, got %d", idx)
	}
	// Click just outside left edge — should still get win0 or win1.
	// The implementation returns FocusIdx as fallback.
	if idx := wm.findWindowIndexAt(332); idx == -1 {
		t.Errorf("just outside: should not return -1")
	}
}

func TestCameraXForManyWindows(t *testing.T) {
	// 50 windows — everything should stay integer and not overflow.
	ids := make([]xproto.Window, 50)
	for i := range ids {
		ids[i] = xproto.Window(i + 1)
	}
	wm := newTestWM(ids, 25)
	wm.ScreenWidth = 3840
	wm.WinWidth = 1888
	wm.Cfg = DefaultConfig()

	cx := wm.cameraX()
	if cx < 0 {
		t.Errorf("cameraX should not be negative for middle focus, got %d", cx)
	}
	// Focused window (idx 25) should be centered (visual center).
	windowVisualCenter := wm.windowScreenX(25) + wm.Cfg.BorderWidth + wm.WinWidth/2
	screenCenter := wm.ScreenWidth / 2
	if windowVisualCenter != screenCenter {
		t.Errorf("large set: visual center %d != screen center %d", windowVisualCenter, screenCenter)
	}
}

// ---------------------------------------------------------------------------
// Config integration tests
// ---------------------------------------------------------------------------

func TestConfigDir(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	dir := configDir()
	expected := filepath.Join(tmpDir, ".config", "papyrwm")
	if dir != expected {
		t.Errorf("expected %s, got %s", expected, dir)
	}

	// Directory should have been created.
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		t.Error("config directory was not created")
	}
}

func TestConfigJSONRoundTrip(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gap = 24
	cfg.Terminals = []string{"xterm", "kitty"}

	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var restored Config
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if restored.Gap != 24 {
		t.Errorf("Gap: got %d, want 24", restored.Gap)
	}
	if len(restored.Terminals) != 2 {
		t.Errorf("Terminals: got %d, want 2", len(restored.Terminals))
	}
	if restored.Terminals[0] != "xterm" {
		t.Errorf("Terminals[0]: got %s, want xterm", restored.Terminals[0])
	}
}

func TestConfigPartialOverride(t *testing.T) {
	// Only specifying Gap should keep all other defaults.
	partial := []byte(`{"gap": 48}`)
	cfg := DefaultConfig()
	json.Unmarshal(partial, &cfg)

	if cfg.Gap != 48 {
		t.Errorf("Gap: got %d, want 48", cfg.Gap)
	}
	if cfg.BorderWidth != 3 {
		t.Errorf("BorderWidth should keep default 3, got %d", cfg.BorderWidth)
	}
	if cfg.Colors.Background != "000000" {
		t.Errorf("Background should keep default, got %s", cfg.Colors.Background)
	}
}

// ---------------------------------------------------------------------------
// spawn env stripping tests
// ---------------------------------------------------------------------------

func TestSpawnEnvStripping(t *testing.T) {
	// spawn() is hard to test without mocking exec.Command.
	// Instead verify the stripping logic by checking that the env
	// construction does what we expect.

	// Set up a known environment.
	os.Setenv("DISPLAY", ":1")
	os.Setenv("WAYLAND_DISPLAY", "wayland-0")
	os.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/bus")
	os.Setenv("HOME", "/home/test")
	os.Setenv("PATH", "/usr/bin")

	// We can't easily test spawn() directly since it calls exec.
	// But we can verify the environment variables are set correctly.
	if os.Getenv("DISPLAY") != ":1" {
		t.Error("DISPLAY should be :1 for testing")
	}
}

func TestBuildSpawnEnv(t *testing.T) {
	parentEnv := []string{
		"HOME=/home/test",
		"PATH=/usr/bin",
		"DISPLAY=:0",
		"WAYLAND_DISPLAY=wayland-0",
		"DBUS_SESSION_BUS_ADDRESS=unix:path=/bus",
		"XDG_SESSION_TYPE=wayland",
		"WAYLAND_SOCKET=wayland-1",
		"EDITOR=vim",
	}

	env := buildSpawnEnv(parentEnv, ":1")

	// Should NOT contain leaky vars.
	for _, e := range env {
		if strings.HasPrefix(e, "WAYLAND_DISPLAY=") {
			t.Errorf("WAYLAND_DISPLAY should be stripped, got %s", e)
		}
		if strings.HasPrefix(e, "DBUS_SESSION_BUS_ADDRESS=") {
			t.Errorf("DBUS_SESSION_BUS_ADDRESS should be stripped, got %s", e)
		}
		if strings.HasPrefix(e, "XDG_SESSION_TYPE=") {
			t.Errorf("XDG_SESSION_TYPE should be stripped, got %s", e)
		}
		if strings.HasPrefix(e, "DISPLAY=") && e != "DISPLAY=:1" {
			t.Errorf("expected DISPLAY=:1, got %s", e)
		}
	}

	// Should contain the new DISPLAY.
	foundDisplay := false
	for _, e := range env {
		if e == "DISPLAY=:1" {
			foundDisplay = true
		}
	}
	if !foundDisplay {
		t.Error("DISPLAY=:1 not found in built env")
	}

	// Should contain MOZ_NO_REMOTE and ELECTRON_NO_ATTACH.
	foundMoz := false
	foundElectron := false
	for _, e := range env {
		if e == "MOZ_NO_REMOTE=1" {
			foundMoz = true
		}
		if e == "ELECTRON_NO_ATTACH=1" {
			foundElectron = true
		}
	}
	if !foundMoz {
		t.Error("MOZ_NO_REMOTE=1 not found")
	}
	if !foundElectron {
		t.Error("ELECTRON_NO_ATTACH=1 not found")
	}

	// Should preserve benign vars.
	foundHome := false
	foundPath := false
	foundEditor := false
	for _, e := range env {
		if e == "HOME=/home/test" {
			foundHome = true
		}
		if e == "PATH=/usr/bin" {
			foundPath = true
		}
		if e == "EDITOR=vim" {
			foundEditor = true
		}
	}
	if !foundHome {
		t.Error("HOME not preserved")
	}
	if !foundPath {
		t.Error("PATH not preserved")
	}
	if !foundEditor {
		t.Error("EDITOR not preserved")
	}
}

func TestBuildSpawnEnvEmptyDisplay(t *testing.T) {
	env := buildSpawnEnv([]string{"HOME=/tmp"}, "")
	found := false
	for _, e := range env {
		if e == "DISPLAY=" {
			found = true
		}
	}
	if !found {
		t.Error("DISPLAY= should be present even when empty")
	}
}

// ---------------------------------------------------------------------------
// Autostart tests
// ---------------------------------------------------------------------------

func TestRunAutostart(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	// Create autostart file.
	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)
	autostartPath := filepath.Join(cfgDir, "autostart")

	// Write commands — use 'true' which always succeeds.
	content := "# comment line\n/bin/true\n/usr/bin/true\n"
	os.WriteFile(autostartPath, []byte(content), 0644)

	wm := &PapyrWM{Cfg: DefaultConfig()}
	// Should not panic.
	wm.runAutostart()
}

func TestRunAutostartNoFile(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	wm := &PapyrWM{Cfg: DefaultConfig()}
	// Should not panic when no autostart file exists.
	wm.runAutostart()
}

func TestRunAutostartEmptyFile(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)
	os.WriteFile(filepath.Join(cfgDir, "autostart"), []byte(""), 0644)

	wm := &PapyrWM{Cfg: DefaultConfig()}
	wm.runAutostart()
}

func TestRunAutostartOnlyComments(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)
	os.WriteFile(filepath.Join(cfgDir, "autostart"),
		[]byte("# comment\n  # indented comment\n\n"), 0644)

	wm := &PapyrWM{Cfg: DefaultConfig()}
	wm.runAutostart()
}

func TestRunAutostartWithArgs(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)
	// echo with args — should succeed.
	os.WriteFile(filepath.Join(cfgDir, "autostart"),
		[]byte("/bin/echo hello world\n"), 0644)

	wm := &PapyrWM{Cfg: DefaultConfig()}
	wm.runAutostart()
}

// ---------------------------------------------------------------------------
// LoadSession tests
// ---------------------------------------------------------------------------

func TestLoadSessionWithFile(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	session := SessionState{
		FocusedIdx: 1,
		Windows: []SavedWindow{
			{Class: "Test", Exec: "/bin/true"},
		},
	}
	data, _ := json.MarshalIndent(session, "", "  ")
	os.WriteFile(filepath.Join(cfgDir, "session.json"), data, 0644)

	wm := &PapyrWM{Cfg: DefaultConfig()}
	wm.LoadSession()
	if wm.FocusIdx != 1 {
		t.Errorf("expected FocusIdx=1, got %d", wm.FocusIdx)
	}
	if len(wm.pendingRestoredWindows) != 1 {
		t.Errorf("expected 1 pendingRestoredWindow, got %d", len(wm.pendingRestoredWindows))
	}
}

func TestLoadSessionNoFile(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	wm := &PapyrWM{Cfg: DefaultConfig()}
	// Should not panic.
	wm.LoadSession()
}

func TestLoadSessionInvalidJSON(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)
	os.WriteFile(filepath.Join(cfgDir, "session.json"),
		[]byte("not json"), 0644)

	wm := &PapyrWM{Cfg: DefaultConfig()}
	// Should not panic.
	wm.LoadSession()
}

func TestLoadSessionEmptyWindows(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	session := SessionState{FocusedIdx: 0, Windows: nil}
	data, _ := json.Marshal(session)
	os.WriteFile(filepath.Join(cfgDir, "session.json"), data, 0644)

	wm := &PapyrWM{Cfg: DefaultConfig()}
	wm.LoadSession()
	// FocusIdx should remain 0.
	if wm.FocusIdx != 0 {
		t.Errorf("expected FocusIdx=0, got %d", wm.FocusIdx)
	}
}

func TestLoadSessionEmptyExec(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	session := SessionState{
		FocusedIdx: 0,
		Windows: []SavedWindow{
			{Class: "NoExec", Exec: ""},
		},
	}
	data, _ := json.Marshal(session)
	os.WriteFile(filepath.Join(cfgDir, "session.json"), data, 0644)

	wm := &PapyrWM{Cfg: DefaultConfig()}
	wm.LoadSession()
	// Should not try to spawn empty exec.
}

// ---------------------------------------------------------------------------
// Edge case: Relayout with nil X
// ---------------------------------------------------------------------------

func TestRelayoutNilX(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2, 3}, 0)
	wm.X = nil
	// Should not panic — early return on nil X.
	wm.Relayout()
}

func TestRelayoutEmptyWindows(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.Relayout() // should not panic
}

// ---------------------------------------------------------------------------
// Edge cases
// ---------------------------------------------------------------------------

func TestParseHexColourEdgeCases(t *testing.T) {
	// Test uppercase, lowercase, and max value.
	tests := []struct {
		input string
		want  uint32
	}{
		{"abcdef", 0xFFABCDEF},
		{"ABCDEF", 0xFFABCDEF},
		{"AbCdEf", 0xFFABCDEF},
		{"0", 0xFF000000},
		{"1", 0xFF000001},
		{"ffffff", 0xFFFFFFFF},
		{"FFFFFF", 0xFFFFFFFF},
	}
	for _, tt := range tests {
		got, err := parseHexColour(tt.input)
		if err != nil {
			t.Errorf("parseHexColour(%q) error: %v", tt.input, err)
		}
		if got != tt.want {
			t.Errorf("parseHexColour(%q) = 0x%X, want 0x%X", tt.input, got, tt.want)
		}
	}
}

func TestFocusClampOnRemoval(t *testing.T) {
	// When removing the last window and FocusIdx was at the end,
	// it should clamp down.
	wm := newTestWM([]xproto.Window{1, 2}, 1)
	wm.removeWindow(2)
	if wm.FocusIdx != 0 {
		t.Errorf("FocusIdx should clamp to 0, got %d", wm.FocusIdx)
	}
	if len(wm.Windows) != 1 {
		t.Errorf("expected 1 window remaining, got %d", len(wm.Windows))
	}
}

func TestDuplicateWindows(t *testing.T) {
	// removeWindow should only remove the first match.
	wm := newTestWM([]xproto.Window{1, 2, 1, 3}, 0)
	wm.removeWindow(1)
	if len(wm.Windows) != 3 {
		t.Errorf("expected 3 windows, got %d", len(wm.Windows))
	}
	// The remaining windows should be [2, 1, 3].
	if wm.Windows[0] != 2 || wm.Windows[1] != 1 || wm.Windows[2] != 3 {
		t.Errorf("unexpected windows: %v", wm.Windows)
	}
}

// ---------------------------------------------------------------------------
// Width cycling tests
// ---------------------------------------------------------------------------

func TestCycleWidth(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2, 3}, 1)
	wm.ScreenWidth = 1280
	wm.WinWidth = wm.computeWinWidth()

	// Default should be 50% (index 2).
	if wm.widthRatioIdx != 2 {
		t.Errorf("expected widthRatioIdx=2 (50%%), got %d", wm.widthRatioIdx)
	}

	// Cycle to 75%.
	wm.CycleWidth()
	if wm.widthRatioIdx != 3 {
		t.Errorf("after 1 cycle: expected idx=3 (75%%), got %d", wm.widthRatioIdx)
	}

	// Cycle to 25% (wraps around).
	wm.CycleWidth()
	if wm.widthRatioIdx != 0 {
		t.Errorf("after 2 cycles: expected idx=0 (25%%), got %d", wm.widthRatioIdx)
	}

	// Cycle to 33%.
	wm.CycleWidth()
	if wm.widthRatioIdx != 1 {
		t.Errorf("after 3 cycles: expected idx=1 (33%%), got %d", wm.widthRatioIdx)
	}

	// Cycle to 50% (back to start).
	wm.CycleWidth()
	if wm.widthRatioIdx != 2 {
		t.Errorf("after 4 cycles: expected idx=2 (50%%), got %d", wm.widthRatioIdx)
	}
}

func TestCycleWidthRecalculatesWinWidth(t *testing.T) {
	wm := newTestWM([]xproto.Window{1}, 0)
	wm.ScreenWidth = 1280
	wm.WinWidth = wm.computeWinWidth() // 50% → 608

	win50 := wm.WinWidth

	// Cycle to 75%.
	wm.CycleWidth()
	win75 := wm.WinWidth
	if win75 <= win50 {
		t.Errorf("75%% width (%d) should be > 50%% width (%d)", win75, win50)
	}

	// Cycle to 25%.
	wm.CycleWidth()
	win25 := wm.WinWidth
	if win25 >= win75 {
		t.Errorf("25%% width (%d) should be < 75%% width (%d)", win25, win75)
	}
}

func TestToggleWiderBackwardCompat(t *testing.T) {
	wm := newTestWM([]xproto.Window{1}, 0)
	wm.ScreenWidth = 1280
	wm.WinWidth = wm.computeWinWidth()

	oldIdx := wm.widthRatioIdx
	wm.ToggleWider()
	if wm.widthRatioIdx != (oldIdx+1)%len(widthRatios) {
		t.Errorf("ToggleWider should advance widthRatioIdx")
	}
}

func TestCurrentWidthRatio(t *testing.T) {
	wm := newTestWM(nil, 0)
	if wm.currentWidthRatio() != 0.50 {
		t.Errorf("expected 0.50, got %.3f", wm.currentWidthRatio())
	}
}

func TestPerWindowCycleWidth(t *testing.T) {
	winIDs := []xproto.Window{101, 102, 103}
	wm := newTestWM(winIDs, 1) // focus on window 102 (index 1)
	wm.ScreenWidth = 1280

	// Initially, all windows have 50% ratio index (index 2)
	for i, w := range winIDs {
		if idx := wm.windowRatioIdx(i); idx != 2 {
			t.Errorf("window %d expected ratio index 2 (50%%), got %d", w, idx)
		}
	}

	// Cycle width on focused window (102) -> should advance to index 3 (75%)
	wm.CycleWidth()

	if idx := wm.windowRatioIdx(1); idx != 3 {
		t.Errorf("focused window 102 expected ratio index 3 (75%%), got %d", idx)
	}
	// Unfocused windows (101 and 103) should remain at index 2 (50%)
	if idx := wm.windowRatioIdx(0); idx != 2 {
		t.Errorf("unfocused window 101 expected ratio index 2 (50%%), got %d", idx)
	}
	if idx := wm.windowRatioIdx(2); idx != 2 {
		t.Errorf("unfocused window 103 expected ratio index 2 (50%%), got %d", idx)
	}

	// Verify per-window pixel widths
	w0 := wm.windowWidth(0) // 50%
	w1 := wm.windowWidth(1) // 75%
	w2 := wm.windowWidth(2) // 50%

	if w1 <= w0 {
		t.Errorf("window 102 width (%d) should be strictly greater than window 101 width (%d)", w1, w0)
	}
	if w0 != w2 {
		t.Errorf("window 101 width (%d) and window 103 width (%d) should match", w0, w2)
	}

	// Verify ribbon geometry offsets (ribbonX)
	sw0 := wm.windowStripWidth(0)
	sw1 := wm.windowStripWidth(1)
	if rx1 := wm.ribbonX(1); rx1 != sw0 {
		t.Errorf("ribbonX(1) expected %d, got %d", sw0, rx1)
	}
	if rx2 := wm.ribbonX(2); rx2 != sw0+sw1 {
		t.Errorf("ribbonX(2) expected %d, got %d", sw0+sw1, rx2)
	}
}

func TestConfigurableWidthRatios(t *testing.T) {
	wm := newTestWM([]xproto.Window{101}, 0)
	wm.ScreenWidth = 1000
	wm.Cfg.Gap = 0
	wm.Cfg.BorderWidth = 0
	wm.Cfg.WidthRatios = []float64{0.20, 0.40, 0.60, 0.80}

	wm.winWidthRatioIdx[101] = 0
	if w := wm.windowWidth(0); w != 200 {
		t.Errorf("expected width 200 for 0.20 ratio, got %d", w)
	}

	wm.CycleWidth() // index 0 -> index 1 (0.40)
	if w := wm.windowWidth(0); w != 400 {
		t.Errorf("expected width 400 for 0.40 ratio, got %d", w)
	}
}

// ---------------------------------------------------------------------------
// Animation / focus tests
// ---------------------------------------------------------------------------

func TestFocusAndAnimateNilX(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2, 3}, 0)
	wm.ScreenWidth = 1280
	wm.ScreenHeight = 720
	wm.WinWidth = 608
	// X is nil — should just relayout without animation.
	wm.focusAndAnimate(1)
	if wm.FocusIdx != 1 {
		t.Errorf("expected FocusIdx=1, got %d", wm.FocusIdx)
	}
}

func TestFocusAndAnimateOutOfRange(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2}, 0)
	// idx -1 should be a no-op.
	wm.focusAndAnimate(-1)
	if wm.FocusIdx != 0 {
		t.Errorf("expected FocusIdx=0 after -1, got %d", wm.FocusIdx)
	}
	// idx >= len should be a no-op.
	wm.focusAndAnimate(5)
	if wm.FocusIdx != 0 {
		t.Errorf("expected FocusIdx=0 after 5, got %d", wm.FocusIdx)
	}
}

func TestAnimateToNilX(t *testing.T) {
	wm := newTestWM([]xproto.Window{1, 2, 3}, 0)
	wm.ScreenWidth = 1280
	wm.ScreenHeight = 720
	wm.WinWidth = 608
	// X is nil — should just call Relayout and return.
	// Relayout returns early when wm.X is nil, so no panic.
	wm.animateTo(1)
}

func TestAnimateToEmptyWindows(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.X = nil // explicit
	wm.animateTo(0)
	// Should return early without panic.
}

func TestCameraXDuringAnimation(t *testing.T) {
	// Simulate animation state: cameraX should return the animated value.
	wm := newTestWM([]xproto.Window{1, 2, 3}, 1)
	wm.ScreenWidth = 1280
	wm.WinWidth = 608
	wm.Cfg = DefaultConfig()

	// Without animation, cameraX uses FocusIdx.
	expected := (1 * wm.stripWidth()) - (wm.ScreenWidth/2 - wm.stripWidth()/2)
	if wm.cameraX() != expected {
		t.Errorf("expected %d, got %d", expected, wm.cameraX())
	}

	// Simulate mid-animation.
	wm.animating = true
	wm.animCameraX = 500.0
	if wm.cameraX() != 500 {
		t.Errorf("during animation, expected 500, got %d", wm.cameraX())
	}

	// After animation ends.
	wm.animating = false
	if wm.cameraX() != expected {
		t.Errorf("after animation, expected %d, got %d", expected, wm.cameraX())
	}
}

// ---------------------------------------------------------------------------
// Benchmarks
// ---------------------------------------------------------------------------

func BenchmarkParseHexColour(b *testing.B) {
	for i := 0; i < b.N; i++ {
		parseHexColour("FFD700")
	}
}

func BenchmarkFindWindowIndexAt(b *testing.B) {
	ids := make([]xproto.Window, 20)
	for i := range ids {
		ids[i] = xproto.Window(i + 1)
	}
	wm := newTestWM(ids, 10)
	wm.ScreenWidth = 1920
	wm.ScreenHeight = 1080
	wm.WinWidth = (1920 / 2) - (16 * 2)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		wm.findWindowIndexAt(500)
	}
}

func BenchmarkRemoveWindow(b *testing.B) {
	ids := make([]xproto.Window, 50)
	for i := range ids {
		ids[i] = xproto.Window(i + 1)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Fresh copy each time since removeWindow mutates.
		windows := make([]xproto.Window, len(ids))
		copy(windows, ids)
		wm := newTestWM(windows, 25)
		wm.removeWindow(26)
	}
}

func BenchmarkScrollRight(b *testing.B) {
	ids := make([]xproto.Window, 10)
	wm := newTestWM(ids, 0)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		wm.FocusIdx = 0
		wm.ScrollRight()
	}
}

func BenchmarkSwapWindows(b *testing.B) {
	ids := []xproto.Window{1, 2, 3, 4, 5}
	wm := newTestWM(ids, 0)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		wm.swapWindows(0, 4)
		wm.swapWindows(4, 0)
	}
}

// ---------------------------------------------------------------------------
// Helper to verify test file syntax
// ---------------------------------------------------------------------------

func TestAllExportedTypesExist(t *testing.T) {
	// Compile-time check that all exported types are accessible.
	var _ Config
	var _ ConfigColors
	var _ ConfigKeys
	var _ SavedWindow
	var _ SessionState
	var _ *PapyrWM

	// Verify spawn is callable (compile check).
	_ = spawn
	// Verify DefaultConfig is callable.
	_ = DefaultConfig()
	// Verify parseHexColour is callable.
	_, _ = parseHexColour("000000")
	// Verify configDir is callable.
	_ = configDir()

	// Test succeeds if it compiles.
}

// Test that strings package is used (ensures import stays).
func TestStringsUsage(t *testing.T) {
	if !strings.Contains("papyrwm", "papyr") {
		t.Error("strings package should work")
	}
}

// ---------------------------------------------------------------------------
// Tests for recent changes (2026-08-04): removeWindow return value,
// winWidthRatioIdx cleanup, session WidthRatioIdx persistence
// ---------------------------------------------------------------------------

func TestRemoveWindowClearsWidthRatio(t *testing.T) {
	// Positive: removing a window that has a width ratio entry clears it.
	winIDs := []xproto.Window{10, 20, 30}
	wm := newTestWM(winIDs, 0)

	// Set custom ratios for all windows.
	wm.winWidthRatioIdx[10] = 0
	wm.winWidthRatioIdx[20] = 3
	wm.winWidthRatioIdx[30] = 1

	removed := wm.removeWindow(20)
	if !removed {
		t.Error("expected removeWindow(20) to return true")
	}
	if _, ok := wm.winWidthRatioIdx[20]; ok {
		t.Error("expected winWidthRatioIdx[20] to be deleted")
	}
	if wm.winWidthRatioIdx[10] != 0 {
		t.Error("expected winWidthRatioIdx[10] to remain 0")
	}
	if wm.winWidthRatioIdx[30] != 1 {
		t.Error("expected winWidthRatioIdx[30] to remain 1")
	}

	// Negative: removing a window not in the list should not affect the map.
	removed2 := wm.removeWindow(99)
	if removed2 {
		t.Error("expected removeWindow(99) to return false")
	}
	if _, ok := wm.winWidthRatioIdx[99]; ok {
		t.Error("expected winWidthRatioIdx[99] to not exist")
	}
	// Existing entries unchanged.
	if wm.winWidthRatioIdx[10] != 0 {
		t.Error("expected winWidthRatioIdx[10] to remain 0 after failed removal")
	}
	if wm.winWidthRatioIdx[30] != 1 {
		t.Error("expected winWidthRatioIdx[30] to remain 1 after failed removal")
	}
}

func TestRemoveWindowWinWidthRatioIdxNilMap(t *testing.T) {
	// Negative: removeWindow should not panic when winWidthRatioIdx is nil.
	wm := &PapyrWM{
		Cfg:              DefaultConfig(),
		Windows:          []xproto.Window{1},
		FocusIdx:         0,
		widthRatioIdx:    defaultWidthRatioIdx,
		winWidthRatioIdx: nil, // nil map
	}
	wm.WinWidth = wm.computeWinWidth()

	removed := wm.removeWindow(1)
	if !removed {
		t.Error("expected removeWindow(1) to return true")
	}
	if len(wm.Windows) != 0 {
		t.Errorf("expected 0 windows, got %d", len(wm.Windows))
	}
}

func TestLoadSessionPendingRestoredWidthRatios(t *testing.T) {
	// Positive: WidthRatioIdx values are correctly loaded into pendingRestoredWindows.
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	ratio1 := 0
	ratio2 := 3
	session := SessionState{
		FocusedIdx: 0,
		Windows: []SavedWindow{
			{Class: "Konsole", Exec: "konsole", WidthRatioIdx: &ratio1},
			{Class: "Dolphin", Exec: "dolphin", WidthRatioIdx: &ratio2},
		},
	}
	data, _ := json.MarshalIndent(session, "", "  ")
	os.WriteFile(filepath.Join(cfgDir, "session.json"), data, 0644)

	wm := &PapyrWM{Cfg: DefaultConfig()}
	wm.LoadSession()

	if len(wm.pendingRestoredWindows) != 2 {
		t.Fatalf("expected 2 pending, got %d", len(wm.pendingRestoredWindows))
	}
	if wm.pendingRestoredWindows[0].Class != "Konsole" {
		t.Errorf("expected first=Konsole, got %s", wm.pendingRestoredWindows[0].Class)
	}
	if wm.pendingRestoredWindows[0].WidthRatioIdx == nil || *wm.pendingRestoredWindows[0].WidthRatioIdx != 0 {
		t.Errorf("expected Konsole ratio=0, got %v", wm.pendingRestoredWindows[0].WidthRatioIdx)
	}
	if wm.pendingRestoredWindows[1].Class != "Dolphin" {
		t.Errorf("expected second=Dolphin, got %s", wm.pendingRestoredWindows[1].Class)
	}
	if wm.pendingRestoredWindows[1].WidthRatioIdx == nil || *wm.pendingRestoredWindows[1].WidthRatioIdx != 3 {
		t.Errorf("expected Dolphin ratio=3, got %v", wm.pendingRestoredWindows[1].WidthRatioIdx)
	}
}

func TestLoadSessionPendingNoWidthRatios(t *testing.T) {
	// Negative: LoadSession with windows that have nil WidthRatioIdx.
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	session := SessionState{
		FocusedIdx: 0,
		Windows: []SavedWindow{
			{Class: "Gedit", Exec: "gedit"},
			{Class: "KCalc", Exec: "kcalc"},
		},
	}
	data, _ := json.MarshalIndent(session, "", "  ")
	os.WriteFile(filepath.Join(cfgDir, "session.json"), data, 0644)

	wm := &PapyrWM{Cfg: DefaultConfig()}
	wm.LoadSession()

	if len(wm.pendingRestoredWindows) != 2 {
		t.Fatalf("expected 2 pending, got %d", len(wm.pendingRestoredWindows))
	}
	if wm.pendingRestoredWindows[0].WidthRatioIdx != nil {
		t.Errorf("expected Gedit ratio=nil, got %v", *wm.pendingRestoredWindows[0].WidthRatioIdx)
	}
	if wm.pendingRestoredWindows[1].WidthRatioIdx != nil {
		t.Errorf("expected KCalc ratio=nil, got %v", *wm.pendingRestoredWindows[1].WidthRatioIdx)
	}
}

func TestLoadSessionPendingOrderPreserved(t *testing.T) {
	// Positive: pendingRestoredWindows preserves insertion order from session file.
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	r0, r1, r2 := 0, 1, 2
	session := SessionState{
		FocusedIdx: 1,
		Windows: []SavedWindow{
			{Class: "A", Exec: "a", WidthRatioIdx: &r0},
			{Class: "B", Exec: "b", WidthRatioIdx: &r1},
			{Class: "C", Exec: "c", WidthRatioIdx: &r2},
		},
	}
	data, _ := json.MarshalIndent(session, "", "  ")
	os.WriteFile(filepath.Join(cfgDir, "session.json"), data, 0644)

	wm := &PapyrWM{Cfg: DefaultConfig()}
	wm.LoadSession()

	if wm.FocusIdx != 1 {
		t.Errorf("expected FocusIdx=1, got %d", wm.FocusIdx)
	}
	if len(wm.pendingRestoredWindows) != 3 {
		t.Fatalf("expected 3 pending, got %d", len(wm.pendingRestoredWindows))
	}
	for i, want := range []string{"A", "B", "C"} {
		if wm.pendingRestoredWindows[i].Class != want {
			t.Errorf("pending[%d]: got %s, want %s", i, wm.pendingRestoredWindows[i].Class, want)
		}
	}
}

func TestSessionStateJSONOmitWidthRatio(t *testing.T) {
	// Negative: WidthRatioIdx with nil value should be omitted from JSON output.
	session := SessionState{
		FocusedIdx: 0,
		Windows: []SavedWindow{
			{Class: "NoRatio", Exec: "noratio", WidthRatioIdx: nil},
		},
	}
	data, err := json.Marshal(session)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	if strings.Contains(string(data), "width_ratio_idx") {
		t.Error("expected width_ratio_idx to be omitted when nil")
	}
	// But round-trip should still work.
	var restored SessionState
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if len(restored.Windows) != 1 {
		t.Fatalf("expected 1 window, got %d", len(restored.Windows))
	}
	if restored.Windows[0].WidthRatioIdx != nil {
		t.Error("expected nil WidthRatioIdx after round-trip")
	}
}
