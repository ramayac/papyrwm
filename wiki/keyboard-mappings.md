---
id: keyboard-mappings
title: Keyboard & Mouse Mappings
type: concept
lifecycle: current
description: "All keyboard and mouse bindings and frame control activation."
created: "2026-08-02"
updated: "2026-10-26"
tags: [keybindings, mouse]
---
# Keyboard & Mouse Mappings

**Feature:** All keybindings and mouse bindings  
**Implemented:** day one (expanded 2026-08-02)  
**Files:** [`config.go`](../internal/wm/config.go), [`config_reload.go`](../internal/wm/config_reload.go) (`registerBindings`), [`main.go`](../internal/wm/main.go) (desktop scroll)

## Overview

PapyrWM is designed for keyboard-driven workflows (a core PaperWM principle).
Navigation, window management, and app launching are all accessible without
touching the mouse. Mouse bindings provide a tactile alternative for
scrolling and reordering.

---

## Keyboard bindings

All keyboard shortcuts use the `Super` key (`Mod4` = Windows/Command key)
as the primary modifier.

### Configurable keys

These can be changed in `~/.config/papyrwm/config.json` under the `keys`
section.

| Config key | Default binding | Action |
|---|---|---|
| `terminal` | `Mod4-Return` | Launch terminal (tries `terminals` list in order) |
| `runner` | `Mod4-d` | Open application runner (`dmenu_run` → `rofi` → `wofi`) |
| `theme_picker` | `Mod4-t` | Open live theme picker above normal/fullscreen windows |
| `focus_left` | `Mod4-h` | Focus previous window (scroll ribbon left) |
| `focus_right` | `Mod4-l` | Focus next window (scroll ribbon right) |
| `cycle_width` | `Mod4-w` | Cycle window width (25% → 33% → 50% → 75% → 25% …) |
| `save_session` | `Mod4-Shift-s` | Save current workspace to `session.json` |
| `quit` | `Mod4-Shift-q` | Quit PapyrWM (saves session first) |
| `clear_session` | `Mod4-Shift-Delete` | Clear session (close all windows + delete session file) |
| `close_window` | `Mod4-Shift-c` | Close focused window |

### Theme picker

**Super+T** opens the keyboard-only theme list. **Up/Down** applies and saves
each successful selection immediately; **Enter/Escape** closes without undoing
the last selection. The `*` marks the active theme. Ordinary application keys
are captured while the picker is open, and client focus is restored on close.

Built-in and user themes share one alphabetical list. Existing appearance
overrides remain in effect; incompatible or malformed themes and failed
config saves show an error and preserve the previous working theme.
See [live theme picker](../README.md#live-theme-picker) for persistence details.

### Frame button actions

Each window frame has four clickable corner buttons (see
[`frame-decorations.md`](frame-decorations.md)). Their actions cannot be remapped;
a theme's `buttons` (or `appearance.buttons`) only chooses which control sits
in which corner. The default layout is:

| Button | Position | Action |
|---|---|---|
| Minimize | Top-left | Collapse window to narrow strip |
| Close | Top-right | Send `WM_DELETE_WINDOW` |
| Slide left | Bottom-left | Swap window one position left in the ribbon |
| Slide right | Bottom-right | Swap window one position right in the ribbon |

`win31` (the default) uses larger beveled controls in the caption and bottom
bar. Primary-button release inside the original control activates it once;
release outside cancels. Explicit `papyr` retains its 8px corner controls and
press-time activation. Theme selection does not rebind shortcuts or Super-drag.

### Keybinding syntax

xgbutil modifier syntax, using X11 keysym names:

| Token | Meaning |
|---|---|
| `Mod4` | Super / Windows key |
| `Mod1` | Alt |
| `Control` | Ctrl |
| `Shift` | Shift |
| `Return` | Enter |
| `Tab` | Tab |
| `h`, `l`, `w`, `f`, `d`, `s` | Letter keys (lowercase) |

Modifiers are joined with `-`: `Mod4-Shift-s`, `Mod4-Return`, `Control-Mod1-t`.

Key names follow [X11 keysym names](https://www.cl.cam.ac.uk/~mgk25/ucs/keysyms.txt)
(lowercase).

### Hardcoded fallbacks

The terminal list and runner list are both configurable in `config.json`.

| Behaviour | Config key | Details |
|---|---|---|
| **Terminal fallback list** | `terminals` | Configurable list, defaults to `konsole` → `st` → `alacritty` → `xterm` |
| **Runner fallback list** | `runners` | Configurable list, defaults to `dmenu_run` → `rofi -show run` → `wofi --show drun` |

The keybinding itself is always configurable.

---

## Mouse bindings

Mouse bindings are **configurable** via the `mouse` section in `config.json`
(`scroll_right` `Mod4-5`, `scroll_left` `Mod4-4`, `drag_reorder` `Mod4-1`,
`click_to_focus` `1`). For keybinding syntax details, see above. Only the bare
desktop scroll below is fixed.

| Button number | Physical action |
|---|---|
| `1` | Left click |
| `4` | Scroll up |
| `5` | Scroll down |

### Navigation (scroll wheel)

| Binding | Action |
|---|---|
| `Super + Scroll Down` (Button 5 + Mod4) | Scroll ribbon right (next window) |
| `Super + Scroll Up` (Button 4 + Mod4) | Scroll ribbon left (previous window) |
| `Scroll Down` (Button 5, no modifier) | Scroll ribbon right |
| `Scroll Up` (Button 4, no modifier) | Scroll ribbon left |

Bare scroll (no modifier) works on the root window background — useful for
quick navigation without reaching for the keyboard.

### Drag-to-reorder

| Binding | Action |
|---|---|
| `Super + Left Click + Drag` (Button 1 + Mod4) | Drag a window horizontally to swap its position in the ribbon |

Hold `Super`, click a window, and drag left or right. When you cross the
midpoint of an adjacent window's strip, the windows swap positions. Release
to confirm.

The drag threshold is dynamic: half of the adjacent window's current strip
width. This keeps swap behavior consistent when windows have different width
ratios.

---

## Modifier reference

| Modifier string | Key |
|---|---|
| `Mod4` | Super (Windows / Command) |
| `Mod1` | Alt |
| `Control` | Ctrl |
| `Shift` | Shift |
| `Mod2` | Num Lock |
| `Mod3` | Caps Lock (rarely used) |
| `Mod5` | Scroll Lock (rarely used) |

Common combinations:

| String | Result |
|---|---|
| `Mod4-h` | Super + H |
| `Mod4-Shift-s` | Super + Shift + S |
| `Mod4-Return` | Super + Enter |
| `Control-Mod1-t` | Ctrl + Alt + T |

---

## Design decisions

- **Mouse bindings use raw X11 button numbers** (`1`, `4`, `5`) in the
  `mouse` config strings. The bare desktop scroll is hardcoded to buttons
  4/5 and only fires on the empty root, so applications keep their wheel.
- **Bare scroll works without Super** — matches PaperWM's philosophy of
  fluid, input-agnostic navigation. You can pan with just the scroll wheel
  on empty desktop space.
- **No touchpad gesture support** — requires XInput2 extension (see
  [`paperwm-concepts.md`](paperwm-concepts.md), section 4). Deferred indefinitely.
- **No remapping of modifier keys** — `Mod4` is always Super. If your
  keyboard layout uses a different modifier, you'd need to change it at
  the X11 level (`xmodmap`/`setxkbmap`), not in PapyrWM config.

## See also

- [`cyclic-width.md`](cyclic-width.md) — cycle width keybinding details
- [`cursor.md`](cursor.md) — mouse cursor configuration
- [`frame-decorations.md`](frame-decorations.md) — frame button design
