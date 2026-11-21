---
status: current
description: "Functional Core, Imperative Shell architecture for PapyrWM workspaces, plus invariant-driven fuzzing, E2E CLI, and X11 regression tests (implemented)."
created: 2026-11-20
updated: 2026-11-20
tags: [architecture, workspaces, testing, implemented]
references: ["source:internal/wm/workspace.go", "source:internal/wm/workspace_ops.go", "source:internal/wm/workspace_test.go", "source:internal/wm/workspace_integration_test.go", "source:internal/wm/main.go", "source:internal/wm/layout.go", "source:internal/wm/frame.go", "source:internal/wm/ipc.go", "source:papyrwm-ctl"]
---
# Functional Core & Automated Testing Plan

## Summary

PapyrWM's codebase is compact (~4,200 LOC production Go), zero-CGo, and
single-threaded on the X11 event loop. After the P1–P4 optimizations in
[audit005.md](audit005.md), two structural opportunities remain before
implementing 1.0 workspaces ([audit003.md](audit003.md)):

1. **Functional Core, Imperative Shell:** Separate pure ribbon/workspace state
   and layout calculation from X11 protocol mutations so 1.0 workspaces drop in
   cleanly and state transitions can be fuzzed at 100k ops/sec without Xvfb.
2. **Automated Testing Upgrades:** Add invariant-driven fuzz tests, a real
   `papyrwm-ctl` end-to-end smoke test in CI, X11 traffic regression tests,
   automated visual regression checks, and a modular split of `main_test.go`.

## Architecture: Current vs. Target

### Current Hub-and-Spoke Design

`PapyrWM` currently owns both pure ribbon state (`Windows`, `FocusIdx`,
`winWidthRatioIdx`, `FullscreenWin`) and X11 side effects (frames, atoms,
grabs, rendering, IPC). Adding workspaces in this layout requires threading
workspace indexing through almost every method on `*PapyrWM`.

```mermaid
flowchart TD
    Main["cmd/papyrwm"] --> WM["PapyrWM (Event Loop + State + X11 I/O)"]
    WM --> Layout["layout.go (Ribbon Math + Relayout)"]
    WM --> Frame["frame.go + theme_draw.go (X11 Frames)"]
    WM --> Text["text.go + title.go (Core + TrueType)"]
    WM --> Picker["theme_picker.go (Popup)"]
    WM --> IPC["ipc.go (Unix Socket + ClientMessage)"]
    WM --> Anim["wm_animation.go + anim.Tween"]
    WM --> Session["session.go + config.go"]
```

### Target Design: Functional Core, Imperative Shell

Keep the same lightweight `internal/wm` package — no new frameworks or
abstraction layers — and introduce two clean boundaries:

```mermaid
flowchart LR
    subgraph Core["Pure Go Core (No X11, 100% Fuzzable)"]
        WS["Workspace / Ribbon State\n(Windows, FocusIdx, WidthRatios, Fullscreen)"]
        Plan["ComputeLayout(screen, theme, cam)\n-> []WindowPlacement"]
        WS --> Plan
    end

    subgraph Shell["X11 Imperative Shell (Main Event Loop)"]
        Loop["PapyrWM Event Loop\n(Workspaces[], ActiveWS, Frames, Atoms)"]
        Apply["ApplyPlacements(desired)\n(Diff vs Frame.{X,Y,W,H,Mapped,Extents})"]
        Render["Theme / Text Renderer"]
        IPC["IPCServer (Snapshot + reqID Queue)"]
        Loop --> Apply
        Apply --> Render
        IPC --> Loop
    end

    Loop --> WS
    Plan --> Apply
```

### Concrete Types (Minimal, Idiomatic Go)

- **`Workspace` (pure state):** Owns `Windows []xproto.Window`, `FocusIdx int`,
  `WidthRatioIdx int`, `WinRatioIdx map[xproto.Window]int`, and
  `FullscreenWin xproto.Window`. Pure methods: `Insert`, `Remove`, `Swap`,
  `FocusLeft`, `FocusRight`, `CycleWidth`, `CameraTarget`, `ComputeLayout`.
- **`WindowPlacement` (pure output):**
  `{Client xproto.Window, X, Y, W, H int, Mapped, Fullscreen, Active bool}`.
- **`ApplyPlacements(desired []WindowPlacement)` (X11 shell):** Single diff
  loop on `PapyrWM` that compares each desired placement against cached `Frame`
  state (`X, Y, W, H, extents, clientMapped, frameMapped`), emitting only the
  minimal X11 requests needed (move-only during pan, resize+extents only on
  size/theme change, map/unmap only on visibility transitions).

### Why This Unlocks 1.0 Workspaces Cleanly

- `PapyrWM` holds `Workspaces []*Workspace` and `ActiveWS int`, while `Frames`,
  `frameToClient`, and `suppressUnmap` remain global maps on `PapyrWM`.
- Switching workspaces swaps `ActiveWS`, recomputes placements (inactive
  workspace frames have `Mapped: false`), and calls `ApplyPlacements` — one
  visibility transition path for workspace switch, minimize, and fullscreen.

## Implementation Phases

### Phase F1 — Extract Pure `Workspace` & `WindowPlacement` (Single Workspace)
- Move ribbon order, focus, per-window width ratios, and `FullscreenWin` into
  `Workspace` (initially `wm.ws` with 1 workspace, zero behavior change).
- Implement pure `ComputeLayout(screenW, screenH, gap, border int, t Theme, camX int, minimized map[xproto.Window]bool) []WindowPlacement`.
- Route `applyGeometry` through `ApplyPlacements(desired)`.
- **Done when:** All existing unit and Xvfb integration tests pass with zero
  behavior or screenshot changes.

### Phase F2 — Invariant-Driven State-Machine & Fuzz Testing
Follow [test001.md](test001.md) using Go's built-in `testing.F`:
- Define a central `assertWorkspaceInvariants(t, ws, placements)`:
  - `FocusIdx` in bounds (`0` when empty, `[0, len-1]` otherwise)
  - No duplicate window IDs
  - Monotonic, non-overlapping `X` coordinates in `placements`
  - Symmetric top/bottom gaps matching `cfg.Gap`
  - Fullscreen window (if set) belongs to `ws.Windows`
- Add `FuzzWorkspaceStateMachine(f *testing.F)` driving random sequences of
  `Insert`, `Remove`, `ScrollLeft`, `ScrollRight`, `CycleWidth`, `Swap`,
  `Minimize`, `Fullscreen`, and `ReloadConfig`.

### Phase F3 — End-to-End CLI, Protocol & Visual Automation
1. **Real `papyrwm-ctl` E2E test in CI:** Under `xvfb-run`, launch
   `bin/papyrwm` + `bin/papyr-mock` and execute the actual
   [papyrwm-ctl](../papyrwm-ctl) shell script (`list-windows`, `get-focused`,
   `focus-right`, `cycle-width`, `reload`, `quit`), validating JSON output and
   exit codes.
2. **X11 traffic & fullscreen regression tests:** Add focused Xvfb tests
   verifying that:
   - Horizontal panning (`applyGeometry(false)`) emits zero client resize
     `ConfigureNotify` events and zero `_NET_FRAME_EXTENTS` `PropertyNotify`
     events.
   - Toggling fullscreen on/off does not swallow a subsequent real client
     `UnmapNotify`.
3. **Automated visual regression checks:** Extend `TestIntegration_ThemeScreenshots`
   and `TestIntegration_ThemePickerScreenshots` with deterministic region-pixel
   checks (or golden hashes) so unintended visual regressions fail CI instead
   of relying solely on manual PNG inspection.
4. **Split `internal/wm/main_test.go` (2,584 LOC):** Break into focused files
   matching production boundaries: `config_test.go`, `layout_test.go`,
   `animation_test.go`, and `spawn_test.go`.

### Phase F4 — Multi-Workspace 1.0 Rollout
- Replace single `wm.ws` with `wm.Workspaces []*Workspace` + `wm.ActiveWS int`
  (configurable count, default 5, per [audit003.md](audit003.md)).
- Add workspace switch, move-focused-window, `_NET_WM_DESKTOP`, IPC snapshot
  fields, and multi-workspace invariants to `FuzzWorkspaceStateMachine`.

## Related Pages

- [audit003.md](audit003.md) — PapyrWM 1.0 workspace, fullscreen, and minimap scope.
- [audit005.md](audit005.md) — Completed Go & X11 optimization and simplicity audit.
- [test001.md](test001.md) — Invariant-driven test plan.
- [workspaces_plan.md](workspaces_plan.md) — Earlier workspace notes.
