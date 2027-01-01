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

// ConfigColors is the deprecated top-level "colors" block. Colours now live in
// theme files (theme/<name>.json); non-empty values here still override them.
type ConfigColors struct {
	Background     string `json:"background,omitempty"`
	BorderActive   string `json:"border_active,omitempty"`
	BorderInactive string `json:"border_inactive,omitempty"`
}

// ConfigKeys holds the keybinding strings.
type ConfigKeys struct {
	Terminal          string `json:"terminal"`
	Runner            string `json:"runner"`
	Plugins           string `json:"plugins"`
	ThemePicker       string `json:"theme_picker"`
	WindowOverview    string `json:"window_overview"`
	Minimap           string `json:"minimap"`
	Screenshot        string `json:"screenshot"`
	ScreenshotWindow  string `json:"screenshot_window"`
	DebugSnapshot     string `json:"debug_snapshot"`
	SpawnTestWindow   string `json:"spawn_test_window"`
	UITestWindow      string `json:"ui_test_window"`
	FocusLeft         string `json:"focus_left"`
	FocusRight        string `json:"focus_right"`
	PanLeft           string `json:"pan_left,omitempty"`
	PanRight          string `json:"pan_right,omitempty"`
	PanHome           string `json:"pan_home,omitempty"`
	PanEnd            string `json:"pan_end,omitempty"`
	WorkspacePrev     string `json:"workspace_prev,omitempty"`
	WorkspaceNext     string `json:"workspace_next,omitempty"`
	MoveLeft          string `json:"move_left,omitempty"`
	MoveRight         string `json:"move_right,omitempty"`
	MoveWorkspacePrev string `json:"move_workspace_prev,omitempty"`
	MoveWorkspaceNext string `json:"move_workspace_next,omitempty"`
	CycleWidth        string `json:"cycle_width"`
	Reload            string `json:"reload,omitempty"`
	Restart           string `json:"restart,omitempty"`
	SaveSession       string `json:"save_session"`
	Quit              string `json:"quit"`
	ClearSession      string `json:"clear_session"`
	CloseWindow       string `json:"close_window"`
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
	Appearance          ConfigAppearance        `json:"appearance"`
	Workspaces          int                     `json:"workspaces,omitempty"`
	Gap                 int                     `json:"gap"`
	BorderWidth         int                     `json:"border_width"`
	WidthRatios         []float64               `json:"width_ratios"`
	AnimationDurationMs int                     `json:"animation_duration_ms"`
	Colors              ConfigColors            `json:"colors,omitzero"`
	Keys                ConfigKeys              `json:"keys"`
	Mouse               ConfigMouse             `json:"mouse"`
	Terminals           []string                `json:"terminals"`
	Runners             []string                `json:"runners"`
	Plugins             map[string]PluginConfig `json:"plugins,omitempty"`
	Rules               []WindowRule            `json:"rules,omitempty"`
}

var (
	defaultTerminals = []string{"konsole", "st", "alacritty", "xterm"}
	defaultRunners   = []string{"dmenu_run", "rofi -show run", "wofi --show drun"}
)

// DefaultConfig returns a sensible built-in configuration.
func DefaultConfig() Config {
	return Config{
		Appearance:          ConfigAppearance{Theme: defaultThemeName},
		Workspaces:          defaultWorkspaceCount,
		Gap:                 16,
		BorderWidth:         3,
		WidthRatios:         append([]float64(nil), defaultWidthRatios...),
		AnimationDurationMs: 180,
		Keys: ConfigKeys{
			Terminal:          "Mod4-Return",
			Runner:            "Mod4-d",
			Plugins:           "Mod4-p",
			ThemePicker:       "Mod4-t",
			WindowOverview:    "Mod4-o",
			Minimap:           "Mod4-m",
			Screenshot:        "Print",
			ScreenshotWindow:  "Mod4-Print",
			DebugSnapshot:     "Mod4-F12",
			SpawnTestWindow:   "Mod4-F9",
			UITestWindow:      "Mod4-F10",
			FocusLeft:         "Mod4-h",
			FocusRight:        "Mod4-l",
			PanLeft:           "Mod4-Left",
			PanRight:          "Mod4-Right",
			PanHome:           "Mod4-Home",
			PanEnd:            "Mod4-End",
			WorkspacePrev:     "Mod4-Up",
			WorkspaceNext:     "Mod4-Down",
			MoveLeft:          "Mod4-Shift-Left",
			MoveRight:         "Mod4-Shift-Right",
			MoveWorkspacePrev: "Mod4-Shift-Up",
			MoveWorkspaceNext: "Mod4-Shift-Down",
			CycleWidth:        "Mod4-w",
			Reload:            "Mod4-Control-r",
			Restart:           "Mod4-Shift-r",
			SaveSession:       "Mod4-Shift-s",
			Quit:              "Mod4-Shift-q",
			ClearSession:      "Mod4-Shift-Delete",
			CloseWindow:       "Mod4-Shift-c",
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

// userConfigDir returns ~/.config/papyrwm without creating it ("" if HOME is unknown).
func userConfigDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "papyrwm")
}

// configDir returns ~/.config/papyrwm, creating it with user-only permissions (0700) if needed.
func configDir() string {
	d := userConfigDir()
	if d != "" {
		_ = os.MkdirAll(d, 0700)
	}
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
			_ = writeFileAtomic(cfgPath, defaultData, 0600)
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
	return parseConfigWithHost(data, newDefaultPluginHost())
}

func parseConfigWithHost(data []byte, host *PluginHost) (Config, error) {
	cfg := DefaultConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}
	fillConfigDefaults(&cfg)
	if _, err := resolveTheme(cfg); err != nil {
		return Config{}, err
	}
	if err := validateConfigWithHost(cfg, host); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func fillConfigDefaults(cfg *Config) {
	d := DefaultConfig()
	if cfg.Workspaces == 0 {
		cfg.Workspaces = d.Workspaces
	}
	if cfg.Keys.Plugins == "" {
		cfg.Keys.Plugins = d.Keys.Plugins
	}
	if cfg.Keys.ThemePicker == "" {
		cfg.Keys.ThemePicker = d.Keys.ThemePicker
	}
	if cfg.Keys.WindowOverview == "" {
		cfg.Keys.WindowOverview = d.Keys.WindowOverview
	}
	if cfg.Keys.Minimap == "" {
		cfg.Keys.Minimap = d.Keys.Minimap
	}
	if cfg.Keys.Screenshot == "" {
		cfg.Keys.Screenshot = d.Keys.Screenshot
	}
	if cfg.Keys.ScreenshotWindow == "" {
		cfg.Keys.ScreenshotWindow = d.Keys.ScreenshotWindow
	}
	if cfg.Keys.DebugSnapshot == "" {
		cfg.Keys.DebugSnapshot = d.Keys.DebugSnapshot
	}
	if cfg.Keys.SpawnTestWindow == "" {
		cfg.Keys.SpawnTestWindow = d.Keys.SpawnTestWindow
	}
	if cfg.Keys.UITestWindow == "" {
		cfg.Keys.UITestWindow = d.Keys.UITestWindow
	}
	if cfg.Keys.PanLeft == "" {
		cfg.Keys.PanLeft = d.Keys.PanLeft
	}
	if cfg.Keys.PanRight == "" {
		cfg.Keys.PanRight = d.Keys.PanRight
	}
	if cfg.Keys.PanHome == "" {
		cfg.Keys.PanHome = d.Keys.PanHome
	}
	if cfg.Keys.PanEnd == "" {
		cfg.Keys.PanEnd = d.Keys.PanEnd
	}
	if cfg.Keys.WorkspacePrev == "" {
		cfg.Keys.WorkspacePrev = d.Keys.WorkspacePrev
	}
	if cfg.Keys.WorkspaceNext == "" {
		cfg.Keys.WorkspaceNext = d.Keys.WorkspaceNext
	}
	if cfg.Keys.MoveLeft == "" {
		cfg.Keys.MoveLeft = d.Keys.MoveLeft
	}
	if cfg.Keys.MoveRight == "" {
		cfg.Keys.MoveRight = d.Keys.MoveRight
	}
	if cfg.Keys.MoveWorkspacePrev == "" {
		cfg.Keys.MoveWorkspacePrev = d.Keys.MoveWorkspacePrev
	}
	if cfg.Keys.MoveWorkspaceNext == "" {
		cfg.Keys.MoveWorkspaceNext = d.Keys.MoveWorkspaceNext
	}
	if cfg.Keys.Reload == "" {
		cfg.Keys.Reload = d.Keys.Reload
	}
	if cfg.Keys.Restart == "" {
		cfg.Keys.Restart = d.Keys.Restart
	}
	if len(cfg.WidthRatios) == 0 {
		cfg.WidthRatios = d.WidthRatios
	}
	if cfg.Mouse.ScrollRight == "" {
		cfg.Mouse.ScrollRight = d.Mouse.ScrollRight
	}
	if cfg.Mouse.ScrollLeft == "" {
		cfg.Mouse.ScrollLeft = d.Mouse.ScrollLeft
	}
	if cfg.Mouse.DragReorder == "" {
		cfg.Mouse.DragReorder = d.Mouse.DragReorder
	}
	if cfg.Mouse.ClickToFocus == "" {
		cfg.Mouse.ClickToFocus = d.Mouse.ClickToFocus
	}
	if len(cfg.Runners) == 0 {
		cfg.Runners = d.Runners
	}
	if len(cfg.Terminals) == 0 {
		cfg.Terminals = d.Terminals
	}
}

func validateConfigWithHost(cfg Config, host *PluginHost) error {
	if err := validateWidthRatios(cfg.WidthRatios); err != nil {
		return err
	}
	if err := validateWorkspaces(cfg.Workspaces); err != nil {
		return err
	}
	if cfg.Gap < 0 || cfg.Gap > 256 {
		return fmt.Errorf("gap=%d out of range [0, 256]", cfg.Gap)
	}
	if cfg.BorderWidth < 0 || cfg.BorderWidth > 64 {
		return fmt.Errorf("border_width=%d out of range [0, 64]", cfg.BorderWidth)
	}
	if cfg.AnimationDurationMs < 0 || cfg.AnimationDurationMs > 5000 {
		return fmt.Errorf("animation_duration_ms=%d out of range [0, 5000]", cfg.AnimationDurationMs)
	}
	if err := validateWindowRules(cfg.Rules, cfg.Workspaces); err != nil {
		return err
	}
	if host != nil {
		if err := host.ValidateConfigs(cfg.Plugins); err != nil {
			return err
		}
	}
	return nil
}

func validateWidthRatios(ratios []float64) error {
	for i, r := range ratios {
		if r <= 0.0 || r > 1.0 {
			return fmt.Errorf("invalid width_ratios[%d]=%.2f — must be in (0.0, 1.0]", i, r)
		}
	}
	return nil
}

func validateWorkspaces(n int) error {
	if n < minWorkspaceCount || n > maxWorkspaceCount {
		return fmt.Errorf("workspaces=%d out of range [%d, %d]", n, minWorkspaceCount, maxWorkspaceCount)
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
