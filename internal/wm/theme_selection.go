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

func decodeRawJSONObject(data []byte, what string) (map[string]json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, fmt.Errorf("read %s object: %w", what, err)
	}
	if obj == nil {
		return nil, fmt.Errorf("%s must be a JSON object", what)
	}
	return obj, nil
}

func patchRawConfigJSON(data []byte, mutate func(root map[string]json.RawMessage) error) ([]byte, error) {
	root, err := decodeRawJSONObject(data, "config")
	if err != nil {
		return nil, err
	}
	if err := mutate(root); err != nil {
		return nil, err
	}
	result, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(result, '\n'), nil
}

func themeConfigData(data []byte, name string) ([]byte, error) {
	return patchRawConfigJSON(data, func(root map[string]json.RawMessage) error {
		appearance := make(map[string]json.RawMessage)
		if raw, ok := root["appearance"]; ok {
			var err error
			if appearance, err = decodeRawJSONObject(raw, "appearance"); err != nil {
				return err
			}
		}
		value, err := json.Marshal(name)
		if err != nil {
			return err
		}
		appearance["theme"] = value
		root["appearance"], err = json.Marshal(appearance)
		return err
	})
}

func pluginConfigData(data []byte, id string, enabled bool) ([]byte, error) {
	return patchRawConfigJSON(data, func(root map[string]json.RawMessage) error {
		plugins := make(map[string]json.RawMessage)
		if raw, ok := root["plugins"]; ok {
			var err error
			if plugins, err = decodeRawJSONObject(raw, "plugins"); err != nil {
				return err
			}
		}
		entry := make(map[string]json.RawMessage)
		if raw, ok := plugins[id]; ok {
			var err error
			if entry, err = decodeRawJSONObject(raw, "plugins."+id); err != nil {
				return err
			}
		}
		val, err := json.Marshal(enabled)
		if err != nil {
			return err
		}
		entry["enabled"] = val
		if plugins[id], err = json.Marshal(entry); err != nil {
			return err
		}
		root["plugins"], err = json.Marshal(plugins)
		return err
	})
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

func savePatchedConfig(host *PluginHost, patch func([]byte) ([]byte, error)) error {
	path := configPath()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		data, err = json.Marshal(DefaultConfig())
	}
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}
	data, err = patch(data)
	if err != nil {
		return err
	}
	if _, err := parseConfigWithHost(data, host); err != nil {
		return fmt.Errorf("validate saved config: %w", err)
	}
	if err := writeFileAtomic(path, data, 0600); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	return nil
}

func (wm *PapyrWM) savePluginEnabled(id string, enabled bool) error {
	host := wm.plugins
	if host == nil {
		host = newDefaultPluginHost()
	}
	return savePatchedConfig(host, func(data []byte) ([]byte, error) {
		return pluginConfigData(data, id, enabled)
	})
}

func (wm *PapyrWM) selectTheme(name string) error {
	cfg := wm.Cfg
	cfg.Appearance.Theme = name
	prepared, err := wm.prepareConfig(cfg)
	if err != nil {
		return err
	}
	host := wm.plugins
	if host == nil {
		host = newDefaultPluginHost()
	}
	if err := savePatchedConfig(host, func(data []byte) ([]byte, error) {
		return themeConfigData(data, name)
	}); err != nil {
		prepared.release(wm)
		return err
	}
	wm.commitConfig(prepared)
	return nil
}
