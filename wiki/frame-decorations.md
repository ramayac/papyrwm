---
id: frame-decorations
title: Frame decorations
type: concept
lifecycle: current
description: "Frame geometry, controls, button placement and rendering for the win31, windowmaker and papyr themes."
created: "2026-08-08"
updated: "2026-10-26"
tags: [themes, frames, ui]
---
# Frame decorations

PapyrWM is a reparenting WM: each client lives in one decorative X11 frame.
The **default is Windows 3.1/3.11-inspired `win31`**. Select `papyr` explicitly
for the original 8px checkerboard surround, or `windowmaker` for a Window
Maker/NeXTSTEP-inspired frame. Each theme is a JSON file in [`theme/`](../theme)
(see [colors](colors.md)); its `style` picks one of the three renderers below.

See [the implementation plan and results](retro-ui-plan.md),
[colors](colors.md), [margins](margins.md), and [button actions](keyboard-mappings.md).

## Configuration and migration

```json
{
  "appearance": {
    "theme": "win31",
    "titlebar_height": 22
  }
}
```

Existing files without `appearance.theme` now use `win31` too. To retain the
previous appearance, set `"appearance": {"theme": "papyr"}` and run
`papyrwm-ctl reload`. Unknown themes are rejected. Theme selection changes the
root background (from the theme file) but not gaps, ratios, animation,
keybindings, application themes, or sessions.

## Window Maker style

```text
+------------------------------------------------------+   1px black outline
|[□][◄]        Application title (centered)     [►][✕]|   title bar (20px default)
+------------------------------------------------------+   black separator
|                    client window                     |   1px side outlines
+------------------------------------------------------+
|    |          resize bar (decorative)           |    |   8px bar with corner grips
+------------------------------------------------------+
```

Extents are `{left 1, right 1, top titlebar+2, bottom 8}`. All four controls
sit in the title bar (raised `face` squares of `titlebar-4` px): miniaturize □
(collapse), slide ◄, slide ►, close ✕. The focused title bar is black with
white centered text; unfocused is grey with black text. The resize bar is
decorative (PapyrWM sizes windows via width ratios), with Window Maker-style
grip notches 28px from each corner. Collapsed width is `4·(titlebar-4)+12`
(68px at 20px). Press/release semantics match win31.

## Configurable button placement

Placement comes from `buttons` (theme file or `appearance.buttons` in
`config.json`). There are four zones, each listed left to right:
`title_left`, `title_right`, `bottom_left`, `bottom_right`. Each of
`collapse`, `close`, `left` and `right` must appear exactly once. Defaults:

| Style | title_left | title_right | bottom_left | bottom_right |
|---|---|---|---|---|
| `win31` / `papyr` | collapse | close | left | right |
| `windowmaker` | collapse, left | right, close | – | – |

Geometry stays in `Theme.layout()`. Placement is parsed into a fixed
`buttonZones` array, so `Theme` stays comparable and reload diffing still
works. Effects of an empty bottom row:

- `win31` bottom extent shrinks from `titlebar+4` to 4.
- `windowmaker` keeps its 8px resize bar.

A `windowmaker` bottom row with controls becomes a `titlebar+2` bar without
grip notches. Collapsed width follows the widest button row. Layout and
hit-testing iterate the same placed buttons, so clicks always match what is
drawn. Unit test: `TestThemeButtonPlacement`. Integration test: the
`windowmaker-bottom-arrows` case of `TestIntegration_ThemeMatrix`.

## Controls

```text
+------------------------------------------------------+
| [collapse]       Application title            [close] |
+------------------------------------------------------+
|                    client window                     |
+------------------------------------------------------+
| [slide left]                           [slide right]  |
+------------------------------------------------------+
```

| Control | Position | Action |
|---|---|---|
| Collapse/restore | Top-left | Toggle narrow ribbon entry; not a desktop icon |
| Close | Top-right | Request WM_DELETE_WINDOW, with existing KillClient fallback |
| Slide left | Bottom-left | Swap with the previous ribbon entry |
| Slide right | Bottom-right | Swap with the next ribbon entry |

`win31` has square beveled buttons, a navy active caption, a grey inactive
caption, and titles in the core bitmap font by default (TrueType is opt-in).
Primary-button presses show a sunken
bevel; release inside the same control activates it once. Moving outside shows
an unpressed control; releasing outside cancels. Reload, fullscreen entry and
frame destruction cancel any held control and release its pointer grab.
Super-drag reorder and click-to-focus retain their existing meanings. Bare
caption clicks focus but do not introduce free-moving or caption-drag behavior.

The visible close X and bottom slide controls are deliberate PapyrWM
adaptations, not a pixel-perfect Windows 3.11 control-box/maximize UI. The
bottom bar is not a free-resize handle.

`papyr` keeps its original 8px corner icons and press-time activation. Its
checkerboard uses a reusable depth-1 8x8 stipple and a single opaque stipple
fill per strip, not one rectangle per pixel. Glyphs use native segments and
fills, without CopyPlane or button subwindows.

## Geometry and X11 correctness

The shared helpers in [theme.go](../internal/wm/theme.go) supply the same
client insets and button rectangles to drawing, hit-testing and layout.

| Preset | Left/right | Top/bottom | Collapsed outer width |
|---|---|---|---|
| `win31` | 4px each | caption height + 4px each (26px by default) | 2 x caption height + 8px (52px by default) |
| `papyr` | 8px each | 8px each | 32px |

Retro controls are caption height minus 4px square. `titlebar_height` accepts
18..40px for `win31`, subject to measured font fit; omitted means 22px.
`papyr` is titleless and accepts only zero or an omitted height.
Collapsed entries hide title and client while retaining all four controls.
Frame/client sizes remain positive and within the signed drawing coordinate
range. Tiny available areas retain minimum decoration geometry, which may
extend beyond an unusually small screen rather than overlap buttons.

`_NET_FRAME_EXTENTS` belongs to the **client** and is updated during layout
and reload. It becomes zero for fullscreen and is removed on withdrawal.
Cached frame positions supply root-relative synthetic ConfigureNotify events.
Fullscreen clients fill the screen with no decoration or button hit areas;
entering fullscreen temporarily shows a collapsed client without discarding
its collapsed state, which resumes on exit.

## Titles and resources

[title.go](../internal/wm/title.go) reads `_NET_WM_NAME` (UTF-8), then ICCCM
`WM_NAME`, then `WM_CLASS`, then a stable window-ID label. Property changes and
deletions update the cache. Control characters are removed and invalid UTF-8
becomes `?`; titles are stored as Unicode (capped at 4096 bytes). Text is
measured, clipped between buttons, and shortened with `...` when it fits.

[text.go](../internal/wm/text.go) owns both backends. The default core path uses
the X server's `fixed` font with `ImageText8`, showing `?` outside printable
ASCII. The opt-in TrueType path (see [truetype-font-plan](truetype-font-plan.md))
rasterizes with `golang.org/x/image` onto an opaque caption-colour image,
encodes it for the frame's depth/visual and uploads it with `PutImage` tiles
bounded by the maximum request length. Only the vertical text band is
uploaded, so Window Maker's caption bevel rows survive. Missing glyphs render
as U+FFFD, or `?` if the face has no U+FFFD; there is no shaping, bidi or fallback chain. No FreeType, Pango,
Xft or CGo is involved.

Caption fit rule (both backends): `ascent + descent + 4 ≤ caption height`.
A font that does not fit is rejected with the required height; geometry and
hit-testing never change to accommodate a font.

Font resources are prepared before committing a live reload. A preparation
failure preserves the previous configuration and returns an IPC error. If an
enabled TrueType font cannot load at startup, the WM logs it and retries the
same theme with the core font; if that also fails, a logged fallback switches
effective appearance to `papyr`. Temporary drawing GCs match each frame's depth, including
32-bit clients; colors have opaque alpha. Normal quit releases resources while
the connection remains usable; the X server releases them on disconnect/crash.

Expose repaints do not depend on a full layout redraw. Theme reload changes
existing frames in place, invalidates stale animation targets, and preserves
client IDs, focus, order, width ratios, fullscreen/minimized state and sessions.

## Limits

Only the WM-owned surround is themed. GTK/Qt widgets, browser chrome, terminal
colors and client-side decorations are separate. There are no system menus,
maximize emulation, desktop icons, Dock/Clip, automatic DPI scaling or
compositing effects. See [the delivery report](retro-ui-plan.md) for tests and
deferred work.
