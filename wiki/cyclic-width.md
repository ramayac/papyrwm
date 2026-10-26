---
id: cyclic-width
title: Cyclic Width Ratios
type: concept
lifecycle: current
description: "PaperWM-style cyclic window width ratios and per-window ratio mapping."
created: "2026-08-02"
updated: "2026-10-17"
tags: [layout, width]
sources:
  - file: internal/wm/layout.go
  - file: internal/wm/config.go
---
# Cyclic Width Ratios

**Feature:** PaperWM-style cyclic window width cycling  
**Implemented:** 2026-08-02  
**Updated:** 2026-08-04 (Per-window ratio index mapping)  
**Files:** `layout.go`, `config.go`, `main.go`

## Overview

Replaces the old binary `ToggleWider` (50% ↔ 95%) with PaperWM's cyclic
width model. Pressing the cycle keybinding advances through four preset
screen-width ratios in a loop for the currently focused window.

## Ratios

| Step | Ratio | 1280×720 screen | 1920×1080 screen |
|---|---|---|---|
| 1 | 25% (¼) | ~288 px | ~448 px |
| 2 | 33% (⅓) | ~395 px | ~608 px |
| 3 | 50% (½) | ~608 px | ~928 px |
| 4 | 75% (¾) | ~928 px | ~1408 px |

After 75%, the cycle wraps back to 25%.

> The values above are content widths. Framed outer width is content plus
> left/right theme extents: +8px for default `win31`, +16px for explicit `papyr`.
> Ribbon strip width is `outer + gap`; the camera centers this outer rectangle.
> Collapsed entries use their theme's minimum outer width instead of a ratio.

## Keybindings

| Shortcut | Action |
|---|---|
| `Super + W` | Cycle width (25% → 33% → 50% → 75% → 25% …) |

## Config

```json
{
  "keys": {
    "cycle_width": "Mod4-w"
  }
}
```

## How it works

1. `winWidthRatioIdx map[xproto.Window]int` tracks each window's independent ratio index (0–3).
2. `CycleWidth()` increments the ratio index for the focused window (`wm.Windows[wm.FocusIdx]`) and animates the camera to keep it centered.
3. Dynamic ribbon geometry helpers (`windowWidth(idx)`, `windowStripWidth(idx)`, and `ribbonX(idx)`) calculate variable positions and cumulative X offsets across windows of different widths.

## Design decisions

- **Per-window ratio index.** Each window independently tracks its width ratio. Cycling width on one window does not resize adjacent windows.
- **Camera re-centers on cycle.** Width changes shift the strip geometry, so the camera animates to keep the focused window centered on screen.

## See also

- [`keyboard-mappings.md`](keyboard-mappings.md) — keybinding reference
- [`margins.md`](margins.md) — width × gap interaction
- [`paperwm-concepts.md`](paperwm-concepts.md) — "Freedom of Width" design principle
