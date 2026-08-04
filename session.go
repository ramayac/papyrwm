package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/jezek/xgbutil/icccm"
)

// ---------------------------------------------------------------------------
// Session types
// ---------------------------------------------------------------------------

// SavedWindow represents a single window entry in the session file.
type SavedWindow struct {
	Class         string `json:"class"`
	Exec          string `json:"exec"`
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
func (wm *PapyrWM) SaveSession() {
	wm.debugf("SaveSession: %d windows, focusIdx=%d", len(wm.Windows), wm.FocusIdx)
	session := SessionState{
		FocusedIdx: wm.FocusIdx,
		Windows:    make([]SavedWindow, 0, len(wm.Windows)),
	}
	for i, winID := range wm.Windows {
		if wm.X != nil {
			wmClass, err := icccm.WmClassGet(wm.X, winID)
			if err == nil && wmClass != nil {
				ratioIdx := wm.windowRatioIdx(i)
				session.Windows = append(session.Windows, SavedWindow{
					Class:         wmClass.Class,
					Exec:          strings.ToLower(wmClass.Class),
					WidthRatioIdx: &ratioIdx,
				})
			}
		}
	}
	data, _ := json.MarshalIndent(session, "", "  ")
	sessionPath := filepath.Join(configDir(), "session.json")
	_ = os.WriteFile(sessionPath, data, 0600)
	wm.debugf("SaveSession: wrote %s (%d bytes)", sessionPath, len(data))
	log.Printf("Session saved → %s", sessionPath)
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

	for _, win := range session.Windows {
		if win.Exec == "" {
			continue
		}
		wm.debugf("LoadSession: spawning '%s'", win.Exec)
		if err := wm.spawn(win.Exec); err != nil {
			wm.debugf("LoadSession: FAILED '%s': %v", win.Exec, err)
			log.Printf("Failed to restore app '%s': %v", win.Exec, err)
		}
	}
	wm.FocusIdx = session.FocusedIdx
}
