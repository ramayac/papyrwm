package wm

import (
	"encoding/binary"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/xevent"
)

// ---------------------------------------------------------------------------
// Window close & delete protocol
// ---------------------------------------------------------------------------

// CloseFocusedWindow sends a WM_DELETE_WINDOW request to the currently
// focused window, asking it to close gracefully.
func (wm *PapyrWM) CloseFocusedWindow() {
	if wm.focusedDialog != 0 {
		if dlg, ok := wm.dialogs[wm.focusedDialog]; ok && dlg.Workspace == wm.ActiveWS && dlg.Mapped {
			wm.debugf("CloseFocusedWindow: closing focused dialog=0x%x", dlg.WinID)
			wm.sendDeleteWindow(dlg.WinID)
			return
		}
		wm.focusedDialog = 0
	}
	if wm.FocusIdx < 0 || wm.FocusIdx >= len(wm.Windows) {
		wm.debugf("CloseFocusedWindow: no window focused (idx=%d, total=%d)", wm.FocusIdx, len(wm.Windows))
		return
	}
	winID := wm.Windows[wm.FocusIdx]
	wm.debugf("CloseFocusedWindow: window=0x%x", winID)
	wm.sendDeleteWindow(winID)
}

// sendDeleteWindow sends WM_DELETE_WINDOW to a single window.
// It first checks if the window supports the protocol; if not, falls back
// to KillClient. Uses proper 32-bit atom decoding (4-byte strides).
func (wm *PapyrWM) sendDeleteWindow(winID xproto.Window) {
	wm.debugf("sendDeleteWindow: window=0x%x", winID)
	if wm.supportsWMProtocol(winID, wm.wmDeleteWindowAtom) {
		cm, err := xevent.NewClientMessage(32, winID, wm.wmProtocolsAtom, int(wm.wmDeleteWindowAtom))
		if err == nil {
			xproto.SendEvent(wm.X.Conn(), false, winID,
				xproto.EventMaskNoEvent, string(cm.Bytes()))
			wm.debugf("sendDeleteWindow: sent WM_DELETE_WINDOW to 0x%x", winID)
			log.Printf("Sent WM_DELETE_WINDOW to window %d", winID)
			return
		}
	}
	// Fallback: kill the client forcefully.
	wm.debugf("sendDeleteWindow: 0x%x lacks WM_DELETE_WINDOW — KillClient", winID)
	log.Printf("Window %d does not support WM_DELETE_WINDOW — killing client", winID)
	xproto.KillClient(wm.X.Conn(), uint32(winID))
}

func (wm *PapyrWM) supportsWMProtocol(winID xproto.Window, protocol xproto.Atom) bool {
	if wm.X == nil || wm.wmProtocolsAtom == 0 || protocol == 0 {
		return false
	}
	cookie := xproto.GetProperty(wm.X.Conn(), false, winID, wm.wmProtocolsAtom, xproto.AtomAtom, 0, 1024)
	reply, err := cookie.Reply()
	if err != nil {
		return false
	}
	return hasProtocolAtom(reply, protocol)
}

func hasProtocolAtom(reply *xproto.GetPropertyReply, protocol xproto.Atom) bool {
	if reply == nil || reply.Format != 32 {
		return false
	}
	for i := 0; i+4 <= len(reply.Value); i += 4 {
		if xproto.Atom(binary.LittleEndian.Uint32(reply.Value[i:])) == protocol {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// WM lifecycle (quit, clear session)
// ---------------------------------------------------------------------------

// Quit saves the current session, closes all managed windows gracefully
// with a timeout, and exits PapyrWM cleanly.
//
// The grace period runs asynchronously: after sending WM_DELETE_WINDOW to
// all windows, a timer goroutine force-kills the X connection after 2 seconds.
// This allows the event loop to continue processing DestroyNotify events
// during the grace period, so windows that close promptly don't leave stale
// state. The quitting flag suppresses Relayout/animation during shutdown.
func (wm *PapyrWM) Quit() {
	if wm.quitting {
		wm.debugf("Quit: already in progress")
		return
	}
	wm.quitting = true
	wm.debugf("Quit: saving session then shutting down")
	// Clear fullscreen state across all workspaces while decoration resources
	// are still alive, so any Relayout() repaints cleanly.
	for _, ws := range wm.Workspaces {
		if ws.FullscreenWin != 0 {
			wm.setFullscreen(ws.FullscreenWin, false)
		}
	}
	if err := wm.SaveSession(); err != nil {
		log.Printf("SaveSession FAILED during quit: %v", err)
	}
	log.Println("Quitting PapyrWM...")

	// Stop the IPC server — no new control connections accepted.
	if wm.ipcServer != nil {
		wm.ipcServer.Stop()
	}

	// Close open floating dialogs and all managed windows across all workspaces gracefully.
	for _, dlg := range wm.dialogs {
		wm.sendDeleteWindow(dlg.WinID)
	}
	allWins := wm.allWindows()
	wm.debugf("Quit: closing %d windows", len(allWins))
	for _, winID := range allWins {
		wm.sendDeleteWindow(winID)
	}
	for _, dlg := range wm.dialogs {
		wm.sendDeleteWindow(dlg.WinID)
	}
	wm.clearDialogTracking()
	wm.releaseDecorationResources()

	if len(allWins) == 0 {
		wm.finishQuit("no windows")
		return
	}

	// Schedule forced shutdown after grace period.
	// The event loop continues running, so DestroyNotify events from windows
	// that close promptly will trigger finishQuit early. The timer routes back
	// to xevent.Main() via a root ClientMessage (reqID=0) so xevent.Quit runs
	// on the single event-loop thread.
	wm.quitTimer = time.AfterFunc(2*time.Second, func() {
		if wm.xDead.Load() || wm.X == nil || wm.ipcCommandAtom == 0 {
			return
		}
		if cm, err := xevent.NewClientMessage(32, wm.X.RootWin(), wm.ipcCommandAtom, 0); err == nil {
			xproto.SendEvent(wm.X.Conn(), false, wm.X.RootWin(),
				xproto.EventMaskSubstructureNotify|xproto.EventMaskSubstructureRedirect,
				string(cm.Bytes()))
		}
	})
}

func (wm *PapyrWM) finishQuit(reason string) {
	if !wm.xDead.CompareAndSwap(false, true) {
		return
	}
	if wm.quitTimer != nil {
		wm.quitTimer.Stop()
	}
	wm.debugf("Quit: %s — exiting event loop", reason)
	if wm.X != nil {
		xevent.Quit(wm.X)
	}
}

// ClearSession closes all managed windows across all workspaces, deletes the
// saved session file, and resets to a blank slate. Does not exit PapyrWM.
func (wm *PapyrWM) ClearSession() {
	wm.activeWS()
	allWins := wm.allWindows()
	wm.debugf("ClearSession: closing %d windows across %d workspaces", len(allWins), len(wm.Workspaces))
	log.Println("Clearing session — closing all windows...")

	for _, winID := range allWins {
		wm.sendDeleteWindow(winID)
	}
	for _, dlg := range wm.dialogs {
		wm.sendDeleteWindow(dlg.WinID)
	}
	wm.clearDialogTracking()
	for _, ws := range wm.Workspaces {
		if ws.FullscreenWin != 0 {
			if wm.X != nil && ws == wm.Workspace {
				wm.setFullscreen(ws.FullscreenWin, false)
			} else {
				ws.FullscreenWin = 0
			}
		}
		if len(ws.Windows) == 0 {
			ws.FocusIdx = 0
		}
		// Prune stale ratio entries for windows no longer managed; live windows
		// retain their ratios until they actually close (via removeWindow).
		live := make(map[xproto.Window]bool, len(ws.Windows))
		for _, w := range ws.Windows {
			live[w] = true
		}
		for w := range ws.winWidthRatioIdx {
			if !live[w] {
				delete(ws.winWidthRatioIdx, w)
			}
		}
	}

	wm.wmRestoreState = wmRestoreState{}
	sessionPath := filepath.Join(configDir(), "session.json")
	if err := os.Remove(sessionPath); err == nil {
		wm.debugf("ClearSession: deleted %s", sessionPath)
		log.Printf("Deleted session file: %s", sessionPath)
	}
	wm.Relayout()
}

// buildRestartArgs returns CLI args for an in-place restart, preserving flags
// like --debug and ensuring --no-autostart is present exactly once.
func buildRestartArgs(origArgs []string) []string {
	out := make([]string, 0, len(origArgs)+1)
	hasNoAutostart := false
	for _, a := range origArgs {
		if a == "--no-autostart" || a == "-no-autostart" {
			hasNoAutostart = true
		}
		out = append(out, a)
	}
	if !hasNoAutostart {
		out = append(out, "--no-autostart")
	}
	return out
}

// Restart performs a clean in-place restart of PapyrWM without closing managed
// applications. Frames are un-reparented back to root while preserving
// _NET_CURRENT_DESKTOP, _NET_WM_DESKTOP, and WM_STATE so the newly exec'd
// PapyrWM re-adopts every window on its exact workspace.
func (wm *PapyrWM) Restart() {
	if wm.quitting {
		wm.debugf("Restart: already shutting down")
		return
	}
	wm.quitting = true
	wm.restartRequested = true
	wm.debugf("Restart: preparing in-place restart")
	log.Println("Restarting PapyrWM in-place...")

	for _, ws := range wm.Workspaces {
		if ws.FullscreenWin != 0 {
			wm.setFullscreen(ws.FullscreenWin, false)
		}
	}
	wm.setCurrentDesktopHint()

	if wm.X != nil && !wm.xDead.Load() {
		for wsIdx, ws := range wm.Workspaces {
			for _, winID := range ws.Windows {
				wm.setWindowDesktop(winID, wsIdx)
				if wm.wmStateAtom != 0 {
					stateData := []byte{1, 0, 0, 0, 0, 0, 0, 0}
					_ = xproto.ChangeProperty(wm.X.Conn(), xproto.PropModeReplace, winID,
						wm.wmStateAtom, wm.wmStateAtom, 32, 2, stateData)
				}
				if f, ok := wm.Frames[winID]; ok {
					wm.destroyFrame(f)
					delete(wm.Frames, winID)
					delete(wm.frameToClient, f.FrameID)
					if wsIdx == wm.ActiveWS {
						xproto.MapWindow(wm.X.Conn(), winID)
					} else {
						xproto.UnmapWindow(wm.X.Conn(), winID)
					}
				}
				delete(wm.clientMeta, winID)
				delete(wm.suppressUnmap, winID)
			}
		}
		wm.clearDialogTracking()
		wm.releaseDecorationResources()
		_ = xproto.ChangeWindowAttributesChecked(wm.X.Conn(), wm.X.RootWin(),
			xproto.CwEventMask, []uint32{0}).Check()
		wm.X.Sync()
	} else {
		wm.clearDialogTracking()
		wm.releaseDecorationResources()
	}

	if wm.ipcServer != nil {
		wm.ipcServer.Stop()
	}
	wm.finishQuit("restart")
}

func (wm *PapyrWM) execRestart(origArgs []string) error {
	exe, err := os.Readlink("/proc/self/exe")
	if err != nil {
		exe, err = os.Executable()
		if err != nil {
			return fmt.Errorf("restart: locate executable: %w", err)
		}
	}
	exe = strings.TrimSuffix(exe, " (deleted)")
	argv := slices.Concat([]string{exe}, buildRestartArgs(origArgs))
	execFn := wm.restartExec
	if execFn == nil {
		execFn = syscall.Exec
	}
	return execFn(exe, argv, os.Environ())
}
