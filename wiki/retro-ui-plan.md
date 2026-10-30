---
id: retro-ui-plan
title: "Retro UI implementation: Windows 3.11 and Window Maker"
type: concept
lifecycle: current
description: "Implemented retro UI plan: Windows 3.11 default, Window Maker, papyr, dark-plus and motif themes, JSON theme files, configurable button placement and the live theme picker."
created: "2026-10-17"
updated: "2026-10-30"
tags: [themes, ui, win31, windowmaker, implemented]
---
# Retro UI implementation: Windows 3.11 and Window Maker

**Status:** Implemented and verified. `win31` is the default; `windowmaker`
(phase 2) and the legacy `papyr` are explicit options. All colours live in
JSON theme files in [`theme/`](../theme/), and button placement is configurable
(see [§ 5b](#5b-phase-2-window-maker-theme-files-and-button-placement)).

This document replaces the original three-preset proposal with the delivered
scope confirmed during implementation. The themes and the picker added no Go
modules or CGo; the later opt-in TrueType text added `golang.org/x/image` (see
[truetype-font-plan](truetype-font-plan.md)).

## 1. Confirmed scope and migration

- Use a Windows 3.1/3.11-inspired surround: grey raised bevels, navy active
  captions, square monochrome controls, and crisp bitmap-font titles.
- `win31` applies to new configurations **and existing configurations that omit
  the theme**. To preserve the original checkerboard appearance, explicitly set
  `appearance.theme` to `papyr`.
- Preserve ribbon ordering, ratios, camera centering, focus, Super-drag, IPC,
  session persistence, fullscreen and collapse state.
- Keep all four control actions: collapse/restore, close, slide-left/right.
  Slides reorder windows; they are not focus navigation commands.
- Do not implement a desktop shell, free-floating layout, Program Manager,
  system menus, maximize emulation or a Window Maker Dock/Clip.
- A close X and bottom slide controls are deliberate PapyrWM adaptations,
  rather than exact Windows 3.11 control-box reproduction.

Window Maker was added in phase 2 as a NeXTSTEP-inspired adaptation, without a
Dock, Clip or free-floating windows.

## 2. Delivered configuration

The theme defaults to `win31` when omitted or empty. Minimal explicit selection:

```json
{"appearance": {"theme": "win31"}}
```

Optional settings:

```json
{
  "appearance": {
    "theme": "win31",
    "titlebar_height": 22,
    "buttons": {
      "title_left": ["collapse"], "title_right": ["close"],
      "bottom_left": ["left"], "bottom_right": ["right"]
    },
    "colors": {
      "background": "008080",
      "face": "C0C0C0",
      "title_active": "000080",
      "text_active": "FFFFFF"
    }
  },
  "animation_duration_ms": 0
}
```

To restore the old look:

```json
{"appearance": {"theme": "papyr"}}
```

Run `papyrwm-ctl reload` after editing. Existing frames are updated without
client reparenting or a restart. Title-bar height is optional, defaults to
22px, and accepts 18..40px for `win31` with measured font-fit validation.
Explicit zero is invalid for `win31`; `papyr` accepts zero or omission only.
Palette roles are `background`, `border_active`, `border_inactive`, `face`,
`highlight`, `shadow`, `outline`, `title_active`, `title_inactive`,
`text_active`, and `text_inactive`. Every role is defined in the theme file;
non-empty `appearance.colors` overrides win, then the deprecated top-level
`colors` block, with the strict six-digit hex parser.

The root colour comes from the theme's `background` (teal for win31). The
border colours apply to `papyr` and unframed fallback borders, not retro captions. Gaps, animation,
keybindings and application/toolkit settings remain independent. See
[colors](colors.md) and [margins](margins.md).

Unknown themes and invalid `buttons` placements are errors. Invalid startup config
follows the existing logged-default policy. Rejected live reload preserves
current configuration and returns an IPC error. Core-font preparation happens
before live commit. At startup, a broken enabled TrueType font is logged and
the same theme is retried with the core font; if that also fails, a logged
fallback switches to `papyr`.

## 3. Implementation details

### Geometry and layout

A small concrete preset resolver and shared pure layout helpers provide frame
extents, client/title rectangles, button actions and half-open hit areas. No
renderer interface, plugin system or JSON drawing language was added.

- `papyr` retains its 8px surround and 32px collapsed outer width.
- `win31` uses 4px left/right extents and caption-height-plus-4 top/bottom
  extents. Controls are caption-height-minus-4 square.
- Collapsed retro entries use outer width `2 * caption height + 8`, without
  double-counting padding. Client and title are hidden; all controls remain.
- Ratio-based client width stays intact; camera and ribbon geometry use outer
  width. The legacy border_width height allowance was later removed for
  framed windows because it made the bottom margin larger than the top one
  (see [margins](margins.md)).
- Size guards keep client dimensions positive and drawing coordinates within
  X11 integer limits. Minimum decoration size may exceed a very small screen.
- `_NET_FRAME_EXTENTS` is on the client, updates with layout/reload, becomes
  zero in fullscreen, and is removed on withdrawal.
- Cached frame positions supply synthetic root-relative ConfigureNotify.
- Fullscreen has no painting or decoration hit areas. A collapsed client is
  temporarily mapped for fullscreen, retaining collapse state for exit.

### Rendering and titles

Native fills/segments draw raised/sunken bevels and original glyphs. Temporary
GCs are created against each frame's drawable, supporting 24-bit and opaque
32-bit clients. Legacy checkerboard drawing uses an initialized reusable
stipple and an opaque fill; GC values follow mask-bit order.

Titles use the X server's `fixed` core bitmap font by default, or opt-in
antialiased TrueType ([plan and delivered scope](truetype-font-plan.md)).
Fallback is `_NET_WM_NAME`
(UTF-8), ICCCM `WM_NAME`, `WM_CLASS`, then a window-ID label. Relevant
PropertyNotify changes and deletions refresh cached titles without removing
existing client event selections. Expected absent properties are normal;
unexpected property failures have diagnostics.

Control characters are removed; the core font shows `?` outside printable
ASCII while TrueType draws any glyph the face contains. Text uses measured
font widths/ascent/descent, clipping between buttons, `...` when it fits, and
bounded property/request lengths. Full Unicode shaping is deferred.

Expose callbacks repaint at the last event of each batch, including during
camera ticks that skip explicit redraw. Frame back pixels use the theme face
rather than legacy gold. Font resources are prepared before live commit;
ordinary quit releases resources while connected, and the server releases
remaining resources on connection loss.

### Interaction and reload

Retro controls use primary-button press feedback and activate once on release
inside the original control. Release outside cancels. Pointer capture and
pressed state are cleared on reload, destruction or fullscreen entry. Legacy
`papyr` keeps its existing press-time activation. Root passive grabs and
click-to-focus replay remain compatible; no caption dragging was added.

Reload validates/prepares first, cancels pending controls, invalidates old
animation generations, commits the theme, and updates existing frames/extents.
It preserves client/frame IDs, focus, ribbon order, ratio and session state,
including fullscreen and minimized windows. Zero-duration pan now relayouts
synchronously without an unnecessary tween goroutine.

## 4. Delivery steps

| Step | Status | Result |
|---|---|---|
| Shared geometry and configuration | Complete | Validated win31 default, explicit legacy selection, consistent extents and hit areas |
| Windows 3.11 renderer and titles | Complete | Bevels, core-font titles, property tracking, drawable-compatible rendering |
| Interaction and reload | Complete | Press/release controls, root-grab compatibility, safe preparation and state preservation |
| Managed-frame tests and documentation | Complete | Unit/race/integration/matrix checks and docs updated |
| Window Maker preset | Complete (phase 2) | `windowmaker` style, JSON theme files, configurable button placement |

## 5. Actual files changed

Paths are relative to repository root. These describe delivered changes, not
speculative files to edit later.

### Production code

| File | Change |
|---|---|
| [theme.go](../internal/wm/theme.go) (new) | Appearance config types, two preset resolver, palette validation, shared extents/layout/hit-testing and geometry guards |
| [theme_draw.go](../internal/wm/theme_draw.go) (new) | Native retro painting, beveled controls, glyphs, title clipping and depth-compatible temporary GCs |
| [title.go](../internal/wm/title.go) (new) | Checked font preparation/lifecycle, title properties/fallback/normalization/truncation and update handler |
| [config.go](../internal/wm/config.go) | Appearance field, win31 defaults and shared theme validation |
| [config_reload.go](../internal/wm/config_reload.go) | Prepare resources before live commit, cancel held controls, invalidate animation and replace theme/font |
| [frame.go](../internal/wm/frame.go) | Shared offsets, theme dispatch, native control events/grabs, client extents, cached positions, mapping transitions, Expose coalescing and stipple fixes |
| [layout.go](../internal/wm/layout.go) | Theme-derived width/height/collapse geometry, frame background and client map transitions |
| [main.go](../internal/wm/main.go) | Resolved runtime theme, startup preparation/fallback, title atoms/events and synthetic ConfigureNotify |
| [wm_fullscreen.go](../internal/wm/wm_fullscreen.go) | Cancel held decoration controls on fullscreen entry; shared geometry handles zero/restored extents |
| [wm_animation.go](../internal/wm/wm_animation.go) | Generation invalidation and synchronous zero-duration pan |
| [wm_lifecycle.go](../internal/wm/wm_lifecycle.go) | Release decoration resources on normal quit |

No changes to session format, IPC commands, the control script, command entry
points, spawn code, tween engine, or dependency manifests were required.
Unlike the original proposal, lifecycle code did need a small resource-cleanup
hook. Hand-built test states resolve an omitted theme consistently to win31.

### Tests, fixtures and tooling

| File | Change |
|---|---|
| [theme_test.go](../internal/wm/theme_test.go) (new) | Defaults/validation/overrides, legacy geometry, layout bounds, camera/collapse and rejected reload state |
| [title_test.go](../internal/wm/title_test.go) (new) | Title fallback, normalization, fit and request bounds |
| [theme_integration_test.go](../internal/wm/theme_integration_test.go) (new) | Actually managed clients, native XTest clicks through root grabs, pixel assertions, title updates, extents/ConfigureNotify and difficult reload states |
| [main_test.go](../internal/wm/main_test.go) | Old 8px expectations select papyr explicitly; separate tests verify new defaults |
| [main_integration_test.go](../internal/wm/main_integration_test.go) | Frame resize assertions use the selected asymmetric extents |
| [crash_integration_test.go](../internal/wm/crash_integration_test.go) | Draw an actual 32-bit retro frame and assert opaque face color/no queued X errors |
| ~~theme-win31.json~~ fixture | Removed in phase 2; tests load [`theme/*.json`](../theme/) directly |
| [Makefile](../Makefile) | Include ThemeMatrix in matrix/artifact test selectors; existing CI job picks it up |

The old ConfigMatrix remains useful for unframed layout scenarios. It does not
prove decorations work; the new ThemeMatrix calls manageWindow instead.
Tests set client title properties directly, so no mock-client flags were added.

## 5b. Phase 2: Window Maker, theme files and button placement

| File | Change |
|---|---|
| [theme/embed.go](../theme/embed.go) (new) | Root package embedding `*.json` (`go:embed` cannot reach parent dirs) |
| [theme/win31.json](../theme/win31.json), [windowmaker.json](../theme/windowmaker.json), [papyr.json](../theme/papyr.json) (new) | Style, titlebar height, button placement and all 11 colour roles |
| [theme.go](../internal/wm/theme.go) | Theme-file loading (user dir `~/.config/papyrwm/theme/` overrides/extends), merge and precedence, `windowmaker` geometry, `buttons` zones parsed into a comparable array, zone-driven layout and extents |
| [theme_draw.go](../internal/wm/theme_draw.go) | Window Maker renderer: outline, beveled caption, resize bar with grips (omitted when it holds controls), centered titles |
| [config.go](../internal/wm/config.go), [config_reload.go](../internal/wm/config_reload.go), [main.go](../internal/wm/main.go), [frame.go](../internal/wm/frame.go), [title.go](../internal/wm/title.go) | No hard-coded colours; `setTheme` applies background/borders; checks use `Theme.Style` |
| [theme_test.go](../internal/wm/theme_test.go) | Built-in file completeness, user theme files, windowmaker metrics, `TestThemeButtonPlacement` |
| [theme_integration_test.go](../internal/wm/theme_integration_test.go) | Matrix over win31/windowmaker/papyr and `windowmaker-bottom-arrows`; expected pixels from the palette |
| [theme_screenshot_integration_test.go](../internal/wm/theme_screenshot_integration_test.go) (new) | One saved and pixel-checked screenshot per built-in theme |

The three remaining `testdata/config-matrix` files cover gap, width and
animation scenarios for `TestIntegration_ConfigMatrix`, not themes.

## 6. Documentation updated

| Document | Delivered update |
|---|---|
| [README](../README.md) | Theme defaults/migration/config, behavior and limitations; corrected slide-versus-focus button descriptions |
| [AGENTS](../AGENTS.md) | Theme architecture, adding-preset guidance and decoration-dependent height limitation |
| [CHANGELOG](../CHANGELOG.md) | New default, renderer/reload behavior and tightly coupled fixes |
| [Frame decorations](frame-decorations.md) | Current geometry, controls, titles, resources and fullscreen behavior |
| [Colors](colors.md) | Palette defaults, precedence and legacy/root-color boundaries |
| [Margins](margins.md) | Extent-based formulas and accurate border_width meaning |
| [Cyclic width](cyclic-width.md) | Client versus theme-dependent outer width |
| [Keyboard mappings](keyboard-mappings.md) | Retro release-time activation and unchanged legacy controls |
| [Lessons](lessons.md) | Corrected checkerboard history and observed stipple/mapping integration lessons |
| [Cursor](cursor.md) | Optional independent cursor setup; no bundled assets or automatic rewriting |
| This document | Approved scope, delivered inventory, verification and deferred work |

## 7. Audit findings addressed

The first and second planning audits identified fixed 8px assumptions,
extents published on frames instead of clients, missing title property events,
old gold back pixels, animation Expose requirements, root-grab interference,
hand-built test constructors and matrix-name filtering. These surfaces are
wired and tested, not merely listed as follow-up tasks.

Implementation additionally found:

1. Legacy stipple GC values were out of mask-bit order, generating BadPixmap
   when switching back from win31. Fixed and checked via queued X errors.
2. Unset stipple bits were undefined on allocation. Explicitly initialized.
3. Repeated minimized layouts could overcount suppressed unmaps; fullscreen
   also needed to show an already-collapsed client. Mapping transitions are
   now explicit and the collapse state survives fullscreen reload/exit.
4. The old plan's default-papyr assumption conflicted with the user's final
   scope. Tests and documentation now distinguish migration from legacy
   preservation rather than silently keeping the old default.

## 8. Verification results

Completed checks during implementation:

- `make build`.
- Isolated runtime smoke test using the compiled WM and real mock client:
  omitted-theme win31 startup, IPC reload to papyr and back, stable client/frame
  IDs and focus, and successful normal IPC quit. Temporary processes and
  configuration were cleaned up.
- `make test` (race-enabled unit tests).
- `make test-integration` (full Xvfb integration suite).
- Targeted managed-theme and ARGB integration tests with the race detector.
- `make test-matrix-artifacts`, including actual managed ThemeMatrix clients,
  initial/pressed/collapsed screenshots and full-ribbon panoramas.
- `make lint` using the repository Docker test image: **0 issues**. The host
  golangci-lint was built with Go 1.26 and could not target Go 1.27; the Docker
  target provided the compatible toolchain without changing dependencies.

The managed tests assert exact client extents, root-relative geometry notices,
bevel/caption pixels, title changes/deletion/fallback, all four controls,
once-only close, release-outside cancellation, collapse/restore, reorder,
width cycle, fullscreen and reload preservation. They drain queued X errors
and check 32-bit alpha. Withdrawal removes extents and releases pointer capture;
switching to papyr releases the unused font. A rejected font-fit preparation
preserves live state.
The initial Windows 3.11 screenshot was inspected for caption, focus contrast,
control placement and bottom-bar composition; no standalone Xephyr interaction
session was claimed.

Generated screenshots are test artifacts, not source assets. Full desktop
appearance still depends on external client/toolkit themes.

### Screenshot fixture correction

The managed theme matrix initializes the root background and gives its dummy
clients explicit, distinguishable background pixels before mapping. These
fixtures have no application drawing loop; without a background, X11 leaves
their contents undefined after resizing/reparenting. Black, grey or gold client
regions in older captures were fixture artifacts, not theme palette choices.
Desktop and client pixels are now checked initially and after the lifecycle
scenario, in addition to the existing decoration assertions.

Matrix captures use `-initial`, `-pressed`, `-collapsed` and `-final-state`
labels. The final screenshot/panorama is a diagnostic of the mutated scenario:
width, title and even theme may differ from the subtest's starting theme.
For representative per-theme previews, use `make theme-snapshots`, not the
matrix's final-state images. See [screenshot fixture rules](../AGENTS.md#x11-screenshot-fixtures).

## 9. Live theme picker

`Super+T` (`keys.theme_picker`, default `Mod4-t`) opens an unmanaged native X11
popup above normal and fullscreen clients. Built-in/user theme names are
discovered on opening, deduplicated with user overrides taking precedence, and
sorted alphabetically. Up/Down selects without wrapping, scrolling the visible
list when necessary. The `*` marks the actual active theme.

Each successful selection immediately updates existing decorations/background
and atomically saves only `appearance.theme` in the current config file.
Enter/Escape closes, with **no Escape rollback**. Opening/reopening and external
reload do not write config. Explicit appearance/legacy colour overrides remain;
an incompatible style, invalid theme, font preparation failure or save error
keeps the prior live theme/file and displays an error plus logged details.
Unknown config fields and unrelated edits survive, although JSON formatting
may normalize. Unrelated disk settings are not applied by theme selection.

The popup owns its own font instance (core or TrueType, from the resolved
theme font) and palette-based native drawing, so switching through `papyr`
cannot invalidate its text resources. Row height is font height + 8; text is
clipped inside the bevel. A font change while the picker is open prepares the
replacement before commit and closes the old one afterwards. It captures the keyboard,
stays outside ribbon/session/client lists, recenters on screen-size changes,
and restores client/root focus and releases resources on close. Reload, layout,
fullscreen and client mapping paths maintain its stacking/focus. No toolkit,
CGo, external selector, mouse selection or new IPC command. It uses
`golang.org/x/image` only through the shared opt-in TrueType text path.

Tests cover discovery, config patching/failure preservation, default shortcut,
real XTEST keyboard switching, all built-in styles, user themes, errors,
fullscreen, reload, focus restoration, resize/Expose and popup cleanup.

Run `make theme-picker-snapshots` for a dedicated screenshot case for every
built-in JSON theme (including `dark-plus` and `motif`), each with TrueType off and on. Each opens with Super+T and navigates from
another theme with real keyboard input, over explicitly painted managed clients.
The tests assert theme persistence, focus/stacking, popup centering, palette
pixels, client fills and ribbon geometry before always writing
`test-artifacts/screenshots/theme-picker-<theme>-truetype-{off,on}.png` plus a same-name `.json`
layout sidecar, relative to the project root. The existing
`PAPYRWM_TEST_ARTIFACT_DIR` override is respected.

Off captures must contain only foreground/background pixels in the picker
header and focused caption; on captures must contain blended (antialiased)
pixels. `TestIntegration_TrueTypeLiveSwitch` toggles on→off→on with the picker
open, checks font resources are released, keeps a Unicode title, and verifies
that a missing font file or a too-tall `size_px` leaves live state intact.

## 10. Deferred and intentional limitations

- Window Maker Dock/Clip, appicons, root menu and shading.
- Program Manager, desktop icons, Dock/Clip, taskbar and native system menus.
- Maximize emulation, title double-click, shading and free-move/resize gestures.
- Full Unicode shaping, font-family lookup and fallback, automatic DPI scaling
  and themes imported from third-party formats. (An opt-in font file and size
  are supported; see [truetype-font-plan](truetype-font-plan.md).)
- Client-side/toolkit theming, compositing, transparency and new layout modes.

win31, windowmaker and papyr are shipped. Existing configs intentionally change visual
appearance unless papyr is selected, but layout/navigation/session semantics
remain intact. Optional terminal, runner, toolkit, wallpaper and cursor setup
can deepen the retro feel without turning PapyrWM into a desktop environment.
