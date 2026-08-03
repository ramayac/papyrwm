# Minimap Position Bar

**Feature:** Transient contextual minimap during navigation  
**Implemented:** 2026-08-02  
**Files:** `layout.go`, `config.go`, `main.go`

## Overview

A thin bar (4px) appears at the bottom of the screen whenever you navigate
the ribbon — keyboard, mouse scroll, or width cycling. Each window in the
ribbon is shown as a small coloured block. The focused window is highlighted.

The minimap auto-hides after 1.5 seconds (configurable).

## Visual design

```
┌──────────────────────────────────────────────────┐
│                                                  │
│   [terminal]  [browser]  [editor]  [chat]        │  ← windows
│                                                  │
│                                                  │
│  ▓▓▒▒░░░░                                      │  ← minimap (4px bar)
└──────────────────────────────────────────────────┘
   ▲ active        ▲ inactive blocks
```

- **Active block:** rendered with `border_active` colour (gold `#FFD700`)
- **Inactive blocks:** rendered with `border_inactive` colour (dim gold `#996515`)
- **Bar height:** 4px
- **Bar margin:** 8px from screen edges
- **Block gap:** 2px between blocks
- **Blocks auto-size** to fill the bar width evenly

## Triggers

The minimap appears on:

| Event | Triggered by |
|---|---|
| Keyboard navigation | `Super + H` / `Super + L` |
| Mouse wheel pan | `Super + Scroll` or bare scroll |
| Width cycling | `Super + W` / `Super + F` |
| Drag-to-reorder | `Super + Click + Drag` |

It does **not** appear on:
- New window mapping (would be annoying during session restore)
- Window closing

## Config

```json
{
  "minimap_duration_ms": 1500
}
```

| Value | Effect |
|---|---|
| `1500` (default) | 1.5 second display |
| `0` | Disabled entirely |
| `5000` | 5 seconds for slower machines |

## Implementation notes

- Draws directly on the **root window** using X11 `PolyFillRectangle`
- Creates a new GC each frame (transient — only 1–2 frames per navigation event)
- No compositing needed — just simple rectangle fills
- The timer callback checks `wm.X != nil` for test safety
- May briefly overlap wallpaper setters (`feh`/`nitrogen`) — acceptable
  since the minimap is transient and wallpaper apps redraw on expose

## Design decisions

- **Root window drawing** (not a dedicated overlay window) — simpler, no
  window management overhead. Tradeoff: can't do transparency.
- **Transient only** — permanent minimap would need damage tracking and
  redraw on expose events. Not worth the complexity for a ~600 line WM.
- **No per-column grouping** — each window gets its own block. With the
  column model (deferred), blocks would group by column.
