package wm

import (
	"encoding/json"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

const (
	pluginIDScreenshots    = "screenshots"
	screenshotModeRoot     = "root"
	screenshotModeWindow   = "window"
	screenshotModePanorama = "panorama"
)

type screenshotResult struct {
	Path   string `json:"path"`
	Mode   string `json:"mode"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type screenshotsPlugin struct {
	seq atomic.Uint32
}

func newScreenshotsPlugin() Plugin { return &screenshotsPlugin{} }

func (p *screenshotsPlugin) ID() string              { return pluginIDScreenshots }
func (p *screenshotsPlugin) Title() string           { return "Screenshots" }
func (p *screenshotsPlugin) Group() string           { return pluginGroupTools }
func (p *screenshotsPlugin) DefaultEnabled() bool    { return true }
func (p *screenshotsPlugin) OnEnable(*PapyrWM) error { return nil }
func (p *screenshotsPlugin) OnDisable(*PapyrWM)      {}

func (p *screenshotsPlugin) ValidateConfig(cfg PluginConfig) error {
	if strings.ContainsRune(cfg.Dir, 0) {
		return fmt.Errorf("invalid dir containing NUL byte")
	}
	if cfg.Mode != "" {
		switch cfg.Mode {
		case screenshotModeRoot, screenshotModeWindow, screenshotModePanorama:
		default:
			return fmt.Errorf("invalid mode %q (supported: root, window, panorama)", cfg.Mode)
		}
	}
	return nil
}

func (p *screenshotsPlugin) outputDir(wm *PapyrWM) string {
	if wm != nil && wm.Cfg.Plugins != nil {
		if dir := strings.TrimSpace(wm.Cfg.Plugins[pluginIDScreenshots].Dir); dir != "" {
			return dir
		}
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, "papyrwm", "screenshots")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".local", "share", "papyrwm", "screenshots")
	}
	return filepath.Join(configDir(), "screenshots")
}

func (p *screenshotsPlugin) defaultMode(wm *PapyrWM) string {
	if wm != nil && wm.Cfg.Plugins != nil {
		if m := strings.TrimSpace(wm.Cfg.Plugins[pluginIDScreenshots].Mode); m != "" {
			if norm, err := normalizeScreenshotMode(m); err == nil {
				return norm
			}
		}
	}
	return screenshotModeRoot
}

func normalizeScreenshotMode(raw string) (string, error) {
	m := strings.ToLower(strings.TrimSpace(raw))
	if m == "" {
		return screenshotModeRoot, nil
	}
	switch m {
	case screenshotModeRoot, screenshotModeWindow, screenshotModePanorama:
		return m, nil
	default:
		return "", fmt.Errorf("unsupported screenshot mode %q (use root, window, or panorama)", raw)
	}
}

func (p *screenshotsPlugin) captureAndSave(wm *PapyrWM, rawMode string) (screenshotResult, error) {
	if strings.TrimSpace(rawMode) == "" {
		rawMode = p.defaultMode(wm)
	}
	mode, err := normalizeScreenshotMode(rawMode)
	if err != nil {
		return screenshotResult{}, err
	}
	if wm == nil || wm.X == nil || wm.xDead.Load() {
		return screenshotResult{}, fmt.Errorf("X11 display is not available")
	}

	var img *image.RGBA
	switch mode {
	case screenshotModeRoot:
		img, err = grabRoot(wm.X)
	case screenshotModeWindow:
		img, err = captureFocusedWindow(wm.X, wm)
	case screenshotModePanorama:
		img, _, err = captureRibbonPanorama(wm.X, wm)
	}
	if err != nil {
		return screenshotResult{}, err
	}

	dir := p.outputDir(wm)
	seq := p.seq.Add(1)
	name := fmt.Sprintf("papyrwm-%s-%s-%03d.png", mode, time.Now().UTC().Format("20060102-150405"), seq)
	outPath := filepath.Join(dir, name)
	if err := writeAtomicPNG(outPath, img, 0600); err != nil {
		return screenshotResult{}, err
	}
	bounds := img.Bounds()
	return screenshotResult{
		Path:   outPath,
		Mode:   mode,
		Width:  bounds.Dx(),
		Height: bounds.Dy(),
	}, nil
}

func (p *screenshotsPlugin) KeyBindings(wm *PapyrWM) []PluginKeyBinding {
	return []PluginKeyBinding{
		{
			Name: "Screenshot",
			Key:  wm.Cfg.Keys.Screenshot,
			Run: func() {
				res, err := p.captureAndSave(wm, "")
				if err != nil {
					log.Printf("Screenshot failed: %v", err)
					return
				}
				log.Printf("Screenshot saved: %s (%dx%d)", res.Path, res.Width, res.Height)
			},
		},
		{
			Name: "ScreenshotWindow",
			Key:  wm.Cfg.Keys.ScreenshotWindow,
			Run: func() {
				res, err := p.captureAndSave(wm, screenshotModeWindow)
				if err != nil {
					log.Printf("Window screenshot failed: %v", err)
					return
				}
				log.Printf("Window screenshot saved: %s (%dx%d)", res.Path, res.Width, res.Height)
			},
		},
	}
}

func (p *screenshotsPlugin) IPCCommands() []PluginIPCCommand {
	return []PluginIPCCommand{
		{
			Name:     "screenshot",
			ReadOnly: false,
			Run: func(wm *PapyrWM, req ipcRequest) (json.RawMessage, error) {
				res, err := p.captureAndSave(wm, req.Target)
				if err != nil {
					return nil, err
				}
				return json.Marshal(res)
			},
		},
	}
}
