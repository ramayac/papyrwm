package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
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
	Class         string `json:"class"`
	Exec          string `json:"exec"`
	Index         int    `json:"index"`
	WidthRatioIdx *int   `json:"width_ratio_idx,omitempty"`
}

// SessionState holds the full saved workspace state.
type SessionState struct {
	FocusedIdx int           `json:"focused_idx"`
	Windows    []SavedWindow `json:"windows"`
}

// ---------------------------------------------------------------------------
// Session persistence
// ---------------------------------------------------------------------------

// SaveSession writes the current workspace state to session.json.
func (wm *PapyrWM) SaveSession() error {
	wm.debugf("SaveSession: %d windows, focusIdx=%d", len(wm.Windows), wm.FocusIdx)
	session := SessionState{
		FocusedIdx: wm.FocusIdx,
		Windows:    make([]SavedWindow, 0, len(wm.Windows)),
	}
	for i, winID := range wm.Windows {
		if wm.X != nil {
			wmClass, err := icccm.WmClassGet(wm.X, winID)
			if err == nil && wmClass != nil {
				execCmd := resolveExec(wm.X, winID, wmClass.Class)
				ratioIdx := wm.windowRatioIdx(i)
				session.Windows = append(session.Windows, SavedWindow{
					Class:         wmClass.Class,
					Exec:          execCmd,
					Index:         i,
					WidthRatioIdx: &ratioIdx,
				})
			}
		}
	}
	data, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		return err
	}
	sessionPath := filepath.Join(configDir(), "session.json")
	tmp := sessionPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, sessionPath); err != nil {
		return err
	}
	wm.debugf("SaveSession: wrote %s (%d bytes)", sessionPath, len(data))
	log.Printf("Session saved → %s", sessionPath)
	return nil
}

// resolveExec attempts to determine the binary name for a window.
// Tries _NET_WM_PID → /proc/PID/cmdline → /proc/PID/comm, falling back to WM_CLASS lowercased.
func resolveExec(X *xgbutil.XUtil, winID xproto.Window, class string) string {
	pid, err := ewmh.WmPidGet(X, winID)
	if err == nil && pid > 0 {
		cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if err == nil && len(cmdline) > 0 {
			parts := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
			args := make([]string, 0, len(parts))
			for _, p := range parts {
				if p == "" {
					continue
				}
				if strings.ContainsAny(p, " \t") {
					args = append(args, strconv.Quote(p))
				} else {
					args = append(args, p)
				}
			}
			if len(args) > 0 {
				return strings.Join(args, " ")
			}
		}
		comm, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
		if err == nil {
			name := strings.TrimSpace(string(comm))
			if name != "" {
				return name
			}
		}
	}
	return strings.ToLower(class)
}

// LoadSession reads session.json and re-launches saved applications.
func (wm *PapyrWM) LoadSession() {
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
	if len(session.Windows) == 0 {
		wm.debugf("LoadSession: empty session (0 windows)")
		return
	}
	wm.debugf("LoadSession: restoring %d windows (focusedIdx=%d)", len(session.Windows), session.FocusedIdx)
	log.Printf("Restoring session with %d windows...", len(session.Windows))

	wm.pendingRestoredWindows = make([]SavedWindow, len(session.Windows))
	copy(wm.pendingRestoredWindows, session.Windows)
	wm.restoreOrderByWin = make(map[xproto.Window]int)
	for i := range wm.pendingRestoredWindows {
		if wm.pendingRestoredWindows[i].Index < 0 {
			wm.pendingRestoredWindows[i].Index = i
		}
	}
	ratiosLen := len(wm.widthRatios())
	for i := range wm.pendingRestoredWindows {
		if wm.pendingRestoredWindows[i].WidthRatioIdx == nil {
			continue
		}
		idx := *wm.pendingRestoredWindows[i].WidthRatioIdx
		if idx < 0 || idx >= ratiosLen {
			wm.debugf("LoadSession: dropping invalid width_ratio_idx=%d for class=%s", idx, wm.pendingRestoredWindows[i].Class)
			wm.pendingRestoredWindows[i].WidthRatioIdx = nil
		}
	}

	for _, win := range session.Windows {
		if win.Exec == "" {
			continue
		}
		wm.debugf("LoadSession: spawning '%s'", win.Exec)
		if err := wm.launch(win.Exec); err != nil {
			wm.debugf("LoadSession: FAILED '%s': %v", win.Exec, err)
			log.Printf("Failed to restore app '%s': %v", win.Exec, err)
		}
	}
	wm.FocusIdx = session.FocusedIdx
	wm.restoreFocusIdx = session.FocusedIdx
	wm.restoreFocusApplied = false
}
