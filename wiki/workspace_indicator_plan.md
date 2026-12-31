---
status: legacy
description: "Historical implementation plan for the X11 workspace indicator overlay, shipped and extended as the minimap plugin."
superseded_by: "plugin-system.md"
created: 2026-11-21
updated: 2026-12-31
tags: [workspaces, ui, overlay, plan]
references: ["source:internal/wm/plugin_minimap.go", "source:internal/wm/overlay.go", "source:internal/wm/text.go", "source:internal/wm/workspace.go", "source:internal/wm/workspace_ops.go", "source:internal/wm/config.go", "source:internal/wm/config_reload.go", "source:internal/wm/main.go", "source:internal/wm/ipc.go"]
---
# Workspace Indicator Overlay Plan

> **Implemented & Extended:** Shipped as the built-in `minimap` plugin (combining clickable workspace pips with a live 1D active-ribbon radar); see [plugin-system.md](plugin-system.md).

## Summary

Now that multi-workspaces are live (`Super+1..0`, `Super+Shift+1..0`, default 5
workspaces), daily-driving PapyrWM benefits from a tiny, glanceable indicator
showing which workspace is active and which workspaces hold windows.

This plan designs a minimalist X11 override-redirect overlay grounded directly in
existing PapyrWM primitives (`theme_picker.go`, `text.go`, `Theme.Palette`,
`ClientMessage` event-loop routing, and `prepareConfig`/`commitConfig`), with
zero new dependencies, zero compositing, and no impact on window geometry.

## Design Goals & Invariants

- **Single X11 event-loop thread:** All window creation, drawing, show/hide, and
  destruction happen on `xevent.Main()`. Auto-hide timers notify the event loop
  via a root `ClientMessage` (`PAPYRWM_INDICATOR_HIDE`) and check `wm.xDead.Load()`.
- **Non-intrusive:** Override-redirect window on `RootDepth`/`RootVisual` (never
  inherits a client's ARGB visual). Never calls `GrabKeyboard` or
  `SetInputFocus`. Never shrinks `windowHeight()` or `windowWidth()`.
- **Theme-native, zero hardcoded colours:** Reads `wm.decorationTheme().Palette`
  (`Face`, `Highlight`, `Shadow`, `Outline`, `TitleActive`, `TitleInactive`,
  `TextActive`, `TextInactive`) so all 5 built-in themes (`win31`, `windowmaker`,
  `papyr`, `dark-plus`, `motif`) and user themes work automatically.
- **Font contract:** Owns its own `*titleFont` opened/closed via
  `openTextFont`/`closeTextFont` (separate from `wm.titleFont` and
  `wm.picker.font`), prepared transactionally in `prepareConfig` and committed in
  `commitConfig`. Supports both core `fixed` and opt-in TrueType via `drawText`.
- **Stacking & fullscreen:** Hidden whenever `wm.FullscreenWin != 0`. Stays below
  `wm.picker` when the theme picker is open (`raiseThemePicker()`).

## Configuration & Controls

Add an optional `indicator` block to `Config` in
[config.go](../internal/wm/config.go):

```json
{
  "indicator": {
    "mode": "auto",
    "position": "top-right",
    "timeout_ms": 1200
  }
}
```

- **`mode`**:
  - `"auto"` *(default)*: pops up on `SwitchWorkspace`, `MoveFocusedToWorkspace`,
    or manual toggle, then hides after `timeout_ms`.
  - `"always"`: stays visible (except when `FullscreenWin != 0`).
  - `"off"`: disabled; no X11 window or font is created.
- **`position`**: `"top-right"` *(default)*, `"bottom-right"`, `"top-center"`,
  `"bottom-center"`.
- **`timeout_ms`**: integer in `[0, 10000]`, default `1200` (ignored when
  `mode != "auto"`).
- **Keybinding & IPC:**
  - `keys.workspace_indicator` (default `"Mod4-m"`): toggles visibility (or
    flashes in `"auto"` mode).
  - `papyrwm-ctl toggle-indicator` via `ipc.go` + [papyrwm-ctl](../papyrwm-ctl).

## Pure Core & X11 Shell Split

Following [functional_core_plan.md](functional_core_plan.md), keep geometry and
hit-testing pure Go in a new file `internal/wm/workspace_indicator.go`:

### Pure Types & Functions (No X11)

```go
type indicatorCell struct {
    Workspace int // 0-based
    Rect      frameRect
    Active    bool
    Occupied  bool
}

type indicatorGeometry struct {
    X, Y, W, H int
    Cells      []indicatorCell
}
```

- `computeIndicatorGeometry(screenW, screenH, gap int, pos string, wsCount, activeWS int, occupied []bool, fontH int) indicatorGeometry`
  - Computes square/pill cells (`cellH = fontH + 8`, `cellW = max(cellH, fontH+12)`,
    2px bevel, 4px padding) positioned at `pos` inset by `gap`, clamped to
    `[0, screenW]` / `[0, screenH]`.
- `(g indicatorGeometry) hitWorkspace(x, y int) int` — returns 0-based workspace
  index on click, or `-1`.

### X11 Shell (`workspaceIndicator` on `PapyrWM`)

```go
type workspaceIndicator struct {
    window    xproto.Window
    gc        xproto.Gcontext
    font      *titleFont
    visible   bool
    geom      indicatorGeometry
    hideTimer *time.Timer
    hideGen   atomic.Uint64
}
```

- **Creation / teardown:**
  - Lazy creation on first `showIndicator()` (mode != `"off"`).
  - Connected handlers on `ind.window`: `ExposeFun` (redraws), `ButtonPressFun`
    (left-click calls `wm.SwitchWorkspace(idx)` via `geom.hitWorkspace`),
    `DestroyNotifyFun` (cleans up cleanly if destroyed externally).
  - `closeIndicator()` stops `hideTimer`, detaches events, destroys window, frees
    GC, closes `ind.font`, and sets `wm.indicator = nil`.
  - Called from `releaseDecorationResources()` ([title.go](../internal/wm/title.go))
    and asserted nil in `assertCleanWMState`
    ([testhelpers_test.go](../internal/wm/testhelpers_test.go)).
- **Auto-hide timer (race-free):**
  - `scheduleIndicatorHide()` increments `hideGen`, stops any previous
    `hideTimer`, and schedules `time.AfterFunc(timeout, func() { wm.postIndicatorHide(gen) })`.
  - `postIndicatorHide(gen)` checks `wm.xDead.Load()` and sends a root
    `ClientMessage` (`wm.indicatorHideAtom`, `Data32[0..1] = gen`).
  - `connectRootEvents()` handles `wm.indicatorHideAtom`: only hides if
    `gen == wm.indicator.hideGen.Load()` and `wm.Cfg.Indicator.Mode == "auto"`.
- **Rendering (`drawIndicator()`):**
  - Reuses batched `PolyFillRectangle` by colour (like `redrawRetroFrame`):
    - Outer bevel: `Face`, 1px `Highlight` (top/left), 1px `Shadow` (bottom/right),
      1px `Outline`.
    - Per cell (`"1"`..`"10"`):
      - Active: `TitleActive` fill + `TextActive` text.
      - Occupied inactive: `TitleInactive` fill + `TextInactive` text.
      - Empty inactive: `Face` fill + `Outline` text.
    - All text drawn via `wm.drawText(ind.font, wm.rootTextTarget(drawable), ind.gc, cell.Rect, tx, label, fg, bg)`.
- **Triggers:**
  - `SwitchWorkspace`, `MoveFocusedToWorkspace` → `wm.showIndicator(true)`
  - `applyState`, `commitConfig`, RandR `ConfigureNotify` → `wm.refreshIndicator()`
    (hides if `FullscreenWin != 0`, updates geometry/occupied cells/font, keeps
    below `wm.picker`).
  - `prepareConfig` / `commitConfig` ([config_reload.go](../internal/wm/config_reload.go)):
    prepares replacement `indicatorFont` when `wm.indicator != nil && wm.indicator.font.spec != theme.Font`,
    releasing it in `preparedConfig.release` on failure.

## Implementation Phases

1. **Phase I1 — Config & Pure Geometry:** Add `ConfigIndicator` to `config.go`
   with defaults/validation, add `indicatorHideAtom` to `wmAtoms`/`internAtoms`,
   implement `computeIndicatorGeometry` and `hitWorkspace`.
2. **Phase I2 — X11 Overlay & Auto-Hide:** Implement `workspaceIndicator`
   lifecycle, batched rendering via `drawText`, click-to-switch, fullscreen
   suppression, `prepareConfig`/`commitConfig` font swap, and
   `releaseDecorationResources` cleanup.
3. **Phase I3 — Keybinding, IPC & Docs:** Wire `Mod4-m` in `registerBindings`,
   `toggle-indicator` in `ipc.go` and `papyrwm-ctl`, and update `README.md`,
   `wiki/keyboard-mappings.md`, and `wiki/ipc_plan.md`.

## Test Plan

### Unit Tests (`internal/wm/workspace_indicator_test.go`)
- **Config parsing & validation:** defaults (`mode="auto"`, `position="top-right"`,
  `timeout_ms=1200`), invalid `mode`/`position`/`timeout_ms` rejected on both
  load and hot-reload.
- **Pure geometry (`computeIndicatorGeometry`):**
  - All 4 positions (`top-right`, `bottom-right`, `top-center`, `bottom-center`).
  - Workspace counts 1, 5, 10; tiny screens (clamped inside viewport, no negative
    sizes).
  - `hitWorkspace` hits inside every cell and returns `-1` on bevel/outside.
- **Timer & resource guardrails:**
  - Rapid `scheduleIndicatorHide` resets cancel prior timers; `closeIndicator()`
    leaves zero leaked goroutines (`assertNoGoroutineLeak`) and passes
    `assertCleanWMState`.

### Xvfb Integration Tests (`internal/wm/workspace_indicator_integration_test.go`)
- **`TestIntegration_WorkspaceIndicatorLifecycle`:**
  - Switch workspace → indicator maps (`MapStateViewable`), shows active cell
    with `TitleActive` pixels and occupied cell with `TitleInactive` pixels.
  - Fullscreen window → indicator unmaps (`MapStateUnmapped`); exit fullscreen →
    remaps in `"always"` mode.
  - Auto-hide `PAPYRWM_INDICATOR_HIDE` ClientMessage with stale `gen` is ignored;
    matching `gen` unmaps the indicator.
  - Synthetic `ButtonPress` on cell 3 switches `wm.ActiveWS` to `2`.
  - `releaseDecorationResources()` passes `assertCleanWMState(t, wm)`.
- **`TestIntegration_WorkspaceIndicatorTextBackends`:**
  - Runs with TrueType **off and on** across themes (`win31`, `dark-plus`,
    `motif`), proves backend with `assertTextBackend`, asserts palette pixels,
    and writes labeled captures (`workspace-indicator-<theme>-truetype-{off,on}`)
    via `writeArtifactPNG` + `logLayoutMetadata`.
- **`TestIntegration_WorkspaceIndicatorConfigReload`:**
  - Live reload changing theme/font updates indicator font atomically; broken
    TrueType font reload preserves old indicator font and live state.

## Related Pages

- [functional_core_plan.md](functional_core_plan.md) — Functional Core / Imperative Shell and multi-workspaces.
- [frame-decorations.md](frame-decorations.md) — Core and TrueType text rendering rules.
- [colors.md](colors.md) — Theme palette roles reused by the indicator.
- [ipc_plan.md](ipc_plan.md) — IPC commands and `papyrwm-ctl`.
