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

// writeFileAtomic writes data to a temporary file in the same directory, syncs
// it to disk, and atomically replaces path.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	defer func() {
		if err := os.Remove(tmp.Name()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("Remove temporary file %s: %v", tmp.Name(), err)
		}
	}()
	writeErr := tmp.Chmod(perm)
	if writeErr == nil {
		_, writeErr = tmp.Write(data)
	}
	if writeErr == nil {
		writeErr = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return fmt.Errorf("write file: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace file: %w", err)
	}
	return nil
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
	if err := writeFileAtomic(path, data, 0600); err != nil {
		return fmt.Errorf("save config: %w", err)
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
		prepared.release(wm)
		return err
	}
	wm.commitConfig(prepared)
	return nil
}
