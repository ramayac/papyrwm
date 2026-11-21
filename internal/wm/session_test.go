package wm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/jezek/xgb/xproto"
)

func TestLoadSessionInvalidWidthRatioIdxSanitized(t *testing.T) {
	withTempHome(t)
	cfgDir := filepath.Join(configDir())
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sessionPath := filepath.Join(cfgDir, "session.json")
	content := `{"focused_idx":0,"windows":[{"class":"Foo","exec":"foo","width_ratio_idx":99}]}`
	if err := os.WriteFile(sessionPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.Exec = mockExecutor{}
	wm.LoadSession()

	if len(wm.pendingRestoredWindows) != 1 {
		t.Fatalf("expected 1 pending restored window, got %d", len(wm.pendingRestoredWindows))
	}
	if wm.pendingRestoredWindows[0].WidthRatioIdx != nil {
		t.Fatalf("expected invalid width_ratio_idx to be dropped, got %v", *wm.pendingRestoredWindows[0].WidthRatioIdx)
	}
}

func TestSaveSessionAtomicWrite(t *testing.T) {
	withTempHome(t)
	wm := newWM(nil, DefaultConfig(), 1280, 720)

	if err := wm.SaveSession(); err != nil {
		t.Fatalf("SaveSession failed: %v", err)
	}

	sessionPath := filepath.Join(configDir(), "session.json")
	if _, err := os.Stat(sessionPath); err != nil {
		t.Fatalf("expected session file to exist: %v", err)
	}
	if _, err := os.Stat(sessionPath + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("expected no .tmp file after atomic rename, err=%v", err)
	}
}

func TestNormalizeSession_LegacyV1(t *testing.T) {
	raw := `{"focused_idx":1,"windows":[{"class":"Alpha","exec":"alpha","index":0,"width_ratio_idx":1},{"class":"Beta","exec":"beta","index":1,"width_ratio_idx":3}]}`
	var s SessionState
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatalf("unmarshal v1: %v", err)
	}
	norm := normalizeSession(s, 5, 4)
	if norm.ActiveWorkspace != 0 {
		t.Fatalf("expected ActiveWorkspace=0, got %d", norm.ActiveWorkspace)
	}
	if norm.FocusByWS[0] != 1 {
		t.Fatalf("expected FocusByWS[0]=1, got %d", norm.FocusByWS[0])
	}
	if len(norm.Pending) != 2 {
		t.Fatalf("expected 2 pending windows, got %d", len(norm.Pending))
	}
	for i, w := range norm.Pending {
		if w.workspace != 0 {
			t.Errorf("pending[%d].workspace=%d, want 0", i, w.workspace)
		}
	}
	if norm.Pending[0].WidthRatioIdx == nil || *norm.Pending[0].WidthRatioIdx != 1 {
		t.Errorf("pending[0] ratio=%v, want 1", norm.Pending[0].WidthRatioIdx)
	}
	if norm.Pending[1].WidthRatioIdx == nil || *norm.Pending[1].WidthRatioIdx != 3 {
		t.Errorf("pending[1] ratio=%v, want 3", norm.Pending[1].WidthRatioIdx)
	}
}

func TestNormalizeSession_V2MultiWorkspace(t *testing.T) {
	r1, rBad := 2, 99
	s := SessionState{
		Version:         2,
		ActiveWorkspace: 3,
		Workspaces: []SavedWorkspace{
			{
				Index:      0,
				FocusedIdx: 1,
				Windows: []SavedWindow{
					{Class: "Term", Exec: "xterm", Index: 0, WidthRatioIdx: &r1},
					{Class: "Browser", Exec: "firefox", Index: 1, WidthRatioIdx: &rBad},
				},
			},
			{
				Index:      3,
				FocusedIdx: 0,
				Windows: []SavedWindow{
					{Class: "Editor", Exec: "code", Index: 0},
				},
			},
		},
	}
	norm := normalizeSession(s, 5, 4)
	if norm.ActiveWorkspace != 3 {
		t.Fatalf("ActiveWorkspace=%d, want 3", norm.ActiveWorkspace)
	}
	if norm.FocusByWS[0] != 1 || norm.FocusByWS[3] != 0 {
		t.Fatalf("unexpected FocusByWS: %+v", norm.FocusByWS)
	}
	if len(norm.Pending) != 3 {
		t.Fatalf("expected 3 pending windows, got %d", len(norm.Pending))
	}
	if norm.Pending[0].workspace != 0 || norm.Pending[1].workspace != 0 || norm.Pending[2].workspace != 3 {
		t.Fatalf("unexpected target workspaces: %d, %d, %d", norm.Pending[0].workspace, norm.Pending[1].workspace, norm.Pending[2].workspace)
	}
	if norm.Pending[1].WidthRatioIdx != nil {
		t.Fatalf("expected invalid width_ratio_idx 99 to be dropped")
	}
}

func TestNormalizeSession_WorkspaceCountShrunk(t *testing.T) {
	s := SessionState{
		Version:         2,
		ActiveWorkspace: 4,
		Workspaces: []SavedWorkspace{
			{Index: 2, FocusedIdx: 0, Windows: []SavedWindow{{Class: "A", Exec: "a", Index: 0}}},
			{Index: 3, FocusedIdx: 0, Windows: []SavedWindow{{Class: "B", Exec: "b", Index: 0}}},
			{Index: 4, FocusedIdx: 0, Windows: []SavedWindow{{Class: "C", Exec: "c", Index: 0}}},
		},
	}
	norm := normalizeSession(s, 3, 4)
	if norm.ActiveWorkspace != 2 {
		t.Fatalf("ActiveWorkspace=%d, want clamped 2", norm.ActiveWorkspace)
	}
	if len(norm.Pending) != 3 {
		t.Fatalf("expected 3 pending windows, got %d", len(norm.Pending))
	}
	for i, w := range norm.Pending {
		if w.workspace != 2 {
			t.Errorf("pending[%d].workspace=%d, want clamped 2", i, w.workspace)
		}
		if w.Index != i {
			t.Errorf("pending[%d].Index=%d, want non-colliding %d", i, w.Index, i)
		}
	}
}

func TestSaveSession_MultiWorkspaceJSON(t *testing.T) {
	withTempHome(t)
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.SwitchWorkspace(2)
	wm.FocusIdx = 1

	if err := wm.SaveSession(); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(configDir(), "session.json"))
	if err != nil {
		t.Fatalf("read session.json: %v", err)
	}
	var got SessionState
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal session.json: %v", err)
	}
	if got.Version != 2 || got.ActiveWorkspace != 2 || got.FocusedIdx != 1 {
		t.Fatalf("unexpected session header: %+v", got)
	}
}

func TestClearSession_ClosesAllWorkspaces(t *testing.T) {
	withTempHome(t)
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.Workspaces[0].FullscreenWin = xproto.Window(10)
	wm.Workspaces[0].winWidthRatioIdx[10] = 2
	wm.Workspaces[2].FullscreenWin = xproto.Window(20)
	wm.Workspaces[2].winWidthRatioIdx[20] = 3
	wm.Workspaces[2].FocusIdx = 4

	wm.ClearSession()

	for i, ws := range wm.Workspaces {
		if ws.FullscreenWin != 0 {
			t.Errorf("ws[%d].FullscreenWin=%d, want 0", i, ws.FullscreenWin)
		}
		if len(ws.winWidthRatioIdx) != 0 {
			t.Errorf("ws[%d].winWidthRatioIdx has %d stale entries, want 0", i, len(ws.winWidthRatioIdx))
		}
		if ws.FocusIdx != 0 {
			t.Errorf("ws[%d].FocusIdx=%d, want 0", i, ws.FocusIdx)
		}
	}
}
