---
status: current
description: "Backwards-compatible v2 per-workspace session save and restore (implemented)."
created: 2026-11-21
updated: 2026-11-21
tags: [session, workspaces, persistence, implemented]
references: ["source:internal/wm/session.go", "source:internal/wm/main.go", "source:internal/wm/workspace.go", "source:internal/wm/workspace_ops.go", "source:internal/wm/wm_lifecycle.go", "source:internal/wm/session_test.go", "source:internal/wm/workspace_integration_test.go"]
---
# Per-Workspace Session Save & Restore Plan

## Summary

Today [session.go](../internal/wm/session.go) saves and restores only the active
workspace's `wm.Windows` and `wm.FocusIdx`. With multi-workspaces live on `main`
(default 5 workspaces, configurable 1–10), quitting or saving a session loses
windows on inactive workspaces and restores everything onto workspace 1.

This plan upgrades `session.json` to a backwards-compatible v2 schema that saves
all workspaces, their ribbon orders, per-window width ratios, per-workspace focus
indices, and the active workspace — while keeping legacy v1 `session.json` files
100% readable and fixing `ClearSession` to close windows across all workspaces.

## Current Gaps in the Codebase

1. **[session.go:40-77](../internal/wm/session.go):** `SaveSession()` iterates
   only `wm.Windows` (active workspace) and writes a flat `SessionState`.
2. **[session.go:114-167](../internal/wm/session.go):** `LoadSession()` copies
   `session.Windows` into a single `wm.pendingRestoredWindows` slice with no
   target workspace tracking.
3. **[main.go:518-617](../internal/wm/main.go):** `manageWindow()` always
   inserts matched restored windows into the active `wm.Windows` and calls
   `insertIndexForRestoredOrder()` against `wm.Windows` only.
4. **[wm_lifecycle.go:140-169](../internal/wm/wm_lifecycle.go):** `ClearSession()`
   sends `WM_DELETE_WINDOW` only to `wm.Windows` (active workspace), leaving
   windows on inactive workspaces open even though `Quit()` uses `wm.allWindows()`.

## Backwards-Compatible v2 Schema

Extend `SessionState` in [session.go](../internal/wm/session.go) additively:

```go
// SavedWorkspace represents one workspace's saved ribbon state.
type SavedWorkspace struct {
    Index      int           `json:"index"`       // 0-based workspace index
    FocusedIdx int           `json:"focused_idx"` // 0-based focused window within this workspace
    Windows    []SavedWindow `json:"windows"`
}

// SessionState holds the full saved multi-workspace state (v2) while remaining
// backwards-compatible with legacy v1 single-workspace files.
type SessionState struct {
    Version         int              `json:"version,omitempty"`          // 2 for multi-workspace; 0 for legacy v1
    ActiveWorkspace int              `json:"active_workspace,omitempty"` // 0-based active workspace
    Workspaces      []SavedWorkspace `json:"workspaces,omitempty"`

    // Legacy v1 fields (read when Version == 0 and len(Workspaces) == 0).
    FocusedIdx int           `json:"focused_idx,omitempty"`
    Windows    []SavedWindow `json:"windows,omitempty"`
}
```

### Pure Normalization Helper (`normalizeSession`)

Keep migration and clamping pure Go (100% unit-testable, no X11):

```go
type pendingRestoreWindow struct {
    SavedWindow
    Workspace int // 0-based target workspace (clamped to [0, wsCount-1])
}

type normalizedSession struct {
    ActiveWorkspace int
    FocusByWS       map[int]int
    Pending         []pendingRestoreWindow
}
```

Rules enforced by `normalizeSession(s SessionState, wsCount, ratiosLen int) normalizedSession`:
1. **Legacy v1 fallback:** If `len(s.Workspaces) == 0 && len(s.Windows) > 0`,
   synthesize `[]SavedWorkspace{{Index: 0, FocusedIdx: s.FocusedIdx, Windows: s.Windows}}`
   and `ActiveWorkspace = 0`.
2. **Workspace index clamping:** Any `SavedWorkspace.Index < 0` clamps to `0`;
   any `Index >= wsCount` clamps to `wsCount - 1` (matching `resizeWorkspaces`
   migration semantics when the user reduces `config.workspaces`). If multiple
   saved workspaces collapse onto `wsCount - 1`, their windows append in order
   with monotonically increasing synthetic `Index` values so ordering stays
   deterministic.
3. **Active workspace clamping:** `ActiveWorkspace` clamps to `[0, wsCount-1]`.
4. **Ratio index validation:** Any `WidthRatioIdx` outside `[0, ratiosLen-1]` is
   dropped to `nil` (existing behavior).
5. **Empty workspaces:** Workspaces with 0 windows are skipped in `Pending`;
   `FocusByWS` records `FocusedIdx` only for workspaces with ≥1 saved window.

## Runtime Save & Restore Flow

### `SaveSession()` ([session.go](../internal/wm/session.go))
- Iterate `wsIdx, ws := range wm.Workspaces`:
  - For each window `i, winID := range ws.Windows`: query `icccm.WmClassGet`,
    `resolveExec`, and `ws.RatioIdx(i)`.
  - Append a `SavedWorkspace{Index: wsIdx, FocusedIdx: ws.FocusIdx, Windows: ...}`
    for each non-empty workspace (or all workspaces with windows).
- Populate `SessionState{Version: 2, ActiveWorkspace: wm.ActiveWS, Workspaces: ...}`
  and write atomically via `writeFileAtomic` (mode `0600`).

### `LoadSession()` ([session.go](../internal/wm/session.go))
- Read and unmarshal `session.json`, then run `norm := normalizeSession(session, len(wm.Workspaces), len(wm.widthRatios()))`.
- Switch immediately to `norm.ActiveWorkspace` (`wm.ActiveWS = norm.ActiveWorkspace; wm.Workspace = wm.Workspaces[wm.ActiveWS]`, updating `_NET_CURRENT_DESKTOP`).
  - Switching immediately avoids a jarring workspace jump seconds after login
    when slow apps finish starting.
- Populate `wmRestoreState`:
  - `pendingRestoredWindows []pendingRestoreWindow`
  - `restoreOrderByWin map[xproto.Window]int`
  - `restoreFocusByWS map[int]int` (and `restoreFocusAppliedByWS map[int]bool`)
- Spawn every entry with non-empty `Exec` via `wm.launch(win.Exec)`.

### `manageWindow()` ([main.go](../internal/wm/main.go))
- Match incoming `WM_CLASS` (case-insensitive, first unmatched entry) in
  `wm.pendingRestoredWindows`:
  - Determine `targetWSIdx` (defaults to `wm.ActiveWS` for normal non-restored
    windows) and `targetWS := wm.Workspaces[targetWSIdx]`.
  - Compute `insertAt := wm.insertIndexForRestoredOrder(targetWS, restoredOrder)`
    so per-workspace ribbon order is preserved regardless of app startup race!
  - Insert into `targetWS` with `ratioIdx`.
  - Create frame and set `_NET_WM_DESKTOP` to `targetWSIdx`.
- **Background-workspace visibility:**
  - If `targetWSIdx != wm.ActiveWS`: call `wm.setFrameMapped(frame, false)` (or
    `suppressUnmap[winID]++` + `UnmapWindow` if unframed) immediately so windows
    restoring onto inactive workspaces never flash on screen or steal focus!
  - Update `_NET_CLIENT_LIST` via `wm.applyState()`.
- **Per-workspace focus application:**
  - Once no entries remain in `pendingRestoredWindows` for `targetWSIdx` and
    `!wm.restoreFocusAppliedByWS[targetWSIdx]`: clamp `restoreFocusByWS[targetWSIdx]`
    to `[0, len(targetWS.Windows)-1]`, mark applied, and set `targetWS.FocusIdx`.
  - If `targetWSIdx == wm.ActiveWS`, call `wm.focusAndAnimate(targetWS.FocusIdx)`.

### `ClearSession()` ([wm_lifecycle.go](../internal/wm/wm_lifecycle.go))
- Iterate `wm.allWindows()` instead of `wm.Windows` so windows on inactive
  workspaces are also asked to close cleanly.
- Clear `wm.FullscreenWin` on all workspaces, prune stale `winWidthRatioIdx`
  entries across all workspaces, remove `session.json`, and `wm.Relayout()`.

## Implementation Phases

1. **Phase S1 — Schema & Pure Normalization:** Add `SavedWorkspace`, v2 fields on
   `SessionState`, and pure `normalizeSession` in `session.go` with full unit
   tests for v1/v2, clamping, and out-of-range ratios.
2. **Phase S2 — Multi-Workspace `SaveSession` & `ClearSession`:** Update
   `SaveSession` to serialize all workspaces (`Version: 2`, `ActiveWorkspace`),
   and update `ClearSession` to close `wm.allWindows()`.
3. **Phase S3 — Multi-Workspace `LoadSession` & `manageWindow` Routing:** Update
   `wmRestoreState`, `LoadSession`, `manageWindow`, and
   `insertIndexForRestoredOrder(ws, order)` to route arriving clients to their
   target workspaces with background-frame hiding and per-workspace focus
   restoration.

## Test Plan

### Unit Tests (`internal/wm/session_test.go`)
- **`TestNormalizeSession_LegacyV1`:** v1 JSON (`{"focused_idx":1,"windows":[...]}`)
  maps cleanly to workspace 0 with `ActiveWorkspace == 0` and preserved indices/ratios.
- **`TestNormalizeSession_V2MultiWorkspace`:** preserves `ActiveWorkspace`,
  per-workspace `FocusByWS`, window ordering, and drops invalid `WidthRatioIdx`.
- **`TestNormalizeSession_WorkspaceCountShrunk`:** session saved with 5
  workspaces loaded with `wsCount=3` clamps workspaces 3 & 4 onto workspace 2
  without index collisions and clamps `ActiveWorkspace`.
- **`TestSaveSession_MultiWorkspaceJSON`:** verifies `Version: 2`,
  `ActiveWorkspace`, and atomic write (`writeFileAtomic`) with nil X fallback.
- **`TestClearSession_ClosesAllWorkspaces`:** verifies `ClearSession` resets
  fullscreen/stale ratios across all workspaces and removes `session.json`.

### Xvfb Integration Tests (`internal/wm/workspace_integration_test.go`)
- **`TestIntegration_PerWorkspaceSessionRoundTrip`:**
  1. Start WM with 5 workspaces on Xvfb; map 2 clients on ws 0 (different width
     ratios, focus on index 1) and 1 client on ws 2; switch to ws 2.
  2. Call `SaveSession()`; verify v2 `session.json` contains both workspaces and
     `active_workspace: 2`.
  3. Start a fresh WM with `LoadSession()` (using `mockExecutor` so we control
     arrival order); verify `wm.ActiveWS == 2`.
  4. Map simulated clients with matching `WM_CLASS` in **reverse** order (ws 0
     window 1, ws 2 window 0, ws 0 window 0).
  5. Assert:
     - ws 2 client is `MapStateViewable` with `_NET_WM_DESKTOP == 2` and focused.
     - ws 0 clients are `MapStateUnmapped` with `_NET_WM_DESKTOP == 0`, in exact
       saved ribbon order `[win0, win1]`, with saved `WidthRatioIdx` and
       `FocusIdx == 1`.
     - Switching to ws 0 maps ws 0 clients cleanly and focuses `win1`.
     - Teardown passes `assertCleanWMState(t, wm)`.
- **`TestIntegration_LegacyV1SessionRestore`:** verifies a hand-written v1
  `session.json` restores cleanly onto workspace 0 under the new code.

## Related Pages

- [functional_core_plan.md](functional_core_plan.md) — Pure `Workspace` core and multi-workspace architecture.
- [workspace_indicator_plan.md](workspace_indicator_plan.md) — Visual workspace indicator overlay.
- [ipc_plan.md](ipc_plan.md) — `save-session` and `clear-session` IPC commands.
