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
	_, ws := wm.findWorkspaceOf(toggleWin)
	if ws == nil {
		return
	}

	switch action {
	case 1: // _NET_WM_STATE_ADD
		wm.setFullscreen(toggleWin, true)
	case 0: // _NET_WM_STATE_REMOVE
		wm.setFullscreen(toggleWin, false)
	case 2: // _NET_WM_STATE_TOGGLE
		wm.setFullscreen(toggleWin, toggleWin != ws.FullscreenWin)
	}
}

// setFullscreen toggles fullscreen state for a managed window on its owning workspace.
// When enabling on the active workspace, hides all other windows; when disabling, remaps them.
// Requests for windows on inactive workspaces update that workspace's state and EWMH hint
// without disturbing the active workspace.
func (wm *PapyrWM) setFullscreen(winID xproto.Window, enable bool) {
	wsIdx, ws := wm.findWorkspaceOf(winID)
	if ws == nil {
		return
	}
	active := wsIdx == wm.ActiveWS
	if enable && ws.FullscreenWin == 0 {
		wm.debugf("Fullscreen: enabling on 0x%x (ws=%d)", winID, wsIdx)
		ws.FullscreenWin = winID
		if wm.X != nil && !wm.xDead.Load() {
			_ = ewmh.WmStateSet(wm.X, winID, []string{"_NET_WM_STATE_FULLSCREEN"})
		}
		if !active {
			return
		}
		wm.cancelFramePress()
		wm.hideWorkspaceDialogs(wsIdx, winID)
		// Hide all other windows on the active workspace.
		for _, w := range ws.Windows {
			if w != winID {
				if f, ok := wm.Frames[w]; ok {
					wm.setFrameMapped(f, false)
				} else if wm.X != nil && !wm.xDead.Load() {
					if wm.suppressUnmap == nil {
						wm.suppressUnmap = make(map[xproto.Window]int)
					}
					wm.suppressUnmap[w]++
					xproto.UnmapWindow(wm.X.Conn(), w)
				}
			}
		}
		wm.Relayout()
		if wm.plugins != nil {
			wm.plugins.emitFullscreenChange(wm, true)
		}
	} else if !enable && ws.FullscreenWin == winID {
		wm.debugf("Fullscreen: disabling on 0x%x (ws=%d)", winID, wsIdx)
		ws.FullscreenWin = 0
		if wm.X != nil && !wm.xDead.Load() {
			_ = ewmh.WmStateSet(wm.X, winID, nil)
		}
		if !active {
			return
		}
		// Remap all other windows on the active workspace.
		for _, w := range ws.Windows {
			if w != winID {
				if f, ok := wm.Frames[w]; ok {
					wm.setFrameMapped(f, true)
				} else if wm.X != nil && !wm.xDead.Load() {
					xproto.MapWindow(wm.X.Conn(), w)
				}
			}
		}
		wm.Relayout()
		wm.showWorkspaceDialogs(wsIdx)
		if wm.plugins != nil {
			wm.plugins.emitFullscreenChange(wm, false)
		}
	}
}
