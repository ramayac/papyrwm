package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strconv"
)

// ---------------------------------------------------------------------------
// Config types
// ---------------------------------------------------------------------------

// ConfigColors holds the hex colour strings read from config.json.
type ConfigColors struct {
	Background     string `json:"background"`
	BorderActive   string `json:"border_active"`
	BorderInactive string `json:"border_inactive"`
}

// ConfigKeys holds the keybinding strings.
type ConfigKeys struct {
	Terminal     string `json:"terminal"`
	Runner       string `json:"runner"`
	FocusLeft    string `json:"focus_left"`
	FocusRight   string `json:"focus_right"`
	CycleWidth   string `json:"cycle_width"`
	ToggleWider  string `json:"toggle_wider"` // deprecated alias for cycle_width
	SaveSession  string `json:"save_session"`
	Quit         string `json:"quit"`
	ClearSession string `json:"clear_session"`
	CloseWindow  string `json:"close_window"`
}

// Config is the top-level configuration loaded from config.json.
type Config struct {
	Gap         int          `json:"gap"`
	BorderWidth int          `json:"border_width"`
	Colors      ConfigColors `json:"colors"`
	Keys        ConfigKeys   `json:"keys"`
	Terminals   []string     `json:"terminals"`
}

// DefaultConfig returns a sensible built-in configuration.
func DefaultConfig() Config {
	return Config{
		Gap:         16,
		BorderWidth: 3,
		Colors: ConfigColors{
			Background:     "000000",
			BorderActive:   "FFD700",
			BorderInactive: "996515",
		},
		Keys: ConfigKeys{
			Terminal:     "Mod4-Return",
			Runner:       "Mod4-d",
			FocusLeft:    "Mod4-h",
			FocusRight:   "Mod4-l",
			CycleWidth:   "Mod4-w",
			ToggleWider:  "Mod4-f",
			SaveSession:  "Mod4-Shift-s",
			Quit:         "Mod4-Shift-q",
			ClearSession: "Mod4-Shift-Delete",
			CloseWindow:  "Mod4-Shift-c",
		},
		Terminals: []string{"konsole", "st", "alacritty", "xterm"},
	}
}

// ---------------------------------------------------------------------------
// Config loading
// ---------------------------------------------------------------------------

// configDir returns ~/.config/papyrwm, creating it if needed.
func configDir() string {
	home, _ := os.UserHomeDir()
	d := filepath.Join(home, ".config", "papyrwm")
	_ = os.MkdirAll(d, 0755)
	return d
}

// loadConfig reads config.json from the config directory, falling back to
// DefaultConfig if the file is missing or invalid.
func loadConfig() Config {
	cfg := DefaultConfig()
	data, err := os.ReadFile(filepath.Join(configDir(), "config.json"))
	if err != nil {
		log.Println("No config.json found — using defaults.")
		return cfg
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		log.Printf("Invalid config.json: %v — using defaults.", err)
		return DefaultConfig()
	}
	log.Println("Loaded config.json")
	return cfg
}

// parseHexColour converts a hex string like "1a1a2e" or "00AFFF" to a uint32.
func parseHexColour(s string) (uint32, error) {
	v, err := strconv.ParseUint(s, 16, 32)
	return uint32(v), err
}
