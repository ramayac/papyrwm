package main

import "testing"

func TestQuitAlreadyInProgressNoop(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.quitting = true
	wm.Quit() // must be a no-op and not panic
}

func TestClearSessionResetsFullscreenAndRatios(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	wm.FullscreenWin = 123
	wm.winWidthRatioIdx[123] = 1
	wm.ClearSession()

	if wm.FullscreenWin != 0 {
		t.Fatalf("expected fullscreen to reset to 0, got %d", wm.FullscreenWin)
	}
	if len(wm.winWidthRatioIdx) != 0 {
		t.Fatalf("expected width ratio map reset, got %d entries", len(wm.winWidthRatioIdx))
	}
}
