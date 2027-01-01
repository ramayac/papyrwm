package wm

import (
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func withTempHome(t *testing.T) string {
	t.Helper()
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)
	return tmpDir
}

// repoRoot returns the project root; go test runs with the package dir as cwd.
func repoRoot() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("failed to resolve caller path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func repoRootPath(t *testing.T, parts ...string) string {
	t.Helper()
	return filepath.Join(append([]string{repoRoot()}, parts...)...)
}

// assertNoGoroutineLeak waits briefly for background goroutines to exit and
// fails with a full stack dump if the count exceeds before.
func assertNoGoroutineLeak(t *testing.T, before int) {
	t.Helper()
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= before {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	buf := make([]byte, 32*1024)
	n := runtime.Stack(buf, true)
	t.Fatalf("goroutine leak: before=%d after=%d\n%s", before, runtime.NumGoroutine(), buf[:n])
}

// assertCleanWMState checks that WM decoration resources and per-window maps
// have been released with no leftover references.
func assertCleanWMState(t *testing.T, wm *PapyrWM) {
	t.Helper()
	if wm.titleFont != nil {
		t.Errorf("leaked titleFont: %+v", wm.titleFont)
	}
	if wm.stipplePixmap != 0 {
		t.Errorf("leaked stipplePixmap: 0x%x", wm.stipplePixmap)
	}
	if wm.drawer != nil {
		t.Errorf("leaked plugin drawer: %+v", wm.drawer)
	}
	if wm.plugins != nil {
		for _, e := range wm.plugins.entries {
			if ca, ok := e.plugin.(PluginCleanAsserter); ok {
				if err := ca.CleanErr(); err != nil {
					t.Errorf("leaked plugin %s resource: %v", e.plugin.ID(), err)
				}
			}
		}
	}
	if wm.pressedFrame != nil {
		t.Errorf("leaked pressedFrame: %+v", wm.pressedFrame)
	}
	if len(wm.Frames) != 0 {
		t.Errorf("leaked Frames entries: %d", len(wm.Frames))
	}
	if len(wm.frameToClient) != 0 {
		t.Errorf("leaked frameToClient entries: %d", len(wm.frameToClient))
	}
	if len(wm.clientMeta) != 0 {
		t.Errorf("leaked clientMeta entries: %d", len(wm.clientMeta))
	}
	if len(wm.suppressUnmap) != 0 {
		t.Errorf("leaked suppressUnmap entries: %d", len(wm.suppressUnmap))
	}
	if len(wm.dialogs) != 0 {
		t.Errorf("leaked dialogs entries: %d", len(wm.dialogs))
	}
	if wm.focusedDialog != 0 {
		t.Errorf("leaked focusedDialog: 0x%x", wm.focusedDialog)
	}
}
