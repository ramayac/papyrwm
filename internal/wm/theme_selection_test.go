package wm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func writeThemeTestFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestAvailableThemes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PAPYRWM_CONFIG_PATH", filepath.Join(dir, "config.json"))
	old := userThemeDir
	userThemeDir = func() string { return filepath.Join(filepath.Dir(configPath()), "theme") }
	t.Cleanup(func() { userThemeDir = old })
	base, err := availableThemes()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"dark-plus", "fasttracker", "motif", "papyr", "win31", "windowmaker"} {
		if !slices.Contains(base, name) {
			t.Fatalf("missing built-in %q: %v", name, base)
		}
	}
	for _, name := range []string{"win31.json", "custom.json", "broken.json", "Bad.json", "note.txt"} {
		writeThemeTestFile(t, filepath.Join(dir, "theme", name), "not json")
	}
	if err := os.Mkdir(filepath.Join(dir, "theme", "directory.json"), 0700); err != nil {
		t.Fatal(err)
	}
	names, err := availableThemes()
	if err != nil {
		t.Fatal(err)
	}
	want := append(slices.Clone(base), "custom", "broken")
	slices.Sort(want)
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("names=%v, want %v", names, want)
	}
	t.Setenv("PAPYRWM_CONFIG_PATH", filepath.Join(dir, "theme", "custom.json", "config.json"))
	if _, err := availableThemes(); err == nil {
		t.Fatal("directory read failure was ignored")
	}
}

func TestThemeConfigData(t *testing.T) {
	original := `{"gap":41,"unknown":{"number":9007199254740993},"appearance":{"theme":"win31","colors":{"face":"123456"},"titlebar_height":22,"extension":[true,2]}}`
	data, err := themeConfigData([]byte(original), "windowmaker")
	if err != nil {
		t.Fatal(err)
	}
	var got, want map[string]json.RawMessage
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(original), &want); err != nil {
		t.Fatal(err)
	}
	compact := func(raw json.RawMessage) string {
		var value interface{}
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.UseNumber()
		if err := dec.Decode(&value); err != nil {
			t.Fatal(err)
		}
		result, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return string(result)
	}
	for _, key := range []string{"gap", "unknown"} {
		if compact(got[key]) != compact(want[key]) {
			t.Fatalf("changed %s", key)
		}
	}
	var appearance map[string]json.RawMessage
	if err := json.Unmarshal(got["appearance"], &appearance); err != nil {
		t.Fatal(err)
	}
	if string(appearance["theme"]) != `"windowmaker"` {
		t.Fatal("theme not patched")
	}
	var oldAppearance map[string]json.RawMessage
	if err := json.Unmarshal(want["appearance"], &oldAppearance); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"colors", "titlebar_height", "extension"} {
		if compact(appearance[key]) != compact(oldAppearance[key]) {
			t.Fatalf("changed appearance.%s", key)
		}
	}
	for _, invalid := range []string{"{", "null", "[]", `{"appearance":null}`, `{"appearance":[]}`} {
		if _, err := themeConfigData([]byte(invalid), "win31"); err == nil {
			t.Fatalf("accepted invalid object %s", invalid)
		}
	}
}

func TestSelectThemePersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	t.Setenv("PAPYRWM_CONFIG_PATH", path)
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	if err := wm.selectTheme("windowmaker"); err != nil {
		t.Fatal(err)
	}
	cfg, err := reloadConfig()
	if err != nil || cfg.Appearance.Theme != "windowmaker" || wm.Theme.Name != "windowmaker" {
		t.Fatalf("config=%+v theme=%s err=%v", cfg, wm.Theme.Name, err)
	}
	stat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if stat.Mode().Perm() != 0600 {
		t.Fatalf("config permissions: %v", stat.Mode())
	}
	// Disk edits to unrelated settings must survive without entering the live WM.
	writeThemeTestFile(t, path, `{"gap":63,"unrecognized":true,"appearance":{"theme":"windowmaker"}}`)
	if err := wm.selectTheme("papyr"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"unrecognized": true`) || wm.Cfg.Gap != DefaultConfig().Gap {
		t.Fatal("lost unrelated edit or applied it to live config")
	}
	cfg, err = reloadConfig()
	if err != nil || cfg.Gap != 63 {
		t.Fatalf("lost disk gap: %+v %v", cfg, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("temporary files left: %v %v", entries, err)
	}
}

func TestSelectThemeFailurePreservesState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("PAPYRWM_CONFIG_PATH", path)
	for _, tc := range []struct{ name, disk string }{
		{"nonexistent", `{}`},
		{"papyr", `{"appearance":{"titlebar_height":22}}`},
		{"win31", `{"appearance":null}`},
		{"windowmaker", "not json"},
	} {
		t.Run(tc.name+tc.disk, func(t *testing.T) {
			writeThemeTestFile(t, path, tc.disk)
			wm := newWM(nil, DefaultConfig(), 1280, 720)
			before := wm.Theme
			if err := wm.selectTheme(tc.name); err == nil {
				t.Fatal("expected error")
			}
			if wm.Theme != before || wm.Cfg.Appearance.Theme != defaultThemeName {
				t.Fatal("changed live state on failure")
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != tc.disk {
				t.Fatal("changed file on failure")
			}
		})
	}
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	height := 22
	wm.Cfg.Appearance.TitlebarHeight = &height
	if err := wm.selectTheme("papyr"); err == nil || wm.Theme.Name != defaultThemeName {
		t.Fatal("incompatible live overrides not preserved")
	}
	// A directory in place of the destination is an explicit save failure.
	t.Setenv("PAPYRWM_CONFIG_PATH", t.TempDir())
	if err := wm.selectTheme("windowmaker"); err == nil || wm.Theme.Name != defaultThemeName {
		t.Fatal("save failure changed live theme")
	}
}

func TestThemePickerDefaultsAndViewport(t *testing.T) {
	cfg, err := parseConfig([]byte(`{"keys":{"terminal":"Mod4-x"}}`))
	if err != nil || cfg.Keys.ThemePicker != "Mod4-t" || cfg.Keys.Terminal != "Mod4-x" {
		t.Fatalf("old config compatibility: %+v %v", cfg.Keys, err)
	}

	cfg = Config{}
	fillConfigDefaults(&cfg)
	if cfg.Keys.ThemePicker != "Mod4-t" {
		t.Fatal("missing programmatic default")
	}
	p := themePicker{names: make([]string, 100), selected: 99, rows: 5}
	p.keepVisible()
	if p.first != 95 {
		t.Fatalf("selected last row not visible: %d", p.first)
	}
	p.selected = 0
	p.keepVisible()
	if p.first != 0 {
		t.Fatal("selected first row not visible")
	}
}

func TestThemeSaveWriteFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory write permissions")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	t.Setenv("PAPYRWM_CONFIG_PATH", path)
	writeThemeTestFile(t, path, `{"appearance":{"theme":"papyr"}}`)
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0700); err != nil {
			t.Error(err)
		}
	})
	wm := newWM(nil, DefaultConfig(), 1280, 720)
	if err := wm.selectTheme("windowmaker"); err == nil {
		t.Fatal("expected temporary file creation error")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != `{"appearance":{"theme":"papyr"}}` || wm.Theme.Name != defaultThemeName {
		t.Fatal("write failure did not preserve file/live theme")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected temporary files: %v %v", entries, err)
	}
}
