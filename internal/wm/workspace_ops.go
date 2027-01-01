package wm

import (
	"encoding/binary"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil/ewmh"
)

const (
	defaultWorkspaceCount = 5
	minWorkspaceCount     = 1
	maxWorkspaceCount     = 10
)

func (wm *PapyrWM) workspacesEnabled() bool {
	return wm.plugins == nil || !wm.plugins.hasPlugin(pluginIDWorkspaces) || wm.plugins.IsEnabled(pluginIDWorkspaces)
}

func (cfg Config) pluginEnabledByID(id string, defaultEnabled bool) bool {
	if cfg.Plugins != nil {
		if pc, ok := cfg.Plugins[id]; ok && pc.Enabled != nil {
			return *pc.Enabled
		}
	}
	return defaultEnabled
}

func (wm *PapyrWM) effectiveWorkspaceCount(cfg Config) int {
	if !cfg.pluginEnabledByID(pluginIDWorkspaces, true) {
		return 1
	}
	if wm != nil && wm.plugins != nil && wm.plugins.hasPlugin(pluginIDWorkspaces) && !wm.plugins.IsEnabled(pluginIDWorkspaces) {
		return 1
	}
	n := cfg.Workspaces
	if n < minWorkspaceCount || n > maxWorkspaceCount {
		n = defaultWorkspaceCount
	}
	return n
}

// activeWS returns the active Workspace, lazily initializing a default one
// for hand-built test structs that bypass newWM.
func (wm *PapyrWM) activeWS() *Workspace {
	if wm.Workspace == nil {
		if len(wm.Workspaces) == 0 {
			n := wm.Cfg.Workspaces
			if n < minWorkspaceCount || n > maxWorkspaceCount {
				n = defaultWorkspaceCount
			}
			wm.Workspaces = make([]*Workspace, n)
			for i := range wm.Workspaces {
				wm.Workspaces[i] = newWorkspace()
			}
			wm.ActiveWS = 0
		}
		if wm.ActiveWS < 0 || wm.ActiveWS >= len(wm.Workspaces) {
			wm.ActiveWS = 0
		}
		wm.Workspace = wm.Workspaces[wm.ActiveWS]
	}
	return wm.Workspace
}

// findWorkspaceOf locates the workspace index and *Workspace owning win,
// checking all workspaces so background client events still resolve cleanly.
func (wm *PapyrWM) findWorkspaceOf(win xproto.Window) (int, *Workspace) {
	wm.activeWS()
	for i, ws := range wm.Workspaces {
		if ws.IndexOf(win) >= 0 {
			return i, ws
		}
	}
	return -1, nil
}

// allWindows returns every managed window across all workspaces (active first
// or in workspace order) for EWMH _NET_CLIENT_LIST and Quit.
func (wm *PapyrWM) allWindows() []xproto.Window {
	wm.activeWS()
	total := 0
	for _, ws := range wm.Workspaces {
		total += len(ws.Windows)
	}
	out := make([]xproto.Window, 0, total)
	for _, ws := range wm.Workspaces {
		out = append(out, ws.Windows...)
	}
	return out
}

// unmapWorkspace hides all windows belonging to ws when switching away from it.
func (wm *PapyrWM) unmapWorkspace(ws *Workspace) {
	if wm.xDead.Load() || wm.X == nil {
		return
	}
	for _, w := range ws.Windows {
		if f, ok := wm.Frames[w]; ok {
			wm.setFrameMapped(f, false)
		} else {
			if wm.suppressUnmap == nil {
				wm.suppressUnmap = make(map[xproto.Window]int)
			}
			wm.suppressUnmap[w]++
			xproto.UnmapWindow(wm.X.Conn(), w)
		}
	}
}

// mapUnframedWorkspace remaps unframed windows on ws when switching to it
// (framed windows are mapped via applyPlacements -> setFrameMapped).
func (wm *PapyrWM) mapUnframedWorkspace(ws *Workspace) {
	if wm.xDead.Load() || wm.X == nil {
		return
	}
	for _, w := range ws.Windows {
		if _, ok := wm.Frames[w]; !ok {
			if ws.FullscreenWin == 0 || w == ws.FullscreenWin {
				xproto.MapWindow(wm.X.Conn(), w)
			}
		}
	}
}

// SwitchWorkspace switches the active workspace to targetIdx (0-based).
func (wm *PapyrWM) SwitchWorkspace(targetIdx int) bool {
	if !wm.workspacesEnabled() {
		return false
	}
	wm.activeWS()
	if targetIdx < 0 || targetIdx >= len(wm.Workspaces) || targetIdx == wm.ActiveWS {
		return false
	}
	wm.debugf("SwitchWorkspace: %d -> %d", wm.ActiveWS, targetIdx)
	wm.cancelFramePress()
	wm.IsDragging = false
	wm.invalidateAnimation()

	oldWSIdx := wm.ActiveWS
	oldWS := wm.Workspaces[oldWSIdx]
	wm.hideWorkspaceDialogs(oldWSIdx, 0)
	wm.unmapWorkspace(oldWS)

	wm.ActiveWS = targetIdx
	wm.Workspace = wm.Workspaces[targetIdx]
	wm.lastFocusedWindow = 0

	wm.mapUnframedWorkspace(wm.Workspace)
	wm.setCurrentDesktopHint()
	wm.Relayout()
	wm.showWorkspaceDialogs(targetIdx)
	if wm.plugins != nil {
		wm.plugins.emitWorkspaceChange(wm, oldWSIdx, targetIdx)
	}
	return true
}

// MoveFocusedToWorkspace moves the currently focused window to targetIdx (0-based).
func (wm *PapyrWM) MoveFocusedToWorkspace(targetIdx int) bool {
	if !wm.workspacesEnabled() {
		return false
	}
	ws := wm.activeWS()
	if targetIdx < 0 || targetIdx >= len(wm.Workspaces) || targetIdx == wm.ActiveWS {
		return false
	}
	if len(ws.Windows) == 0 || ws.FocusIdx < 0 || ws.FocusIdx >= len(ws.Windows) {
		return false
	}

	win := ws.Windows[ws.FocusIdx]
	ratioIdx := ws.RatioIdx(ws.FocusIdx)
	if win == ws.FullscreenWin {
		if wm.X != nil {
			wm.setFullscreen(win, false)
		} else {
			ws.FullscreenWin = 0
		}
	}

	wm.debugf("MoveFocusedToWorkspace: 0x%x ws %d -> %d", win, wm.ActiveWS, targetIdx)
	wm.cancelFramePress()
	wm.IsDragging = false
	wm.invalidateAnimation()

	ws.Remove(win)
	if wm.X != nil && !wm.xDead.Load() {
		if f, ok := wm.Frames[win]; ok {
			wm.setFrameMapped(f, false)
		} else {
			if wm.suppressUnmap == nil {
				wm.suppressUnmap = make(map[xproto.Window]int)
			}
			wm.suppressUnmap[win]++
			xproto.UnmapWindow(wm.X.Conn(), win)
		}
	}

	dst := wm.Workspaces[targetIdx]
	if dst.FullscreenWin != 0 {
		if wm.X != nil && !wm.xDead.Load() {
			_ = ewmh.WmStateSet(wm.X, dst.FullscreenWin, nil)
		}
		dst.FullscreenWin = 0
	}
	dst.Insert(win, len(dst.Windows), ratioIdx)
	dst.FocusIdx = len(dst.Windows) - 1
	dst.AttachCamera()
	wm.setWindowDesktop(win, targetIdx)
	wm.moveParentDialogs(win, targetIdx)

	wm.lastFocusedWindow = 0
	wm.Relayout()
	return true
}

// SwitchWorkspaceRelative switches active workspace by delta (-1 up, +1 down).
func (wm *PapyrWM) SwitchWorkspaceRelative(delta int) bool {
	return wm.SwitchWorkspace(wm.ActiveWS + delta)
}

// MoveFocusedToWorkspaceRelative moves the focused window by delta (-1 up, +1 down).
func (wm *PapyrWM) MoveFocusedToWorkspaceRelative(delta int) bool {
	return wm.MoveFocusedToWorkspace(wm.ActiveWS + delta)
}

// readCardinalProp reads a single 32-bit CARDINAL property from win.
func (wm *PapyrWM) readCardinalProp(win xproto.Window, atom xproto.Atom) (int, bool) {
	if wm.xDead.Load() || wm.X == nil || atom == 0 {
		return 0, false
	}
	reply, err := xproto.GetProperty(wm.X.Conn(), false, win, atom, xproto.AtomCardinal, 0, 1).Reply()
	if err != nil || reply == nil || reply.Format != 32 || len(reply.Value) < 4 {
		return 0, false
	}
	return int(binary.LittleEndian.Uint32(reply.Value[:4])), true
}

// restoreCurrentDesktopFromRoot reads root _NET_CURRENT_DESKTOP before initEWMH
// so an in-place restart preserves the active workspace.
func (wm *PapyrWM) restoreCurrentDesktopFromRoot() {
	wm.activeWS()
	if wm.xDead.Load() || wm.X == nil {
		return
	}
	if wsIdx, ok := wm.readCardinalProp(wm.X.RootWin(), wm.netCurrentDesktopAtom); ok &&
		wsIdx >= 0 && wsIdx < len(wm.Workspaces) {
		wm.ActiveWS = wsIdx
		wm.Workspace = wm.Workspaces[wsIdx]
	}
}

// resizeWorkspaces adjusts the workspace slice to count workspaces. If shrunk,
// windows on removed workspaces are migrated to the last remaining workspace.
func (wm *PapyrWM) resizeWorkspaces(count int) {
	wm.activeWS()
	if count < minWorkspaceCount {
		count = minWorkspaceCount
	}
	if count > maxWorkspaceCount {
		count = maxWorkspaceCount
	}
	if count == len(wm.Workspaces) {
		return
	}
	if count > len(wm.Workspaces) {
		for len(wm.Workspaces) < count {
			wm.Workspaces = append(wm.Workspaces, newWorkspace())
		}
	} else {
		last := count - 1
		activeMoved := wm.ActiveWS >= count
		for i := count; i < len(wm.Workspaces); i++ {
			if fsWin := wm.Workspaces[i].FullscreenWin; fsWin != 0 {
				if wm.X != nil && !wm.xDead.Load() {
					_ = ewmh.WmStateSet(wm.X, fsWin, nil)
				}
				wm.Workspaces[i].FullscreenWin = 0
			}
			for idx, win := range wm.Workspaces[i].Windows {
				ratioIdx := wm.Workspaces[i].RatioIdx(idx)
				wm.Workspaces[last].Insert(win, len(wm.Workspaces[last].Windows), ratioIdx)
				wm.setWindowDesktop(win, last)
			}
		}
		wm.Workspaces = wm.Workspaces[:count]
		for _, dlg := range wm.dialogs {
			if dlg.Workspace >= count {
				dlg.Workspace = last
			}
		}
		if activeMoved {
			wm.ActiveWS = last
			wm.Workspace = wm.Workspaces[last]
			wm.lastFocusedWindow = 0
			wm.mapUnframedWorkspace(wm.Workspace)
			wm.showWorkspaceDialogs(last)
		} else if wm.ActiveWS == last {
			wm.mapUnframedWorkspace(wm.Workspace)
			wm.showWorkspaceDialogs(last)
		}
	}
	wm.setNumberOfDesktopsHint()
	wm.setCurrentDesktopHint()
}

func (wm *PapyrWM) setWindowDesktop(win xproto.Window, wsIdx int) {
	if wm.xDead.Load() || wm.X == nil || wm.netWMDesktopAtom == 0 {
		return
	}
	var data [4]byte
	binary.LittleEndian.PutUint32(data[:], uint32(wsIdx))
	_ = xproto.ChangeProperty(wm.X.Conn(), xproto.PropModeReplace, win,
		wm.netWMDesktopAtom, xproto.AtomCardinal, 32, 1, data[:])
}

func (wm *PapyrWM) setNumberOfDesktopsHint() {
	if wm.xDead.Load() || wm.X == nil || wm.netNumberOfDesktopsAtom == 0 {
		return
	}
	var data [4]byte
	binary.LittleEndian.PutUint32(data[:], uint32(len(wm.Workspaces)))
	_ = xproto.ChangeProperty(wm.X.Conn(), xproto.PropModeReplace, wm.X.RootWin(),
		wm.netNumberOfDesktopsAtom, xproto.AtomCardinal, 32, 1, data[:])
}

func (wm *PapyrWM) setCurrentDesktopHint() {
	if wm.xDead.Load() || wm.X == nil || wm.netCurrentDesktopAtom == 0 {
		return
	}
	var data [4]byte
	binary.LittleEndian.PutUint32(data[:], uint32(wm.ActiveWS))
	_ = xproto.ChangeProperty(wm.X.Conn(), xproto.PropModeReplace, wm.X.RootWin(),
		wm.netCurrentDesktopAtom, xproto.AtomCardinal, 32, 1, data[:])
}
