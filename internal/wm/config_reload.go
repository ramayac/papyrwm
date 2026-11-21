package wm

import (
	"fmt"
	"log"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgbutil"
	"github.com/jezek/xgbutil/keybind"
	"github.com/jezek/xgbutil/mousebind"
	"github.com/jezek/xgbutil/xevent"
)

// ---------------------------------------------------------------------------
// Configuration hot-reload
// ---------------------------------------------------------------------------

// applyConfig validates and applies a new configuration at runtime.
// If any validation fails, the old config is preserved and an error is returned.
// On success, colours, gaps, ratios, and keybindings are updated without
// restarting the WM.
func (wm *PapyrWM) applyConfig(newCfg Config) error {
	prepared, err := wm.prepareConfig(newCfg)
	if err != nil {
		return err
	}
	wm.commitConfig(prepared)
	return nil
}

// preparedConfig owns any fonts opened during preparation until commit or release.
type preparedConfig struct {
	cfg        Config
	theme      Theme
	font       *titleFont
	pickerFont *titleFont // Replacement for an open picker whose font changed.
}

// release closes resources prepared for a configuration that is not committed.
func (p preparedConfig) release(wm *PapyrWM) {
	if p.font != wm.titleFont {
		wm.closeTextFont(p.font)
	}
	wm.closeTextFont(p.pickerFont)
}

func (wm *PapyrWM) prepareConfig(newCfg Config) (preparedConfig, error) {
	// Phase 1: Validate everything before applying anything.
	fillConfigDefaults(&newCfg)
	if err := validateWidthRatios(newCfg.WidthRatios); err != nil {
		return preparedConfig{}, err
	}
	if err := validateWorkspaces(newCfg.Workspaces); err != nil {
		return preparedConfig{}, err
	}
	if newCfg.AnimationDurationMs < 0 || newCfg.AnimationDurationMs > 5000 {
		return preparedConfig{}, fmt.Errorf("animation_duration_ms out of range [0, 5000]")
	}

	theme, err := resolveTheme(newCfg)
	if err != nil {
		return preparedConfig{}, err
	}
	font, err := wm.prepareTitleFont(theme)
	if err != nil {
		return preparedConfig{}, err
	}
	prepared := preparedConfig{cfg: newCfg, theme: theme, font: font}
	if wm.picker != nil && wm.picker.font.spec != theme.Font {
		if prepared.pickerFont, err = wm.openTextFont(theme.Font); err != nil {
			prepared.release(wm)
			return preparedConfig{}, err
		}
	}
	return prepared, nil
}

func (wm *PapyrWM) commitConfig(prepared preparedConfig) {
	newCfg, theme, font := prepared.cfg, prepared.theme, prepared.font
	// Phase 2: Check if keybindings changed (requires re-grab).
	oldCfg := wm.Cfg
	keysChanged := oldCfg.Keys != newCfg.Keys || oldCfg.Mouse != newCfg.Mouse || oldCfg.Workspaces != newCfg.Workspaces

	// Phase 3: Apply non-keybinding changes.
	wm.cancelFramePress()
	wm.invalidateAnimation()
	oldFont := wm.titleFont
	wm.Cfg = newCfg
	wm.setTheme(theme)
	if wm.picker != nil {
		wm.picker.err = ""
		if prepared.pickerFont != nil {
			wm.closeTextFont(wm.picker.font)
			wm.picker.setFont(prepared.pickerFont)
		}
	}
	wm.titleFont = font
	if oldFont != font {
		wm.closeTextFont(oldFont)
	}

	// Resize workspace list if configured workspace count changed, and clamp
	// per-window ratio indices across all workspaces.
	wm.resizeWorkspaces(newCfg.Workspaces)
	maxIdx := len(newCfg.WidthRatios) - 1
	for _, ws := range wm.Workspaces {
		ws.ClampRatios(maxIdx)
	}

	// Phase 4: Re-grab keys if bindings changed.
	if keysChanged && wm.X != nil {
		wm.registerBindings()
	}

	if wm.X != nil {
		wm.setupRootBackground()
	}
	wm.Relayout()

	wm.debugf("Config reloaded — gap=%d border=%d ratios=%v anim_ms=%d",
		wm.Cfg.Gap, wm.Cfg.BorderWidth, wm.Cfg.WidthRatios, wm.Cfg.AnimationDurationMs)
	log.Println("Configuration reloaded successfully.")
}

// registerBindings detaches and re-attaches all key/mouse grabs from wm.Cfg.
// Must be called from the main event loop goroutine.
func (wm *PapyrWM) registerBindings() {
	wm.debugf("Config: registering keybindings")
	keybind.Detach(wm.X, wm.X.RootWin())
	mousebind.Detach(wm.X, wm.X.RootWin())

	root := wm.X.RootWin()
	cfg := wm.Cfg

	// Re-attach keyboard bindings.
	keys := []struct {
		name, key string
		run       func()
	}{
		{"ThemePicker", cfg.Keys.ThemePicker, func() {
			if err := wm.openThemePicker(); err != nil {
				log.Printf("Theme picker: %v", err)
			}
		}},
		{"Terminal", cfg.Keys.Terminal, func() {
			for _, term := range wm.Cfg.Terminals {
				err := wm.launch(term)
				if err == nil {
					log.Printf("Launched terminal: %s", term)
					return
				}
				log.Printf("Terminal '%s' not available: %v", term, err)
			}
			log.Println("ERROR: No terminal found")
		}},
		{"Runner", cfg.Keys.Runner, func() {
			for _, r := range wm.Cfg.Runners {
				if err := wm.launch(r); err == nil {
					log.Printf("Launched runner: %s", r)
					return
				}
			}
			log.Println("No runner found — install dmenu, rofi, or wofi")
		}},
		{"FocusLeft", cfg.Keys.FocusLeft, wm.ScrollLeft},
		{"FocusRight", cfg.Keys.FocusRight, wm.ScrollRight},
		{"CycleWidth", cfg.Keys.CycleWidth, wm.CycleWidth},
		{"SaveSession", cfg.Keys.SaveSession, func() {
			if err := wm.SaveSession(); err != nil {
				log.Printf("SaveSession FAILED: %v", err)
			}
		}},
		{"Quit", cfg.Keys.Quit, wm.Quit},
		{"ClearSession", cfg.Keys.ClearSession, wm.ClearSession},
		{"CloseWindow", cfg.Keys.CloseWindow, wm.CloseFocusedWindow},
	}
	for _, k := range keys {
		if err := keybind.KeyPressFun(func(xu *xgbutil.XUtil, e xevent.KeyPressEvent) {
			wm.debugf("Key: %s (%s)", k.name, k.key)
			k.run()
		}).Connect(wm.X, root, k.key, true); err != nil {
			log.Printf("Register %s shortcut %q: %v", k.name, k.key, err)
		}
	}

	// Workspace switching (Mod4-1..9, Mod4-0) and moving focused window (Mod4-Shift-1..9, Mod4-Shift-0).
	wsKeys := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "0"}
	wsCount := len(wm.Workspaces)
	if wsCount == 0 {
		wsCount = cfg.Workspaces
	}
	for i := 0; i < wsCount && i < len(wsKeys); i++ {
		idx := i
		switchKey := "Mod4-" + wsKeys[i]
		if err := keybind.KeyPressFun(func(_ *xgbutil.XUtil, _ xevent.KeyPressEvent) {
			wm.debugf("Key: SwitchWorkspace %d (%s)", idx+1, switchKey)
			wm.SwitchWorkspace(idx)
		}).Connect(wm.X, root, switchKey, true); err != nil {
			log.Printf("Register SwitchWorkspace %d shortcut %q: %v", idx+1, switchKey, err)
		}
		moveKey := "Mod4-Shift-" + wsKeys[i]
		if err := keybind.KeyPressFun(func(_ *xgbutil.XUtil, _ xevent.KeyPressEvent) {
			wm.debugf("Key: MoveToWorkspace %d (%s)", idx+1, moveKey)
			wm.MoveFocusedToWorkspace(idx)
		}).Connect(wm.X, root, moveKey, true); err != nil {
			log.Printf("Register MoveToWorkspace %d shortcut %q: %v", idx+1, moveKey, err)
		}
	}

	// Re-attach mouse bindings.
	for _, b := range []struct {
		name, button string
		run          func()
	}{
		{"ScrollRight", cfg.Mouse.ScrollRight, wm.ScrollRight},
		{"ScrollLeft", cfg.Mouse.ScrollLeft, wm.ScrollLeft},
	} {
		mousebind.ButtonPressFun(func(xu *xgbutil.XUtil, e xevent.ButtonPressEvent) {
			wm.debugf("Mouse: %s (%s)", b.name, b.button)
			b.run()
		}).Connect(wm.X, root, b.button, false, true)
	}

	mousebind.ButtonPressFun(func(xu *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		clickIdx := wm.findExactWindowIndexAt(e.RootX)
		wm.debugf("Mouse: DragStart (%s) rootX=%d → idx=%d", cfg.Mouse.DragReorder, e.RootX, clickIdx)
		if clickIdx != -1 {
			wm.IsDragging = true
			wm.DragStartX = int(e.RootX)
			wm.DragWinIdx = clickIdx
			wm.FocusIdx = clickIdx
			wm.Relayout()
		}
	}).Connect(wm.X, root, cfg.Mouse.DragReorder, false, true)

	mousebind.ButtonPressFun(func(xu *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		clickIdx := wm.findWindowIndexAt(e.RootX)
		if clickIdx != -1 && clickIdx != wm.FocusIdx {
			wm.debugf("Mouse: ClickToFocus (%s) rootX=%d  %d→%d", cfg.Mouse.ClickToFocus, e.RootX, wm.FocusIdx, clickIdx)
			wm.focusAndAnimate(clickIdx)
		}
		xproto.AllowEvents(xu.Conn(), xproto.AllowReplayPointer, 0)
	}).Connect(wm.X, root, cfg.Mouse.ClickToFocus, true, true)
}
