package wm

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
	SaveSession  string `json:"save_session"`
	Quit         string `json:"quit"`
	ClearSession string `json:"clear_session"`
	CloseWindow  string `json:"close_window"`
}

// ConfigMouse holds the mouse binding strings.
type ConfigMouse struct {
	ScrollRight  string `json:"scroll_right"`   // default: "Mod4-5"
	ScrollLeft   string `json:"scroll_left"`    // default: "Mod4-4"
	DragReorder  string `json:"drag_reorder"`   // default: "Mod4-1"
	ClickToFocus string `json:"click_to_focus"` // default: "1"
}

// Config is the top-level configuration loaded from config.json.
type Config struct {
	Appearance          ConfigAppearance `json:"appearance"`
	Gap                 int              `json:"gap"`
	BorderWidth         int              `json:"border_width"`
	WidthRatios         []float64        `json:"width_ratios"`
	AnimationDurationMs int              `json:"animation_duration_ms"`
	Colors              ConfigColors     `json:"colors"`
	Keys                ConfigKeys       `json:"keys"`
	Mouse               ConfigMouse      `json:"mouse"`
	Terminals           []string         `json:"terminals"`
	Runners             []string         `json:"runners"`
}

var (
	defaultTerminals = []string{"konsole", "st", "alacritty", "xterm"}
	defaultRunners   = []string{"dmenu_run", "rofi -show run", "wofi --show drun"}
)

// DefaultConfig returns a sensible built-in configuration.
func DefaultConfig() Config {
	return Config{
		Appearance:          ConfigAppearance{Theme: "win31"},
		Gap:                 16,
		BorderWidth:         3,
		WidthRatios:         append([]float64(nil), defaultWidthRatios...),
		AnimationDurationMs: 180,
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
			SaveSession:  "Mod4-Shift-s",
			Quit:         "Mod4-Shift-q",
			ClearSession: "Mod4-Shift-Delete",
			CloseWindow:  "Mod4-Shift-c",
		},
		Mouse: ConfigMouse{
			ScrollRight:  "Mod4-5",
			ScrollLeft:   "Mod4-4",
			DragReorder:  "Mod4-1",
			ClickToFocus: "1",
		},
		Terminals: append([]string(nil), defaultTerminals...),
		Runners:   append([]string(nil), defaultRunners...),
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

func configPath() string {
	if p := os.Getenv("PAPYRWM_CONFIG_PATH"); p != "" {
		return p
	}
	return filepath.Join(configDir(), "config.json")
}

// loadConfig reads config.json from the config directory, creating a default
// config.json with user-only permissions (0600) if missing, or falling back to DefaultConfig if invalid.
func loadConfig() Config {
	cfg := DefaultConfig()
	cfgPath := configPath()
	_ = os.MkdirAll(filepath.Dir(cfgPath), 0700)
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		log.Println("No config.json found — creating default configuration.")
		if defaultData, err := json.MarshalIndent(cfg, "", "  "); err == nil {
			_ = os.WriteFile(cfgPath, defaultData, 0600)
		}
		return cfg
	}

	parsed, err := parseConfig(data)
	if err != nil {
		log.Printf("Invalid config.json: %v — using defaults.", err)
		return DefaultConfig()
	}
	cfg = parsed
	log.Println("Loaded config.json")
	return cfg
}

func reloadConfig() (Config, error) {
	cfgPath := configPath()
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return Config{}, err
	}
	return parseConfig(data)
}

func parseConfig(data []byte) (Config, error) {
	cfg := DefaultConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}
	fillConfigDefaults(&cfg)
	if _, err := resolveTheme(cfg); err != nil {
		return Config{}, err
	}
	if err := validateWidthRatios(cfg.WidthRatios); err != nil {
		return Config{}, err
	}
	if cfg.AnimationDurationMs < 0 {
		cfg.AnimationDurationMs = 0
	}
	if cfg.AnimationDurationMs > 5000 {
		cfg.AnimationDurationMs = 5000
	}
	if _, err := parseHexColour(cfg.Colors.Background); err != nil {
		return Config{}, fmt.Errorf("invalid config colours.background: %q", cfg.Colors.Background)
	}
	if _, err := parseHexColour(cfg.Colors.BorderActive); err != nil {
		return Config{}, fmt.Errorf("invalid config colours.border_active: %q", cfg.Colors.BorderActive)
	}
	if _, err := parseHexColour(cfg.Colors.BorderInactive); err != nil {
		return Config{}, fmt.Errorf("invalid config colours.border_inactive: %q", cfg.Colors.BorderInactive)
	}
	return cfg, nil
}

func fillConfigDefaults(cfg *Config) {
	if len(cfg.WidthRatios) == 0 {
		cfg.WidthRatios = append([]float64(nil), defaultWidthRatios...)
	}
	if cfg.Mouse.ScrollRight == "" {
		cfg.Mouse.ScrollRight = "Mod4-5"
	}
	if cfg.Mouse.ScrollLeft == "" {
		cfg.Mouse.ScrollLeft = "Mod4-4"
	}
	if cfg.Mouse.DragReorder == "" {
		cfg.Mouse.DragReorder = "Mod4-1"
	}
	if cfg.Mouse.ClickToFocus == "" {
		cfg.Mouse.ClickToFocus = "1"
	}
	if len(cfg.Runners) == 0 {
		cfg.Runners = append([]string(nil), defaultRunners...)
	}
	if len(cfg.Terminals) == 0 {
		cfg.Terminals = append([]string(nil), defaultTerminals...)
	}
}

func validateWidthRatios(ratios []float64) error {
	for i, r := range ratios {
		if r <= 0.0 || r > 1.0 {
			return fmt.Errorf("invalid width_ratios[%d]=%.2f — must be in (0.0, 1.0]", i, r)
		}
	}
	return nil
}

// parseHexColour converts a hex string like "1a1a2e", "00AFFF", or "#00AFFF" to a uint32.
// The high byte is set to 0xFF (fully opaque) so colours display correctly
// on both 24-bit and 32-bit (ARGB) visuals.
func parseHexColour(s string) (uint32, error) {
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return 0, fmt.Errorf("expected 6 hex digits, got %d", len(s))
	}
	v, err := strconv.ParseUint(s, 16, 24)
	if err != nil {
		return 0, err
	}
	return 0xFF000000 | uint32(v), nil
}
