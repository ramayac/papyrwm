# Retro UI plan: Windows 3.1 and Window Maker

**Status:** Proposed design; no theme configuration or rendering changes are
implemented by this document.

## Recommendation

Keep PapyrWM's paper ribbon and add **three built-in decoration presets**:

- `papyr`: today's checkerboard surround and four corner buttons; the default.
- `win31`: Windows 3.1/3.11-inspired navy captions, grey bevels, square controls,
  and crisp bitmap-style text.
- `windowmaker`: Window Maker-inspired compact grey title bars, raised controls,
  strong focus contrast, and a bottom resize-bar-like visual accent.

Start with shared geometry, then ship `win31`, then add `windowmaker` using the
same drawing helpers. Do not build a desktop shell, general-purpose theme engine,
or free-floating layout to obtain this look.

The goal is **retro decoration and tactile feedback, not desktop emulation**.
Window Maker is a later, NeXTSTEP-inspired reference rather than a Windows 3.x
contemporary; keep the two visual identities separate.

## 1. What "look and feel" means here

| Surface | Windows 3.1-inspired | Window Maker-inspired |
|---|---|---|
| Frame | Thin black outline, grey raised surround | Compact grey raised surround |
| Active caption | Navy, white title | Dark grey, light title |
| Inactive caption | Grey, dark title | Lighter grey, dark title |
| Controls | Square, raised edges, triangle-style minimize glyph | Small square controls and restrained monochrome glyphs |
| Feedback | Reversed bevel and one-pixel glyph shift while pressed | Same shared pressed-state mechanism |
| Background | Suggested muted teal | Suggested dark blue-grey |
| Motion | Optional instant camera pan | Existing smooth pan remains available |

Use solid fills and one- or two-pixel highlight/shadow edges: no antialiasing,
rounded corners, gradients, transparency, or shadows. Draw original geometric
glyphs rather than copying proprietary icons or fonts.

Windows 3.1 did not have the Windows 95-style title-bar close X. Our first
`win31` preset deliberately retains a visible close control for usability:
it is an adaptation, not a pixel-perfect replica. A genuine control-box menu,
minimize/maximize triangles, Program Manager, or Window Maker Dock/Clip would
require additional behavior and is outside the initial scope.

### Preserve PapyrWM behavior

- Keep ribbon ordering, width ratios, camera centering, click-to-focus,
  Super-drag reorder, keybindings, IPC, and session persistence.
- Keep minimize as a collapsed ribbon entry, not a desktop icon.
- Keep slide-left/right actions available in every preset. These reorder
  windows; they are not the focus-left/right commands.
- Do not label a control "maximize" when it actually means fullscreen,
  width cycling, or collapse.
- Fullscreen remains edge-to-edge, without decoration.
- Theme selection must not silently change gap, animation, mouse bindings, or
  application settings.

PapyrWM can theme its own frames and root background. GTK/Qt controls,
browser chrome, terminal colors, and client-side title bars belong to the
applications. Matching toolkit themes, X resources, cursor themes, and runner
colors are optional user setup, not something the WM should rewrite.
See [cursor configuration](cursor.md) and [colors](colors.md).

## 2. Current code and the actual work required

The implementation already has the right foundation: one reparenting frame per
client and native X11 drawing, with no CGo or new rendering library required.

| Current surface | Implication for themes |
|---|---|
| [`frame.go`](../internal/wm/frame.go): fixed `buttonSize = 8`, symmetric padding, coordinate-based corner actions | Separate frame insets, button rectangles, and glyph size before adding captions |
| [`layout.go`](../internal/wm/layout.go): frame widths, minimized widths, camera geometry, and heights use the fixed size | All these calculations must consume the same resolved metrics |
| [`main.go`](../internal/wm/main.go): synthetic ConfigureNotify uses fixed offsets | Report the real client rectangle in root coordinates, including fullscreen |
| [`frame.go`](../internal/wm/frame.go): `_NET_FRAME_EXTENTS` is currently written on the frame | Publish correct extents on the **client**, updating on theme changes and fullscreen |
| [`config.go`](../internal/wm/config.go): defaults are populated before JSON decoding | Preserve whether new override fields were omitted; do not let default colors mask presets |
| [`config_reload.go`](../internal/wm/config_reload.go): validation then live apply and relayout | Resolve/validate themes and prepare X resources before committing new state |
| [`main.go`](../internal/wm/main.go): clients select StructureNotify, but there is no title update handler | Add PropertyChange selection and title-property handling without dropping existing events |
| [`wm_animation.go`](../internal/wm/wm_animation.go): camera updates run through the event loop | Keep theme state and drawing on that thread; invalidate old camera targets on metric changes |

The existing [frame design](frame-decorations.md) documents the legacy preset,
including historical decisions against title bars and text. This proposal
supersedes those decisions only for the opt-in retro presets.

## 3. Small, explicit configuration

**Proposed schema, not supported yet.** The useful minimum is one setting:

```json
{
  "appearance": {
    "theme": "win31"
  }
}
```

Optional overrides should remain small:

```json
{
  "appearance": {
    "theme": "win31",
    "titlebar_height": 22,
    "colors": {
      "face": "C0C0C0",
      "title_active": "000080",
      "text_active": "FFFFFF"
    }
  },
  "colors": {
    "background": "008080"
  },
  "animation_duration_ms": 0
}
```

`windowmaker` is selected in exactly the same way. Users wanting only the
appearance can leave the existing animation and background untouched.

### Resolution rules

1. Missing `appearance` means `papyr`, preserving existing configurations.
2. The selected preset supplies frame metrics and semantic decoration colors.
3. Non-empty `appearance.colors` values override those palette roles.
4. Existing `colors.background` continues to control the root background.
   Existing `border_active` and `border_inactive` remain unchanged for `papyr`
   and unframed fallback windows; retro captions use the new palette instead.
5. Gap, ratios, animation, keybindings, and mouse behavior remain independent.
6. An omitted `titlebar_height` uses the preset value. An explicit zero is not
   omission: `papyr` accepts zero; retro presets reject zero because controls
   and text require space. Use an optional integer field to distinguish them.

Suggested initial palette roles are `face`, `highlight`, `shadow`, `outline`,
`title_active`, `title_inactive`, `text_active`, and `text_inactive`.
Example `win31` defaults: face `C0C0C0`, highlight `FFFFFF`, shadow `808080`,
outline `000000`, active title `000080`, active text `FFFFFF`, inactive title
`808080`, inactive text `C0C0C0`. For `windowmaker`, begin with face `AAAAAA`,
active title `444444`, inactive title `AAAAAA`, active text `FFFFFF`, and
inactive text `000000`; tune screenshots before freezing these defaults.

Validate names, six-digit hex colors, and metrics at startup and reload with
the same resolver. Start with retro title-bar heights in `[18, 40]` logical
pixels, also requiring enough space for measured font ascent/descent and
padding. Reject invalid values with a field-specific error. Startup follows
the existing logged-default policy; rejected reloads retain the working theme
and return an IPC error. Never silently choose another theme.

Do not add arbitrary button layouts, JSON drawing commands, external theme
files, plugins, automatic DPI detection, or configurable fonts in version one.
The title-bar-height option offers larger hit targets without promising full
HiDPI scaling. `border_width` retains its existing meaning; it is not a second
retro-frame thickness setting.

## 4. Implementation design

### Shared geometry first

Add one small internal theme module, for example
`internal/wm/theme.go`, containing concrete preset data and pure helpers.
No renderer interface or plugin registry is needed for three known styles.

Resolve a theme once into an immutable palette and metrics. A pure
`frameLayout` helper should produce:

- Effective left/right/top/bottom extents.
- Client rectangle relative to the frame.
- Title text clipping rectangle.
- Rectangles and action identifiers for each button.
- Minimum expanded and collapsed outer dimensions.

Drawing and hit-testing must use these same rectangles. Use half-open bounds
and reject points outside the frame. Do not capture the initial metrics in
event closures: look up current layout after a reload.

For the legacy preset, preserve today's geometry exactly, including the
current `border_width` contribution to vertical sizing. Do not combine theme
work with an unrelated spacing cleanup.

For retro presets, retain ratio-based **client width** and add left/right
extents for outer width. Derive client height from the available outer height
and top/bottom extents, retaining the legacy vertical allowance. Center the
camera on outer width. Before converting to X11 integer types, guard against
negative sizes, undersized screens, and coordinate/dimension overflow.

Update creation, resize, outer-width math, ribbon spacing, camera targets,
pointer lookup, synthetic ConfigureNotify, and EWMH extents together.
Fullscreen uses zero effective extents, not merely hidden paint. Restore
normal extents on exit. Remove client frame-extents properties when releasing
management.

### Controls and collapsed windows

For both retro presets, use this initial arrangement:

```text
+------------------------------------------------------+
| [collapse]       Application title            [close] |
+------------------------------------------------------+
|                                                      |
|                    client window                     |
|                                                      |
+------------------------------------------------------+
| [slide left]                           [slide right] |
+------------------------------------------------------+
```

The bottom bar is a PapyrWM adaptation, not an interactive resize handle.
Use roughly 18px square controls at the default 22px caption height.
`papyr` keeps its existing 8px corner controls.

For retro collapsed entries, use a narrow tile wide enough for two top
controls and two bottom controls without overlap. Hide the title and client,
retain collapse/restore, close, and slide actions. Derive its ribbon width
from its **outer** width, rather than adding frame padding twice. Preserve the
legacy preset's current collapsed dimensions.

Add pressed feedback for the new presets using ButtonPress, ButtonRelease,
and pointer motion/leave handling. Only primary-button actions apply; capture
the pointer so release outside the frame is received. Execute once on release
inside the originally pressed control; cancel outside. Reset state and ungrab
on destruction, reload, or fullscreen entry. Do not steal the configured
Super-drag gesture. Bare caption clicks focus; caption dragging does not add
free movement or new reorder semantics in this version.

Keep legacy control activation unchanged initially. Test root passive grabs
and event replay together with frame events: one physical click must not
trigger an action twice.

### Native X11 rendering and titles

Reuse fills and segments for raised/sunken bevels and original control glyphs.
Keep the existing stipple path for `papyr`. Share bevel and glyph helpers across
the retro presets; dispatch by theme only where composition differs.

Use the X server's core bitmap `fixed` font initially, through xgb: no Pango,
FreeType, CGo, or new Go module. Open/query it with checked requests, cache its
metrics, and close it when unused or on shutdown. Failure to obtain the font
must be logged and reported: reject a live switch, or use the explicitly
logged existing startup fallback policy. Do not pretend a failed font load
succeeded.

Read `_NET_WM_NAME` as UTF-8, falling back to ICCCM `WM_NAME`, then `WM_CLASS`
or a stable window-ID label when no name exists. Cache titles and update only
on relevant PropertyNotify events, including property deletion. Expected
missing properties are not errors; unexpected X failures need diagnostics.
Add PropertyChange to, rather than replace, the client's existing event mask.
Detach handlers and release cached title state when the client disappears.

Core font rendering is not UTF-8 text rendering. Decode titles first, remove
control characters, map unsupported glyphs to `?`, and document this initial
limitation. Use measured glyph widths and ascent/descent for baseline and
clipping. Bound the displayed title length to X request limits and add `...`
only if it fits; never draw through buttons. Full internationalized text is
a separate follow-up, not an implicit promise.

Frame drawables currently match each client's depth/visual/colormap. Ensure
colors are correct for supported visuals and alpha remains opaque on 32-bit
frames. Any cached GCs or pixmaps must be compatible with their drawable and
released at the right lifecycle boundary; do not share a root-depth GC with
an arbitrary client-depth frame. Keep checked resource allocation and useful
X error diagnostics. Do not reintroduce the old CopyPlane depth problem.

### Reload without losing clients

1. Parse and validate the full configuration and resolve candidate theme data.
2. Prepare required font/drawing resources before changing live state.
3. On the event-loop thread, cancel pending decoration interaction and
   invalidate the current animation generation before changing metrics.
4. Commit configuration/theme data, update existing frame/client geometry and
   client extents, recenter the focused window, and redraw.
5. Keep fullscreen clients undecorated and collapsed clients collapsed.
6. Release superseded resources after they are no longer referenced.

### Event-loop details found during audit

- Animation ticks call `applyGeometry(false)`: frames are moved without an
  explicit redraw. Retro titles and bevels must therefore render correctly
  from Expose alone. Redraw on the last Expose of a batch (`Count == 0`)
  instead of repainting the full frame for every exposed rectangle.
- `createFrame()` and `applyGeometry()` set the frame `CwBackPixel` to
  `border_active`/`border_inactive`. Retro presets must use the theme
  face/title colour, or every move/resize flashes gold before repainting.
- The root ConfigureNotify (RandR) handler calls `Relayout()`. Screen size
  changes must go through the same theme metrics; no extra path is needed.
- Event closures in `createFrame()` capture the constant `bs`. They must read
  the current layout on each event so reloads change hit areas.
- The Super-drag (`Mod4-1`) and click-to-focus (`1`, synchronous replay)
  root grabs see clicks before frame handlers. Pressed-control state must only
  start after the replayed frame ButtonPress, and must not trigger when the
  drag binding consumed the click.

Do not destroy/reparent frames just to switch themes. Preserve window IDs,
focus, ribbon order, width-ratio state, and session contents. Re-grab bindings
only when the bindings changed, following the current implementation.
Preparation failures leave live state untouched; if a client vanishes during
the apply phase, handle that lifecycle race with diagnostics rather than
claiming arbitrary X server operations can be rolled back atomically.

## 5. Delivery sequence

| Step | Deliverable | Exit condition |
|---|---|---|
| 1. Geometry foundation | Pure frame-layout helper; replace fixed assumptions at every consumer | Legacy geometry/behavior tests unchanged; asymmetric extents and collapsed-layout unit tests pass |
| 2. Config + `win31` | Preset resolver, bevels, titles, larger controls, pressed feedback | Working opt-in theme; invalid reload retains previous state; control actions verified |
| 3. `windowmaker` | Second palette/composition using the same primitives and interaction code | Recognizably distinct preset without a duplicated renderer or altered ribbon behavior |
| 4. Compatibility and documentation | Managed-frame theme matrix, screenshots, reload/fullscreen checks, user docs | All acceptance checks below pass; README shows real supported configuration |

Steps 2 and 3 depend on step 1; step 4 completes the feature. Prefer these
small reviewable changes over one large desktop redesign. The highest-risk
part is geometry/event integration, not drawing a bevel.

Update the documentation listed in [section 7](#7-documentation-to-update)
as the implementation lands. Until then, keep this plan clearly marked as
proposed.

## 6. Files to change

Paths are relative to the repository root. "Step" refers to the delivery
sequence above.

### Production code

| File | Step | Change |
|---|---|---|
| `internal/wm/theme.go` (new) | 1–3 | `ThemeName` constants (`papyr`, `win31`, `windowmaker`); `Theme` struct (palette + metrics); built-in preset table; `resolveTheme(cfg) (Theme, error)`; pure `frameLayout(theme, w, h, minimized)` returning extents, client rect, title rect, and button rects/actions; `hitTest(layout, x, y)`. No X calls. |
| `internal/wm/theme_draw.go` (new) | 2–3 | Bevel helper (raised/sunken), retro button and glyph helpers, title rendering with core-font metrics, `redrawRetroFrame()`. Shared by both retro presets. |
| `internal/wm/title.go` (new) | 2 | `_NET_WM_NAME` → `WM_NAME` → `WM_CLASS` → window-ID fallback; normalization (control chars, unsupported glyph → `?`); truncation with `...`; PropertyNotify handler. |
| `internal/wm/config.go` | 2 | `ConfigAppearance` (`Theme string`, `TitlebarHeight *int`, `Colors ConfigAppearanceColors`); `Appearance` field on `Config`; default theme `papyr` in `DefaultConfig()`; validation in `parseConfig()` via `resolveTheme()`. |
| `internal/wm/config_reload.go` | 2 | In `applyConfig()`: resolve theme and open font before commit; cancel pressed state and bump animation generation; commit `wm.Theme`; update frame extents/back pixels; `Relayout()`. |
| `internal/wm/frame.go` | 1–2 | Remove `buttonSize` from all consumers except the legacy preset table; `Frame` gains `Title string` and pressed-control state; `createFrame()` / `resizeFrame()` use `frameLayout()`; ButtonPress/ButtonRelease/Motion/Leave handlers use `hitTest()`; `_NET_FRAME_EXTENTS` moved to the client and removed in `destroyFrame()`; `redrawFrame()` dispatches `papyr` (existing stipple path) or retro renderer; Expose coalescing. |
| `internal/wm/layout.go` | 1 | `windowWidth()` (collapsed width), `windowOuterWidth()`, `windowHeight()`, and `applyGeometry()` use theme extents; theme-aware frame `CwBackPixel`. |
| `internal/wm/main.go` | 1–2 | `PapyrWM` gains `Theme` and font/GC resource fields; `newWM()` resolves the theme so zero-value structs default to `papyr`; startup opens the font next to `initStipple()`; `manageWindow()` adds `EventMaskPropertyChange` and the title handler; `sendSyntheticConfigure()` uses real extents; unmap/destroy release title state; shutdown closes the font. |
| `internal/wm/wm_fullscreen.go` | 1 | Set client `_NET_FRAME_EXTENTS` to zero on enter and restore on exit; cancel pressed-control state on enter. |
| `internal/wm/wm_animation.go` | 2 | Expose a small helper for reload to invalidate `animGen` (no behavior change otherwise). |

Files that do **not** need changes: `cmd/papyrwm/main.go`, `papyrwm-ctl`
(reload already exists), `session.go`, `ipc.go`, `wm_spawn.go`,
`wm_lifecycle.go`, `anim/`, and `go.mod` (no new dependencies).

### Tests and fixtures

| File | Step | Change |
|---|---|---|
| `internal/wm/theme_test.go` (new) | 1–3 | Resolver precedence, invalid input, `frameLayout()` snapshots (legacy unchanged), asymmetric extents, collapsed width, hit-test edges, integer bounds. |
| `internal/wm/title_test.go` (new) | 2 | Fallback order, normalization, truncation. |
| `internal/wm/main_test.go` | 1 | Replace `buttonSize*2` (minimized width) and `buttonSize*4 + Gap` expectations with layout-helper values; add camera/outer-width cases for retro metrics. |
| `internal/wm/main_integration_test.go` | 1–2 | Frame geometry tests (currently using `bs := buttonSize`) read extents from the layout; add client `_NET_FRAME_EXTENTS`, title PropertyNotify, and pressed-control tests. |
| `internal/wm/mock_helpers_integration_test.go` | 1 | The hand-built `&PapyrWM{...}` must still work: either use `newWM()` or rely on zero-value theme defaulting to `papyr`. |
| `internal/wm/config_matrix_integration_test.go` | 4 | New managed-frame theme test (e.g. `TestIntegration_ThemeMatrix`) that calls `manageWindow()`; reload sequence `papyr → win31 → windowmaker → papyr`. |
| `internal/wm/crash_integration_test.go` | 2 | 32-bit client under each retro preset (opaque colours, no BadMatch). |
| `testdata/config-matrix/theme-win31.json` (new) | 4 | `win31` preset fixture. |
| `testdata/config-matrix/theme-windowmaker.json` (new) | 4 | `windowmaker` preset fixture. |
| `Makefile` | 4 | Add the new theme test to the `test-matrix` and `test-matrix-artifacts` `-run` regexes; CI already runs `make test-matrix-artifacts`. |

`cmd/papyr-mock` already supports `-name`; title-change tests can set
properties directly from the test, so the mock does not need new flags.

## 7. Documentation to update

| Document | Update |
|---|---|
| [README.md](../README.md) | Features list (themes); `appearance` block in the config example and a short "Themes" section; frame-button table per preset. Also fix the existing error: ◄/► slide the window, they do not focus left/right. |
| [AGENTS.md](../AGENTS.md) | Architecture tree (`theme.go`, `theme_draw.go`, `title.go`); design-decisions row for themes and core-font titles; file structure (add `retro-ui-plan.md` and other missing wiki pages); new "Adding a theme preset" how-to; Known limitation 6 (decoration size depends on theme). |
| [CHANGELOG.md](../CHANGELOG.md) | Unreleased entry for each delivered step. |
| [frame-decorations.md](frame-decorations.md) | Describe per-theme layouts, button rectangles, extents on client, pressed feedback; fix stale "1×1 PolyFillRectangle" checkerboard text (it uses a stipple now). |
| [colors.md](colors.md) | `appearance.colors` roles, precedence over presets, and which keys apply to which theme. |
| [margins.md](margins.md) | Outer width = client + left/right extents; height uses top/bottom extents. |
| [cyclic-width.md](cyclic-width.md) | Replace "content + 16px (2 × buttonSize)" with theme extents. |
| [keyboard-mappings.md](keyboard-mappings.md) | Frame-button section: per-theme placement and press-release activation. |
| [lessons.md](lessons.md) | Fix stale checkerboard note; add lessons learned during implementation (font failures, Expose coalescing, extents on client). |
| [cursor.md](cursor.md) | Optional retro cursor theme suggestion. |
| This plan | Mark steps done; change status to "Implemented" when complete. |

## 8. Second audit pass

Rechecked this plan against the code in October 2026. Corrections now
included above:

1. **Animation ticks skip redraw** (`applyGeometry(false)`); Expose must be
   sufficient for retro frames and should be coalesced.
2. **Frame back pixel** is gold/dim-gold in `createFrame()` and
   `applyGeometry()`; retro themes need the theme colour to avoid flashes.
3. **Hand-built `PapyrWM` structs** in integration helpers bypass `newWM()`;
   the zero-value theme must equal `papyr`.
4. **Unit tests hard-code `buttonSize` arithmetic** (minimized width and
   strip-width checks in `main_test.go`).
5. **Makefile `-run` regexes** select matrix tests by name; new theme tests are
   invisible to `test-matrix`/CI unless added.
6. **Root passive grabs** (Super-drag, click-to-focus replay) precede frame
   events; pressed state must not double-fire or fight drag reorder.
7. **Existing documentation errors** to fix during this work: README says the
   ◄/► frame buttons focus left/right (they slide the window), and
   `frame-decorations.md`/`lessons.md` describe the old per-pixel checkerboard.

Verified as already correct: reload failure returns an IPC error and keeps the
old config; `_NET_FRAME_EXTENTS` is currently written on the frame (so the
move to the client is needed); `papyrwm-ctl reload` needs no change;
`papyr-mock` needs no new flags.

## 9. Verification and acceptance

### Unit tests

- Missing/partial appearance config, each preset, override precedence, explicit
  zero versus omission, invalid names/colors/heights, and reload rejection.
- Legacy geometry snapshots unchanged, including collapsed widths and gaps.
- Asymmetric client offsets, outer widths, camera centers, tiny frames, button
  edges, non-overlap, clipping, fullscreen zero extents, and safe integer ranges.
- Title fallback, deleted properties, controls/non-ASCII normalization,
  long-title truncation, and unsupported glyphs.
- Press/release inside, release outside, reload cancellation, and exactly-once
  action dispatch.

### Xvfb integration and visual checks

Extend the existing frame tests and config-matrix fixtures. The current
`TestIntegration_ConfigMatrix` assigns mock IDs directly to `wm.Windows`:
it does **not** create managed frames. Add theme cases that actually manage
clients; simply adding JSON fixtures would not validate decorations.

- Assert parent/child geometry and `_NET_FRAME_EXTENTS` on the client, not only
  screenshot appearance; compare synthetic ConfigureNotify with actual root
  coordinates.
- Test focus changes, title updates/deletion, all four control actions,
  collapse/restore, reorder, and width cycling under each preset.
- Reload `papyr -> win31 -> windowmaker -> papyr`, including during animation,
  pressed interaction, minimized state, and fullscreen. Confirm unchanged client
  IDs, order, focus, and ratios, with no lost clients or leaked pointer grab.
- Run with 24-bit and available 32-bit clients; verify opaque, visible colors
  and no new BadMatch, BadGC, or drawing-resource failures.
- Use existing screenshot/panorama artifact helpers for active/inactive frames,
  pressed controls, long titles, and collapsed entries. Add deterministic
  pixel assertions for selected bevel/palette regions; use Xephyr for subjective
  visual review rather than treating screenshots alone as proof of behavior.

Run targeted unit and frame integration tests first, then `make test`,
`make test-integration`, and the expanded `make test-matrix-artifacts`.
Use `make build` and the existing lint tooling before merging. These are
implementation acceptance steps, not tests claimed to have run for this plan.

**Done means:** old configurations still look and behave as before; either
retro preset is one configuration field away; hot reload works without a WM
restart; frame visuals and clickable areas agree; fullscreen stays clean; and
the dependency count remains unchanged.

## 10. Explicitly deferred

- Program Manager, desktop icons, Window Maker Dock/Clip, taskbar, or panel.
- Native system menus, maximize/restore emulation, title-bar double-click,
  shading, and free resize/move gestures.
- Full Unicode font shaping, automatic DPI scaling, theme importers, and
  pixel-perfect reproduction of either reference environment.
- Application toolkit/CSD rewriting, compositing, and new layout modes.

For a stronger whole-desktop effect, document optional matching terminal,
runner, toolkit, wallpaper, and cursor settings separately. This delivers most
of the retro atmosphere without turning a small Go window manager into a
desktop environment.
