---
id: colors
title: Colors
type: concept
lifecycle: current
description: "Colour roles, JSON theme files, override precedence and theme previews."
created: "2026-08-02"
updated: "2026-10-30"
tags: [themes, colors]
---
# Colors

**Feature:** Colour configuration via JSON theme files  
**Implemented:** day one (legacy keys); theme files with the Window Maker theme  
**Files:** [theme/](../theme), [theme.go](../internal/wm/theme.go), [config.go](../internal/wm/config.go)

## Overview

**All colours live in theme files**, not in `config.json`. Built-in themes are
[`theme/papyr.json`](../theme/papyr.json), [`theme/win31.json`](../theme/win31.json),
[`theme/windowmaker.json`](../theme/windowmaker.json),
[`theme/dark-plus.json`](../theme/dark-plus.json) and
[`theme/motif.json`](../theme/motif.json), compiled into the binary with
`go:embed`.

[`theme/dark-plus.json`](../theme/dark-plus.json) adds a VS Code Dark+-inspired
palette using the existing win31 renderer: `1E1E1E` desktop, `252526` controls,
`094771` focused caption and light text. Select it with
`{"appearance":{"theme":"dark-plus"}}` or the live picker (Super+T).
The filename/picker identifier is `dark-plus` because theme names do not allow
uppercase letters or `+`. This changes WM decorations, not application themes.
Its light outline also keeps button glyphs and picker help readable: the
existing renderer uses that colour role for both.

[`theme/motif.json`](../theme/motif.json) is a colours-only theme on the win31
renderer, taken from a Sun OpenWindows screenshot: `3FA0C0` desktop, `CCCCCC`
faces, `A0A0A0` shadows, black outlines, and a `AAAAAA` focused caption over the
`CCCCCC` unfocused one. Text is black in both states. It has no OPEN LOOK
geometry (centred titles, corner marks): that would need a new style.

`config.json` only picks a theme:

```json
{"appearance": {"theme": "windowmaker"}}
```

Users override a built-in theme or add new ones by placing `<name>.json` in
`~/.config/papyrwm/theme/` (or `$(dirname $PAPYRWM_CONFIG_PATH)/theme/`).
Missing keys in a user file are inherited from the built-in file of its
`style`; e.g. a `hotdog.json` with `{"style": "win31", "colors": {"title_active": "FF0000"}}`
is a red-caption win31.

## Colour roles

Every theme file defines all 11 roles (enforced by `TestBuiltinThemeFilesComplete`):

| Role | papyr | win31 | windowmaker | dark-plus | motif | Use |
|---|---|---|---|---|---|---|
| `background` | `000000` | `008080` | `505075` | `1E1E1E` | `3FA0C0` | Root window (desktop) and gaps |
| `border_active` | `FFD700` | `000080` | `000000` | `007ACC` | `000000` | papyr checkerboard / unframed fallback border, focused |
| `border_inactive` | `996515` | `808080` | `555555` | `3C3C3C` | `808080` | Same, unfocused |
| `face` | `FFD700` | `C0C0C0` | `AEAAAE` | `252526` | `CCCCCC` | Surround, buttons, resize bar |
| `highlight` | `FFFFFF` | `FFFFFF` | `FFFFFF` | `515151` | `FFFFFF` | Raised top/left edges |
| `shadow` | `996515` | `808080` | `555555` | `181818` | `A0A0A0` | Raised bottom/right edges, grips |
| `outline` | `000000` | `000000` | `000000` | `CCCCCC` | `000000` | Outlines, separators, glyphs |
| `title_active` | `FFD700` | `000080` | `000000` | `094771` | `AAAAAA` | Focused caption |
| `title_inactive` | `996515` | `808080` | `BEBEBE` | `333333` | `CCCCCC` | Unfocused caption |
| `text_active` | `000000` | `FFFFFF` | `FFFFFF` | `FFFFFF` | `000000` | Focused title text |
| `text_inactive` | `000000` | `C0C0C0` | `000000` | `CCCCCC` | `000000` | Unfocused title text |

The papyr renderer only uses `background`, `border_active` and `border_inactive`;
its other roles exist so every file is complete.

## Precedence

For each role (first non-empty wins):

1. `appearance.colors.<role>` in `config.json` — per-user tweak without a theme file;
2. deprecated top-level `colors` block (`background`, `border_active`,
   `border_inactive` only) — kept so old configs keep working; new default
   configs no longer write it;
3. the theme file (user file, then built-in of the same style).

Missing roles, invalid hex, unknown fields or unknown styles are errors;
`papyrwm-ctl reload` rejects them and keeps the live theme.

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

- **Root background** is set from `background` at startup and on every reload.
  A wallpaper setter in `autostart` (e.g. `feh`) paints over it.
- **papyr** frames draw the checkerboard in `border_active`/`border_inactive`
  over `background`; unframed fallback windows use the same border colours.
- **win31/windowmaker** frames paint with the remaining roles; see
  [frame-decorations.md](frame-decorations.md).

## Previewing themes

`make theme-snapshots` renders each `theme/*.json` in Xvfb, one theme at a
time. For each theme it writes three files to `test-artifacts/themes/`:

- `theme-<name>-screenshot.png`
- `theme-<name>-frame.png` (focused-frame close-up)
- `theme-<name>-collapsed.png`

The files are embedded when the test compiles, so a new theme file shows up
on the next run with no code changes. Key pixels are checked against the
palette, so a broken theme fails the run.

## Design decisions

- **Colours in theme files** — one place per look, shippable/shareable as a
  single JSON file; tests read expected colours from the resolved palette so
  editing a theme file never requires a code change.
- **No colour for scratch layer** — the scratch layer is deferred (see
  [`paperwm-concepts.md`](paperwm-concepts.md)). When implemented, it would get its own
  colour role.
- **Exact 6-digit hex only** — optional `#` prefix accepted, but no 3-digit
  shorthand (`FFF`) and no named colours (`"gold"`). This keeps the parser
  strict and the config unambiguous.
- **Solid colours only** — no gradients, no transparency, no RGBA. PapyrWM
  doesn't do compositing. See [`wontdo.md`](wontdo.md) for why.
- **Alpha prefix** — `parseHexColour()` prepends `0xFF` to every colour
  so it renders opaque on 32-bit (ARGB) visuals. This avoids invisible
  borders/frames on transparency-capable X11 visuals. See
  [`lessons.md`](lessons.md) (lesson 2) for the bug that motivated this.

## Fonts are not colours

A theme file may also carry a `font` object (see the README's Fonts section and
[truetype-font-plan](truetype-font-plan.md)). It is resolved separately from the
palette: `appearance.font` fields override the theme's, and a user theme that
omits `font` inherits it from the built-in file of its `style` (or of its own
name when `style` is omitted). TrueType text is antialiased against the
background it is drawn on: `text_*` over `title_*` for captions and the
picker's header and selected row, `outline` over `face` for the other picker
rows and help text,
so changing colours never needs a font change. No built-in theme, including
`dark-plus`, enables TrueType yet; try it with
`{"appearance":{"theme":"dark-plus","font":{"enabled":true}}}`.

## See also

- [`frame-decorations.md`](frame-decorations.md) — frame decoration design
- [`margins.md`](margins.md) — border width and gap configuration
- [`lessons.md`](lessons.md) — 32-bit visual transparency bug
