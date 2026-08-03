# Cyclic Width Ratios

**Feature:** PaperWM-style cyclic window width cycling  
**Implemented:** 2026-08-02  
**Files:** `layout.go`, `config.go`, `main.go`

## Overview

Replaces the old binary `ToggleWider` (50% ↔ 95%) with PaperWM's cyclic
width model. Pressing the cycle keybinding advances through four preset
screen-width ratios in a loop.

## Ratios

| Step | Ratio | 1280×720 screen | 1920×1080 screen |
|---|---|---|---|
| 1 | 25% (¼) | ~288 px | ~448 px |
| 2 | 33% (⅓) | ~395 px | ~608 px |
| 3 | 50% (½) | ~608 px | ~928 px |
| 4 | 75% (¾) | ~928 px | ~1408 px |

After 75%, the cycle wraps back to 25%.

## Keybindings

| Shortcut | Action |
|---|---|
| `Super + W` | Cycle width (25% → 33% → 50% → 75% → 25% …) |
| `Super + F` | Same (deprecated alias, kept for backward compat) |

## Config

```json
{
  "keys": {
    "cycle_width": "Mod4-w",
    "toggle_wider": "Mod4-f"
  }
}
```

Both keys trigger the same `CycleWidth()` function. `toggle_wider` is
retained so existing configs don't break.

## How it works

1. `widthRatioIdx` (0–3) tracks the current preset position
2. `CycleWidth()` increments the index, recomputes `WinWidth`, triggers
   the minimap, and animates the camera to re-center
3. `computeWinWidth()` reads `widthRatios[wm.widthRatioIdx]` and multiplies
   by `ScreenWidth` minus gaps

## Design decisions

- **Global width, not per-window.** All windows share the same width ratio.
  Per-window width memory would require a column model (deferred — see
  `wiki/paperwm-concepts.md`).
- **Camera re-centers on cycle.** Width changes shift the strip width, so
  the camera animates to keep the focused window centered.
- **Minimap fires on cycle.** Same as any navigation event — gives visual
  feedback that the width changed.
