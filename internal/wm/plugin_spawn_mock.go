package wm

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"

	"papyrwm/internal/mockcolors"
)

const (
	pluginIDSpawnTestWindows = "spawn_test_windows"
	internalTestWindowFlag   = "--internal-test-window"
)

type spawnedTestWindowResult struct {
	Name   string `json:"name"`
	Color  string `json:"color"`
	Binary string `json:"binary"`
}

func nextTestWindowSpec(seq int, requested string) (string, string, error) {
	req := strings.TrimSpace(requested)
	if req != "" {
		for _, r := range req {
			valid := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_'
			if !valid {
				return "", "", fmt.Errorf("invalid test window label %q (use letters, digits, '-' or '_')", req)
			}
		}
		if hex, ok := mockcolors.Lookup(req); ok {
			return strings.ToLower(req), hex, nil
		}
		if len(req) == 6 {
			if _, err := parseHexColour(req); err == nil {
				return "hex-" + strings.ToLower(req), strings.ToLower(req), nil
			}
		}
		return req, mockcolors.Fallback, nil
	}

	palette := mockcolors.Sequence
	base := palette[seq%len(palette)]
	hex, _ := mockcolors.Lookup(base)
	round := seq / len(palette)
	if round == 0 {
		return base, hex, nil
	}
	return fmt.Sprintf("%s-%d", base, round+1), hex, nil
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func resolveTestWindowCommand(name, hexColor string) (string, []string, error) {
	selfExe, selfErr := os.Executable()
	if selfErr == nil && selfExe != "" {
		selfExe = strings.TrimSuffix(selfExe, " (deleted)")
		siblingMock := filepath.Join(filepath.Dir(selfExe), "papyr-mock")
		if isExecutableFile(siblingMock) {
			return siblingMock, []string{"-name", name, "-color", hexColor}, nil
		}
	}
	if pathMock, err := exec.LookPath("papyr-mock"); err == nil && pathMock != "" {
		return pathMock, []string{"-name", name, "-color", hexColor}, nil
	}
	if selfErr != nil || selfExe == "" {
		return "", nil, fmt.Errorf("cannot locate papyr-mock or current executable: %w", selfErr)
	}
	return selfExe, []string{internalTestWindowFlag, "-name", name, "-color", hexColor}, nil
}

type spawnTestWindowsPlugin struct {
	seq atomic.Uint32
}

func newSpawnTestWindowsPlugin() Plugin { return &spawnTestWindowsPlugin{} }

func (p *spawnTestWindowsPlugin) ID() string              { return pluginIDSpawnTestWindows }
func (p *spawnTestWindowsPlugin) Title() string           { return "Spawn Test Windows" }
func (p *spawnTestWindowsPlugin) Group() string           { return pluginGroupDebug }
func (p *spawnTestWindowsPlugin) DefaultEnabled() bool    { return false }
func (p *spawnTestWindowsPlugin) OnEnable(*PapyrWM) error { return nil }
func (p *spawnTestWindowsPlugin) OnDisable(*PapyrWM)      {}

func (p *spawnTestWindowsPlugin) spawnOne(wm *PapyrWM, target string) (spawnedTestWindowResult, error) {
	idx := 0
	if strings.TrimSpace(target) == "" {
		idx = int(p.seq.Add(1) - 1)
	}
	name, hexCol, err := nextTestWindowSpec(idx, target)
	if err != nil {
		return spawnedTestWindowResult{}, err
	}
	bin, args, err := resolveTestWindowCommand(name, hexCol)
	if err != nil {
		return spawnedTestWindowResult{}, err
	}
	if err := wm.Exec.Exec(bin, args...); err != nil {
		return spawnedTestWindowResult{}, fmt.Errorf("launch test window %q: %w", name, err)
	}
	return spawnedTestWindowResult{
		Name:   name,
		Color:  hexCol,
		Binary: filepath.Base(bin),
	}, nil
}

func (p *spawnTestWindowsPlugin) KeyBindings(wm *PapyrWM) []PluginKeyBinding {
	return []PluginKeyBinding{
		{
			Name: "SpawnTestWindow",
			Key:  wm.Cfg.Keys.SpawnTestWindow,
			Run: func() {
				res, err := p.spawnOne(wm, "")
				if err != nil {
					log.Printf("Spawn test window failed: %v", err)
					return
				}
				log.Printf("Spawned test window %q (#%s via %s)", res.Name, res.Color, res.Binary)
			},
		},
	}
}

func (p *spawnTestWindowsPlugin) IPCCommands() []PluginIPCCommand {
	return []PluginIPCCommand{
		{
			Name:     "spawn-test-window",
			ReadOnly: false,
			Run: func(wm *PapyrWM, req ipcRequest) (json.RawMessage, error) {
				res, err := p.spawnOne(wm, req.Target)
				if err != nil {
					return nil, err
				}
				return json.Marshal(res)
			},
		},
	}
}
