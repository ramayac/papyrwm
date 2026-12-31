---
status: current
description: "Gap, fallback border width and theme frame extents."
created: 2026-08-02
updated: 2026-12-31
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
- `border_width` controls the X11 border of an unframed fallback client only.
  Frames have no X border, so it does not affect framed geometry. It is
  **not** the retro frame thickness.
- Theme extents determine visible decoration thickness and client offset.
  Default `win31`: left/right 4px, top/bottom `titlebar_height + 4px` (4px if no
  control sits in a bottom zone). `windowmaker`: left/right 1px, top
  `titlebar_height + 2px`, bottom an 8px resize bar (`titlebar_height + 2px` if
  a control sits in a bottom zone). `fasttracker`: left/right 4px, top
  `titlebar_height + 6px`, bottom a 6px chiseled strip (`titlebar_height + 6px`
  if a control sits in a bottom zone). Explicit `papyr`: 8px on each side.
  `dark-plus` and `motif` use the `win31` style, so they have the `win31` extents.

## Geometry

For ordinary frames (before minimum/maximum dimension guards):

```text
clientWidth = screenWidth * ratio - 2 * gap
outerWidth  = clientWidth + leftExtent + rightExtent
stripWidth  = outerWidth + gap
clientHeight = screenHeight - 2 * gap - topExtent - bottomExtent
outerHeight = clientHeight + topExtent + bottomExtent   # = screenHeight - 2 * gap
screenX = gap + cumulativePreviousStripWidths - cameraX
screenY = gap
```

Unframed fallback clients (and test fixtures that assign `wm.Windows`
without creating frames) use `windowClientHeight(idx)`, which subtracts their
real X border instead of theme extents:

```text
clientHeight = screenHeight - 2 * gap - 2 * border_width
outerHeight  = clientHeight + 2 * border_width          # = screenHeight - 2 * gap
```

Either way the top and bottom margins both equal `gap`.

> **Fixed asymmetry (2026-10):** `windowHeight()` used to subtract both
> `2 * border_width` and the theme extents for every window. Framed windows
> got `gap + 2 * border_width` at the bottom (22px vs 16px), and unframed ones
> also lost the unused theme extents (68px vs 16px with `win31`). Screenshot
> layout sidecars (see below) now flag this as an "asymmetric margins" warning.

Client width is still ratio-based; the theme does not redefine width ratios.
Two 50% windows happen to fill 1280px at the old `papyr`/gap=16 defaults, but
that is not an invariant of every theme. The camera centers the focused
**outer frame**, and hit-testing uses that same outer width.

At 1280x720, gap=16, border_width=3 and the 50% ratio:

| Theme | Client width | Outer width | Client height | Outer height |
|---|---|---|---|---|
| Default `win31` (22px caption) | 608 | 616 | 636 | 688 |
| `windowmaker` (20px caption) | 608 | 610 | 658 | 688 |
| `fasttracker` (20px caption) | 608 | 616 | 656 | 688 |
| Explicit `papyr` | 608 | 624 | 672 | 688 |
| Unframed fallback | 608 | 614 | 682 | 688 |

Collapsed frames do not use a ratio: with default button placement, `win31`
outer width is `2 * titlebar_height + 8` (52px at 22px), `windowmaker` is
`4 + 4 * (titlebar_height - 2)` (76px at 20px), `fasttracker` is
`12 + 4 * (titlebar_height - 2)` (84px at 20px), and `papyr` retains 32px.
All controls remain available and client/title are hidden. Padding is not
added a second time to collapsed outer widths.

Geometry guards keep client sizes positive and frame dimensions within the
signed X11 drawing range (32767px). An extremely small screen can be smaller
than minimum frame geometry; controls stay non-overlapping rather than being
silently shrunk or assigned negative dimensions.

## Zero and large values

`gap: 0` removes spacing, **not decorations**. `border_width: 0` removes the
fallback X11 border, **not themed frames**. A large border_width does not make a retro frame thicker; use
`appearance.titlebar_height` (18..40 for `win31`, `windowmaker`, and `fasttracker`) for larger controls.
Fonts never change geometry: a caption must hold `ascent + descent + 4`, and a
too-large TrueType `size_px` is rejected instead of growing the frame.

Fullscreen is separate: client/frame fill the screen at (0,0), effective
extents are zero, and neither gaps nor decoration hit areas apply. Leaving
fullscreen restores the selected theme and prior collapse state.

## Troubleshooting with layout sidecars

Integration screenshots and panoramas get a JSON file with the same base name
(`rainbow-close-keep-green.png` → `rainbow-close-keep-green.json`). Each
window entry has `expected_outer`, `actual_outer` (queried from X),
`actual_client`, `screen_margins` (top/bottom/left/right) and `gap_to_next`.
The top-level `warnings` lists asymmetric margins, unexpected gaps and
expected/actual mismatches. Panorama files also list `panorama_strips` (source
crop X, panorama X, width and camera per strip). `theme.font` records the
text backend (`core`/`truetype`), source, file name, size, ascent and descent,
and `theme_picker` gives the picker rectangle when it is open. `dialogs` records
tracked floating dialogs (window ID, parent, workspace, mapped state, geometry).
Generate them with `PAPYRWM_TEST_DUMP_SCREENSHOTS=1 PAPYRWM_TEST_DUMP_PANORAMA=1`.
