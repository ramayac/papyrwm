# Margins & Borders

**Feature:** Gaps and border-width configuration  
**Implemented:** day one  
**Files:** `config.go`, `layout.go`

## Overview

PapyrWM uses two configurable spacing values to separate windows visually:
a **gap** and a **border width**. For framed windows, the visible outer size
is the client content plus frame decorations (8px on each side), and the gap
is applied between neighboring strips.

## Visual layout

```
┌── screen edge ─────────────────────────────────────┐
│                                                    │
│  gap (top)                                         │
│  ┌── border (border_width px) ────────────────┐    │
│  │                                              │    │
│  │              window content                  │    │
│  │                                              │    │
│  └──────────────────────────────────────────────┘    │
│  gap (bottom)                                        │
│                                                      │
│         ← gap → [window A] ← gap → [window B]        │
│                                                      │
└──────────────────────────────────────────────────────┘
```

## Config

```json
{
  "gap": 16,
  "border_width": 3
}
```

| Key | Default | Range | Description |
|---|---|---|---|
| `gap` | `16` | 0–∞ px | Space between screen edges, between windows, and around borders |
| `border_width` | `3` | 0–∞ px | X11 frame border drawn around each window |

## How they interact

### Vertical space

```
windowHeight = ScreenHeight - (gap × 2) - (border_width × 2) - (buttonBarHeight × 2)
```

The available height for a window's **content area** is the full screen
height minus top/bottom gaps, top/bottom borders, and the frame button
bars (8px each). The gap sits between
the screen edge and the border, giving each window breathing room.

### Horizontal space

```
frameOuterWidth = contentWidth + (2 × buttonSize)   // framed windows
stripWidth      = frameOuterWidth + gap
```

Each window occupies a strip in the ribbon. For framed windows, strip width
uses the frame's true outer width plus one trailing gap. With two 50% windows,
`stripWidth(0) + stripWidth(1) == ScreenWidth`.

### Window positioning

```
screenX = gap + (idx × stripWidth) - cameraX
screenY = gap
```

- **X position:** starts at `gap` from the left screen edge, then each
  subsequent window is offset by cumulative strip widths, minus the camera
  offset
- **Y position:** always starts at `gap` from the top — windows are
  top-aligned

## Effect of zero values

| Setting | Effect |
|---|---|
| `"gap": 0` | Windows touch screen edges and each other — no breathing room |
| `"border_width": 0` | No visible window frame — active/inactive state is invisible |

Setting both to zero produces a seamless ribbon of content-abutting windows
with no visual separation.

## Effect of large values

| Setting | Effect |
|---|---|
| `"gap": 64` | Wide spacing — "gallery wall" aesthetic, fewer windows visible at once |
| `"border_width": 10` | Thick frame — highly visible focus indicator, but eats screen real estate |

## Width ratio interaction

The gap is subtracted *after* computing the window content width from the
ratio, so the formula is:

```
contentWidth = (ScreenWidth × ratio) - (gap × 2)
```

At 50% width on a 1920px screen with `gap=16`:
```
contentWidth = (1920 × 0.50) - 32 = 928 px
```

## Design decisions

- **Gap is uniform** (same value for top, bottom, left, right) — simpler
  config, cleaner aesthetic. PaperWM uses a single gap value too.
- **Border is drawn by X server** — not an overlay. This means the border
  is part of the window's configured geometry, not a separate decoration.
- **No per-window overrides** — all windows share the same gap and border.
  Per-window spacing would require a column model (deferred).

## See also

- [`colors.md`](colors.md) — border colour configuration
- [`cyclic-width.md`](cyclic-width.md) — width ratio × gap interaction
- [`frame-decorations.md`](frame-decorations.md) — frame button bars effect on height
