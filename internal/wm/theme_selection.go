package wm

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	builtinthemes "papyrwm/theme"

	"github.com/jezek/xgb/xproto"
)

func availableThemes() ([]string, error) {
	entries, err := fs.ReadDir(builtinthemes.Files, ".")
	if err != nil {
		return nil, fmt.Errorf("list built-in themes: %w", err)
	}
	names := make(map[string]bool)
	add := func(entries []fs.DirEntry) {
		for _, entry := range entries {
			name, ok := strings.CutSuffix(entry.Name(), ".json")
			if ok && !entry.IsDir() && themeNamePattern.MatchString(name) {
				names[name] = true
			}
		}
	}
	add(entries)
	if dir := userThemeDir(); dir != "" {
		entries, err = os.ReadDir(dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("list user themes: %w", err)
		}
		add(entries)
	}
	result := make([]string, 0, len(names))
	for name := range names {
		result = append(result, name)
	}
	slices.Sort(result)
	return result, nil
}

func themeConfigData(data []byte, name string) ([]byte, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("read config object: %w", err)
	}
	if root == nil {
		return nil, fmt.Errorf("config must be a JSON object")
	}
	appearance := make(map[string]json.RawMessage)
	if raw, ok := root["appearance"]; ok {
		if err := json.Unmarshal(raw, &appearance); err != nil {
			return nil, fmt.Errorf("read appearance object: %w", err)
		}
		if appearance == nil {
			return nil, fmt.Errorf("appearance must be a JSON object")
		}
	}
	value, err := json.Marshal(name)
	if err != nil {
		return nil, err
	}
	appearance["theme"] = value
	root["appearance"], err = json.Marshal(appearance)
	if err != nil {
		return nil, err
	}
	result, err := json.MarshalIndent(root, "", "  ")
	return append(result, '\n'), err
}

func saveThemeSelection(name string) error {
	path := configPath()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		data, err = json.Marshal(DefaultConfig())
	}
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}
	data, err = themeConfigData(data, name)
	if err != nil {
		return err
	}
	if _, err := parseConfig(data); err != nil {
		return fmt.Errorf("validate saved config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".theme-config-*")
	if err != nil {
		return fmt.Errorf("create config temporary file: %w", err)
	}
	defer func() {
		if err := os.Remove(tmp.Name()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			// Rename removes the temporary path on success.
			log.Printf("Remove theme config temporary file: %v", err)
		}
	}()
	_, writeErr := tmp.Write(data)
	if writeErr == nil {
		writeErr = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}

func (wm *PapyrWM) selectTheme(name string) error {
	cfg := wm.Cfg
	cfg.Appearance.Theme = name
	prepared, err := wm.prepareConfig(cfg)
	if err != nil {
		return err
	}
	if err := saveThemeSelection(name); err != nil {
		if prepared.font != nil && prepared.font != wm.titleFont && wm.X != nil {
			xproto.CloseFont(wm.X.Conn(), prepared.font.ID)
		}
		return err
	}
	wm.commitConfig(prepared)
	return nil
}
