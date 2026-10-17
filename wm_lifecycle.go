package main

import (
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/xevent"
)

// ---------------------------------------------------------------------------
// Window close & delete protocol
// ---------------------------------------------------------------------------

// CloseFocusedWindow sends a WM_DELETE_WINDOW request to the currently
// focused window, asking it to close gracefully.
func (wm *PapyrWM) CloseFocusedWindow() {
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
	// Check if the window supports WM_DELETE_WINDOW.
	cookie := xproto.GetProperty(wm.X.Conn(), false, winID,
		wm.wmProtocolsAtom, xproto.AtomAtom, 0, 1024)
	reply, err := cookie.Reply()
	if err == nil && reply != nil && reply.Format == 32 {
		// Decode atoms from raw bytes (4 bytes per atom).
		for i := 0; i+4 <= len(reply.Value); i += 4 {
			atom := xproto.Atom(xgb.Get32(reply.Value[i:]))
			if atom == wm.wmDeleteWindowAtom {
				cm, err := xevent.NewClientMessage(32, winID, wm.wmProtocolsAtom, int(wm.wmDeleteWindowAtom))
				if err == nil {
					xproto.SendEvent(wm.X.Conn(), false, winID,
						xproto.EventMaskNoEvent, string(cm.Bytes()))
					wm.debugf("sendDeleteWindow: sent WM_DELETE_WINDOW to 0x%x", winID)
					log.Printf("Sent WM_DELETE_WINDOW to window %d", winID)
					return
				}
			}
		}
	}
	// Fallback: kill the client forcefully.
	wm.debugf("sendDeleteWindow: 0x%x lacks WM_DELETE_WINDOW — KillClient", winID)
	log.Printf("Window %d does not support WM_DELETE_WINDOW — killing client", winID)
	xproto.KillClient(wm.X.Conn(), uint32(winID))
}

// ensureWMDeleteWindow adds WM_DELETE_WINDOW to the window's WM_PROTOCOLS
// if it isn't already present, so the WM can gracefully close the client.
// Called once per window during MapRequest.
func (wm *PapyrWM) ensureWMDeleteWindow(winID xproto.Window) {
	if wm.xDead.Load() || wm.X == nil {
		return
	}
	cookie := xproto.GetProperty(wm.X.Conn(), false, winID,
		wm.wmProtocolsAtom, xproto.AtomAtom, 0, 1024)
	reply, err := cookie.Reply()
	if err != nil || reply == nil || reply.Format != 32 {
		// No protocols set — set WM_DELETE_WINDOW.
		wm.debugf("ensureWMDeleteWindow: 0x%x has no WM_PROTOCOLS — adding WM_DELETE_WINDOW", winID)
		_ = xproto.ChangeProperty(wm.X.Conn(), xproto.PropModeReplace, winID,
			wm.wmProtocolsAtom, xproto.AtomAtom, 32, 1,
			[]byte{
				byte(wm.wmDeleteWindowAtom), byte(wm.wmDeleteWindowAtom >> 8),
				byte(wm.wmDeleteWindowAtom >> 16), byte(wm.wmDeleteWindowAtom >> 24),
			})
		return
	}
	// Check if WM_DELETE_WINDOW is already present.
	for i := 0; i+4 <= len(reply.Value); i += 4 {
		if xproto.Atom(xgb.Get32(reply.Value[i:])) == wm.wmDeleteWindowAtom {
			return // already present
		}
	}
	// Append WM_DELETE_WINDOW to existing protocols.
	wm.debugf("ensureWMDeleteWindow: 0x%x missing WM_DELETE_WINDOW — appending", winID)
	newData := append(reply.Value,
		byte(wm.wmDeleteWindowAtom), byte(wm.wmDeleteWindowAtom>>8),
		byte(wm.wmDeleteWindowAtom>>16), byte(wm.wmDeleteWindowAtom>>24))
	_ = xproto.ChangeProperty(wm.X.Conn(), xproto.PropModeReplace, winID,
		wm.wmProtocolsAtom, xproto.AtomAtom, 32, uint32(len(newData)/4), newData)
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
	// Clear fullscreen state first so all windows are remapped before close.
	if wm.FullscreenWin != 0 {
		wm.setFullscreen(wm.FullscreenWin, false)
	}
	if err := wm.SaveSession(); err != nil {
		log.Printf("SaveSession FAILED during quit: %v", err)
	}
	log.Println("Quitting PapyrWM...")

	// Stop the IPC server — no new control connections accepted.
	ipcPath := ipcSocketPath()
	if wm.ipcServer != nil {
		wm.ipcServer.Stop(ipcPath)
	}

	// Close all managed windows gracefully.
	wm.debugf("Quit: closing %d windows", len(wm.Windows))
	for _, winID := range wm.Windows {
		wm.sendDeleteWindow(winID)
	}

	if len(wm.Windows) == 0 {
		wm.debugf("Quit: no windows, closing X connection now")
		wm.xDead.Store(true)
		if wm.X != nil {
			wm.X.Conn().Close()
		}
		return
	}

	// Schedule forced shutdown after grace period.
	// The event loop continues running, so DestroyNotify events from windows
	// that close promptly will be processed normally.
	time.AfterFunc(2*time.Second, func() {
		wm.debugf("Quit: grace period expired — force shutdown")
		wm.xDead.Store(true)
		if wm.X != nil {
			wm.X.Conn().Close()
		}
		wm.debugf("Quit: connection closed")
	})
}

// ClearSession closes all managed windows, deletes the saved session file,
// and resets to a blank slate. Does not exit PapyrWM.
func (wm *PapyrWM) ClearSession() {
	wm.debugf("ClearSession: closing %d windows", len(wm.Windows))
	log.Println("Clearing session — closing all windows...")

	for _, winID := range wm.Windows {
		wm.sendDeleteWindow(winID)
	}
	wm.FullscreenWin = 0
	wm.FocusIdx = 0
	// Reset per-window ratio tracking so stale entries don't accumulate.
	wm.winWidthRatioIdx = make(map[xproto.Window]int)

	sessionPath := filepath.Join(configDir(), "session.json")
	if err := os.Remove(sessionPath); err == nil {
		wm.debugf("ClearSession: deleted %s", sessionPath)
		log.Printf("Deleted session file: %s", sessionPath)
	}
	wm.Relayout()
}
