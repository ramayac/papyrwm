# Changelog

## Unreleased

- **Decoupled camera panning, directional shortcuts, `window_rules` globs/group affinity & in-place restart:**
  - Added decoupled camera panning (`Super+Left`/`Right`/`Home`/`End`, IPC `pan-left`/`pan-right`/`pan-home`/`pan-end`) via `Workspace.CameraDetached`/`CameraIdx` so panning the ribbon keeps keyboard focus on the active window until clicking another window or explicitly moving focus.
  - Added directional & lifecycle shortcuts while preserving core bindings (`Super+Return` terminal, `Super+P` plugins, `Super+T` theme picker, `Super+Shift+C` close, `Super+Shift+Q` quit): `Super+Up`/`Down` (workspace switch), `Super+Shift+Left`/`Right` (slide window in ribbon), `Super+Shift+Up`/`Down` (move window across workspaces), `Super+Control+R` (config reload), and `Super+Shift+R` (in-place restart).
  - Extended `window_rules` plugin (`internal/wm/plugin_window_rules.go`) with case-insensitive `*`/`?` glob pattern matching and `WM_CLIENT_LEADER`/`_NET_WM_PID` group affinity so secondary windows/chats spawned by workspace-pinned apps (e.g. Steam) follow the pinned workspace.
  - Added `EventMaskSubstructureRedirect` + `ConfigureRequest`/`MapRequest` interception on reparenting `frameID` (`internal/wm/frame.go`) so framed clients (Steam Friends, KCalc) cannot escape frame bounds.
  - Added in-place restart (`Super+Shift+R`, `papyrwm-ctl restart`, `--no-autostart`) with EWMH-aware `adoptExistingWindows()` preserving `_NET_CURRENT_DESKTOP` and per-window `_NET_WM_DESKTOP` across restarts.
- **FastTracker II (`ft2-clone`) Default Theme, Two-Surface Widget Toolkit & UI Component Test Bench (`theme/fasttracker.json`, `ui_widgets.go`, `plugin_ui_bench.go`):**
  Made `fasttracker` the default theme (`defaultThemeName = styleFastTracker`) with authentic `ft2_tables.c` (`palTable[10]`) two-surface colours (`#497582` steel teal-blue `FRAMEWORK_TYPE1` panels + `#8ADBF3`/`#18282D` bevels, `#9E9E9E` silver-grey 3D buttons/checkboxes via optional `button_*` roles, `#000000` pitch-black CRT wells with `#FFFF82` tracker-yellow readouts, and `(+1, +1)` drop-shadowed white labels). Upgraded `Mod4-p` Plugins & Mods, `Mod4-t` Choose theme, and `Mod4-o` Window Overview with `13x12` 3D checkboxes, `11x11` carved 3D diamond radio buttons, `00..0F` hex gutters, clickable FT2 yellow-thumb scrollbars, and 3D pushbuttons, and added the opt-in `ui_test_window` (`Super+F10` / `papyrwm-ctl ui-test`) interactive FT2 sampler & widget test deck.
- **Built-in Plugin System & `Super+P` Plugins Drawer (`plugin_host.go`, `overlay.go`, `plugin_drawer.go`):**
  Catacumba-inspired in-process `PluginHost` with narrow opt-in hooks, shared modal/HUD `overlaySurface`, atomic raw-JSON `config.json` persistence, lock-free `list-plugins` IPC snapshots, and 9 built-in toggleable plugins: `workspaces` (consolidates onto workspace 1 when disabled), `window_overview` (`Super+O` searchable cross-workspace & floating-dialog jump list), `window_rules` (`WM_CLASS`/instance routing and `float: true`), `theme_picker` (`Super+T`), `minimap` (`Super+M` clickable workspace pips + 1D active-ribbon radar), `screenshots` (`Print`/`Super+Print` pure-Go `root`, `window`, and `panorama` PNG capture), `debug_session` (`Super+F12` opt-in `debug-snapshot.json`), `spawn_test_windows` (`Super+F9` opt-in coloured test client spawner with `--internal-test-window` fallback), and `ui_test_window` (`Super+F10` opt-in interactive FT2 widget test bench). Added `FuzzMinimapGeometry` and `python3` `AF_UNIX` fallback to `papyrwm-ctl`. See [`wiki/plugin-system.md`](wiki/plugin-system.md).
- **Added `fasttracker` theme & renderer (`theme/fasttracker.json`, `styleFastTracker`):**
  Triton FastTracker II-inspired chiseled steel teal-blue panels (`#497582`) and silver-grey 3D buttons (`#9E9E9E`) over a `#0A1014` CRT desktop, sunken `#000000` readout caption bar with `#FFFF82` yellow text, pixel tracker control glyphs, and a 6px chiseled bottom strip with divider grooves.
- **Audit 006 hardening & fixes (`audit006`):** Bounded IPC connection cap (16),
  5s I/O deadlines, `Stop()` active-connection teardown, sanitized `DISPLAY`
  socket paths + `fs.ModeSocket` unlink check, atomic `0700` socket creation,
  lossless session `Args` / `joinCommandLine`, atomic default `config.json`,
  shared `validateConfig` (`gap`, `border_width`, `animation_duration_ms`),
  `Quit()` teardown order & `ClearSession()` dialog cleanup, theme-picker focus
  restoration to active modal dialogs, empty-workspace `SetInputFocus`, RandR
  dialog re-centering, partial theme-picker redraw, EWMH root property diffing,
  and immediate `activeTween.Stop()`. See [`wiki/audit006.md`](wiki/audit006.md).
- **Floating, transient & popup window classifier (`floating.go`):** 3-pass
  pipelined classifier (`_NET_WM_WINDOW_TYPE`, `WM_TRANSIENT_FOR`, fixed-size
  `WM_NORMAL_HINTS`, tiny self-referencing group-leader passthrough) with
  workspace-following centered dialogs, focus restoration, and 4-phase Xvfb
  screenshot matrix tests (`TestIntegration_FloatingDialogScreenshots`).
- **Local CI parity harness:** `make ci-local`, `make lint-local`,
  `make fuzz-smoke`, `make install-hooks` (`.githooks/pre-push`), and PR
  `concurrency:` cancellation in `.github/workflows/ci.yml`.
- **Per-workspace session save & restore (v2 `session.json`):** `SaveSession`
  and `LoadSession` now persist all workspaces' windows, ribbon order,
  per-window width ratios, per-workspace focus, and `active_workspace`, while
  remaining backwards-compatible with legacy v1 session files. `ClearSession`
  now closes windows across all workspaces. See
  [`wiki/per_workspace_session_plan.md`](wiki/per_workspace_session_plan.md).
- **Functional Core & Multi-Workspaces:** Extracted pure X11-free `Workspace`
  and `WindowPlacement` (`workspace.go`) with `applyPlacements` diffing,
  configurable workspaces (default 5, range 1–10), `Super+1..0` /
  `Super+Shift+1..0` bindings, `_NET_WM_DESKTOP`, `papyrwm-ctl workspace` /
  `move-to-workspace`, `FuzzWorkspaceStateMachine`, and `papyrwm-ctl` E2E tests.
  See [`wiki/functional_core_plan.md`](wiki/functional_core_plan.md).
- **Go & X11 optimizations and guardrails (`audit005`):** Fixed fullscreen
  `ignoreUnmap` leak, added `anim.Tween.Stop()`, O(N) tear-free panning with
  move-only `resizeFrame`, batched frame drawing, hoisted TrueType pixel masks,
  pipelined `internAtoms`, `reqID`-only IPC, collapsed `Theme.Palette` colors,
  and `make check` / `-race` integration / `govulncheck` guardrails. See
  [`wiki/audit005.md`](wiki/audit005.md).
- **Added `motif` theme:** Sun OpenWindows/Motif-era palette (`#3FA0C0` desktop,
  light-grey faces, black outlines, darker grey focused caption) on the `win31`
  renderer (`theme/motif.json`).
- **Live theme picker** (Super+T, `keys.theme_picker`): Up/Down applies and
  saves `appearance.theme`; Enter/Escape closes without undoing. Invalid themes
  and failed saves keep the last working theme. `make theme-picker-snapshots`
  captures it in every built-in theme.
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
  (missing ones as `�`); the core font still shows `?` outside printable ASCII.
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
  tests.
- **Graceful shutdown on SIGINT/SIGTERM:** both signals post `quit` to the
  event loop (session saved, windows asked to close, 2 s grace period with
  immediate exit once all windows close).
- **Fixed a jump at the end of a camera pan:** unified static and animated
  camera targets under `cameraTarget` and removed dead global `WinWidth` state.
- Removed deprecated `toggle_wider` key alias; use `cycle_width` (`Mod4-w`) for width cycling.
- Bumped toolchain references to Go 1.27 (`go.mod`, CI, Docker build image, docs).

All notable changes to PapyrWM are documented in the project wiki.
See [`wiki/lessons.md`](wiki/lessons.md) for a detailed history of bug fixes,
root cause analyses, and architectural decisions.

For current architecture and plans, see [`wiki/functional_core_plan.md`](wiki/functional_core_plan.md).
