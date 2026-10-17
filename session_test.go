package main

import (
	"os"
	"path/filepath"
	"testing"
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
