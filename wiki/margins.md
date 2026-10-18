---
status: current
description: "Gap, fallback border width and theme frame extents."
created: 2026-08-02
updated: 2026-10-17
tags: [layout, themes]
---
# Margins and frame extents

PapyrWM separates **gap**, fallback X11 **border width**, and theme-owned
**frame extents**. See [frame decorations](frame-decorations.md) and
[cyclic widths](cyclic-width.md).

```json
{
  "gap": 16,
  "border_width": 3,
  "appearance": {"theme": "win31"}
}
```

- `gap` is the top/side spacing and trailing space between ribbon entries.
- `border_width` controls the X11 border of an unframed fallback client. For
  compatibility, twice this value also remains a vertical layout allowance
  for framed clients. It is **not** the retro frame thickness.
- Theme extents determine visible decoration thickness and client offset.
  Default `win31`: left/right 4px, top/bottom `titlebar_height + 4px`.
  Explicit `papyr`: 8px on each side.

## Geometry

For ordinary frames (before minimum/maximum dimension guards):

```text
clientWidth = screenWidth * ratio - 2 * gap
outerWidth  = clientWidth + leftExtent + rightExtent
stripWidth  = outerWidth + gap
clientHeight = screenHeight - 2 * gap - 2 * border_width
               - topExtent - bottomExtent
outerHeight = clientHeight + topExtent + bottomExtent
screenX = gap + cumulativePreviousStripWidths - cameraX
screenY = gap
```

Client width is still ratio-based; the theme does not redefine width ratios.
Two 50% windows happen to fill 1280px at the old `papyr`/gap=16 defaults, but
that is not an invariant of every theme. The camera centers the focused
**outer frame**, and hit-testing uses that same outer width.

At 1280x720, gap=16, border_width=3 and the 50% ratio:

| Theme | Client width | Outer width | Client height | Outer height |
|---|---|---|---|---|
| Default `win31` (22px caption) | 608 | 616 | 630 | 682 |
| Explicit `papyr` | 608 | 624 | 666 | 682 |

Collapsed frames do not use a ratio: `win31` outer width is
`2 * titlebar_height + 8` (52px by default), while `papyr` retains 32px.
All controls remain available and client/title are hidden. Padding is not
added a second time to collapsed outer widths.

Geometry guards keep client sizes positive and frame dimensions within the
signed X11 drawing range (32767px). An extremely small screen can be smaller
than minimum frame geometry; controls stay non-overlapping rather than being
silently shrunk or assigned negative dimensions.

## Zero and large values

`gap: 0` removes spacing, **not decorations**. `border_width: 0` removes the
fallback X11 border and its compatibility height allowance, **not themed
frames**. A large border_width does not make a retro frame thicker; use
`appearance.titlebar_height` (18..40 for `win31`) for larger controls.

Fullscreen is separate: client/frame fill the screen at (0,0), effective
extents are zero, and neither gaps nor decoration hit areas apply. Leaving
fullscreen restores the selected theme and prior collapse state.
