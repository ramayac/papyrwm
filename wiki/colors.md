# Colors

**Feature:** Window border and background colour configuration  
**Implemented:** day one  
**Files:** `config.go`, `main.go`

## Overview

PapyrWM uses three colours: a solid **background** fill for the root window,
an **active border** colour for the focused window, and an **inactive border**
colour for all other windows. Colours are specified as 6-digit hex strings
(no `#` prefix).

## Config

```json
{
  "colors": {
    "background": "000000",
    "border_active": "FFD700",
    "border_inactive": "996515"
  }
}
```

| Key | Default | What it colours |
|---|---|---|
| `background` | `000000` (black) | Root window fill behind all windows |
| `border_active` | `FFD700` (gold) | Border of the focused window |
| `border_inactive` | `996515` (dim gold) | Border of all unfocused windows |

## Colour format

6-digit hexadecimal, case-insensitive, no `#` prefix.

| Example | Colour |
|---|---|
| `000000` | Black |
| `FFFFFF` | White |
| `FFD700` | Gold |
| `00AFFF` | Cyan |
| `1a1a2e` | Dark navy |
| `FF0000` | Red |

The `parseHexColour()` function in `config.go` parses these via
`strconv.ParseUint(s, 16, 32)` — any valid 24-bit hex value works.

## Visual behaviour

### Root background

Set once at startup via `xproto.ChangeWindowAttributes` with `CwBackPixel`.
This fills the entire root window with a solid colour. If you use a
wallpaper setter (like `feh`) in your `autostart`, it will paint over this
background — the WM background only matters if you don't use a wallpaper.

### Focused window

The window with input focus gets the `border_active` colour. This is your
visual anchor — look for the gold (or your custom) border to know which
window will receive keystrokes.

### Unfocused windows

All other tiled windows get the `border_inactive` colour. The default is a
dimmer shade of gold (`996515` vs `FFD700`) so the active/inactive
distinction is clear but not harsh.

### Minimap

The minimap position bar reuses `border_active` and `border_inactive` for
its blocks:
- Current position block → `border_active` colour
- Other position blocks → `border_inactive` colour

## Design decisions

- **No colour for scratch layer** — the scratch layer is deferred (see
  `wiki/paperwm-concepts.md`). When implemented, it would get its own
  colour config key.
- **No colour for minimap background** — the minimap draws directly on the
  root window. Its "background" is whatever is behind it (wallpaper or
  root fill). Individual blocks provide the contrast.
- **6-digit hex only** — no `#` prefix, no 3-digit shorthand (`FFF`),
  no named colours (`"gold"`). This keeps the parser trivial (no
  dependencies) and the config unambiguous.
- **Solid colours only** — no gradients, no transparency, no RGBA. PapyrWM
  doesn't do compositing. See `wiki/wontdo.md` for why.
