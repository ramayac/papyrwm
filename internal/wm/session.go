package wm

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/ewmh"
	"github.com/jezek/xgbutil/icccm"
)

// ---------------------------------------------------------------------------
// Session types
// ---------------------------------------------------------------------------

// SavedWindow represents a single window entry in the session file.
type SavedWindow struct {
	Class         string   `json:"class"`
	Exec          string   `json:"exec"`
	Args          []string `json:"args,omitempty"`
	Index         int      `json:"index"`
	WidthRatioIdx *int     `json:"width_ratio_idx,omitempty"`
	workspace     int      // target 0-based workspace during restore (not serialized)
}

// SavedWorkspace represents one workspace's saved ribbon state in v2 sessions.
type SavedWorkspace struct {
	Index      int           `json:"index"`
	FocusedIdx int           `json:"focused_idx"`
	Windows    []SavedWindow `json:"windows"`
}

// SessionState holds the full saved multi-workspace state (v2) while remaining
// backwards-compatible with legacy v1 single-workspace files.
type SessionState struct {
	Version         int              `json:"version,omitempty"`
	ActiveWorkspace int              `json:"active_workspace,omitempty"`
	Workspaces      []SavedWorkspace `json:"workspaces,omitempty"`

	// Legacy v1 fields (read when Version == 0 and len(Workspaces) == 0).
	FocusedIdx int           `json:"focused_idx,omitempty"`
	Windows    []SavedWindow `json:"windows,omitempty"`
}

type normalizedSession struct {
	ActiveWorkspace int
	FocusByWS       map[int]int
	Pending         []SavedWindow
}

// normalizeSession upgrades legacy v1 sessions, clamps workspace indices to
// [0, wsCount-1], validates width_ratio_idx against ratiosLen, and returns the
// flattened restore queue tagged with each window's target workspace.
func normalizeSession(s SessionState, wsCount, ratiosLen int) normalizedSession {
	if wsCount < minWorkspaceCount {
		wsCount = minWorkspaceCount
	}
	workspaces := s.Workspaces
	activeWS := s.ActiveWorkspace
	if len(workspaces) == 0 && len(s.Windows) > 0 {
		workspaces = []SavedWorkspace{{
			Index:      0,
			FocusedIdx: s.FocusedIdx,
			Windows:    s.Windows,
		}}
		activeWS = 0
	}
	if activeWS < 0 {
		activeWS = 0
	}
	if activeWS >= wsCount {
		activeWS = wsCount - 1
	}

	norm := normalizedSession{
		ActiveWorkspace: activeWS,
		FocusByWS:       make(map[int]int),
	}
	// Track next synthetic order per clamped workspace so collapsed workspaces
	// keep deterministic, non-colliding ribbon indices.
	nextOrderByWS := make(map[int]int)
	for _, sw := range workspaces {
		if len(sw.Windows) == 0 {
			continue
		}
		targetWS := sw.Index
		if targetWS < 0 {
			targetWS = 0
		}
		if targetWS >= wsCount {
			targetWS = wsCount - 1
		}
		// Only record focus for the first workspace mapped onto targetWS so a
		// collapsed overflow workspace does not overwrite targetWS's own focus.
		if _, exists := norm.FocusByWS[targetWS]; !exists {
			norm.FocusByWS[targetWS] = sw.FocusedIdx
		}
		baseOrder := nextOrderByWS[targetWS]
		for i, win := range sw.Windows {
			w := win
			w.workspace = targetWS
			if w.Index < 0 {
				w.Index = i
			}
			w.Index += baseOrder
			if w.WidthRatioIdx != nil {
				idx := *w.WidthRatioIdx
				if idx < 0 || idx >= ratiosLen {
					w.WidthRatioIdx = nil
				} else {
					v := idx
					w.WidthRatioIdx = &v
				}
			}
			norm.Pending = append(norm.Pending, w)
			if w.Index+1 > nextOrderByWS[targetWS] {
				nextOrderByWS[targetWS] = w.Index + 1
			}
		}
	}
	return norm
}

// ---------------------------------------------------------------------------
// Session persistence
// ---------------------------------------------------------------------------

// SaveSession writes all workspaces' state (v2) to session.json atomically.
func (wm *PapyrWM) SaveSession() error {
	wm.activeWS()
	wm.debugf("SaveSession: %d workspaces (active=%d)", len(wm.Workspaces), wm.ActiveWS)
	session := SessionState{
		Version:         2,
		ActiveWorkspace: wm.ActiveWS,
		FocusedIdx:      wm.FocusIdx,
		Workspaces:      make([]SavedWorkspace, 0, len(wm.Workspaces)),
	}
	for wsIdx, ws := range wm.Workspaces {
		if len(ws.Windows) == 0 || wm.X == nil {
			continue
		}
		savedWins := make([]SavedWindow, 0, len(ws.Windows))
		for i, winID := range ws.Windows {
			wmClass, err := icccm.WmClassGet(wm.X, winID)
			if err == nil && wmClass != nil {
				execCmd, execArgs := resolveExecArgs(wm.X, winID, wmClass.Class)
				ratioIdx := ws.RatioIdx(i)
				savedWins = append(savedWins, SavedWindow{
					Class:         wmClass.Class,
					Exec:          execCmd,
					Args:          execArgs,
					Index:         i,
					WidthRatioIdx: &ratioIdx,
				})
			}
		}
		if len(savedWins) > 0 {
			session.Workspaces = append(session.Workspaces, SavedWorkspace{
				Index:      wsIdx,
				FocusedIdx: ws.FocusIdx,
				Windows:    savedWins,
			})
		}
	}
	data, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		return err
	}
	sessionPath := filepath.Join(configDir(), "session.json")
	if err := writeFileAtomic(sessionPath, data, 0600); err != nil {
		return err
	}
	wm.debugf("SaveSession: wrote %s (%d bytes, %d workspaces)", sessionPath, len(data), len(session.Workspaces))
	log.Printf("Session saved → %s", sessionPath)
	return nil
}

// joinCommandLine encodes argv into a shell-like string that splitCommandLine
// decodes losslessly (handling whitespace, quotes, and backslashes).
func joinCommandLine(args []string) string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if a == "" {
			out = append(out, "''")
			continue
		}
		if !strings.ContainsAny(a, " \t'\"\\") {
			out = append(out, a)
			continue
		}
		var b strings.Builder
		b.WriteByte('\'')
		for _, r := range a {
			switch r {
			case '\'':
				b.WriteString(`'\''`)
			case '\\':
				b.WriteString(`\\`)
			default:
				b.WriteRune(r)
			}
		}
		b.WriteByte('\'')
		out = append(out, b.String())
	}
	return strings.Join(out, " ")
}

// resolveExecArgs attempts to determine the command line and exact argv for a window.
// Tries _NET_WM_PID -> /proc/PID/cmdline -> /proc/PID/comm, falling back to WM_CLASS lowercased.
func resolveExecArgs(X *xgbutil.XUtil, winID xproto.Window, class string) (string, []string) {
	pid, err := ewmh.WmPidGet(X, winID)
	if err == nil && pid > 0 {
		cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if err == nil && len(cmdline) > 0 {
			parts := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
			args := make([]string, 0, len(parts))
			for _, p := range parts {
				if p != "" {
					args = append(args, p)
				}
			}
			if len(args) > 0 {
				return joinCommandLine(args), args
			}
		}
		comm, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
		if err == nil {
			name := strings.TrimSpace(string(comm))
			if name != "" {
				return name, []string{name}
			}
		}
	}
	fallback := strings.ToLower(class)
	return fallback, nil
}

// LoadSession reads session.json (v1 or v2) and re-launches saved applications
// across all workspaces, switching immediately to the saved active workspace.
func (wm *PapyrWM) LoadSession() {
	wm.activeWS()
	data, err := os.ReadFile(filepath.Join(configDir(), "session.json"))
	if err != nil {
		wm.debugf("LoadSession: no saved session found — starting fresh")
		log.Println("No saved session found. Starting fresh.")
		return
	}
	var session SessionState
	if err := json.Unmarshal(data, &session); err != nil {
		wm.debugf("LoadSession: parse error: %v", err)
		log.Printf("Failed to parse session file: %v", err)
		return
	}
	norm := normalizeSession(session, len(wm.Workspaces), len(wm.widthRatios()))
	if len(norm.Pending) == 0 {
		wm.debugf("LoadSession: empty session (0 windows)")
		return
	}
	wm.debugf("LoadSession: restoring %d windows (activeWS=%d)", len(norm.Pending), norm.ActiveWorkspace)
	log.Printf("Restoring session with %d windows...", len(norm.Pending))

	wm.ActiveWS = norm.ActiveWorkspace
	wm.Workspace = wm.Workspaces[wm.ActiveWS]
	wm.setCurrentDesktopHint()

	wm.pendingRestoredWindows = norm.Pending
	wm.restoreOrderByWin = make(map[xproto.Window]int)
	wm.restoreFocusByWS = norm.FocusByWS
	wm.restoreFocusAppliedByWS = make(map[int]bool)

	for _, win := range norm.Pending {
		if len(win.Args) > 0 {
			wm.debugf("LoadSession: spawning args=%v for ws %d", win.Args, win.workspace)
			if err := wm.Exec.Exec(win.Args[0], win.Args[1:]...); err != nil {
				wm.debugf("LoadSession: FAILED %v: %v", win.Args, err)
				log.Printf("Failed to restore app %v: %v", win.Args, err)
			}
			continue
		}
		if win.Exec == "" {
			continue
		}
		wm.debugf("LoadSession: spawning '%s' for ws %d", win.Exec, win.workspace)
		if err := wm.launch(win.Exec); err != nil {
			wm.debugf("LoadSession: FAILED '%s': %v", win.Exec, err)
			log.Printf("Failed to restore app '%s': %v", win.Exec, err)
		}
	}
}
