package wm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/jezek/xgb/xproto"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	if cfg.Gap != 16 {
		t.Errorf("expected Gap=16, got %d", cfg.Gap)
	}
	if cfg.BorderWidth != 3 {
		t.Errorf("expected BorderWidth=3, got %d", cfg.BorderWidth)
	}
	if cfg.Colors != (ConfigColors{}) {
		t.Errorf("expected no legacy colour overrides (colours live in theme files), got %+v", cfg.Colors)
	}
	if cfg.Keys.Terminal != "Mod4-Return" {
		t.Errorf("expected Terminal=Mod4-Return, got %s", cfg.Keys.Terminal)
	}
	if cfg.Keys.Runner != "Mod4-d" {
		t.Errorf("expected Runner=Mod4-d, got %s", cfg.Keys.Runner)
	}
	if cfg.Keys.FocusLeft != "Mod4-h" {
		t.Errorf("expected FocusLeft=Mod4-h, got %s", cfg.Keys.FocusLeft)
	}
	if cfg.Keys.FocusRight != "Mod4-l" {
		t.Errorf("expected FocusRight=Mod4-l, got %s", cfg.Keys.FocusRight)
	}
	if cfg.Keys.PanLeft != "Mod4-Left" || cfg.Keys.PanRight != "Mod4-Right" ||
		cfg.Keys.PanHome != "Mod4-Home" || cfg.Keys.PanEnd != "Mod4-End" {
		t.Errorf("unexpected pan bindings: %+v", cfg.Keys)
	}
	if cfg.Keys.WorkspacePrev != "Mod4-Up" || cfg.Keys.WorkspaceNext != "Mod4-Down" ||
		cfg.Keys.MoveLeft != "Mod4-Shift-Left" || cfg.Keys.MoveRight != "Mod4-Shift-Right" ||
		cfg.Keys.MoveWorkspacePrev != "Mod4-Shift-Up" || cfg.Keys.MoveWorkspaceNext != "Mod4-Shift-Down" {
		t.Errorf("unexpected directional move/workspace bindings: %+v", cfg.Keys)
	}
	if cfg.Keys.CycleWidth != "Mod4-w" {
		t.Errorf("expected CycleWidth=Mod4-w, got %s", cfg.Keys.CycleWidth)
	}
	if cfg.Keys.Reload != "Mod4-Control-r" || cfg.Keys.Restart != "Mod4-Shift-r" {
		t.Errorf("unexpected reload/restart bindings: reload=%s restart=%s", cfg.Keys.Reload, cfg.Keys.Restart)
	}
	if cfg.Keys.SaveSession != "Mod4-Shift-s" {
		t.Errorf("expected SaveSession=Mod4-Shift-s, got %s", cfg.Keys.SaveSession)
	}
	if cfg.Keys.Quit != "Mod4-Shift-q" {
		t.Errorf("expected Quit=Mod4-Shift-q, got %s", cfg.Keys.Quit)
	}
	if cfg.Keys.ClearSession != "Mod4-Shift-Delete" {
		t.Errorf("expected ClearSession=Mod4-Shift-Delete, got %s", cfg.Keys.ClearSession)
	}
	if cfg.Keys.CloseWindow != "Mod4-Shift-c" {
		t.Errorf("expected CloseWindow=Mod4-Shift-c, got %s", cfg.Keys.CloseWindow)
	}
	if len(cfg.Terminals) != 4 {
		t.Errorf("expected 4 terminals, got %d", len(cfg.Terminals))
	}
	if len(cfg.WidthRatios) != 4 {
		t.Errorf("expected 4 width ratios, got %d", len(cfg.WidthRatios))
	}
	if cfg.AnimationDurationMs != 180 {
		t.Errorf("expected AnimationDurationMs=180, got %d", cfg.AnimationDurationMs)
	}
	if len(cfg.Runners) != 3 {
		t.Errorf("expected 3 runners, got %d", len(cfg.Runners))
	}
	if cfg.Runners[0] != "dmenu_run" {
		t.Errorf("expected first runner=dmenu_run, got %s", cfg.Runners[0])
	}
}

func TestParseHexColour(t *testing.T) {
	tests := []struct {
		input    string
		expected uint32
		wantErr  bool
	}{
		{"000000", 0xFF000000, false},
		{"FFFFFF", 0xFFFFFFFF, false},
		{"FFD700", 0xFFFFD700, false},
		{"00AFFF", 0xFF00AFFF, false},
		{"#00AFFF", 0xFF00AFFF, false},
		{"1a1a2e", 0xFF1A1A2E, false},
		{"996515", 0xFF996515, false},
		{"", 0, true},
		{"GGGGGG", 0, true},
		{"12345", 0, true},
		{"1234567", 0, true},
	}

	for _, tt := range tests {
		got, err := parseHexColour(tt.input)
		if tt.wantErr && err == nil {
			t.Errorf("parseHexColour(%q) expected error, got nil", tt.input)
		}
		if !tt.wantErr && err != nil {
			t.Errorf("parseHexColour(%q) unexpected error: %v", tt.input, err)
		}
		if got != tt.expected {
			t.Errorf("parseHexColour(%q) = 0x%X, want 0x%X", tt.input, got, tt.expected)
		}
	}
}

func TestLoadConfigRoundtrip(t *testing.T) {
	// Save original HOME and restore it.
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	// Without config file — should get defaults.
	cfg := loadConfig()
	if cfg.Gap != DefaultConfig().Gap {
		t.Error("expected default config when no file exists")
	}

	// Write a custom config.
	custom := DefaultConfig()
	custom.Gap = 32
	custom.Colors.BorderActive = "FF0000"

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)
	data, _ := json.MarshalIndent(custom, "", "  ")
	os.WriteFile(filepath.Join(cfgDir, "config.json"), data, 0644)

	cfg = loadConfig()
	if cfg.Gap != 32 {
		t.Errorf("expected Gap=32, got %d", cfg.Gap)
	}
	if cfg.Colors.BorderActive != "FF0000" {
		t.Errorf("expected BorderActive=FF0000, got %s", cfg.Colors.BorderActive)
	}
	// Unspecified fields should keep defaults (no legacy background override).
	if cfg.Colors.Background != "" {
		t.Errorf("expected empty Background override, got %s", cfg.Colors.Background)
	}
}

func TestLoadConfigInvalidJSON(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)
	os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte("not json"), 0644)

	cfg := loadConfig()
	if cfg.Gap != DefaultConfig().Gap {
		t.Error("expected fallback to defaults on invalid JSON")
	}
}

func TestLoadConfigEmptyWidthRatios(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	// Config with explicitly empty width_ratios array.
	custom := DefaultConfig()
	custom.WidthRatios = []float64{}
	data, _ := json.MarshalIndent(custom, "", "  ")
	os.WriteFile(filepath.Join(cfgDir, "config.json"), data, 0644)

	cfg := loadConfig()
	// The len==0 guard should restore defaults.
	if len(cfg.WidthRatios) != 4 {
		t.Errorf("expected 4 default width ratios, got %d", len(cfg.WidthRatios))
	}
	if cfg.WidthRatios[2] != 0.50 {
		t.Errorf("expected 0.50 at index 2, got %.2f", cfg.WidthRatios[2])
	}
}

func TestFillConfigDefaults(t *testing.T) {
	cfg := Config{
		Mouse: ConfigMouse{},
	}

	fillConfigDefaults(&cfg)

	if len(cfg.WidthRatios) != len(defaultWidthRatios) {
		t.Fatalf("expected %d width ratios, got %d", len(defaultWidthRatios), len(cfg.WidthRatios))
	}
	if cfg.Mouse.ScrollRight != "Mod4-5" || cfg.Mouse.ScrollLeft != "Mod4-4" ||
		cfg.Mouse.DragReorder != "Mod4-1" || cfg.Mouse.ClickToFocus != "1" {
		t.Fatalf("expected default mouse bindings, got %+v", cfg.Mouse)
	}
	if len(cfg.Runners) != len(defaultRunners) {
		t.Fatalf("expected %d runners, got %d", len(defaultRunners), len(cfg.Runners))
	}
	if len(cfg.Terminals) != len(defaultTerminals) {
		t.Fatalf("expected %d terminals, got %d", len(defaultTerminals), len(cfg.Terminals))
	}
}

func TestLoadConfigMissingFileGetsDefaults(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	// No config file at all — should create default and return it.
	cfg := loadConfig()
	if cfg.Gap != DefaultConfig().Gap {
		t.Error("expected default Gap")
	}
	// Verify the default config file was created.
	cfgPath := filepath.Join(tmpDir, ".config", "papyrwm", "config.json")
	if _, err := os.Stat(cfgPath); os.IsNotExist(err) {
		t.Error("default config.json should have been created")
	}
}

func TestConfigDir(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	dir := configDir()
	expected := filepath.Join(tmpDir, ".config", "papyrwm")
	if dir != expected {
		t.Errorf("expected %s, got %s", expected, dir)
	}

	// Directory should have been created.
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		t.Error("config directory was not created")
	}
}

func TestConfigJSONRoundTrip(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gap = 24
	cfg.Terminals = []string{"xterm", "kitty"}

	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var restored Config
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if restored.Gap != 24 {
		t.Errorf("Gap: got %d, want 24", restored.Gap)
	}
	if len(restored.Terminals) != 2 {
		t.Errorf("Terminals: got %d, want 2", len(restored.Terminals))
	}
	if restored.Terminals[0] != "xterm" {
		t.Errorf("Terminals[0]: got %s, want xterm", restored.Terminals[0])
	}
}

func TestConfigPartialOverride(t *testing.T) {
	// Only specifying Gap should keep all other defaults.
	partial := []byte(`{"gap": 48}`)
	cfg := DefaultConfig()
	json.Unmarshal(partial, &cfg)

	if cfg.Gap != 48 {
		t.Errorf("Gap: got %d, want 48", cfg.Gap)
	}
	if cfg.BorderWidth != 3 {
		t.Errorf("BorderWidth should keep default 3, got %d", cfg.BorderWidth)
	}
	if cfg.Appearance.Theme != defaultThemeName {
		t.Errorf("Appearance.Theme should keep default %q, got %s", defaultThemeName, cfg.Appearance.Theme)
	}
}

func TestParseHexColourEdgeCases(t *testing.T) {
	// Test uppercase, lowercase, and max value.
	tests := []struct {
		input string
		want  uint32
	}{
		{"abcdef", 0xFFABCDEF},
		{"ABCDEF", 0xFFABCDEF},
		{"AbCdEf", 0xFFABCDEF},
		{"#abcdef", 0xFFABCDEF},
		{"ffffff", 0xFFFFFFFF},
		{"FFFFFF", 0xFFFFFFFF},
	}
	for _, tt := range tests {
		got, err := parseHexColour(tt.input)
		if err != nil {
			t.Errorf("parseHexColour(%q) error: %v", tt.input, err)
		}
		if got != tt.want {
			t.Errorf("parseHexColour(%q) = 0x%X, want 0x%X", tt.input, got, tt.want)
		}
	}

	for _, input := range []string{"0", "1", "abcd", "1234567", "#12345"} {
		if _, err := parseHexColour(input); err == nil {
			t.Errorf("parseHexColour(%q) expected error, got nil", input)
		}
	}
}

func TestConfigurableWidthRatios(t *testing.T) {
	wm := newTestWM([]xproto.Window{101}, 0)
	wm.ScreenWidth = 1000
	wm.Cfg.Gap = 0
	wm.Cfg.BorderWidth = 0
	wm.Cfg.WidthRatios = []float64{0.20, 0.40, 0.60, 0.80}

	wm.winWidthRatioIdx[101] = 0
	if w := wm.windowWidth(0); w != 200 {
		t.Errorf("expected width 200 for 0.20 ratio, got %d", w)
	}

	wm.CycleWidth() // index 0 -> index 1 (0.40)
	if w := wm.windowWidth(0); w != 400 {
		t.Errorf("expected width 400 for 0.40 ratio, got %d", w)
	}
}

func TestWidthRatiosCustomConfig(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.Cfg.WidthRatios = []float64{0.10, 0.90}
	ratios := wm.widthRatios()
	if len(ratios) != 2 || ratios[0] != 0.10 || ratios[1] != 0.90 {
		t.Errorf("expected custom ratios [0.10, 0.90], got %v", ratios)
	}
}

func TestWidthRatiosEmptyConfig(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.Cfg.WidthRatios = nil
	ratios := wm.widthRatios()
	// Should fall back to package-level widthRatios default.
	if len(ratios) != 4 {
		t.Errorf("expected 4 default ratios, got %d", len(ratios))
	}
}

func TestWidthRatiosEmptySliceConfig(t *testing.T) {
	wm := newTestWM(nil, 0)
	wm.Cfg.WidthRatios = []float64{}
	ratios := wm.widthRatios()
	// Empty slice has len==0, so widthRatios() falls back to package-level defaults.
	// This matches loadConfig's guard: if len==0, defaults are used.
	if len(ratios) != len(defaultWidthRatios) {
		t.Errorf("empty config slice should fall back to %d defaults, got %d", len(defaultWidthRatios), len(ratios))
	}
}

func TestSaveSessionConfigDirCreated(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	// Ensure config dir does not exist yet.
	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.RemoveAll(cfgDir)

	wm := newWM(nil, DefaultConfig(), 0, 0)
	wm.SaveSession()

	// Config dir should have been created by configDir().
	if _, err := os.Stat(cfgDir); os.IsNotExist(err) {
		t.Error("config directory was not created by SaveSession")
	}

	// Session file should exist.
	if _, err := os.Stat(filepath.Join(cfgDir, "session.json")); os.IsNotExist(err) {
		t.Error("session.json was not created")
	}
}

func BenchmarkParseHexColour(b *testing.B) {
	for i := 0; i < b.N; i++ {
		parseHexColour("FFD700")
	}
}

func TestLoadConfigInvalidWidthRatios(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	custom := DefaultConfig()
	custom.WidthRatios = []float64{0.25, -0.5, 2.0}
	data, _ := json.MarshalIndent(custom, "", "  ")
	os.WriteFile(filepath.Join(cfgDir, "config.json"), data, 0644)

	cfg := loadConfig()
	if len(cfg.WidthRatios) != 4 {
		t.Errorf("expected default 4 ratios after invalid input, got %d", len(cfg.WidthRatios))
	}
	if cfg.WidthRatios[0] != 0.25 {
		t.Errorf("expected 0.25 as first default ratio, got %.2f", cfg.WidthRatios[0])
	}
}

func TestLoadConfigAnimationDurationClamped(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	custom := DefaultConfig()
	custom.AnimationDurationMs = 6000 // exceeds 5000 max
	data, _ := json.MarshalIndent(custom, "", "  ")
	os.WriteFile(filepath.Join(cfgDir, "config.json"), data, 0644)

	cfg := loadConfig()
	if cfg.AnimationDurationMs != DefaultConfig().AnimationDurationMs {
		t.Errorf("expected invalid AnimationDurationMs to fall back to default %d, got %d",
			DefaultConfig().AnimationDurationMs, cfg.AnimationDurationMs)
	}
}

func TestLoadConfigRunnersDefaults(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	custom := DefaultConfig()
	custom.Runners = []string{}
	data, _ := json.MarshalIndent(custom, "", "  ")
	os.WriteFile(filepath.Join(cfgDir, "config.json"), data, 0644)

	cfg := loadConfig()
	if len(cfg.Runners) != 3 {
		t.Errorf("expected default 3 runners, got %d", len(cfg.Runners))
	}
}

func TestLoadConfigCustomRunners(t *testing.T) {
	origHome := os.Getenv("HOME")
	defer os.Setenv("HOME", origHome)

	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)

	cfgDir := filepath.Join(tmpDir, ".config", "papyrwm")
	os.MkdirAll(cfgDir, 0755)

	custom := DefaultConfig()
	custom.Runners = []string{"rofi -show run"}
	data, _ := json.MarshalIndent(custom, "", "  ")
	os.WriteFile(filepath.Join(cfgDir, "config.json"), data, 0644)

	cfg := loadConfig()
	if len(cfg.Runners) != 1 {
		t.Errorf("expected 1 runner, got %d", len(cfg.Runners))
	}
	if cfg.Runners[0] != "rofi -show run" {
		t.Errorf("expected rofi, got %s", cfg.Runners[0])
	}
}
