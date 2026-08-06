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
	WidthRatios []float64    `json:"width_ratios"`
	Colors      ConfigColors `json:"colors"`
	Keys        ConfigKeys   `json:"keys"`
	Terminals   []string     `json:"terminals"`
}

// DefaultConfig returns a sensible built-in configuration.
func DefaultConfig() Config {
	return Config{
		Gap:         16,
		BorderWidth: 3,
		WidthRatios: []float64{0.25, 0.333, 0.50, 0.75},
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

// configDir returns ~/.config/papyrwm, creating it with user-only permissions (0700) if needed.
func configDir() string {
	home, _ := os.UserHomeDir()
	d := filepath.Join(home, ".config", "papyrwm")
	_ = os.MkdirAll(d, 0700)
	return d
}

// loadConfig reads config.json from the config directory, creating a default
// config.json with user-only permissions (0600) if missing, or falling back to DefaultConfig if invalid.
func loadConfig() Config {
	cfg := DefaultConfig()
	configPath := filepath.Join(configDir(), "config.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		log.Println("No config.json found — creating default configuration.")
		if defaultData, err := json.MarshalIndent(cfg, "", "  "); err == nil {
			_ = os.WriteFile(configPath, defaultData, 0600)
		}
		return cfg
	}

	if err := json.Unmarshal(data, &cfg); err != nil {
		log.Printf("Invalid config.json: %v — using defaults.", err)
		return DefaultConfig()
	}
	if len(cfg.WidthRatios) == 0 {
		cfg.WidthRatios = []float64{0.25, 0.333, 0.50, 0.75}
	}
	log.Println("Loaded config.json")
	return cfg
}

// parseHexColour converts a hex string like "1a1a2e" or "00AFFF" to a uint32.
// The high byte is set to 0xFF (fully opaque) so colours display correctly
// on both 24-bit and 32-bit (ARGB) visuals.
func parseHexColour(s string) (uint32, error) {
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, err
	}
	return 0xFF000000 | uint32(v), nil
}
