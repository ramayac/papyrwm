package main

import (
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
)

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

func TestHasProtocolAtom(t *testing.T) {
	protoA := xproto.Atom(10)

	reply := &xproto.GetPropertyReply{
		Format: 32,
		Value: []byte{
			10, 0, 0, 0,
			20, 0, 0, 0,
		},
	}

	if !hasProtocolAtom(reply, protoA) {
		t.Fatal("expected protocol 10 to be found")
	}
	if hasProtocolAtom(reply, xproto.Atom(30)) {
		t.Fatal("did not expect protocol 30 to be found")
	}
}

func TestHasProtocolAtomRejectsMalformedOrMissing(t *testing.T) {
	if hasProtocolAtom(nil, xproto.Atom(1)) {
		t.Fatal("nil reply should not contain protocol")
	}
	if hasProtocolAtom(&xproto.GetPropertyReply{Format: 8, Value: []byte{1, 0, 0, 0}}, xproto.Atom(1)) {
		t.Fatal("non-32-bit format should not contain protocol")
	}
	if hasProtocolAtom(&xproto.GetPropertyReply{Format: 32, Value: []byte{1, 0, 0}}, xproto.Atom(1)) {
		t.Fatal("truncated atom bytes should not match protocol")
	}
}

func TestInstallSignalShutdownStopWithoutSignal(t *testing.T) {
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	stop := wm.installSignalShutdown()
	done := make(chan struct{})
	go func() {
		stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(1 * time.Second):
		t.Fatal("installSignalShutdown stop should not block")
	}
}
