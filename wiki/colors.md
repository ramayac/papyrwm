# Colors

**Feature:** Window border and background colour configuration  
**Implemented:** day one  
**Files:** `config.go`, `main.go`

## Overview

PapyrWM uses three colours: a solid **background** fill for the root window,
an **active border** colour for the focused window, and an **inactive border**
colour for all other windows. Colours are specified as exactly 6-digit hex
strings, with an optional leading `#`.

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

Exactly 6 hexadecimal digits, case-insensitive. A leading `#` is accepted.

| Example | Colour |
|---|---|
| `000000` | Black |
| `FFFFFF` | White |
| `FFD700` | Gold |
| `00AFFF` | Cyan |
| `1a1a2e` | Dark navy |
| `FF0000` | Red |

The `parseHexColour()` function in `config.go` trims an optional leading `#`,
requires exactly 6 hex digits, then parses with `strconv.ParseUint(..., 16, 24)`.
The high byte is automatically set to `0xFF` (fully opaque) so colours
display correctly on both 24-bit and 32-bit (ARGB) visuals.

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

With frame decorations (see [`frame-decorations.md`](frame-decorations.md)), the entire
frame background is painted with the active colour, and the button
icons/checkerboard texture are drawn on top in the `background` colour.

### Unfocused windows

All other tiled windows get the `border_inactive` colour. The default is a
dimmer shade of gold (`996515` vs `FFD700`) so the active/inactive
distinction is clear but not harsh.

With frame decorations, unfocused frames use the inactive colour as their
background.

## Design decisions

- **No colour for scratch layer** — the scratch layer is deferred (see
  [`paperwm-concepts.md`](paperwm-concepts.md)). When implemented, it would get its own
  colour config key.
- **Exact 6-digit hex only** — optional `#` prefix accepted, but no 3-digit
  shorthand (`FFF`) and no named colours (`"gold"`). This keeps the parser
  strict and the config unambiguous.
- **Solid colours only** — no gradients, no transparency, no RGBA. PapyrWM
  doesn't do compositing. See [`wontdo.md`](wontdo.md) for why.
- **Alpha prefix** — `parseHexColour()` prepends `0xFF` to every colour
  so it renders opaque on 32-bit (ARGB) visuals. This avoids invisible
  borders/frames on transparency-capable X11 visuals. See
  [`lessons.md`](lessons.md) (lesson 2) for the bug that motivated this.

## See also

- [`frame-decorations.md`](frame-decorations.md) — frame decoration design
- [`margins.md`](margins.md) — border width and gap configuration
- [`lessons.md`](lessons.md) — 32-bit visual transparency bug
