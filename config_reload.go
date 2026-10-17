package main

import (
	"fmt"
	"log"
	"strings"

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
	// Phase 1: Validate everything before applying anything.
	if _, err := parseHexColour(newCfg.Colors.Background); err != nil {
		return fmt.Errorf("invalid colours.background: %w", err)
	}
	if _, err := parseHexColour(newCfg.Colors.BorderActive); err != nil {
		return fmt.Errorf("invalid colours.border_active: %w", err)
	}
	if _, err := parseHexColour(newCfg.Colors.BorderInactive); err != nil {
		return fmt.Errorf("invalid colours.border_inactive: %w", err)
	}
	for i, r := range newCfg.WidthRatios {
		if r <= 0.0 || r > 1.0 {
			return fmt.Errorf("invalid width_ratios[%d]=%.2f — must be in (0.0, 1.0]", i, r)
		}
	}
	if newCfg.AnimationDurationMs < 0 || newCfg.AnimationDurationMs > 5000 {
		return fmt.Errorf("animation_duration_ms out of range [0, 5000]")
	}

	// Preserve defaults for empty mouse bindings.
	if newCfg.Mouse.ScrollRight == "" {
		newCfg.Mouse.ScrollRight = "Mod4-5"
	}
	if newCfg.Mouse.ScrollLeft == "" {
		newCfg.Mouse.ScrollLeft = "Mod4-4"
	}
	if newCfg.Mouse.DragReorder == "" {
		newCfg.Mouse.DragReorder = "Mod4-1"
	}
	if newCfg.Mouse.ClickToFocus == "" {
		newCfg.Mouse.ClickToFocus = "1"
	}
	if len(newCfg.Runners) == 0 {
		newCfg.Runners = []string{"dmenu_run", "rofi -show run", "wofi --show drun"}
	}
	if len(newCfg.Terminals) == 0 {
		newCfg.Terminals = []string{"konsole", "st", "alacritty", "xterm"}
	}

	// Phase 2: Check if keybindings changed (requires re-grab).
	oldCfg := wm.Cfg
	keysChanged := oldCfg.Keys != newCfg.Keys || oldCfg.Mouse != newCfg.Mouse

	// Phase 3: Apply non-keybinding changes.
	wm.Cfg = newCfg

	bg, _ := parseHexColour(newCfg.Colors.Background)
	ba, _ := parseHexColour(newCfg.Colors.BorderActive)
	bi, _ := parseHexColour(newCfg.Colors.BorderInactive)
	wm.BgColor = bg
	wm.BorderActive = ba
	wm.BorderInactive = bi

	// Clamp per-window ratio indices if the new ratio list is shorter.
	maxIdx := len(newCfg.WidthRatios) - 1
	for win, idx := range wm.winWidthRatioIdx {
		if idx > maxIdx {
			wm.winWidthRatioIdx[win] = maxIdx
		}
	}
	if wm.widthRatioIdx > maxIdx {
		wm.widthRatioIdx = maxIdx
	}

	// Phase 4: Re-grab keys if bindings changed.
	if keysChanged {
		wm.reregisterKeybindings()
	}

	wm.WinWidth = wm.computeWinWidth()
	wm.setupRootBackground()
	wm.Relayout()

	wm.debugf("Config reloaded — gap=%d border=%d ratios=%v anim_ms=%d",
		wm.Cfg.Gap, wm.Cfg.BorderWidth, wm.Cfg.WidthRatios, wm.Cfg.AnimationDurationMs)
	log.Println("Configuration reloaded successfully.")
	return nil
}

// reregisterKeybindings detaches all existing key/mouse grabs and re-attaches
// them using the current config. Called on config reload when bindings change.
// Must be called from the main event loop goroutine.
func (wm *PapyrWM) reregisterKeybindings() {
	wm.debugf("Config: re-registering keybindings")
	keybind.Detach(wm.X, wm.X.RootWin())
	mousebind.Detach(wm.X, wm.X.RootWin())

	root := wm.X.RootWin()
	cfg := wm.Cfg

	// Re-attach keyboard bindings.
	keybind.KeyPressFun(func(xu *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: Terminal (%s)", cfg.Keys.Terminal)
		for _, term := range cfg.Terminals {
			err := wm.Exec.Exec(term)
			if err == nil {
				log.Printf("Launched terminal: %s", term)
				return
			}
			log.Printf("Terminal '%s' not available: %v", term, err)
		}
		log.Println("ERROR: No terminal found")
	}).Connect(wm.X, root, cfg.Keys.Terminal, true)

	keybind.KeyPressFun(func(xu *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: Runner (%s)", cfg.Keys.Runner)
		for _, r := range cfg.Runners {
			parts := strings.Fields(r)
			if len(parts) > 0 {
				if err := wm.Exec.Exec(parts[0], parts[1:]...); err == nil {
					log.Printf("Launched runner: %s", r)
					return
				}
			}
		}
		log.Println("No runner found — install dmenu, rofi, or wofi")
	}).Connect(wm.X, root, cfg.Keys.Runner, true)

	keybind.KeyPressFun(func(xu *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: FocusLeft (%s)", cfg.Keys.FocusLeft)
		wm.ScrollLeft()
	}).Connect(wm.X, root, cfg.Keys.FocusLeft, true)

	keybind.KeyPressFun(func(xu *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: FocusRight (%s)", cfg.Keys.FocusRight)
		wm.ScrollRight()
	}).Connect(wm.X, root, cfg.Keys.FocusRight, true)

	keybind.KeyPressFun(func(xu *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: ToggleWider (deprecated) → CycleWidth")
		wm.CycleWidth()
	}).Connect(wm.X, root, cfg.Keys.ToggleWider, true)

	keybind.KeyPressFun(func(xu *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: CycleWidth (%s)", cfg.Keys.CycleWidth)
		wm.CycleWidth()
	}).Connect(wm.X, root, cfg.Keys.CycleWidth, true)

	keybind.KeyPressFun(func(xu *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: SaveSession (%s)", cfg.Keys.SaveSession)
		if err := wm.SaveSession(); err != nil {
			log.Printf("SaveSession FAILED: %v", err)
		}
	}).Connect(wm.X, root, cfg.Keys.SaveSession, true)

	keybind.KeyPressFun(func(xu *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: Quit (%s)", cfg.Keys.Quit)
		wm.Quit()
	}).Connect(wm.X, root, cfg.Keys.Quit, true)

	keybind.KeyPressFun(func(xu *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: ClearSession (%s)", cfg.Keys.ClearSession)
		wm.ClearSession()
	}).Connect(wm.X, root, cfg.Keys.ClearSession, true)

	keybind.KeyPressFun(func(xu *xgbutil.XUtil, e xevent.KeyPressEvent) {
		wm.debugf("Key: CloseWindow (%s)", cfg.Keys.CloseWindow)
		wm.CloseFocusedWindow()
	}).Connect(wm.X, root, cfg.Keys.CloseWindow, true)

	// Re-attach mouse bindings.
	mousebind.ButtonPressFun(func(xu *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		wm.debugf("Mouse: ScrollRight (%s)", cfg.Mouse.ScrollRight)
		wm.ScrollRight()
	}).Connect(wm.X, root, cfg.Mouse.ScrollRight, false, true)

	mousebind.ButtonPressFun(func(xu *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		wm.debugf("Mouse: ScrollLeft (%s)", cfg.Mouse.ScrollLeft)
		wm.ScrollLeft()
	}).Connect(wm.X, root, cfg.Mouse.ScrollLeft, false, true)

	mousebind.ButtonPressFun(func(xu *xgbutil.XUtil, e xevent.ButtonPressEvent) {
		clickIdx := wm.findWindowIndexAt(e.RootX)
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
