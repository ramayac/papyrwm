package wm

import (
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/xevent"
)

// ---------------------------------------------------------------------------
// Fullscreen support (_NET_WM_STATE_FULLSCREEN)
// ---------------------------------------------------------------------------

// handleNetWMState processes _NET_WM_STATE client messages (e.g. fullscreen toggle).
// Handles actions: _NET_WM_STATE_ADD (1), _NET_WM_STATE_REMOVE (0),
// _NET_WM_STATE_TOGGLE (2).
func (wm *PapyrWM) handleNetWMState(e xevent.ClientMessageEvent) {
	action := int(e.Data.Data32[0])
	atom1 := xproto.Atom(e.Data.Data32[1])
	atom2 := xproto.Atom(e.Data.Data32[2])

	if atom1 != wm.netWMStateFullscreenAtom && atom2 != wm.netWMStateFullscreenAtom {
		return
	}

	toggleWin := e.Window

	switch action {
	case 1: // _NET_WM_STATE_ADD
		wm.setFullscreen(toggleWin, true)
	case 0: // _NET_WM_STATE_REMOVE
		wm.setFullscreen(toggleWin, false)
	case 2: // _NET_WM_STATE_TOGGLE
		wm.setFullscreen(toggleWin, toggleWin != wm.FullscreenWin)
	}
}

// setFullscreen toggles fullscreen state for a window.
// When enabling, hides all other windows. When disabling, remaps them.
func (wm *PapyrWM) setFullscreen(winID xproto.Window, enable bool) {
	if enable && wm.FullscreenWin == 0 {
		wm.debugf("Fullscreen: enabling on 0x%x", winID)
		wm.cancelFramePress()
		wm.FullscreenWin = winID
		// Hide all other windows.
		for _, w := range wm.Windows {
			if w != winID {
				if f, ok := wm.Frames[w]; ok {
					// Unmapping the parent frame does not emit UnmapNotify for ClientID.
					xproto.UnmapWindow(wm.X.Conn(), f.FrameID)
				} else {
					if wm.suppressUnmap == nil {
						wm.suppressUnmap = make(map[xproto.Window]int)
					}
					wm.suppressUnmap[w]++
					xproto.UnmapWindow(wm.X.Conn(), w)
				}
			}
		}
		_ = ewmh.WmStateSet(wm.X, winID, []string{"_NET_WM_STATE_FULLSCREEN"})
		wm.Relayout()
	} else if !enable && wm.FullscreenWin == winID {
		wm.debugf("Fullscreen: disabling on 0x%x", winID)
		wm.FullscreenWin = 0
		// Remap all other windows.
		for _, w := range wm.Windows {
			if w != winID {
				if f, ok := wm.Frames[w]; ok {
					xproto.MapWindow(wm.X.Conn(), f.FrameID)
				} else {
					xproto.MapWindow(wm.X.Conn(), w)
				}
			}
		}
		_ = ewmh.WmStateSet(wm.X, winID, nil)
		wm.Relayout()
	}
}
