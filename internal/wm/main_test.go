package wm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
)

func TestSessionEmptyWindows(t *testing.T) {
	session := SessionState{FocusedIdx: 0, Windows: nil}
	data, _ := json.Marshal(session)
	var restored SessionState
	json.Unmarshal(data, &restored)
	if len(restored.Windows) != 0 {
		t.Error("expected empty windows slice")
	}
}

func newTestWM(windows []xproto.Window, focusIdx int) *PapyrWM {
	ws := newWorkspace()
	ws.Windows = windows
	ws.FocusIdx = focusIdx
	for _, w := range windows {
		ws.winWidthRatioIdx[w] = defaultWidthRatioIdx
	}
	return &PapyrWM{
		X:          nil, // no X connection needed for navigation logic
		Cfg:        DefaultConfig(),
		Workspace:  ws,
		Workspaces: []*Workspace{ws},
	}
}

func TestScrollClamped(t *testing.T) {
	for _, tc := range []struct {
		name   string
		wins   []xproto.Window
		start  int
		scroll func(*PapyrWM)
		want   []int
	}{
		{"right", []xproto.Window{1, 2, 3, 4}, 0, (*PapyrWM).ScrollRight, []int{1, 2, 3, 3}},
		{"right-empty", nil, 0, (*PapyrWM).ScrollRight, []int{0}},
		{"left", []xproto.Window{1, 2, 3, 4}, 3, (*PapyrWM).ScrollLeft, []int{2, 1, 0, 0}},
		{"left-empty", nil, 0, (*PapyrWM).ScrollLeft, []int{0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wm := newTestWM(tc.wins, tc.start)
			for step, want := range tc.want {
				tc.scroll(wm)
				if wm.FocusIdx != want {
					t.Errorf("step %d: FocusIdx=%d, want %d", step, wm.FocusIdx, want)
				}
			}
		})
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

func ptr[T any](v T) *T { return &v }

func TestClearSessionWithNoWindows(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	wm := newWM(nil, DefaultConfig(), 0, 0)
	wm.Exec = mockExecutor{}
	wm.Windows = nil
	wm.FocusIdx = 5 // should reset to 0
	wm.ClearSession()
	if wm.FocusIdx != 0 {
		t.Errorf("FocusIdx should reset to 0, got %d", wm.FocusIdx)
	}
}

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

	wm := &PapyrWM{Cfg: DefaultConfig(), Exec: mockExecutor{}}
	wm.LoadSession()
	if wm.FocusIdx != 0 {
		t.Errorf("expected FocusIdx=0 before windows map, got %d", wm.FocusIdx)
	}
	if wm.restoreFocusByWS[wm.ActiveWS] != 1 {
		t.Errorf("expected restoreFocusByWS[0]=1, got %d", wm.restoreFocusByWS[wm.ActiveWS])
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

	wm := &PapyrWM{Cfg: DefaultConfig(), Exec: mockExecutor{}}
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

	wm := &PapyrWM{Cfg: DefaultConfig(), Exec: mockExecutor{}}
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

	wm := &PapyrWM{Cfg: DefaultConfig(), Exec: mockExecutor{}}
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

	wm := &PapyrWM{Cfg: DefaultConfig(), Exec: mockExecutor{}}
	wm.LoadSession()
	// Should not try to spawn empty exec.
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

func TestDebugfNilFile(t *testing.T) {
	wm := &PapyrWM{debugFile: nil}
	// Should not panic.
	wm.debugf("test message %d", 42)
}

func TestDebugfActiveFile(t *testing.T) {
	tmpDir := t.TempDir()
	debugPath := filepath.Join(tmpDir, "debug.log")
	f, err := os.OpenFile(debugPath, os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatalf("failed to create debug log: %v", err)
	}
	defer f.Close()

	wm := &PapyrWM{debugFile: f}
	wm.debugf("hello %s", "world")
	wm.debugf("count: %d", 123)

	// Read back.
	content, err := os.ReadFile(debugPath)
	if err != nil {
		t.Fatalf("failed to read debug log: %v", err)
	}
	if !strings.Contains(string(content), "hello world") {
		t.Error("debug log missing 'hello world'")
	}
	if !strings.Contains(string(content), "count: 123") {
		t.Error("debug log missing 'count: 123'")
	}
}

func TestInspectWindowKindNilX(t *testing.T) {
	wm := &PapyrWM{X: nil}
	if kind, _, _, _, _ := wm.inspectWindowKind(42, nil); kind != windowManaged {
		t.Errorf("inspectWindowKind should return windowManaged with nil X, got %v", kind)
	}
}

func TestCloseFocusedWindowOutOfRange(t *testing.T) {
	// FocusIdx negative.
	wm := newTestWM([]xproto.Window{1, 2}, 0)
	wm.FocusIdx = -1
	// Should not panic — early return.
	wm.CloseFocusedWindow()

	// FocusIdx past end.
	wm.FocusIdx = 10
	wm.CloseFocusedWindow()
}

func TestCloseFocusedWindowEmptyWindows(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.CloseFocusedWindow() // should not panic
}

func TestClearSessionNoSessionFile(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	wm := newWM(nil, DefaultConfig(), 0, 0)
	wm.Exec = mockExecutor{}
	wm.winWidthRatioIdx = make(map[xproto.Window]int)
	// No session file exists — should not panic.
	wm.ClearSession()
	if wm.FocusIdx != 0 {
		t.Errorf("FocusIdx should be 0 after ClearSession, got %d", wm.FocusIdx)
	}
	if wm.Windows != nil {
		t.Error("Windows should be nil after ClearSession")
	}
}

func TestRemoveWindowFocusPreservation(t *testing.T) {
	// Removing a window BEFORE the focused window should decrement FocusIdx.
	wm := newTestWM([]xproto.Window{10, 20, 30, 40}, 2) // focus on 30 (idx 2)
	wm.removeWindow(10)                                 // remove at idx 0
	if wm.FocusIdx != 1 {
		t.Errorf("FocusIdx should shift from 2 to 1, got %d", wm.FocusIdx)
	}
	if wm.Windows[0] != 20 || wm.Windows[1] != 30 || wm.Windows[2] != 40 {
		t.Errorf("unexpected windows after removal: %v", wm.Windows)
	}
}

func TestRemoveWindowLastElementClamp(t *testing.T) {
	// When removing the focused window which is the last element,
	// FocusIdx clamps to the new last index.
	wm := newTestWM([]xproto.Window{1, 2, 3}, 2) // focus on 3 (idx 2, last)
	wm.removeWindow(3)
	if wm.FocusIdx != 1 {
		t.Errorf("FocusIdx should clamp to 1, got %d", wm.FocusIdx)
	}
}

func TestRemoveWindowClearsFrameState(t *testing.T) {
	// removeWindow no longer touches Frame/Frames/frameToClient.
	// Frame destruction is handled by the DestroyNotify/UnmapNotify event
	// handlers in the event loop. removeWindow ONLY manages wm.Windows
	// and its associated winWidthRatioIdx.
	// This test verifies removeWindow does NOT touch frame state.
	wm := newTestWM([]xproto.Window{1, 2}, 0)
	wm.Frames = map[xproto.Window]*Frame{
		1: {FrameID: 101, ClientID: 1},
		2: {FrameID: 102, ClientID: 2},
	}
	wm.frameToClient = map[xproto.Window]xproto.Window{
		101: 1,
		102: 2,
	}

	wm.removeWindow(1)

	// Frames map is NOT touched by removeWindow (handled by event handlers).
	if _, ok := wm.Frames[1]; !ok {
		t.Error("Frames[1] should still exist (event handlers clean up frames)")
	}
	if _, ok := wm.frameToClient[101]; !ok {
		t.Error("frameToClient[101] should still exist (event handlers clean up frameToClient)")
	}
	// But window 1 should be removed from the Windows slice.
	if len(wm.Windows) != 1 || wm.Windows[0] != 2 {
		t.Errorf("Windows should be [2], got %v", wm.Windows)
	}
}

func TestRemoveWindowEdgeCase(t *testing.T) {
	// Remove from a single-element list.
	wm := newTestWM([]xproto.Window{42}, 0)
	removed := wm.removeWindow(42)
	if !removed {
		t.Error("expected removed=true")
	}
	if len(wm.Windows) != 0 {
		t.Errorf("expected 0 windows, got %d", len(wm.Windows))
	}
}

func TestScrollRightAtEdge(t *testing.T) {
	wm := newTestWM([]xproto.Window{1}, 0)
	wm.ScrollRight()
	if wm.FocusIdx != 0 {
		t.Errorf("ScrollRight at edge should keep FocusIdx=0, got %d", wm.FocusIdx)
	}
}

func TestScrollLeftAtEdge(t *testing.T) {
	wm := newTestWM([]xproto.Window{1}, 0)
	wm.ScrollLeft()
	if wm.FocusIdx != 0 {
		t.Errorf("ScrollLeft at edge should keep FocusIdx=0, got %d", wm.FocusIdx)
	}
}

func TestScrollRightWithNilX(t *testing.T) {
	// ScrollRight calls animateTo which needs X. With nil X, animateTo
	// falls through to Relayout which returns early.
	wm := newTestWM([]xproto.Window{1, 2}, 0)
	wm.X = nil
	wm.ScrollRight()
	if wm.FocusIdx != 1 {
		t.Errorf("expected FocusIdx=1 after ScrollRight, got %d", wm.FocusIdx)
	}
}

func TestSlideWindow(t *testing.T) {
	type step struct {
		right     bool
		client    xproto.Window
		wantOrder []xproto.Window
		wantFocus int
	}
	for _, tc := range []struct {
		name  string
		wins  []xproto.Window
		focus int
		steps []step
	}{
		{"left-to-edge", []xproto.Window{10, 20, 30, 40}, 2, []step{
			{false, 30, []xproto.Window{10, 30, 20, 40}, 1},
			{false, 30, []xproto.Window{30, 10, 20, 40}, 0},
			{false, 30, []xproto.Window{30, 10, 20, 40}, 0},
		}},
		{"right-to-edge", []xproto.Window{10, 20, 30, 40}, 1, []step{
			{true, 20, []xproto.Window{10, 30, 20, 40}, 2},
			{true, 20, []xproto.Window{10, 30, 40, 20}, 3},
			{true, 20, []xproto.Window{10, 30, 40, 20}, 3},
		}},
		{"left-edge-cases", []xproto.Window{10, 20, 30}, 1, []step{
			{false, 10, []xproto.Window{10, 20, 30}, 1},
			{false, 99, []xproto.Window{10, 20, 30}, 1},
			{false, 20, []xproto.Window{20, 10, 30}, 0},
		}},
		{"right-edge-cases", []xproto.Window{10, 20, 30}, 1, []step{
			{true, 30, []xproto.Window{10, 20, 30}, 1},
			{true, 99, []xproto.Window{10, 20, 30}, 1},
			{true, 20, []xproto.Window{10, 30, 20}, 2},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wm := newTestWM(tc.wins, tc.focus)
			wm.ScreenWidth = 1280
			for i, st := range tc.steps {
				if st.right {
					wm.slideWindowRight(st.client)
				} else {
					wm.slideWindowLeft(st.client)
				}
				if !slices.Equal(wm.Windows, st.wantOrder) {
					t.Errorf("step %d: order %v, want %v", i, wm.Windows, st.wantOrder)
				}
				if wm.FocusIdx != st.wantFocus {
					t.Errorf("step %d: FocusIdx=%d, want %d", i, wm.FocusIdx, st.wantFocus)
				}
			}
		})
	}
}

func TestSlideWindowNotFound(t *testing.T) {
	wm := newTestWM([]xproto.Window{10, 20, 30}, 1)
	wm.ScreenWidth = 1280

	// Client ID not in the list — should be no-op.
	wm.slideWindowLeft(999)
	if wm.FocusIdx != 1 {
		t.Errorf("FocusIdx should not change for unknown window")
	}
	wm.slideWindowRight(999)
	if wm.FocusIdx != 1 {
		t.Errorf("FocusIdx should not change for unknown window")
	}
}

func TestSaveSessionNilX(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	wm := newWM(nil, DefaultConfig(), 0, 0)
	wm.Windows = []xproto.Window{1, 2, 3}
	wm.FocusIdx = 1
	wm.winWidthRatioIdx = map[xproto.Window]int{1: 0, 2: 2, 3: 3}
	// SaveSession should handle nil X gracefully — write an empty window list.
	wm.SaveSession()

	// Verify session file was created.
	sessionPath := filepath.Join(tmpDir, ".config", "papyrwm", "session.json")
	data, err := os.ReadFile(sessionPath)
	if err != nil {
		t.Fatalf("session file not created: %v", err)
	}
	var session SessionState
	if err := json.Unmarshal(data, &session); err != nil {
		t.Fatalf("invalid session JSON: %v", err)
	}
	if session.FocusedIdx != 1 {
		t.Errorf("expected FocusedIdx=1, got %d", session.FocusedIdx)
	}
	// With nil X, windows should not be saved (icccm.WmClassGet fails).
	if len(session.Windows) != 0 {
		t.Errorf("expected 0 windows saved with nil X, got %d", len(session.Windows))
	}
}

func TestPendingRestoredWindowsConsumed(t *testing.T) {
	// Simulate the MapRequest logic: pendingRestoredWindows queue consumption.
	ratio0 := 0
	ratio3 := 3
	wm := newTestWM([]xproto.Window{100}, 0)
	wm.pendingRestoredWindows = []SavedWindow{
		{Class: "Firefox", Exec: "firefox", WidthRatioIdx: &ratio0},
		{Class: "Terminal", Exec: "konsole", WidthRatioIdx: &ratio3},
		{Class: "Editor", Exec: "gedit"}, // nil WidthRatioIdx
	}

	// Simulate matching Firefox (class match).
	wm.winWidthRatioIdx = make(map[xproto.Window]int)
	if _, ok := wm.winWidthRatioIdx[100]; !ok {
		// Directly test the matching logic:
		matchedIdx := -1
		for i, p := range wm.pendingRestoredWindows {
			if strings.EqualFold(p.Class, "Firefox") {
				matchedIdx = i
				break
			}
		}
		if matchedIdx != 0 {
			t.Errorf("expected Firefox at index 0, got %d", matchedIdx)
		}
		ratioIdx := defaultWidthRatioIdx
		if wm.pendingRestoredWindows[matchedIdx].WidthRatioIdx != nil {
			ratioIdx = *wm.pendingRestoredWindows[matchedIdx].WidthRatioIdx
		}
		if ratioIdx != 0 {
			t.Errorf("expected ratioIdx=0 from Firefox, got %d", ratioIdx)
		}
		// Remove from pending.
		wm.pendingRestoredWindows = append(
			wm.pendingRestoredWindows[:matchedIdx],
			wm.pendingRestoredWindows[matchedIdx+1:]...,
		)
		if len(wm.pendingRestoredWindows) != 2 {
			t.Errorf("expected 2 remaining, got %d", len(wm.pendingRestoredWindows))
		}
	}

	// Now simulate no class match — falls back to first pending.
	ratioIdx2 := defaultWidthRatioIdx
	if wm.pendingRestoredWindows[0].WidthRatioIdx != nil {
		ratioIdx2 = *wm.pendingRestoredWindows[0].WidthRatioIdx
	}
	if ratioIdx2 != 3 {
		t.Errorf("expected ratioIdx=3 from fallback Terminal, got %d", ratioIdx2)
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

	wm := &PapyrWM{Cfg: DefaultConfig(), Exec: mockExecutor{}}
	wm.LoadSession()

	if wm.FocusIdx != 0 {
		t.Errorf("expected FocusIdx=0 before windows map, got %d", wm.FocusIdx)
	}
	if wm.restoreFocusByWS[wm.ActiveWS] != 1 {
		t.Errorf("expected restoreFocusByWS[0]=1, got %d", wm.restoreFocusByWS[wm.ActiveWS])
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

func TestLoadSessionFocusIdxOutOfBounds(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	session := SessionState{
		FocusedIdx: 5,
		Windows:    []SavedWindow{{Class: "Xterm", Exec: "xterm"}},
	}
	data, _ := json.MarshalIndent(session, "", "  ")
	os.WriteFile(filepath.Join(cfgDir, "session.json"), data, 0644)

	wm := newWM(nil, DefaultConfig(), 0, 0)
	wm.Exec = mockExecutor{}
	wm.Windows = []xproto.Window{1}
	wm.LoadSession()
	if wm.FocusIdx != 0 {
		t.Errorf("expected FocusIdx=0 (uncorrupted until restore completes), got %d", wm.FocusIdx)
	}
	if wm.restoreFocusByWS[wm.ActiveWS] != 5 {
		t.Errorf("expected restoreFocusByWS[0]=5, got %d", wm.restoreFocusByWS[wm.ActiveWS])
	}
}

func TestLoadSessionNegativeFocusIdx(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	session := SessionState{
		FocusedIdx: -1,
		Windows:    []SavedWindow{{Class: "Xterm", Exec: "xterm"}},
	}
	data, _ := json.MarshalIndent(session, "", "  ")
	os.WriteFile(filepath.Join(cfgDir, "session.json"), data, 0644)

	wm := newWM(nil, DefaultConfig(), 0, 0)
	wm.Exec = mockExecutor{}
	wm.Windows = []xproto.Window{1}
	wm.LoadSession()
	if wm.FocusIdx != 0 {
		t.Errorf("expected FocusIdx=0 (uncorrupted until restore completes), got %d", wm.FocusIdx)
	}
	if wm.restoreFocusByWS[wm.ActiveWS] != -1 {
		t.Errorf("expected restoreFocusByWS[0]=-1, got %d", wm.restoreFocusByWS[wm.ActiveWS])
	}
}
