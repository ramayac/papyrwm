//go:build integration

package wm

import (
	"encoding/binary"
	"image"
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/icccm"
	"github.com/jezek/xgbutil/xwindow"
)

func createSizedWindow(t *testing.T, client *xgbutil.XUtil, x, y, w, h int, fill uint32) xproto.Window {
	t.Helper()
	winID, err := xproto.NewWindowId(client.Conn())
	if err != nil {
		t.Fatalf("NewWindowId: %v", err)
	}
	if err := xproto.CreateWindowChecked(client.Conn(), client.Screen().RootDepth,
		winID, client.RootWin(), int16(x), int16(y), uint16(w), uint16(h), 0,
		xproto.WindowClassInputOutput, client.Screen().RootVisual,
		xproto.CwBackPixel, []uint32{fill}).Check(); err != nil {
		t.Fatalf("CreateWindowChecked: %v", err)
	}
	return winID
}

func TestIntegration_FloatingClassificationAndWorkspaceDialogs(t *testing.T) {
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
	wm := newWM(X, cfg, xvfbWidth, xvfbHeight)
	wm.internAtoms()
	wm.initStipple()
	wm.setupRootBackground()
	wm.setNumberOfDesktopsHint()
	wm.setCurrentDesktopHint()
	defer wm.releaseDecorationResources()

	// 1. Normal managed parent window on workspace 0.
	parent := createColoredSquare(t, client, "parent", 0xff33aa33)
	client.Sync()
	wm.manageWindow(parent, true)
	themePump(t, X)

	// 2. Tiny 10x10 self-referencing group-leader window (Firefox/GTK pattern)
	//    must NOT be framed or added to wm.Windows.
	leader := createSizedWindow(t, client, 0, 0, 10, 10, 0xff111111)
	var leaderBuf [4]byte
	binary.LittleEndian.PutUint32(leaderBuf[:], uint32(leader))
	if err := xproto.ChangePropertyChecked(client.Conn(), xproto.PropModeReplace, leader,
		wm.wmClientLeaderAtom, xproto.AtomWindow, 32, 1, leaderBuf[:]).Check(); err != nil {
		t.Fatalf("set WM_CLIENT_LEADER: %v", err)
	}
	client.Sync()
	wm.manageWindow(leader, true)
	themePump(t, X)
	if len(wm.Windows) != 1 || wm.Frames[leader] != nil || wm.dialogs[leader] != nil {
		t.Fatalf("tiny group-leader 0x%x must be passthrough (windows=%v)", leader, wm.Windows)
	}

	// 3. EWMH _NET_WM_WINDOW_TYPE_POPUP_MENU (even with WM_TRANSIENT_FOR) must
	//    map without stealing keyboard focus from parent.
	popup := createSizedWindow(t, client, 20, 20, 180, 120, 0xffcccccc)
	if err := icccm.WmTransientForSet(client, popup, parent); err != nil {
		t.Fatalf("WmTransientForSet(popup): %v", err)
	}
	if err := ewmh.WmWindowTypeSet(client, popup, []string{"_NET_WM_WINDOW_TYPE_POPUP_MENU"}); err != nil {
		t.Fatalf("WmWindowTypeSet(popup): %v", err)
	}
	client.Sync()
	wm.manageWindow(popup, true)
	themePump(t, X)
	if len(wm.Windows) != 1 || wm.Frames[popup] != nil || wm.dialogs[popup] != nil {
		t.Fatalf("popup menu 0x%x must not be managed or tracked as dialog", popup)
	}
	focusReply, err := xproto.GetInputFocus(X.Conn()).Reply()
	if err != nil {
		t.Fatalf("GetInputFocus: %v", err)
	}
	if focusReply.Focus != parent {
		t.Errorf("popup menu stole focus: focus=0x%x, want parent 0x%x", focusReply.Focus, parent)
	}

	// 4. EWMH _NET_WM_WINDOW_TYPE_DIALOG (without WM_TRANSIENT_FOR) must float,
	//    center on screen, receive focus, follow workspace 0, and restore focus on close.
	ewmhDialog := createSizedWindow(t, client, 0, 0, 400, 300, 0xffddaa22)
	if err := ewmh.WmWindowTypeSet(client, ewmhDialog, []string{"_NET_WM_WINDOW_TYPE_DIALOG"}); err != nil {
		t.Fatalf("WmWindowTypeSet(dialog): %v", err)
	}
	client.Sync()
	wm.manageWindow(ewmhDialog, true)
	themePump(t, X)

	if len(wm.Windows) != 1 || wm.Frames[ewmhDialog] != nil {
		t.Fatalf("EWMH dialog 0x%x must not be framed or added to ribbon", ewmhDialog)
	}
	if wm.dialogs[ewmhDialog] == nil || wm.dialogs[ewmhDialog].Workspace != 0 {
		t.Fatalf("expected EWMH dialog tracked on ws 0, got %+v", wm.dialogs[ewmhDialog])
	}
	geom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(ewmhDialog)).Reply()
	if err != nil {
		t.Fatalf("GetGeometry(ewmhDialog): %v", err)
	}
	wantX, wantY := centerDialogRect(xvfbWidth, xvfbHeight, 400, 300)
	if int(geom.X) != wantX || int(geom.Y) != wantY {
		t.Errorf("EWMH dialog position=(%d,%d), want centered (%d,%d)", geom.X, geom.Y, wantX, wantY)
	}
	focusReply, err = xproto.GetInputFocus(X.Conn()).Reply()
	if err != nil {
		t.Fatalf("GetInputFocus after dialog: %v", err)
	}
	if focusReply.Focus != ewmhDialog {
		t.Errorf("EWMH dialog did not receive focus: got 0x%x, want 0x%x", focusReply.Focus, ewmhDialog)
	}

	// 5. Switch to workspace 1 → dialog must be hidden (and still tracked!).
	if !wm.SwitchWorkspace(1) {
		t.Fatal("SwitchWorkspace(1) returned false")
	}
	themePump(t, X)
	attrs, err := xproto.GetWindowAttributes(X.Conn(), ewmhDialog).Reply()
	if err != nil {
		t.Fatalf("GetWindowAttributes(ewmhDialog) on ws 1: %v", err)
	}
	if attrs.MapState != xproto.MapStateUnmapped {
		t.Errorf("dialog should be unmapped on ws 1, got MapState=%d", attrs.MapState)
	}
	if wm.dialogs[ewmhDialog] == nil {
		t.Fatal("dialog was erroneously forgotten when hidden by workspace switch")
	}

	// 6. Switch back to workspace 0 → dialog must remap and regain focus.
	if !wm.SwitchWorkspace(0) {
		t.Fatal("SwitchWorkspace(0) returned false")
	}
	themePump(t, X)
	attrs, err = xproto.GetWindowAttributes(X.Conn(), ewmhDialog).Reply()
	if err != nil {
		t.Fatalf("GetWindowAttributes(ewmhDialog) back on ws 0: %v", err)
	}
	if attrs.MapState != xproto.MapStateViewable {
		t.Errorf("dialog should remap when returning to ws 0, got MapState=%d", attrs.MapState)
	}
	focusReply, err = xproto.GetInputFocus(X.Conn()).Reply()
	if err != nil {
		t.Fatalf("GetInputFocus back on ws 0: %v", err)
	}
	if focusReply.Focus != ewmhDialog {
		t.Errorf("dialog should regain focus on return to ws 0: got 0x%x, want 0x%x", focusReply.Focus, ewmhDialog)
	}

	// 7. Dismiss dialog → removed from tracking and focus restored to parent!
	xwindow.New(client, ewmhDialog).Unmap()
	client.Sync()
	themePump(t, X)
	if wm.dialogs[ewmhDialog] != nil {
		t.Fatalf("dismissed dialog 0x%x still in wm.dialogs", ewmhDialog)
	}
	focusReply, err = xproto.GetInputFocus(X.Conn()).Reply()
	if err != nil {
		t.Fatalf("GetInputFocus after dismiss: %v", err)
	}
	if focusReply.Focus != parent {
		t.Errorf("focus after dialog dismiss = 0x%x, want parent 0x%x", focusReply.Focus, parent)
	}

	// 8. Fixed-size WM_NORMAL_HINTS (min == max, no WM_TRANSIENT_FOR, no EWMH type)
	//    must float & center rather than being stretched into a ribbon strip.
	fixedWin := createSizedWindow(t, client, 0, 0, 300, 350, 0xff6688cc)
	if err := icccm.WmNormalHintsSet(client, fixedWin, &icccm.NormalHints{
		Flags:     icccm.SizeHintPMinSize | icccm.SizeHintPMaxSize,
		MinWidth:  300,
		MinHeight: 350,
		MaxWidth:  300,
		MaxHeight: 350,
	}); err != nil {
		t.Fatalf("WmNormalHintsSet: %v", err)
	}
	client.Sync()
	wm.manageWindow(fixedWin, true)
	themePump(t, X)
	if len(wm.Windows) != 1 || wm.Frames[fixedWin] != nil || wm.dialogs[fixedWin] == nil {
		t.Fatalf("fixed-size window 0x%x should float as dialog (windows=%v, tracked=%v)",
			fixedWin, wm.Windows, wm.dialogs[fixedWin] != nil)
	}
	fixedGeom, err := xproto.GetGeometry(X.Conn(), xproto.Drawable(fixedWin)).Reply()
	if err != nil {
		t.Fatalf("GetGeometry(fixedWin): %v", err)
	}
	if fixedGeom.Width != 300 || fixedGeom.Height != 350 {
		t.Errorf("fixed-size window resized to %dx%d, want 300x350", fixedGeom.Width, fixedGeom.Height)
	}

	// 9. Moving parent window to another workspace brings its WM_TRANSIENT_FOR dialog along.
	childDlg := createSizedWindow(t, client, 0, 0, 240, 160, 0xffcc6688)
	if err := icccm.WmTransientForSet(client, childDlg, parent); err != nil {
		t.Fatalf("WmTransientForSet(childDlg): %v", err)
	}
	client.Sync()
	wm.manageWindow(childDlg, true)
	themePump(t, X)
	if wm.dialogs[childDlg] == nil || wm.dialogs[childDlg].Workspace != 0 {
		t.Fatalf("childDlg should start on ws 0, got %+v", wm.dialogs[childDlg])
	}
	if !wm.MoveFocusedToWorkspace(2) {
		t.Fatal("MoveFocusedToWorkspace(2) returned false")
	}
	themePump(t, X)
	if wm.dialogs[childDlg].Workspace != 2 {
		t.Errorf("childDlg workspace after MoveFocusedToWorkspace(2) = %d, want 2", wm.dialogs[childDlg].Workspace)
	}
	attrs, err = xproto.GetWindowAttributes(X.Conn(), childDlg).Reply()
	if err != nil {
		t.Fatalf("GetWindowAttributes(childDlg): %v", err)
	}
	if attrs.MapState != xproto.MapStateUnmapped {
		t.Errorf("childDlg should be hidden after parent moved to ws 2, got MapState=%d", attrs.MapState)
	}

	// Cleanup & leak check.
	wm.unmanage(parent)
	wm.releaseDecorationResources()
	assertCleanWMState(t, wm)
}

func TestIntegration_FloatingDialogScreenshots(t *testing.T) {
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
	wm := newWM(X, cfg, xvfbWidth, xvfbHeight)
	wm.internAtoms()
	wm.initStipple()
	wm.setupRootBackground()
	wm.setNumberOfDesktopsHint()
	wm.setCurrentDesktopHint()
	defer wm.releaseDecorationResources()

	const (
		leftFill   uint32 = 0xffcc3333
		centerFill uint32 = 0xff33aa33
		dialogFill uint32 = 0xffddaa22
	)
	bgRGB := rgb(wm.decorationTheme().Palette.Background)

	wLeft := createColoredSquare(t, client, "left-ribbon", leftFill)
	wCenter := createColoredSquare(t, client, "focused-parent", centerFill)
	client.Sync()
	wm.manageWindow(wLeft, false)
	wm.manageWindow(wCenter, true)
	themePump(t, X)

	// Create a centered EWMH dialog transient for wCenter with an explicit fill.
	dlg := createSizedWindow(t, client, 0, 0, 360, 220, dialogFill)
	if err := icccm.WmTransientForSet(client, dlg, wCenter); err != nil {
		t.Fatalf("WmTransientForSet: %v", err)
	}
	if err := ewmh.WmWindowTypeSet(client, dlg, []string{"_NET_WM_WINDOW_TYPE_DIALOG"}); err != nil {
		t.Fatalf("WmWindowTypeSet: %v", err)
	}
	client.Sync()
	wm.manageWindow(dlg, true)
	themePump(t, X)

	imgRGB := func(img *image.RGBA, x, y int) uint32 {
		c := img.RGBAAt(x, y)
		return uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
	}
	capturePhase := func(label string) *image.RGBA {
		t.Helper()
		themePump(t, X)
		assertLayoutClean(t, X, wm)
		img := captureRoot(t, X)
		path, err := writeArtifactPNG(img, label+".png")
		if err != nil {
			t.Fatalf("writeArtifactPNG(%s): %v", label, err)
		}
		t.Logf("screenshot saved: %s", path)
		logLayoutMetadata(t, X, wm, label, "screenshot", path, nil)
		return img
	}

	// Phase 1: Dialog centered over focused ribbon window.
	openImg := capturePhase("floating-dialog-open")
	if gotBg := imgRGB(openImg, 4, 4); gotBg != bgRGB {
		t.Errorf("[open] desktop margin (4,4) pixel=%06x, want background %06x", gotBg, bgRGB)
	}
	if gotCenter := imgRGB(openImg, xvfbWidth/2, xvfbHeight/2); gotCenter != rgb(dialogFill) {
		t.Errorf("[open] screen center pixel=%06x, want dialog fill %06x", gotCenter, rgb(dialogFill))
	}
	// Ribbon parent interior below the centered dialog must still show parent fill.
	if gotParent := imgRGB(openImg, xvfbWidth/2, xvfbHeight-60); gotParent != rgb(centerFill) {
		t.Errorf("[open] parent interior below dialog pixel=%06x, want %06x", gotParent, rgb(centerFill))
	}

	// Phase 2: Switch to empty workspace 1 -> both ribbon and dialog hidden.
	if !wm.SwitchWorkspace(1) {
		t.Fatal("SwitchWorkspace(1) returned false")
	}
	switchedImg := capturePhase("floating-dialog-ws-switched")
	if gotCenter := imgRGB(switchedImg, xvfbWidth/2, xvfbHeight/2); gotCenter != bgRGB {
		t.Errorf("[ws-switched] screen center pixel=%06x, want desktop background %06x", gotCenter, bgRGB)
	}

	// Phase 3: Switch back to workspace 0 -> dialog remapped above ribbon.
	if !wm.SwitchWorkspace(0) {
		t.Fatal("SwitchWorkspace(0) returned false")
	}
	restoredImg := capturePhase("floating-dialog-ws-restored")
	if gotCenter := imgRGB(restoredImg, xvfbWidth/2, xvfbHeight/2); gotCenter != rgb(dialogFill) {
		t.Errorf("[ws-restored] screen center pixel=%06x, want dialog fill %06x", gotCenter, rgb(dialogFill))
	}

	// Phase 4: Dismiss dialog -> underlying focused ribbon client fills screen center.
	xwindow.New(client, dlg).Unmap()
	client.Sync()
	dismissedImg := capturePhase("floating-dialog-dismissed")
	if gotCenter := imgRGB(dismissedImg, xvfbWidth/2, xvfbHeight/2); gotCenter != rgb(centerFill) {
		t.Errorf("[dismissed] screen center pixel=%06x, want parent fill %06x", gotCenter, rgb(centerFill))
	}

	wm.unmanage(wLeft)
	wm.unmanage(wCenter)
	wm.releaseDecorationResources()
	assertCleanWMState(t, wm)
}
