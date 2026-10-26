---
id: truetype-font-plan
title: TrueType font rendering plan
type: concept
lifecycle: current
description: "Pure-Go TrueType text rendering: design, delivered scope, deviations, configuration, X11 upload and on/off tests."
created: "2026-10-18"
updated: "2026-10-26"
tags: [fonts, rendering, themes, testing]
---
# TrueType font rendering plan

## Status

**Implemented** and merged in PR #4 (2026-10-24; opt-in, off by default). The
sections after "Known limitations" are the original plan (2026-10-18), kept
unchanged as design rationale: "Current implementation", "today's loader",
the 14px default, the startup-stop rule, the code sketches and "the future
branch" describe the state *before* this work. Where they differ from the
code, the [deviations](#deviations-from-the-plan) table and the code are
correct.

### Delivered

- [text.go](../internal/wm/text.go): `ConfigFont` schema, comparable `fontSpec`,
  `resolveFont` (appearance > theme > defaults), bounded font loading,
  `fitFace`/`coreText`, `renderLabel`, ZPixmap encoder (16/24/32 bpp, both byte
  orders, opaque extra bits for ARGB), request-size tiling, `PutImage` upload,
  `openTextFont`/`closeTextFont` and the shared `drawText` for both backends.
- Captions ([theme_draw.go](../internal/wm/theme_draw.go)) and the picker
  ([theme_picker.go](../internal/wm/theme_picker.go)) draw through `drawText`.
  The picker owns a separate font instance; `preparedConfig` prepares a
  replacement picker font and releases it on every failure path.
- `golang.org/x/image` v0.47.0 (indirect x/sys, x/text); notices in
  [THIRD_PARTY_NOTICES](../THIRD_PARTY_NOTICES), installed by `make install`
  and the Docker image.
- Tests: `TestResolveFont`, `TestThemeFontInheritance`, `TestLoadFontFiles`,
  `TestFitFace`, `TestRenderLabelAntialiased`, `TestEncodeZPixmap`,
  `TestImageTiles`, `FuzzImageTiles`, `BenchmarkTrueTypeLabel`; Xvfb
  `TestIntegration_ThemePickerScreenshots` (every theme × off/on, pixel-level
  antialiasing check on picker header and focused caption) and
  `TestIntegration_TrueTypeLiveSwitch` (on→off→on with the picker open, resource
  release, Unicode title, missing-file and too-tall `size_px` rejection; the
  16 MiB file limit is covered by `TestLoadFontFiles`). Sidecars carry
  `theme.font` and `theme_picker`.

### Deviations from the plan

| Plan | Delivered | Why |
|---|---|---|
| Default `size_px` 14 | **13** | Go Regular 14px has ascent 14 + descent 3 = 17, needing a 21px caption; Window Maker's is 20px. 13px (16 high) fits every built-in theme. |
| Broken enabled font stops startup | Logged, then **retry the same theme with the core font**, then the existing `papyr` fallback | Aborting leaves a user with a black session and no way to fix it from the WM. Live reload/picker still reject atomically. |
| Precedence includes a renderer-style base layer | appearance > theme file > defaults; a user theme omitting `font` inherits it from the built-in file of its `style` (or its own name if `style` is omitted) | No built-in style needs its own font defaults yet. |
| — | `file` without `source` implies `source=file` | Avoids a redundant required field; `bundled` + `file` in one layer is still rejected. |
| Upload the text rectangle | Upload only the vertical **text band** (font height centred in the caption) | Matches `ImageText8` and keeps Window Maker's 1px caption bevel rows. |
| Dark+ may enable TrueType | Not enabled; all built-in themes default to off | Kept as a separate, intentional change. |

### Measurements (2026-10-23, Ryzen 9 6900HX)

- Binary: 6,842,704 → 7,533,775 bytes (+0.69 MB, mostly Go Regular and the rasterizer).
- `BenchmarkTrueTypeLabel` (fit + raster + encode, 600px label, no X round trip):
  14px 0.33 ms short / 0.45 ms long; 24px 0.51 / 0.64 ms; 8–27 allocs. Far
  below the 16.7 ms frame budget, so no text cache was added. Text is only
  rasterized on frame redraws, never on animation ticks.
- Full `go test -race -tags integration ./...` ≈ 20s; `make test-matrix` 8s.

### Known limitations

No shaping, bidi, fallback fonts, emoji, font-family lookup, DPI scaling or
subpixel rendering. Go Regular lacks CJK, so those characters render as `�`.
Font parsing trusts local files (bounded to 16 MiB, not sandboxed).

**Goal:** readable, grayscale-antialiased text in the theme picker and frame
captions, configurable through theme files and appearance overrides, without
CGo, Fontconfig, Xft, a compositor or an external helper process.

Related: [retro UI and picker](retro-ui-plan.md),
[colours and themes](colors.md), [frame geometry](frame-decorations.md),
[margins](margins.md), [dependencies](dependencies.md), and
[fixture lessons](lessons.md).

## Current implementation and constraints (before this work)

- [title.go](../internal/wm/title.go) opens the X server's `fixed` core font,
  stores ASCII widths and replaces non-printable/non-ASCII title characters.
- [theme_draw.go](../internal/wm/theme_draw.go) uses core `ImageText8` for
  captions. [theme_picker.go](../internal/wm/theme_picker.go) has a separate
  core font resource and derives row heights from its metrics.
- [theme.go](../internal/wm/theme.go) resolves theme geometry and palettes.
  Theme names identify presets, not renderers: `dark-plus` uses win31 geometry.
  Keep resolved theme values comparable; do not put faces or byte slices there.
- [config_reload.go](../internal/wm/config_reload.go) prepares resources before
  committing reload. [theme_selection.go](../internal/wm/theme_selection.go)
  prepares before saving the selected theme and committing live state.
- Papyr has no caption but its picker still needs text. A shared font
  implementation must not tie picker lifetime to the presence of captions.
- Client interiors remain application-owned. Draw/upload only into WM-owned
  caption and popup rectangles, never into clients to conceal fixture bugs.

## Decisions for the first implementation

1. Use `golang.org/x/image/font/opentype`, `font`, `math/fixed` and
   `font/gofont/goregular`. Add one direct module, `golang.org/x/image`, pinned
   to a Go-compatible version selected on the implementation branch. Inspect
   and document its transitive modules; do not promise exactly one new module.
2. Bundle Go Regular through its Go byte-data package for a deterministic,
   proportional sans-serif default. No system font installation is required.
   Retain the font and module license notices in distributed materials.
3. Rasterize text in Go, composite onto an opaque theme-colour image, encode
   for the destination X visual, then upload with core `PutImage`. No XRender
   dependency or compositing manager is necessary for grayscale antialiasing.
4. Ship as **opt-in**: omitted font settings retain the existing core `fixed`
   path. Off remains a supported compatibility mode, not an ignored setting.
   Do not change shipped theme defaults during the initial feature commit.
5. A single resolved font specification applies to picker and captions.
   Independently prepared face instances may share immutable parsed font data.
   Use the main event-loop thread for mutable faces and drawing.
6. Support bundled Go Regular and explicit absolute `.ttf`/`.otf` file paths.
   Do not implement font-family discovery, `~`/environment expansion, TTC
   collections, variable-font controls, emoji fonts or arbitrary fallback chains.
7. Preserve printable Unicode when TrueType is enabled, but do not claim full
   international typography: shaping, bidi, grapheme-aware editing and complex
   scripts are deferred. Basic rune rendering is not a substitute for shaping.

## Proposed configuration contract

Theme JSON (illustrative extension, not accepted by today's loader):

```json
{
  "style": "win31",
  "titlebar_height": 22,
  "font": {
    "enabled": true,
    "source": "bundled",
    "size_px": 14
  }
}
```

The example omits the existing required colour roles for brevity. A local
configuration can override just some fields:

```json
{
  "appearance": {
    "theme": "dark-plus",
    "font": {
      "enabled": true,
      "source": "file",
      "file": "/home/user/.local/share/fonts/Example-Regular.ttf",
      "size_px": 16
    }
  }
}
```

Disable explicitly, including when a theme enables TrueType:

```json
{"appearance":{"font":{"enabled":false}}}
```

Resolution: explicit appearance fields > selected theme fields > renderer-style
base fields > compatibility defaults (`enabled=false`, bundled source, 14px).
Use optional input fields/pointers so omitted and explicit false differ.
Resolve to a small comparable value type; reuse existing theme merge patterns.
When the effective source is bundled, ignore an inherited file path; reject a
file explicitly supplied with an explicit bundled source as contradictory.

- `enabled` selects core versus TrueType rendering; it does not remove text.
- `size_px`: finite number from 8 to 32 inclusive. Use fixed 72 DPI so the
  OpenType point-size API maps numerically to pixels; no automatic DPI scaling.
- `source`: `bundled` or `file`; file mode requires an absolute, nonempty path.
  Validate structural errors even when disabled, but do not open a disabled
  custom font. Switching off must work if that font file has disappeared.
- Bound external file reads to 16 MiB using a bounded read (not just a stat).
  Reject malformed, unsupported or oversized fonts with an actionable error.
  Fonts are trusted local configuration inputs: the upstream parser explicitly
  does not claim hardening against malicious font data.
- Derive ascent/descent from the face. Require caption content to fit with the
  existing vertical padding; reject a too-small explicit caption height rather
  than clipping or silently changing theme geometry. Report required height.
- Recompute picker rows, clipping and center from actual font metrics. For a
  tiny screen, clip safely inside the popup, including when one row cannot fit.
- Preserve appearance font overrides when picker selection patches only
  `appearance.theme`; keep unknown/unrelated config values intact.

## Rendering architecture and code examples

Extend the existing text/font ownership rather than introducing a general GUI
framework. A focused `internal/wm/text.go` may hold the new rasterization and
pixel-upload helpers; keep theme schema/resolution in the existing theme code.
Reuse the repository's core-font path when disabled.

### Parse and create a face without X

This illustrative fragment uses public upstream APIs. Implement error context,
size validation, parsed-data reuse and ownership around it:

```go
import (
    "fmt"

    "golang.org/x/image/font"
    "golang.org/x/image/font/gofont/goregular"
    "golang.org/x/image/font/opentype"
)

func newBundledFace(sizePx float64) (font.Face, error) {
    parsed, err := opentype.Parse(goregular.TTF)
    if err != nil {
        return nil, fmt.Errorf("parse bundled font: %w", err)
    }
    face, err := opentype.NewFace(parsed, &opentype.FaceOptions{
        Size: sizePx, DPI: 72, Hinting: font.HintingNone,
    })
    if err != nil {
        return nil, fmt.Errorf("create bundled face: %w", err)
    }
    return face, nil
}
```

Always close each owned face after replacement/rollback/shutdown. Parse bundled
data once if helpful, but do not add an unbounded cache of custom fonts/glyphs.
No shared mutable `font.Face` across goroutines.

### Draw measured, clipped text on an opaque background

The following fragment assumes a validated face, positive bounded rectangle
and a pre-fitted string; the production helper must enforce those conditions.
Caller supplies colours from the resolved palette, never hard-coded literals.

```go
import (
    "image"
    "image/color"
    "image/draw"

    "golang.org/x/image/font"
    "golang.org/x/image/math/fixed"
)

func renderLabel(face font.Face, text string, w, h int,
    fg, bg color.Color) *image.RGBA {
    dst := image.NewRGBA(image.Rect(0, 0, w, h))
    draw.Draw(dst, dst.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
    metrics := face.Metrics()
    ascent, descent := metrics.Ascent.Ceil(), metrics.Descent.Ceil()
    baseline := (h-ascent-descent)/2 + ascent
    d := font.Drawer{
        Dst: dst, Src: image.NewUniform(fg), Face: face,
        Dot: fixed.P(0, baseline),
    }
    d.DrawString(text)
    return dst
}
```

Use `font.MeasureString` plus ink bounds, kerning and rune-aware truncation
to fit the available rectangle. Measure the final ASCII `...` suffix too.
Allow glyph overhangs without bleeding into adjacent controls. Replace missing
glyphs deterministically with a supported replacement glyph, finally `?`.
Keep property normalization separate from backend-specific substitution so
Unicode titles are not irreversibly lost before the TrueType renderer sees them.
Bound input length and work; keep the current title fallback chain.

### Upload correctly to X11

Do **not** upload `image.RGBA.Pix` directly or assume host little-endian BGRX.
Build one tested production encoder using server setup and destination metadata:

1. Determine destination depth and visual RGB masks; use the frame/root visual
   for each target, not an unrelated client's visual.
2. Find bits-per-pixel and scanline padding from advertised pixmap formats.
   Encode masks and byte order; clear unused bits, and preserve required opaque
   alpha for supported ARGB destinations. Do not treat every depth-32 visual as
   having identical masks/alpha semantics.
3. Compute padded row stride with overflow checks. Bound dimensions and scratch
   allocation; avoid full-desktop buffers for a short label.
4. Split uploads by negotiated request length, accounting for `PutImage`
   overhead and request padding. Tile horizontally as well if one row cannot
   fit. Keep source/destination coordinates correct for every tile.
5. Use a compatible GC and drawable depth. Upload only the caption/text
   rectangle after native bevel/background painting; restore/detach any GC clip.
6. Fail unsupported enabled visual formats during resource preparation where
   possible. Surface protocol errors via the existing error reporting, not
   silent blank labels or automatic success-shaped fallback.

Keep pure image encoding separate from X request submission so endian,
stride/mask, tiling and allocation edge cases are unit-testable without X.
Existing screenshot decoders are test helpers, not production upload encoders.

## Reload, picker and resource lifecycle

Extend `preparedConfig` to own all pending font resources for both caption and
open picker. Provide one cleanup path used by validation failure, save failure
and shutdown; remove scattered X-only assumptions such as direct CloseFont on
an object that might now hold a TrueType face.

Prepare -> validate metrics/visual support -> save selection if requested ->
commit new palette/font/layout -> release old resources. No window reparenting,
focus loss, session reset or width/order mutation. Opening the picker prepares
its own resources; selecting papyr must never destroy its active text face.

- On failed runtime reload/selection, keep both old file and live state intact.
  Picker reports the error and logs the cause; ordinary reload returns an error.
- On startup with an explicitly enabled broken font, report the error and stop
  startup rather than silently claiming the requested theme/font is active.
  Integrate deliberately with the current startup theme fallback.
- Backend/source/size changes invalidate any text image cache. Palette/title
  changes must also repaint. Cache nothing initially unless benchmarks justify it.
- Repaint on Expose and keep font changes safe during fullscreen, minimize,
  resize, theme switching and an open picker.

## Implementation order on the future branch

1. Add the pinned module, review transitive dependencies and license notices;
   introduce optional schema fields, resolution and config tests.
2. Implement pure face creation, metrics, fitting, normalization and raster
   tests, retaining the disabled core path.
3. Implement/test the X pixel encoder and bounded uploads; integrate captions
   and picker through shared helpers and transactional font ownership.
4. Wire reload, persisted selection, shutdown, error paths and visual-format
   validation. Add configuration-driven on/off integration cases.
5. Generate screenshots, inspect them, measure cost and update the docs below.
   Consider enabling TrueType in Dark+ only as a separate intentional change.

## Tests without X (feature on and off)

Extend existing config/theme/title tests with table-driven subtests:

| Area | On | Off / compatibility |
|---|---|---|
| Schema and precedence | Theme enable, partial overrides, file source, size bounds | Omitted stays core; explicit false overrides theme true; malformed fields rejected |
| Font loading | Bundled/custom face; missing/corrupt/oversized font errors | Disabled missing file not opened |
| Text | Measured proportional advances, kerning, Unicode, missing glyph, clipping | Existing ASCII sanitization, fallback chain and ellipsis behavior preserved |
| Rasterization | Bundled curved glyph has intermediate coverage pixels; background/ink stay in bounds | Core path selected; no TrueType allocation/loading |
| Encoding | RGB masks, depth 24/32, both byte orders, padding, alpha | Same native non-text drawing path |
| Bounds and ownership | NaN/infinity, zero/tiny/huge rectangles, chunk boundaries, rollback closes once | Off transition releases old face; no double-close of X font |

Test antialiasing on a glyph coverage mask, not coloured output alone; a passed
palette-pixel check cannot prove antialiasing. Include fuzz cases for fitting and
encoding arithmetic. Keep malformed-font tests bounded; do not suggest the
parser is a hardened untrusted-font sandbox.

## Tests with X (Xvfb and visual checks)

- Table-drive every discovered built-in theme with font explicitly on/off.
  Keep the default disabled matrix as a regression baseline.
- Exercise actual Super+T, keyboard theme selection, file persistence and
  config reload; switch on -> off -> on with the picker still open.
- Check topmost/focus, selected/active text, usable row counts, centering and
  clipping. Include errors, scrolling, tiny screen, Expose and long labels.
- Check captions at left/center alignment, ellipsis, Unicode, missing glyphs,
  title-property updates and font-fit rejection. Papyr remains captionless.
- Cover fullscreen/collapse/resize, client creation/destruction and shutdown;
  drain queued X errors and fail on BadMatch/BadGC/BadDrawable.
- Use root-depth and existing ARGB-client fixtures, plus a supported 32-bit
  drawing destination when available. Test unsupported format rejection
  explicitly. Only skip unavailable visual capabilities with a logged reason.
- Ensure simulated save/font-load failures preserve live resources and config.
- Capture using shared helpers under root `test-artifacts/screenshots/`, with
  labels such as `theme-picker-dark-plus-truetype-on.png` and
  `theme-picker-dark-plus-truetype-off.png`, and same-name JSON sidecars.
- Add effective backend, source (without exposing unnecessary absolute paths),
  size, ascent/descent and popup rectangle to sidecar metadata. Preserve existing
  geometry/order/margin fields; call `assertLayoutClean`.
- Use painted clients from the shared mock palette, event pumping instead of
  sleeps, and visual inspection of both modes. Assert representative text ink
  and interior pixels; avoid OS/system-font-dependent whole-image goldens.

Proposed validation commands (new selectors/targets must be wired when built):

```sh
make test
go test -race ./...
go test -race -count=1 -tags integration \
  -run 'TestIntegration_(ThemePicker|ThemeMatrix|ThemeScreenshots|TrueType)' ./internal/wm/
go test -race -count=1 -tags integration ./...
go vet ./...
go vet -tags integration ./...
CGO_ENABLED=0 go build ./cmd/papyrwm
go mod verify
make theme-picker-snapshots
make theme-snapshots
wiki-engine lint
```

Run offscreen raster benchmarks at 14px and 24px for short/long titles, plus
end-to-end picker navigation and caption repaint measurements. Record baseline
and enabled allocations, latency and binary size; do not add a cache merely to
meet an invented target. For 60 Hz interaction, investigate any redraw consuming
the full 16.7ms frame budget on the documented test machine. Never rerasterize
unchanged text on geometry-only animation ticks.

## Documentation checklist for implementation

| Document | Required update |
|---|---|
| [README](../README.md) | Actual font schema/defaults, on/off examples, file paths, errors, dependency count, Unicode limitations and screenshot commands |
| [Colours](colors.md) | Font inheritance, palette/text compositing, Dark+ example; keep fonts separate from colour roles |
| [Frame decorations](frame-decorations.md) and [margins](margins.md) | Caption metric validation, clipping, preserved geometry/hit-testing invariants |
| [Retro UI](retro-ui-plan.md) | Replace fixed-font-only limitation; picker metrics, live-switch behavior and font previews |
| [Dependencies](dependencies.md) | Pinned x/image/transitive modules, font source/license, no CGo/fontconfig/Xft requirement |
| [Docker](docker.md) | Confirm bundled font needs no OS package; deterministic capture setup |
| [AGENTS.md](../AGENTS.md) | Architecture/font ownership, pure-Go dependency count, fixture/Unicode/on-off rules; use customization workflow when editing |
| [Changelog](../CHANGELOG.md) | Feature, opt-in compatibility, configuration and any explicitly enabled presets |
| [Repo map](prologue/repo-map.md) | Shared text/font helpers, resource lifecycle and tests |
| [Index](index.md), this plan and [log](prologue/log.md) | Status/evidence, delivered scope, limitations and dated validation record |

Include third-party font/software notices in source and binary distribution
materials, and ensure install/package paths carry them. Do not bundle
proprietary fonts or silently depend on a developer's installed fonts.

## Acceptance and deferred work

Done means: readable antialiased picker/captions in enabled mode; unchanged core
behavior by default; deterministic bundled rendering with no external font
installation; reliable enabled/disabled live transitions; atomic errors and
bounded resources; inspected screenshots/metadata; all applicable tests pass.

Deferred: font-family lookup, DPI/multi-monitor policy, shaping/bidi, colour emoji,
font fallback chains, subpixel/LCD rendering, font selection UI, theme-specific
picker/title font splits, and application/toolkit typography.

## References

- [Go OpenType rasterizer](https://pkg.go.dev/golang.org/x/image/font/opentype):
  Parse/NewFace APIs, TTF/OTF support and malformed-input limitations.
- [Go font drawing interfaces](https://pkg.go.dev/golang.org/x/image/font):
  Face/Drawer, metrics, measurement and concurrency constraints.
- [Bundled Go Regular font](https://pkg.go.dev/golang.org/x/image/font/gofont/goregular)
  and [Go fonts background](https://go.dev/blog/go-fonts).
- [Go font licensing notice](https://github.com/golang/image/blob/master/font/gofont/ttfs/README)
  and [x/image software license](https://github.com/golang/image/blob/master/LICENSE).
- [X11 protocol specification](https://www.x.org/releases/current/doc/xproto/x11protocol.html):
  setup image formats, visuals, PutImage, GC clipping and request sizes.
- [xgb protocol bindings](https://pkg.go.dev/github.com/jezek/xgb/xproto):
  verify actual setup and request APIs against the pinned module.

References checked 2026-10-18. API examples are design sketches, not an
implemented repository API; revalidate versions, supported formats and licenses
on the future implementation branch.
