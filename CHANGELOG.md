# Changelog

## Unreleased

- **Live theme picker** (Super+T, `keys.theme_picker`): Up/Down applies and
  saves `appearance.theme`; Enter/Escape closes without undoing. Invalid
  themes and failed saves keep the last working theme. `make
  theme-picker-snapshots` captures it in every built-in theme.
- **Opt-in TrueType text** for frame captions and the theme picker. Set
  `appearance.font` (or a theme's `font`) to `{"enabled": true}` for the
  bundled Go Regular face, or give an absolute `.ttf`/`.otf` `file` and
  `size_px` (8–32, default 13). Text is rasterized and antialiased in pure Go
  and uploaded with `PutImage`: no CGo, Xft, fontconfig or system fonts.
  Omitted settings keep the core `fixed` font, so existing setups look
  unchanged; no built-in theme enables TrueType yet.
- Font changes are transactional on reload and picker selection. A missing,
  oversized (>16 MiB), malformed or too-tall font keeps the live state; at
  startup a broken TrueType font falls back to the core font with a log entry.
- Titles keep Unicode internally. TrueType draws glyphs the font contains
  (missing ones as `�`, or `?` if the font has no `�`); the core font still shows `?` outside printable ASCII.
- New dependency `golang.org/x/image` (plus indirect `x/sys`, `x/text`);
  licenses are in `THIRD_PARTY_NOTICES`, which `make install` copies to
  `/usr/local/share/doc/papyrwm/`. Binary grows by ~0.7 MB.
- Picker screenshot tests now cover every theme with TrueType off and on
  (`theme-picker-<name>-truetype-{off,on}`), verify antialiasing by pixel
  analysis, and add a live on/off switching test. Layout sidecars record the
  font backend, size and metrics.
- Added `dark-plus`, a VS Code Dark+-inspired charcoal/blue theme using the
  win31 renderer. Embedded theme and picker screenshot tests discover it
  automatically from its JSON file.
- Added `motif`, a Sun OpenWindows/Motif-era theme (teal desktop, light-grey
  faces, black outlines, darker focused caption) on the win31 renderer. Colours
  only: no new style or geometry.
- Removed duplicated code: one mock colour table (`internal/mockcolors`),
  theme style constants, a shared config-dir helper, table-driven key/mouse
  bindings, one root ClientMessage dispatcher, shared screenshot/pixel test
  helpers, and table-driven scroll/slide/autostart/four-window tests.
  Mock indigo/violet windows now render in colour instead of grey.
- **Fixed uneven vertical margins:** framed windows no longer subtract the
  unused `border_width` from their height (bottom margin was `gap + 2×border`).
  Unframed fallback windows no longer subtract theme extents they don't draw.
  Top and bottom margins now both equal `gap` (default win31 client height
  630 → 636px).
- Integration screenshots/panoramas write a same-name `.json` layout sidecar
  (window order, expected vs actual geometry, margins, gaps, warnings).
- Added the Window Maker-inspired `windowmaker` theme: black focused title bar
  with centered title, raised title-bar buttons (□ ◄ ► ✕), 1px outline and a
  bottom resize bar with grips on a `#505075` desktop.
- `make theme-snapshots` saves a full screenshot, a focused-frame close-up and
  a collapsed shot for every `theme/*.json` in `test-artifacts/themes/`.
- Frame button placement is configurable via `buttons` (theme file or
  `appearance.buttons`): four zones (`title_left`, `title_right`,
  `bottom_left`, `bottom_right`) for `collapse`, `close`, `left`, `right`.
  For example, Window Maker can use the win31 bottom-corner arrows.
- **All colours now live in JSON theme files** in [`theme/`](theme/)
  (`papyr.json`, `win31.json`, `windowmaker.json`, embedded via `go:embed`).
  Users can override or add themes in `~/.config/papyrwm/theme/`. The
  top-level `colors` block in `config.json` is deprecated (still honoured as an
  override) and no longer written by default. win31's desktop is now teal.
- Tests read theme colours from the theme files; added
  `TestIntegration_ThemeScreenshots` (saves and checks a screenshot per theme)
  and dropped the `testdata/config-matrix/theme-*.json` fixtures.
- Windows 3.1/3.11-inspired `win31` decorations are now the default, including
  configurations without `appearance.theme`; select `papyr` for the old look.
- Added native beveled controls, bitmap-font titles, palette/height overrides,
  and in-place theme reload with preserved clients and fullscreen state.
- Unified frame geometry and client extents; corrected stipple GC ordering and
  minimized-client mapping transitions. Added managed-frame and 32-bit rendering
  tests. See [the delivery report](wiki/retro-ui-plan.md).
- In-flight audit execution and wave tracking: [`wiki/docker_audit_plan.md`](wiki/docker_audit_plan.md).
- **Graceful shutdown on SIGINT/SIGTERM:** both signals now post the same
  `quit` as `papyrwm-ctl quit` to the event loop (session saved, windows asked
  to close, 2 s grace period). In Docker, `docker/entrypoint.sh` traps INT,
  TERM and HUP, sends SIGTERM to PapyrWM, stops x11vnc, websockify and Xvfb,
  and exits with PapyrWM's status (128 plus the signal number if the signal
  arrives first, for example 143 for TERM).
- **Fixed a jump at the end of a camera pan.** The animation target was `gap/2`
  px (8 px by default) off the static layout. One `cameraTarget` formula now
  serves both. Removed the dead global `WinWidth` state. See
  [`wiki/audit001.md`](wiki/audit001.md).
- Removed deprecated `toggle_wider` key alias; use `cycle_width` (`Mod4-w`) for width cycling.
- Bumped toolchain references to Go 1.27 (`go.mod`, CI, Docker build image, docs).

All notable changes to PapyrWM are documented in the project wiki.
See [`wiki/lessons.md`](wiki/lessons.md) for a detailed history of bug fixes,
root cause analyses, and architectural decisions.

For planned work and feature roadmaps, see [`wiki/fixplan.md`](wiki/fixplan.md).
