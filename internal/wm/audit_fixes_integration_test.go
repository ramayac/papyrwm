//go:build integration

package wm

import (
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"
)

func TestIntegration_InactiveWorkspaceFullscreenMessage(t *testing.T) {
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("NewConnDisplay: %v", err)
	}
	defer X.Conn().Close()

	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("client NewConnDisplay: %v", err)
	}
	defer client.Conn().Close()

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	wm := newIntegrationWMWith(X, cfg)
	wm.internAtoms()
	wm.initEWMH()
	defer wm.releaseDecorationResources()

	w1, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	w2, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	wUnmanaged, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	client.Sync()

	wm.manageWindow(w1.Id, true)
	wm.SwitchWorkspace(1)
	wm.manageWindow(w2.Id, true)
	wm.SwitchWorkspace(0)
	X.Sync()

	// Send _NET_WM_STATE_FULLSCREEN ADD for unmanaged window: must be ignored.
	wm.handleNetWMState(xevent.ClientMessageEvent{ClientMessageEvent: &xproto.ClientMessageEvent{
		Window: wUnmanaged.Id,
		Type:   wm.netWMStateAtom,
		Data:   xproto.ClientMessageDataUnionData32New([]uint32{1, uint32(wm.netWMStateFullscreenAtom), 0, 0, 0}),
	}})
	if wm.FullscreenWin != 0 {
		t.Fatalf("unmanaged fullscreen set active FullscreenWin = 0x%x", wm.FullscreenWin)
	}

	// Send _NET_WM_STATE_FULLSCREEN ADD for w2 on inactive workspace 1.
	wm.handleNetWMState(xevent.ClientMessageEvent{ClientMessageEvent: &xproto.ClientMessageEvent{
		Window: w2.Id,
		Type:   wm.netWMStateAtom,
		Data:   xproto.ClientMessageDataUnionData32New([]uint32{1, uint32(wm.netWMStateFullscreenAtom), 0, 0, 0}),
	}})
	if wm.FullscreenWin != 0 {
		t.Fatalf("inactive ws fullscreen leaked into active ws0: 0x%x", wm.FullscreenWin)
	}
	if wm.Workspaces[1].FullscreenWin != w2.Id {
		t.Fatalf("ws1 FullscreenWin = 0x%x, want 0x%x", wm.Workspaces[1].FullscreenWin, w2.Id)
	}
	// Active workspace window w1 must still be mapped.
	attrs1, err := xproto.GetWindowAttributes(X.Conn(), wm.Frames[w1.Id].FrameID).Reply()
	if err != nil || attrs1.MapState != xproto.MapStateViewable {
		t.Fatalf("active ws0 frame w1 should remain viewable, got mapState=%v err=%v", attrs1, err)
	}

	// Switching to workspace 1 should render w2 fullscreen.
	wm.SwitchWorkspace(1)
	X.Sync()
	geom2, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(wm.Frames[w2.Id].FrameID)).Reply()
	if err != nil {
		t.Fatalf("GetGeometry(w2): %v", err)
	}
	if int(geom2.Width) != xvfbWidth || int(geom2.Height) != xvfbHeight {
		t.Fatalf("w2 fullscreen geom = %dx%d, want %dx%d", geom2.Width, geom2.Height, xvfbWidth, xvfbHeight)
	}
}

func TestIntegration_CreateFrameUnmappedAndCachedGC(t *testing.T) {
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("NewConnDisplay: %v", err)
	}
	defer X.Conn().Close()

	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("client NewConnDisplay: %v", err)
	}
	defer client.Conn().Close()

	wm := newIntegrationWM(X)
	wm.internAtoms()
	defer wm.releaseDecorationResources()

	w, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	client.Sync()

	f, err := wm.createFrameMapped(w.Id, 0, 0, 300, 300, nil, false)
	if err != nil {
		t.Fatalf("createFrameMapped: %v", err)
	}
	if f.frameMapped {
		t.Fatal("expected frameMapped=false")
	}
	if f.gc == 0 {
		t.Fatal("expected cached per-frame GC to be allocated")
	}
	X.Sync()
	attrs, err := xproto.GetWindowAttributes(X.Conn(), f.FrameID).Reply()
	if err != nil {
		t.Fatalf("GetWindowAttributes: %v", err)
	}
	if attrs.MapState != xproto.MapStateUnmapped {
		t.Fatalf("unmapped frame MapState = %d, want MapStateUnmapped", attrs.MapState)
	}

	wm.destroyFrame(f)
	if f.gc != 0 {
		t.Fatalf("expected frame GC to be freed on destroyFrame, got 0x%x", f.gc)
	}
}

func TestIntegration_UnmanageFullscreenRemapsUnframedSiblings(t *testing.T) {
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("NewConnDisplay: %v", err)
	}
	defer X.Conn().Close()

	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("client NewConnDisplay: %v", err)
	}
	defer client.Conn().Close()

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	wm := newIntegrationWMWith(X, cfg)
	wm.internAtoms()
	defer wm.releaseDecorationResources()

	w1, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	w2, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	xproto.MapWindow(client.Conn(), w1.Id)
	xproto.MapWindow(client.Conn(), w2.Id)
	client.Sync()

	wm.Workspaces[0].Insert(w1.Id, 0, defaultWidthRatioIdx)
	wm.Workspaces[0].Insert(w2.Id, 1, defaultWidthRatioIdx)
	wm.Relayout()
	X.Sync()

	wm.setFullscreen(w1.Id, true)
	X.Sync()
	attrs2, err := xproto.GetWindowAttributes(X.Conn(), w2.Id).Reply()
	if err != nil || attrs2.MapState != xproto.MapStateUnmapped {
		t.Fatalf("sibling w2 should be unmapped during fullscreen, got %v err=%v", attrs2, err)
	}

	wm.unmanage(w1.Id)
	X.Sync()
	attrs2, err = xproto.GetWindowAttributes(X.Conn(), w2.Id).Reply()
	if err != nil || attrs2.MapState != xproto.MapStateViewable {
		t.Fatalf("sibling w2 should be remapped after fullscreen w1 unmanages, got %v err=%v", attrs2, err)
	}
}

func TestIntegration_PixelFormatCacheAndRedrawSkip(t *testing.T) {
	disp, stop := startXvfb(t)
	defer stop()

	X, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("NewConnDisplay: %v", err)
	}
	defer X.Conn().Close()

	client, err := xgbutil.NewConnDisplay(disp)
	if err != nil {
		t.Fatalf("client NewConnDisplay: %v", err)
	}
	defer client.Conn().Close()

	cfg := DefaultConfig()
	cfg.AnimationDurationMs = 0
	enabled := true
	cfg.Appearance.Font = &ConfigFont{Enabled: &enabled}
	wm := newIntegrationWMWith(X, cfg)
	wm.internAtoms()
	wm.initStartupTheme()
	defer wm.releaseDecorationResources()

	w1, err := xwindow.Create(client, client.RootWin())
	if err != nil {
		t.Fatal(err)
	}
	client.Sync()

	wm.manageWindow(w1.Id, true)
	X.Sync()

	if len(wm.pixelFormatCache) == 0 {
		t.Fatal("expected pixelFormatCache to be populated after TrueType draw")
	}
	f := wm.Frames[w1.Id]
	if !f.drawn.valid {
		t.Fatal("expected frame to be marked drawn after initial Relayout")
	}
	if f.needsRedraw(true, f.W, f.H, wm.decorationTheme()) {
		t.Fatal("unchanged frame should report needsRedraw=false")
	}
}
