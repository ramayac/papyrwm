---
status: current
description: "Append-only timeline of wiki maintenance activity."
superseded_by: ""
---
# Wiki Log

Append-only timeline of wiki maintenance activity.

## [2027-01-01] feature | merge PR #17 decoupled panning, directional shortcuts, window_rules globs & in-place restart

- Fixed framed-client misalignment bug (Steam Friends List, KCalc): added `EventMaskSubstructureRedirect` + `ConfigureRequestFun`/`MapRequestFun` to reparenting frames in `internal/wm/frame.go` (plus `TestIntegration_FramedClientConfigureRequestBlocked`) and documented in [lessons.md](../lessons.md).
- Added decoupled camera panning (`Workspace.CameraDetached`/`CameraIdx`, `Super+Left`/`Right`/`Home`/`End`, IPC `pan-*`) keeping keyboard focus unchanged until clicking another window or explicitly focusing.
- Added directional & lifecycle shortcuts (`Super+Up`/`Down`, `Super+Shift+Left`/`Right`/`Up`/`Down`, `Super+Control+R`, `Super+Shift+R`) while preserving core/plugin shortcuts (`Super+Return`, `Super+P`, `Super+T`, `Super+Shift+C`, `Super+Shift+Q`).
- Folded `*`/`?` glob matching and `WM_CLIENT_LEADER`/`_NET_WM_PID` pinned-app workspace affinity into `internal/wm/plugin_window_rules.go`, and added in-place restart (`Restart()`, `--no-autostart`, EWMH-aware `adoptExistingWindows()`); synced [keyboard-mappings.md](../keyboard-mappings.md), [ipc_plan.md](../ipc_plan.md), and [tile_inspired_roadmap.md](../tile_inspired_roadmap.md).

## [2027-01-01] ci | migrate to ramayac/workflows on ubuntu-slim and fix ARGB theme test

- Fixed `TestIntegration_ARGB32BitFrame` (`internal/wm/crash_integration_test.go`) to compare against `wm.decorationTheme().Palette.Face` instead of hardcoded `win31` `0xffc0c0c0` after `fasttracker` became the default theme.
- Migrated `.github/workflows/ci.yml` to `ramayac/workflows/.github/workflows/go-ci.yml@v2.0.0` (`verify`, `govulncheck`, `gosec` + `gitleaks`), `integration` (Xvfb `-race` + matrix screenshot artifacts), and `golangci-lint` on `ubuntu-slim` with 40-character SHA pins and `permissions: {}`.
- Added `.github/workflows/release.yml` (hardened static `linux/amd64` + `linux/arm64` `.tar.gz` archives, `checksums.txt`, and SLSA build provenance), `.github/CODEOWNERS`, `.github/dependabot.yml`, `.github/workflows/dependabot-automerge.yml`, and `make vuln`; synced `AGENTS.md` and `README.md`.

## [2026-12-31] feature | authentic two-surface FastTracker II UI pass and default theme switch

- Made `fasttracker` the default theme (`defaultThemeName = styleFastTracker`), added optional `button_*` palette roles for FT2's two-surface contrast (`#497582` steel teal-blue `FRAMEWORK_TYPE1` panels vs `#9E9E9E` silver-grey 3D buttons/checkboxes vs `#000000`/`#FFFF82` sunken CRT wells), added `drawTextShadow` (`textOutShadow`), `00..0F` hex index gutters, clickable FT2 yellow-thumb scrollbars, and the sampler-deck UI Component Test Bench (`BPM`/`Spd.` steppers, 4-channel mini scopes, `00..03` sample bank, waveform scope with cyan loop pins, and 8-digit hex counters).
- Updated `AGENTS.md`, `README.md`, `CHANGELOG.md`, [colors.md](../colors.md), [frame-decorations.md](../frame-decorations.md), [keyboard-mappings.md](../keyboard-mappings.md), [plugin-system.md](../plugin-system.md), and `wiki/screenshots/fasttracker*.png`.

## [2026-12-31] feature | add FastTracker II widget toolkit and UI Component Test Bench

- Added theme-native FastTracker II (`ft2-clone`) UI widgets (`internal/wm/ui_widgets.go`: `13x12` 3D checkboxes, `11x11` 3D diamond radio buttons, chiseled section frameworks, sunken LCD readout wells, and press-and-release 3D pushbuttons), upgraded `Mod4-p` Plugins & Mods, `Mod4-t` Choose theme, and `Mod4-o` Window Overview, and added the opt-in `ui_test_window` (`Mod4-F10` / `papyrwm-ctl ui-test`) interactive test bench (`internal/wm/plugin_ui_bench.go`).
- Synced `README.md`, `CHANGELOG.md`, [plugin-system.md](../plugin-system.md), [keyboard-mappings.md](../keyboard-mappings.md), [ipc_plan.md](../ipc_plan.md), and [repo-map.md](repo-map.md).

## [2026-12-31] fix | resolve adversarial audit findings across plugin system, capture, and docs

- Fixed `PluginHost.SyncConfig` rollback against `oldCfg` + `PluginOverlayHook` teardown, moved `themePicker` ownership onto `themePickerPlugin`, protected modal-to-modal handoffs from dropping X11 focus on failure, guarded modified shortcuts (`Control`/`Alt`/`Mod4`) and added floating-dialog jumping in `window_overview`, wired `plugins.screenshots.mode` defaults, hardened `capture.go` ZPixmap opaque alpha/scanline stride and geometry-only panorama stitching, removed off-loop `time.Sleep` goroutines in `internal/mockclient`, fixed `isExecutableFile` and `papyrwm-ctl` zero-padded workspace JSON, unified overlay font/grouped-list/bevel helpers, added `assertTextBackend` pixel proofs + `MATRIX_TESTS` + CI `make fuzz-smoke`, and synced `CHANGELOG.md`, `README.md`, [plugin-system.md](../plugin-system.md), [workspace_indicator_plan.md](../workspace_indicator_plan.md), [index.md](../index.md), [margins.md](../margins.md), [frame-decorations.md](../frame-decorations.md), [ipc_plan.md](../ipc_plan.md), and [keyboard-mappings.md](../keyboard-mappings.md).

## [2026-12-31] feature | add PluginHost, Mod4-p Plugins drawer, and 8 built-in plugins

- Implemented Catacumba-inspired in-process `PluginHost` (`internal/wm/plugin_host.go`), shared modal/HUD `overlaySurface` (`internal/wm/overlay.go`), and interactive `Mod4-p` Plugins & Mods drawer (`internal/wm/plugin_drawer.go`) with atomic raw-JSON `config.json` persistence and lock-free `list-plugins` IPC snapshots.
- Shipped 8 built-in toggleable plugins: `workspaces` (consolidates onto workspace 1 when disabled), `theme_picker`, `window_overview` (`Mod4-o` searchable cross-workspace switcher), `window_rules` (`WM_CLASS`/instance routing and `float: true`), `minimap` (`Mod4-m` clickable workspace pips + 1D ribbon radar), `screenshots` (shared pure-Go `capture.go` `root`/`window`/`panorama` PNG capture), `debug_session` (`debug-snapshot.json` diagnostic state), and `spawn_test_windows` (shared `internal/mockclient` + `--internal-test-window` fallback).
- Extended `papyrwm-ctl` with plugin commands and a `python3` `AF_UNIX` fallback; added [plugin-system.md](../plugin-system.md) and updated [index.md](../index.md), [repo-map.md](repo-map.md), [keyboard-mappings.md](../keyboard-mappings.md), and [ipc_plan.md](../ipc_plan.md).

## [2026-12-31] feature | add fasttracker theme and frame style

- Added [fasttracker.json](../../theme/fasttracker.json) with the Triton FastTracker II palette and dedicated `fasttracker` frame renderer (`styleFastTracker`).
- Updated [frame-decorations.md](../frame-decorations.md), [colors.md](../colors.md), and [index.md](../index.md) with `fasttracker` extents, default buttons, sunken LCD readout bar, and colour roles.

## [2026-11-22] fix | resolve all 23 audit006 findings (security, logic, perf, docs)

- Resolved all 23 findings from [audit006.md](../audit006.md) on `docs/audit-006`:
  - **Security (S1–S5):** Bounded IPC concurrency (16), 5s deadlines, `Stop()` active-connection teardown, `DISPLAY` sanitization + `fs.ModeSocket` unlink guard in `ipc.go` and `papyrwm-ctl`, atomic `0700` temp-dir socket creation, lossless session `Args` + `joinCommandLine`, and atomic default `config.json`.
  - **Logic (L1–L9):** Reordered `Quit()` teardown & `ClearSession()` dialog cleanup, restored theme-picker focus to `focusedDialog`, unified `validateConfig` bounds (`gap`, `border_width`, `animation_duration_ms`), removed premature `LoadSession` `FocusIdx` write, added empty-workspace `SetInputFocus` & dialog `_NET_ACTIVE_WINDOW` hint, added RandR `recenterDialogs()`, unmapped inactive adopted dialogs, added `setClientMapped` `xDead` guard + `resizeFrameFullscreen` diffing, and clamped `papyr` `stripH` + checked `initStipple()` GC.
  - **Performance (P1–P5):** Removed synchronous theme-picker `Expose` round-trip, added partial-row picker redraw, skipped unframed border/pixel updates during pan ticks, diffed `_NET_CLIENT_LIST`/`_NET_ACTIVE_WINDOW` in `applyState()`, and called `activeTween.Stop()` immediately on supersede/invalidate.
  - **Docs (D1–D4):** Removed dead `wiki/retro-ui-plan.md` link in `README.md`, synced `README.md`, `CHANGELOG.md`, [frame-decorations.md](../frame-decorations.md), [margins.md](../margins.md), [dependencies.md](../dependencies.md), [ipc_plan.md](../ipc_plan.md), `Makefile`, and `Dockerfile`.

## [2026-11-22] audit | add audit006 covering logic, security, performance, and doc drift

- Audited `main` (`dee36f2`, post PR #15) across all production Go packages,
  shell scripts, `Dockerfile`, `Makefile`, `README.md`, `CHANGELOG.md`, and
  `wiki/`.
- Added [audit006.md](../audit006.md) recording 23 verified findings (5 security,
  9 logic/correctness, 5 performance, 4 documentation drift) with prioritized
  remediation order; listed in [index.md](../index.md). Docs-only branch, no
  runtime code changed.

## [2026-11-22] feature | implement 3-pass transient/dialog classifier and tile-inspired roadmap

- Implemented three-pass floating/transient window classification and
  workspace-following dialogs in `internal/wm/floating.go` (pipelined
  `GetGeometry`, `WM_TRANSIENT_FOR`, `_NET_WM_WINDOW_TYPE`, `WM_NORMAL_HINTS`,
  `WM_CLIENT_LEADER` inspection; pure `classifyWindow` and `centerDialogRect`;
  no-focus-steal popups/menus; workspace/fullscreen/move-to-workspace dialog
  tracking and focus restoration on close; unit + Xvfb race integration +
  4-phase screenshot matrix tests).
- Added local CI parity harness (`make ci-local`, `make lint-local`,
  `make fuzz-smoke`, `make install-hooks`, `.githooks/pre-push`) and PR
  `concurrency` cancellation in `.github/workflows/ci.yml` so `golangci-lint`
  v2, `govulncheck`, fuzz smoke, Xvfb `-race`, and screenshot matrix run locally
  before every push.
- Expanded [tile-ideas.md](../tile-ideas.md) with a source-backed inspection of
  `isene/tile`'s compositing (external `picom`, X RENDER glyphs only) and
  multi-monitor (RandR 1.5 `RRGetMonitors`, Xinerama fallback, hotplug,
  workspace-to-output pinning) designs and usability takeaways for PapyrWM.
- Added [tile_inspired_roadmap.md](../tile_inspired_roadmap.md) planning
  Phases T1–T5 for the remaining transferable features (EWMH pager & smart
  cycling, cold overlays, `exec-here`/rules/stash, soft recovery/compositor
  polish, and optional RandR 1.5 multi-monitor).
- Updated [repo-map.md](repo-map.md) and [index.md](../index.md).

## [2026-11-22] audit | inspect isene/tile and file transferable ideas for PapyrWM

- Inspected `isene/tile` (`8089393aaaebc783c752920d1e0fe64746d188ba`, `v0.1.91`)
  across `tile.asm`, `strip.asm`, `PLAN.md`, `CLAUDE.md`, `tilerc.example`,
  `ws0`, `gen_strip_glyphs.py`, and `test/run.sh`, comparing against PapyrWM
  `66bc163511756183e920b6b043cd289c00b3f4d3`.
- Added [tile-ideas.md](../tile-ideas.md) cataloging prioritized transferable
  concepts (three-pass transient/dialog/menu handling, smart workspace cycling
  and back-and-forth, cold-until-opened HyperList overview & searchable key
  reference, EWMH pager ClientMessages & map-before-unmap switch, `exec-here`
  CWD spawning, declarative `WM_CLASS` rules/stash, in-place restart/soft
  recovery, and workspace-indicator visual cadence) plus out-of-scope items.
- Listed [tile-ideas.md](../tile-ideas.md) in [index.md](../index.md); docs-only
  branch, no runtime code changed.

## [2026-11-21] audit | fix logic, performance, and test/CI gaps across codebase

- Fixed workspace-aware `_NET_WM_STATE_FULLSCREEN` handling (`wm_fullscreen.go`)
  so inactive-workspace and unmanaged windows cannot blank the active workspace.
- Fixed live config reload for `terminals`/`runners` (`config_reload.go`),
  shrinking `resizeWorkspaces` fullscreen/unframed handling (`workspace_ops.go`),
  `MoveFocusedToWorkspace` into a fullscreened workspace (`workspace_ops.go`),
  `unmanage` remapping unframed siblings (`main.go`), `ClearSession` clearing
  `wmRestoreState` (`wm_lifecycle.go`), `Quit` clearing fullscreen across all
  workspaces (`wm_lifecycle.go`), and `createFrameMapped` avoiding 1-frame flash
  when restoring onto inactive workspaces (`frame.go`, `main.go`).
- Performance improvements: per-frame cached GC (`frame.go`, `theme_draw.go`),
  `Frame.needsRedraw` diffing (`frame.go`, `layout.go`), `pixelFormatFor` cache
  (`text.go`), pipelined `refreshTitle` property queries (`title.go`), O(N)
  `findExactWindowIndexAt` (`layout.go`), and EWMH desktop hints moved to
  startup + RandR resize (`main.go`, `layout.go`).
- Automation & docs: added `sh -n` checks to `make check` and CI, enabled
  `-race` in `make docker-test`, removed `test-matric-ci` typo, updated
  `README.md`, and added unit + Xvfb regression tests (`audit_fixes_test.go`,
  `audit_fixes_integration_test.go`).

## [2026-11-21] lint | sync wiki reference pages with current codebase

- Audited all wiki pages against `main` and fixed drift:
  - [repo-map.md](repo-map.md): added `workspace.go`, `workspace_ops.go`, and
    `wm_*.go` files, updated `session.go` description, and added `make check` /
    `make test-integration-race`.
  - [phases.md](phases.md): marked Phase 2 (`First ingest cycle`) completed.
  - [ipc_plan.md](../ipc_plan.md): documented implemented `workspace` /
    `move-to-workspace` commands, optional `"arg"`, and `list-windows` workspace
    fields.
  - [keyboard-mappings.md](../keyboard-mappings.md): added workspace bindings
    (`Mod4-1..0`, `Mod4-Shift-1..0`), updated `save_session` / `clear_session`
    descriptions, and fixed the contradictory mouse-bindings design note.
  - [colors.md](../colors.md): fixed lesson cross-reference (lesson 7).
  - [cyclic-width.md](../cyclic-width.md): added `workspace.go` to `Files`.
  - [dependencies.md](../dependencies.md): updated launcher config key to
    `runners` list.
  - [lessons.md](../lessons.md): added entries #30–#36 to the summary table.

## [2026-11-21] test | add Moving Squares behavioral oracle, X11 protocol tests, and CI fuzzing

- Added `internal/wm/behavior_oracle_integration_test.go` with the 4-oracle
  `TestIntegration_MovingSquares` scenario test (geometry, visibility,
  framebuffer pixel, and EWMH verification after every step), plus Xvfb tests
  for override-redirect/transient dialogs, `_NET_WM_STATE` fullscreen messages,
  `WM_DELETE_WINDOW` vs `KillClient` fallback, RandR screen resize, and
  multi-window `papyrwm-ctl` E2E.
- Added 5-second CI fuzz smoke tests (`FuzzWorkspaceStateMachine` and
  `FuzzImageTiles`) to `.github/workflows/ci.yml` and added `socat` to the
  Docker `test` stage so `papyrwm-ctl` E2E runs in Docker CI too.

## [2026-11-21] feature | implement per-workspace session save and restore

- Implemented [per_workspace_session_plan.md](../per_workspace_session_plan.md)
  (now `current`): v2 `session.json` saving all workspaces, ribbon order,
  per-window width ratios, per-workspace focus, and `active_workspace`, with
  pure `normalizeSession` upgrading legacy v1 files and clamping shrunk
  workspace counts.
- Updated `manageWindow` to route arriving clients to their saved target
  workspace (keeping inactive-workspace frames unmapped) and updated
  `ClearSession` to close `wm.allWindows()` across all workspaces.
- Added unit tests in `session_test.go` and Xvfb round-trip + legacy v1 restore
  tests in `workspace_integration_test.go`.

## [2026-11-21] plan | add workspace indicator and per-workspace session plans

- Added [workspace_indicator_plan.md](../workspace_indicator_plan.md) detailing
  a minimalist, theme-aware X11 workspace indicator overlay (pure geometry core,
  auto-hide `ClientMessage`, core/TrueType rendering, unit + Xvfb visual tests).
- Added [per_workspace_session_plan.md](../per_workspace_session_plan.md)
  detailing backwards-compatible v2 per-workspace session save/restore,
  out-of-order client routing, `ClearSession` multi-workspace fix, and unit +
  Xvfb round-trip tests.
- Listed both plans in [index.md](../index.md).

## [2026-11-20] themes | port motif theme and PR #6/#7 updates to main

- Ported `theme/motif.json` and `wiki/screenshots/motif.png` from PR #7 onto
  current `main`, updating `internal/wm/theme.go`, `theme_selection_test.go`,
  [colors.md](../colors.md), [margins.md](../margins.md), `README.md`, and
  `CHANGELOG.md`.
- Adapted non-superseded PR #6 fixes: anchored `/papyrwm` and `/papyrwm-ctl` in
  `.gitignore`, added `jezek/xgb` and `jezek/xgbutil` to `THIRD_PARTY_NOTICES`,
  and synced `README.md` / `CHANGELOG.md` drift.

## [2026-11-20] feature | implement Functional Core, workspaces, and automated testing

- Marked [functional_core_plan.md](../functional_core_plan.md) `current`
  (implemented across Phases F1–F4).
- Extracted pure X11-free `Workspace` and `WindowPlacement` (`workspace.go`),
  added `ApplyPlacements` diffing (`layout.go`, `frame.go`), and implemented
  configurable multi-workspaces (default 5, `Mod4-1..0` / `Mod4-Shift-1..0`,
  `_NET_WM_DESKTOP`, `papyrwm-ctl workspace` / `move-to-workspace`).
- Added `FuzzWorkspaceStateMachine` (`workspace_test.go`), Xvfb workspace /
  fullscreen / pan-traffic / `papyrwm-ctl` E2E tests
  (`workspace_integration_test.go`), and split `main_test.go` into
  `config_test.go`, `layout_test.go`, `spawn_test.go`, and `main_test.go`.
- Pruned 12 superseded/redundant wiki docs (`docker_audit_plan.md`,
  `config_and_session_plan.md`, `retro-ui-plan.md`, `truetype-font-plan.md`,
  `workspaces_plan.md`, `audit003.md`, `audit004.md`, `niri-comparison.md`,
  `test001.md`, `paperwm-concepts.md`, `minimap.md`, `cursor.md`) to keep only
  essential current reference docs.

## [2026-11-20] audit | implement Go & X11 optimization and simplicity audit

- Added [audit005.md](../audit005.md) documenting the implemented P1–P4 audit:
  fullscreen `ignoreUnmap` fix, `anim.Tween.Stop()`, tear-free O(N) panning and
  move-only `resizeFrame`, batched frame drawing, hoisted TrueType pixel masks,
  pipelined `internAtoms`, `reqID`-only IPC, collapsed `Theme.Palette` colors,
  and `PapyrWM` sub-struct grouping.
- Added [functional_core_plan.md](../functional_core_plan.md) planning the
  Functional Core / Imperative Shell refactor and automated testing upgrades,
  plus CI/local guardrails (`make check`, `-race` integration tests,
  `CGO_ENABLED=0`, `govulncheck`, and `TestGuardrail_*`).
- Listed [audit005.md](../audit005.md) and
  [functional_core_plan.md](../functional_core_plan.md) in
  [index.md](../index.md) and removed superseded historical plans
  (`fixplan.md`, `mega_plan.md`, `original-idea.md`, `audit001.md`).

## [2026-10-24] audit | document interaction polish and evidence

- Added `audit004.md` (later pruned) to distinguish existing PapyrWM
  interactions from optional polish and to prioritize workspace correctness.
- Recorded conditional candidates for reverse width cycling, focus-pan policy
  and drag edge auto-scroll, with trade-offs and evidence to gather first.
- Recommended opt-in local diagnostics only; no remote telemetry or runtime
  behavior changes.

## [2026-10-24] plan | add invariant-driven test plan

- Added `test001.md` (later superseded by [functional_core_plan.md](../functional_core_plan.md)) with staged recommendations for geometry
  fuzzing, workspace operation sequences, centralized invariants, Xvfb
  visibility/EWMH checks, fullscreen messages, minimap lifecycle, IPC and
  session compatibility.
- Linked the plan from `audit003.md` and the wiki catalog.
- Documentation only; no tests or runtime behavior changed.

## [2026-10-24] audit | record niri concepts for PapyrWM 1.0

- Added `audit003.md` and `niri-comparison.md` (later pruned after 1.0
  workspaces landed in [functional_core_plan.md](../functional_core_plan.md)).
- Marked the older workspace-count and move-window choices as superseded in
  `workspaces_plan.md`; no runtime code changed.

## [2026-10-23] feature | implement opt-in TrueType text

- `truetype-font-plan.md` reached `current` with delivered
  scope, deviations (13px default, startup core-font fallback, text-band upload)
  and measurements (+0.69 MB binary, 0.3–0.6 ms per caption raster).
- Updated [frame decorations](../frame-decorations.md), `retro-ui-plan.md`,
  [colours](../colors.md), [margins](../margins.md), [dependencies](../dependencies.md),
  [docker](../docker.md) and the [repo map](repo-map.md); picker artifacts are now
  `theme-picker-<name>-truetype-{off,on}`.
- Lesson: stored titles keep Unicode now; tests asserting `?` substitution must
  check the core backend's drawn text (`titleFont.fit`), not `Frame.Title`.

## [2026-10-18] plan | TrueType rendering for a future branch

- Added a planned design for pure-Go antialiased picker/caption fonts, bundled
  font licensing, configuration precedence and transactional reload.
- Included API sketches, X11 upload constraints, enabled/disabled tests,
  screenshot validation, references and implementation documentation checklist.
- No runtime code, font dependency or current rendering behavior changed.

## [2026-10-18] themes | add Dark+-inspired palette and verify discovery

- Added [dark-plus.json](../../theme/dark-plus.json), using win31 geometry
  with a charcoal/blue palette; documented selection in [colors](../colors.md).
- Picker screenshot cases now discover all built-in themes automatically.
  Removed test assumptions that theme names must equal renderer names or that
  the built-in list always has three entries.

## [2026-10-18] merge | reconcile live theme picker with main

- Added three keyboard-driven picker screenshot cases and
  `make theme-picker-snapshots`; documented PNG/JSON outputs in
  `retro-ui-plan.md`.

- Preserved both live-picker behavior and screenshot fixture guidance in
  `retro-ui-plan.md`.
- Included picker tests in the shared matrix selector and migrated their
  captures to the shared pixel helpers and same-name JSON layout sidecars.
- Restored the shell CLI client referenced by [IPC documentation](../ipc_plan.md).

## [2026-10-17] lint | bootstrap wiki-engine structure and fix lint findings

- Added required files (README, index, prologue/, operations/) from the wiki-engine scaffold and filled in the PapyrWM repo map and index.
- Added front matter to every page; retro-ui-plan.md is `current` (implemented).
- Linked leaf pages to related pages; fixed heading levels, a bare URL, a false link match and stray `#` lines.
