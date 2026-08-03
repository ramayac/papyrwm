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
	Class string `json:"class"`
	Exec  string `json:"exec"`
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
	session := SessionState{
		FocusedIdx: wm.FocusIdx,
		Windows:    make([]SavedWindow, 0, len(wm.Windows)),
	}
	for _, winID := range wm.Windows {
		wmClass, err := icccm.WmClassGet(wm.X, winID)
		if err == nil && wmClass != nil {
			session.Windows = append(session.Windows, SavedWindow{
				Class: wmClass.Class,
				Exec:  strings.ToLower(wmClass.Class),
			})
		}
	}
	data, _ := json.MarshalIndent(session, "", "  ")
	sessionPath := filepath.Join(configDir(), "session.json")
	_ = os.WriteFile(sessionPath, data, 0644)
	log.Printf("Session saved → %s", sessionPath)
}

// LoadSession reads session.json and re-launches saved applications.
func (wm *PapyrWM) LoadSession() {
	data, err := os.ReadFile(filepath.Join(configDir(), "session.json"))
	if err != nil {
		log.Println("No saved session found. Starting fresh.")
		return
	}
	var session SessionState
	if err := json.Unmarshal(data, &session); err != nil {
		log.Printf("Failed to parse session file: %v", err)
		return
	}
	if len(session.Windows) == 0 {
		return
	}
	log.Printf("Restoring session with %d windows...", len(session.Windows))
	for _, win := range session.Windows {
		if win.Exec == "" {
			continue
		}
		if err := spawn(win.Exec); err != nil {
			log.Printf("Failed to restore app '%s': %v", win.Exec, err)
		}
	}
	wm.FocusIdx = session.FocusedIdx
}
