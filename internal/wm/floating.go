package wm

import (
	"encoding/binary"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/icccm"
	"github.com/jezek/xgbutil/xevent"
	"github.com/jezek/xgbutil/xwindow"
)

// ---------------------------------------------------------------------------
// Pure floating/transient window classification & dialog geometry core
// ---------------------------------------------------------------------------

// tinyGroupLeaderMaxPx is the maximum width/height of a GTK/Firefox/Qt
// group-leader helper window (which sets WM_CLIENT_LEADER to itself).
const tinyGroupLeaderMaxPx = 10

type windowKind int

const (
	windowManaged     windowKind = iota // normal ribbon client (framed and tiled)
	windowDialog                        // modal/dialog/utility/fixed-size: center, raise, focus, follow workspace
	windowPopup                         // menu/popup/tooltip/notification: map verbatim without stealing focus or raising
	windowPassthrough                   // override-redirect, InputOnly, dock, desktop, tiny group-leader: map verbatim, untracked
)

type windowTypeAtoms struct {
	Desktop      xproto.Atom
	Dock         xproto.Atom
	Toolbar      xproto.Atom
	Menu         xproto.Atom
	Utility      xproto.Atom
	Splash       xproto.Atom
	Dialog       xproto.Atom
	DropdownMenu xproto.Atom
	PopupMenu    xproto.Atom
	Tooltip      xproto.Atom
	Notification xproto.Atom
	Combo        xproto.Atom
	DND          xproto.Atom
}

type windowClassifyInput struct {
	Window           xproto.Window
	OverrideRedirect bool
	InputOnly        bool
	Width, Height    int
	ClientLeader     xproto.Window
	TransientFor     xproto.Window
	WindowTypes      []xproto.Atom
	FixedSize        bool
}

// classifyWindow determines how PapyrWM should handle a newly mapped window.
// Pure function: inspects ICCCM WM_TRANSIENT_FOR, EWMH _NET_WM_WINDOW_TYPE,
// fixed-size WM_NORMAL_HINTS, and tiny self-referencing group-leader windows.
//
// Priority order ensures popup/menu types (e.g. Chromium/Electron context menus
// that also set WM_TRANSIENT_FOR) never steal focus, while dialogs and fixed-size
// popups float and follow their parent's workspace.
func classifyWindow(in windowClassifyInput, t windowTypeAtoms) (windowKind, xproto.Window) {
	if in.InputOnly || in.OverrideRedirect {
		return windowPassthrough, 0
	}

	// Pass 1: EWMH _NET_WM_WINDOW_TYPE (checked before WM_TRANSIENT_FOR so
	// popup menus with a transient parent still take the no-focus-steal path).
	for _, wt := range in.WindowTypes {
		if wt == 0 {
			continue
		}
		switch wt {
		case t.Desktop, t.Dock:
			return windowPassthrough, 0
		case t.Menu, t.PopupMenu, t.DropdownMenu, t.Notification, t.Tooltip, t.Combo, t.DND:
			return windowPopup, 0
		case t.Dialog, t.Utility, t.Toolbar, t.Splash:
			return windowDialog, in.TransientFor
		}
	}

	// Pass 2: ICCCM WM_TRANSIENT_FOR (classic X11/xterm/GTK dialogs).
	if in.TransientFor != 0 {
		return windowDialog, in.TransientFor
	}

	// Tiny self-referencing group-leader helper (e.g. Firefox/GTK 10x10 leader).
	if in.ClientLeader != 0 && in.ClientLeader == in.Window &&
		in.Width > 0 && in.Height > 0 &&
		in.Width <= tinyGroupLeaderMaxPx && in.Height <= tinyGroupLeaderMaxPx {
		return windowPassthrough, 0
	}

	// Pass 3: ICCCM WM_NORMAL_HINTS fixed-size window (PMinSize & PMaxSize
	// with min == max, e.g. updaters and fixed preference panels).
	if in.FixedSize {
		return windowDialog, 0
	}

	return windowManaged, 0
}

// isFixedSizeHints reports whether raw WM_NORMAL_HINTS bytes specify both
// PMinSize and PMaxSize with equal non-zero dimensions.
func isFixedSizeHints(reply *xproto.GetPropertyReply) bool {
	if reply == nil || reply.Format != 32 || len(reply.Value) < 36 {
		return false
	}
	flags := binary.LittleEndian.Uint32(reply.Value[0:4])
	const minMaxMask = uint32(icccm.SizeHintPMinSize | icccm.SizeHintPMaxSize)
	if flags&minMaxMask != minMaxMask {
		return false
	}
	minW := binary.LittleEndian.Uint32(reply.Value[20:24])
	minH := binary.LittleEndian.Uint32(reply.Value[24:28])
	maxW := binary.LittleEndian.Uint32(reply.Value[28:32])
	maxH := binary.LittleEndian.Uint32(reply.Value[32:36])
	return minW > 0 && minH > 0 && minW == maxW && minH == maxH
}

func decodeWindowAtom(reply *xproto.GetPropertyReply) xproto.Window {
	if reply == nil || reply.Format != 32 || len(reply.Value) < 4 {
		return 0
	}
	return xproto.Window(binary.LittleEndian.Uint32(reply.Value[0:4]))
}

func decodeAtomList(reply *xproto.GetPropertyReply) []xproto.Atom {
	if reply == nil || reply.Format != 32 || len(reply.Value) < 4 {
		return nil
	}
	n := len(reply.Value) / 4
	out := make([]xproto.Atom, 0, n)
	for i := 0; i+4 <= len(reply.Value); i += 4 {
		if a := xproto.Atom(binary.LittleEndian.Uint32(reply.Value[i : i+4])); a != 0 {
			out = append(out, a)
		}
	}
	return out
}

// centerDialogRect returns the clamped top-left (x, y) that centers a dialog
// of size (winW, winH) inside a viewport of size (screenW, screenH).
func centerDialogRect(screenW, screenH, winW, winH int) (int, int) {
	if winW < 1 {
		winW = 1
	}
	if winH < 1 {
		winH = 1
	}
	x := (screenW - winW) / 2
	if x < 0 {
		x = 0
	}
	y := (screenH - winH) / 2
	if y < 0 {
		y = 0
	}
	return x, y
}

// ---------------------------------------------------------------------------
// X11 Imperative Shell: pipelined classification & workspace-following dialogs
// ---------------------------------------------------------------------------

// floatingDialog tracks an unmanaged floating dialog so it hides/shows with
// its owning workspace and restores keyboard focus when dismissed.
type floatingDialog struct {
	WinID     xproto.Window
	Parent    xproto.Window
	Workspace int
	W, H      int
	Mapped    bool
	PrevFocus xproto.Window
}

func (wm *PapyrWM) windowTypeAtomSet() windowTypeAtoms {
	return windowTypeAtoms{
		Desktop:      wm.netWMWindowTypeDesktopAtom,
		Dock:         wm.netWMWindowTypeDockAtom,
		Toolbar:      wm.netWMWindowTypeToolbarAtom,
		Menu:         wm.netWMWindowTypeMenuAtom,
		Utility:      wm.netWMWindowTypeUtilityAtom,
		Splash:       wm.netWMWindowTypeSplashAtom,
		Dialog:       wm.netWMWindowTypeDialogAtom,
		DropdownMenu: wm.netWMWindowTypeDropdownMenuAtom,
		PopupMenu:    wm.netWMWindowTypePopupMenuAtom,
		Tooltip:      wm.netWMWindowTypeTooltipAtom,
		Notification: wm.netWMWindowTypeNotificationAtom,
		Combo:        wm.netWMWindowTypeComboAtom,
		DND:          wm.netWMWindowTypeDNDAtom,
	}
}

// inspectWindowKind pipelines all classification queries (GetGeometry,
// WM_TRANSIENT_FOR, _NET_WM_WINDOW_TYPE, WM_NORMAL_HINTS, WM_CLIENT_LEADER)
// into a single X11 round-trip.
func (wm *PapyrWM) inspectWindowKind(winID xproto.Window, attrs *xproto.GetWindowAttributesReply) (windowKind, xproto.Window, xproto.Window, int, int) {
	if attrs != nil && (attrs.OverrideRedirect || attrs.Class == xproto.WindowClassInputOnly) {
		return windowPassthrough, 0, 0, 0, 0
	}
	if wm.X == nil || wm.xDead.Load() {
		return windowManaged, 0, 0, 0, 0
	}
	conn := wm.X.Conn()
	geomCookie := xproto.GetGeometry(conn, xproto.Drawable(winID))
	transCookie := xproto.GetProperty(conn, false, winID, xproto.AtomWmTransientFor, xproto.AtomWindow, 0, 1)
	hintsCookie := xproto.GetProperty(conn, false, winID, xproto.AtomWmNormalHints, xproto.AtomWmSizeHints, 0, 18)

	var typeCookie xproto.GetPropertyCookie
	hasTypeCookie := wm.netWMWindowTypeAtom != 0
	if hasTypeCookie {
		typeCookie = xproto.GetProperty(conn, false, winID, wm.netWMWindowTypeAtom, xproto.AtomAtom, 0, 16)
	}
	var leaderCookie xproto.GetPropertyCookie
	hasLeaderCookie := wm.wmClientLeaderAtom != 0
	if hasLeaderCookie {
		leaderCookie = xproto.GetProperty(conn, false, winID, wm.wmClientLeaderAtom, xproto.AtomWindow, 0, 1)
	}

	geom, geomErr := geomCookie.Reply()
	transReply, _ := transCookie.Reply()
	hintsReply, _ := hintsCookie.Reply()
	var typeReply *xproto.GetPropertyReply
	if hasTypeCookie {
		typeReply, _ = typeCookie.Reply()
	}
	var leaderReply *xproto.GetPropertyReply
	if hasLeaderCookie {
		leaderReply, _ = leaderCookie.Reply()
	}

	w, h := 0, 0
	if geomErr == nil && geom != nil {
		w, h = int(geom.Width), int(geom.Height)
	}

	leader := decodeWindowAtom(leaderReply)
	in := windowClassifyInput{
		Window:       winID,
		Width:        w,
		Height:       h,
		ClientLeader: leader,
		TransientFor: decodeWindowAtom(transReply),
		WindowTypes:  decodeAtomList(typeReply),
		FixedSize:    isFixedSizeHints(hintsReply),
	}
	kind, parent := classifyWindow(in, wm.windowTypeAtomSet())
	return kind, parent, leader, w, h
}

// dialogWorkspace resolves the owning workspace for a new floating dialog:
// its WM_TRANSIENT_FOR parent's workspace (managed client or parent dialog),
// falling back to the currently active workspace.
func (wm *PapyrWM) dialogWorkspace(parent xproto.Window) int {
	wm.activeWS()
	if parent != 0 {
		if wsIdx, ws := wm.findWorkspaceOf(parent); ws != nil {
			return wsIdx
		}
		if parentDlg, ok := wm.dialogs[parent]; ok {
			if parentDlg.Workspace >= 0 && parentDlg.Workspace < len(wm.Workspaces) {
				return parentDlg.Workspace
			}
		}
	}
	return wm.ActiveWS
}

func (wm *PapyrWM) currentFocusedManaged() xproto.Window {
	ws := wm.activeWS()
	if ws.FocusIdx >= 0 && ws.FocusIdx < len(ws.Windows) {
		return ws.Windows[ws.FocusIdx]
	}
	return 0
}

// manageDialog centers, tracks, and optionally maps & focuses a floating dialog.
func (wm *PapyrWM) manageDialog(winID, parent xproto.Window, winW, winH int, attrs *xproto.GetWindowAttributesReply, focus bool) {
	wm.manageDialogOnWorkspace(winID, parent, wm.dialogWorkspace(parent), winW, winH, attrs, focus)
}

func (wm *PapyrWM) manageDialogOnWorkspace(winID, parent xproto.Window, wsIdx, winW, winH int, attrs *xproto.GetWindowAttributesReply, focus bool) {
	if wm.X == nil || wm.xDead.Load() {
		return
	}
	if wm.dialogs == nil {
		wm.dialogs = make(map[xproto.Window]*floatingDialog)
	}
	wm.activeWS()
	wsIdx = max(0, min(len(wm.Workspaces)-1, wsIdx))
	cx, cy := centerDialogRect(wm.ScreenWidth, wm.ScreenHeight, winW, winH)

	existing, tracked := wm.dialogs[winID]
	if !tracked {
		var existingMask uint32
		if attrs != nil {
			existingMask = attrs.YourEventMask
		}
		_ = xproto.ChangeWindowAttributesChecked(wm.X.Conn(), winID, xproto.CwEventMask, []uint32{
			existingMask | xproto.EventMaskStructureNotify,
		}).Check()
		xevent.UnmapNotifyFun(func(_ *xgbutil.XUtil, ev xevent.UnmapNotifyEvent) {
			wm.handleDialogUnmap(ev.Window)
		}).Connect(wm.X, winID)
		xevent.DestroyNotifyFun(func(_ *xgbutil.XUtil, ev xevent.DestroyNotifyEvent) {
			wm.handleDialogDismiss(ev.Window)
		}).Connect(wm.X, winID)

		existing = &floatingDialog{
			WinID:     winID,
			Parent:    parent,
			Workspace: wsIdx,
			W:         winW,
			H:         winH,
		}
		wm.dialogs[winID] = existing
	} else {
		existing.Parent = parent
		existing.Workspace = wsIdx
		if winW > 0 {
			existing.W = winW
		}
		if winH > 0 {
			existing.H = winH
		}
	}

	ws := wm.Workspaces[wsIdx]
	canShow := wsIdx == wm.ActiveWS && (ws.FullscreenWin == 0 || (parent != 0 && parent == ws.FullscreenWin))
	if canShow {
		_ = xproto.ConfigureWindow(wm.X.Conn(), winID,
			xproto.ConfigWindowX|xproto.ConfigWindowY|xproto.ConfigWindowStackMode,
			[]uint32{uint32(int32(cx)), uint32(int32(cy)), xproto.StackModeAbove})
		xwindow.New(wm.X, winID).Map()
		existing.Mapped = true
		if focus {
			existing.PrevFocus = wm.currentFocusedManaged()
			wm.focusedDialog = winID
			wm.focusWindow(winID)
		}
		wm.raiseOverlays()
	} else {
		// Position now so it appears centered when its workspace becomes active.
		_ = xproto.ConfigureWindow(wm.X.Conn(), winID,
			xproto.ConfigWindowX|xproto.ConfigWindowY,
			[]uint32{uint32(int32(cx)), uint32(int32(cy))})
		if attrs != nil && attrs.MapState != xproto.MapStateUnmapped {
			if wm.suppressUnmap == nil {
				wm.suppressUnmap = make(map[xproto.Window]int)
			}
			wm.suppressUnmap[winID]++
			xproto.UnmapWindow(wm.X.Conn(), winID)
		}
		existing.Mapped = false
	}
}

func (wm *PapyrWM) handleDialogUnmap(winID xproto.Window) {
	if count := wm.suppressUnmap[winID]; count > 0 {
		wm.suppressUnmap[winID] = count - 1
		if wm.suppressUnmap[winID] == 0 {
			delete(wm.suppressUnmap, winID)
		}
		return
	}
	wm.handleDialogDismiss(winID)
}

func (wm *PapyrWM) handleDialogDismiss(winID xproto.Window) {
	dlg, ok := wm.dialogs[winID]
	if !ok {
		return
	}
	delete(wm.dialogs, winID)
	delete(wm.suppressUnmap, winID)
	if wm.X != nil && !wm.xDead.Load() {
		xevent.Detach(wm.X, winID)
	}
	if wm.focusedDialog == winID {
		wm.focusedDialog = 0
		wm.lastFocusedWindow = 0
		wm.restoreFocusAfterDialog(dlg.PrevFocus)
	}
}

func (wm *PapyrWM) restoreFocusAfterDialog(prev xproto.Window) {
	if wm.X == nil || wm.xDead.Load() || wm.hasModalOpen() {
		return
	}
	ws := wm.activeWS()
	// If another dialog is still mapped on the active workspace, hand focus to it.
	for _, other := range wm.dialogs {
		if other.Workspace == wm.ActiveWS && other.Mapped {
			wm.focusedDialog = other.WinID
			wm.focusWindow(other.WinID)
			return
		}
	}
	if prev != 0 && ws.IndexOf(prev) >= 0 {
		wm.focusWindow(prev)
		wm.lastFocusedWindow = prev
		return
	}
	if target := wm.currentFocusedManaged(); target != 0 {
		wm.focusWindow(target)
		wm.lastFocusedWindow = target
	}
}

// hideWorkspaceDialogs unmaps floating dialogs owned by wsIdx, suppressing
// their synthetic UnmapNotify so they are preserved until returning to wsIdx.
// When keepParent != 0 (fullscreen parent), dialogs transient for keepParent remain visible.
func (wm *PapyrWM) hideWorkspaceDialogs(wsIdx int, keepParent xproto.Window) {
	if wm.X == nil || wm.xDead.Load() || len(wm.dialogs) == 0 {
		return
	}
	for _, dlg := range wm.dialogs {
		if dlg.Workspace != wsIdx || !dlg.Mapped {
			continue
		}
		if keepParent != 0 && dlg.Parent == keepParent {
			continue
		}
		if wm.suppressUnmap == nil {
			wm.suppressUnmap = make(map[xproto.Window]int)
		}
		wm.suppressUnmap[dlg.WinID]++
		dlg.Mapped = false
		if wm.focusedDialog == dlg.WinID {
			wm.focusedDialog = 0
		}
		xproto.UnmapWindow(wm.X.Conn(), dlg.WinID)
	}
}

// showWorkspaceDialogs remaps and raises floating dialogs owned by wsIdx
// (unless blocked by fullscreen) and focuses the last visible dialog.
func (wm *PapyrWM) showWorkspaceDialogs(wsIdx int) {
	if wm.X == nil || wm.xDead.Load() || len(wm.dialogs) == 0 {
		return
	}
	if wsIdx < 0 || wsIdx >= len(wm.Workspaces) {
		return
	}
	fsWin := wm.Workspaces[wsIdx].FullscreenWin
	var focusDlg *floatingDialog
	for _, dlg := range wm.dialogs {
		if dlg.Workspace != wsIdx {
			continue
		}
		if fsWin != 0 && (dlg.Parent == 0 || dlg.Parent != fsWin) {
			continue
		}
		if !dlg.Mapped {
			dlg.Mapped = true
			xwindow.New(wm.X, dlg.WinID).Map()
		}
		_ = xproto.ConfigureWindow(wm.X.Conn(), dlg.WinID,
			xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
		focusDlg = dlg
	}
	if focusDlg != nil {
		focusDlg.PrevFocus = wm.currentFocusedManaged()
		wm.focusedDialog = focusDlg.WinID
		wm.focusWindow(focusDlg.WinID)
		wm.raiseOverlays()
	}
}

// moveParentDialogs migrates any dialogs transient for parent to targetWSIdx
// and hides them from the current workspace.
func (wm *PapyrWM) moveParentDialogs(parent xproto.Window, targetWSIdx int) {
	if parent == 0 || len(wm.dialogs) == 0 {
		return
	}
	for _, dlg := range wm.dialogs {
		if dlg.Parent != parent {
			continue
		}
		dlg.Workspace = targetWSIdx
		if dlg.Mapped && wm.X != nil && !wm.xDead.Load() {
			if wm.suppressUnmap == nil {
				wm.suppressUnmap = make(map[xproto.Window]int)
			}
			wm.suppressUnmap[dlg.WinID]++
			dlg.Mapped = false
			if wm.focusedDialog == dlg.WinID {
				wm.focusedDialog = 0
			}
			xproto.UnmapWindow(wm.X.Conn(), dlg.WinID)
		}
	}
}

// recenterDialogs re-centers all tracked floating dialogs after a screen resize.
func (wm *PapyrWM) recenterDialogs() {
	if wm.X == nil || wm.xDead.Load() || len(wm.dialogs) == 0 {
		return
	}
	for _, dlg := range wm.dialogs {
		cx, cy := centerDialogRect(wm.ScreenWidth, wm.ScreenHeight, dlg.W, dlg.H)
		_ = xproto.ConfigureWindow(wm.X.Conn(), dlg.WinID,
			xproto.ConfigWindowX|xproto.ConfigWindowY,
			[]uint32{uint32(int32(cx)), uint32(int32(cy))})
	}
}

// clearDialogTracking detaches event handlers and clears tracked dialog state
// during WM teardown.
func (wm *PapyrWM) clearDialogTracking() {
	for winID := range wm.dialogs {
		if wm.X != nil && !wm.xDead.Load() {
			xevent.Detach(wm.X, winID)
		}
		delete(wm.suppressUnmap, winID)
		delete(wm.dialogs, winID)
	}
	wm.focusedDialog = 0
}
