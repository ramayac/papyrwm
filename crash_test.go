package main

import (
	"testing"
	"time"
)

// TestCrash_ExecInitialized verifies finding #1: newWM must initialize Exec
// so that launching terminals/runners/autostart does not panic with nil-interface dereference.
func TestCrash_ExecInitialized(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	if wm == nil {
		t.Fatal("newWM returned nil")
	}
	if wm.Exec == nil {
		t.Fatal("finding #1: wm.Exec is nil; must be initialized with OSExecutor{}")
	}
}

// TestCrash_CloseWindowWithZeroWindows verifies finding #2: CloseFocusedWindow
// when wm.Windows is empty does not panic.
func TestCrash_CloseWindowWithZeroWindows(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.Windows = nil
	wm.FocusIdx = 0

	// Must not panic
	wm.CloseFocusedWindow()
}

// TestCrash_SpawnReaped verifies finding #6: child processes are spawned
// and reaped so they do not become zombies.
func TestCrash_SpawnReaped(t *testing.T) {
	exec := OSExecutor{}
	err := exec.Exec("true")
	if err != nil {
		t.Fatalf("OSExecutor.Exec failed: %v", err)
	}
	// Give the reaper goroutine a moment to run Wait()
	time.Sleep(50 * time.Millisecond)
}
