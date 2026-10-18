# Changelog

## Unreleased

- Added `dark-plus`, a VS Code Dark+-inspired charcoal/blue theme using the
  win31 renderer. Embedded theme and picker screenshot tests discover it
  automatically from its JSON file.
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
- Removed deprecated `toggle_wider` key alias; use `cycle_width` (`Mod4-w`) for width cycling.
- Bumped toolchain references to Go 1.27 (`go.mod`, CI, Docker build image, docs).

All notable changes to PapyrWM are documented in the project wiki.
See [`wiki/lessons.md`](wiki/lessons.md) for a detailed history of bug fixes,
root cause analyses, and architectural decisions.

For planned work and feature roadmaps, see [`wiki/fixplan.md`](wiki/fixplan.md).
