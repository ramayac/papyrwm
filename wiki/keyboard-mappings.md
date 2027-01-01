---
status: current
description: "All keyboard and mouse bindings and frame control activation."
created: 2026-08-02
updated: 2026-12-31
tags: [keybindings, mouse]
---
# Keyboard & Mouse Mappings

**Feature:** All keybindings and mouse bindings  
**Implemented:** day one (expanded 2026-08-02, workspaces 2026-11-20)  
**Files:** `config.go`, `config_reload.go`, `main.go`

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
| `plugins` | `Mod4-p` | Open interactive Plugins & Mods drawer (Space toggles + saves; Enter/Esc closes) |
| `theme_picker` | `Mod4-t` | Open live theme picker (`theme_picker` plugin) |
| `window_overview` | `Mod4-o` | Open searchable cross-workspace window jump list (`window_overview` plugin) |
| `minimap` | `Mod4-m` | Toggle or flash the workspace & 1D ribbon minimap HUD (`minimap` plugin) |
| `screenshot` | `Print` | Save full-screen PNG screenshot (`screenshots` plugin) |
| `screenshot_window` | `Mod4-Print` | Save focused-window PNG screenshot (`screenshots` plugin) |
| `debug_snapshot` | `Mod4-F12` | Save live diagnostic JSON snapshot (`debug_session` plugin, opt-in) |
| `spawn_test_window` | `Mod4-F9` | Spawn a coloured test window (`spawn_test_windows` plugin, opt-in) |
| `ui_test_window` | `Mod4-F10` | Open interactive FT2 UI Component Test Bench (`ui_test_window` plugin, opt-in) |
| `focus_left` | `Mod4-h` | Focus previous window (and center camera on it) |
| `focus_right` | `Mod4-l` | Focus next window (and center camera on it) |
| `pan_left` | `Mod4-Left` | Pan ribbon left without moving keyboard focus |
| `pan_right` | `Mod4-Right` | Pan ribbon right without moving keyboard focus |
| `pan_home` | `Mod4-Home` | Pan to beginning of ribbon without moving focus |
| `pan_end` | `Mod4-End` | Pan to end of ribbon without moving focus |
| `workspace_prev` | `Mod4-Up` | Switch to workspace above (`ActiveWS - 1`, `workspaces` plugin) |
| `workspace_next` | `Mod4-Down` | Switch to workspace below (`ActiveWS + 1`, `workspaces` plugin) |
| `move_left` | `Mod4-Shift-Left` | Slide focused window one slot left in the ribbon |
| `move_right` | `Mod4-Shift-Right` | Slide focused window one slot right in the ribbon |
| `move_workspace_prev` | `Mod4-Shift-Up` | Move focused window to workspace above (`workspaces` plugin) |
| `move_workspace_next` | `Mod4-Shift-Down` | Move focused window to workspace below (`workspaces` plugin) |
| `cycle_width` | `Mod4-w` | Cycle window width (25% → 33% → 50% → 75% → 25% …) |
| `reload` | `Mod4-Control-r` | Live-reload `config.json` without restarting |
| `restart` | `Mod4-Shift-r` | Restart PapyrWM in-place (preserves open windows & workspaces) |
| `save_session` | `Mod4-Shift-s` | Save all workspaces to `session.json` |
| `quit` | `Mod4-Shift-q` | Quit PapyrWM (saves session first) |
| `clear_session` | `Mod4-Shift-Delete` | Clear session (close all windows across all workspaces + delete session file) |
| `close_window` | `Mod4-Shift-c` | Close focused window |

### Workspace keys

Workspace count defaults to 5 and is configurable via `workspaces` (1–10) in `config.json`.

| Binding | Action |
|---|---|
| `Mod4-1` … `Mod4-9`, `Mod4-0` | Switch to workspace 1 … 10 |
| `Mod4-Shift-1` … `Mod4-Shift-9`, `Mod4-Shift-0` | Move focused window to workspace 1 … 10 |
| `Mod4-Up` / `Mod4-Down` | Switch to workspace above / below |
| `Mod4-Shift-Up` / `Mod4-Shift-Down` | Move focused window to workspace above / below |

### Theme picker

**Super+T** opens the live theme list. **Up/Down** (or clicking a row) applies and saves
each successful selection immediately; **Enter**, **Escape**, or **Exit** closes without undoing
the last selection. The lit 3D diamond radio indicator marks the active theme. Ordinary application keys
are captured while the picker is open, and client focus is restored on close.

Built-in and user themes share one alphabetical list. Existing appearance
overrides remain in effect; incompatible or malformed themes and failed
config saves show an error and preserve the previous working theme.
See [live theme picker](../README.md#live-theme-picker) for persistence details.

### Frame button actions

Each window frame has four clickable buttons (see
[`frame-decorations.md`](frame-decorations.md)). Their actions are fixed, while
their placement across the four frame zones (`title_left`, `title_right`,
`bottom_left`, `bottom_right`) is configurable per theme or via
`appearance.buttons` in `config.json`:

| Button | Default `win31` / `papyr` position | Default `windowmaker` / `fasttracker` position | Action |
|---|---|---|---|
| Minimize (`collapse`) | Top-left | Title bar, far left | Collapse window to narrow strip |
| Close (`close`) | Top-right | Title bar, far right | Send `WM_DELETE_WINDOW` |
| Slide left (`left`) | Bottom-left | Title bar, after collapse | Swap window one position left in the ribbon |
| Slide right (`right`) | Bottom-right | Title bar, before close | Swap window one position right in the ribbon |

`fasttracker` (the default), `win31`, and `windowmaker` use beveled controls in
the caption/bottom bars. Primary-button release inside the original control
activates it once; release outside cancels. Explicit `papyr` retains its 8px
corner controls and press-time activation. Theme selection does not rebind
shortcuts or Super-drag.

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

Mouse bindings are **configurable** via the `mouse` section in `config.json`.
For keybinding syntax details, see above.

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

- **Mouse bindings are configurable** — set via `mouse` (`scroll_right`,
  `scroll_left`, `drag_reorder`, `click_to_focus`) in `config.json` using
  xgbutil button strings (e.g. `"Mod4-5"`, `"Mod4-1"`, `"1"`).
- **Bare scroll works without Super** — matches PaperWM's philosophy of
  fluid, input-agnostic navigation. You can pan with just the scroll wheel
  on empty desktop space.
- **No touchpad gesture support** — requires XInput2 extension; deferred indefinitely.
- **No remapping of modifier keys** — `Mod4` is always Super. If your
  keyboard layout uses a different modifier, you'd need to change it at
  the X11 level (`xmodmap`/`setxkbmap`), not in PapyrWM config.

## See also

- [`plugin-system.md`](plugin-system.md) — `Mod4-p` Plugins drawer and per-plugin shortcuts
- [`cyclic-width.md`](cyclic-width.md) — cycle width keybinding details
- [`frame-decorations.md`](frame-decorations.md) — frame button design
