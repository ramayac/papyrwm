---
id: workspaces_plan
title: Virtual Desktops / Workspaces Plan
type: concept
lifecycle: planned
description: "Plan for virtual desktops/workspaces on top of the ribbon."
created: "2026-08-08"
updated: "2026-08-08"
tags: [workspaces, plan]
---

> ⚠️ **STATUS: PLANNED** — Future/intended work, not yet built. Do not assume it exists.

# Virtual Desktops / Workspaces Plan

**Status:** 🔲 Planned | **Target:** Phase 1 (gold release) | **Date:** 2026-08-08

> **Updated direction:** The fixed-ten/no-window-migration choices below are
> historical draft decisions. The 1.0 direction is a configurable count
> defaulting to five, with moving the focused window between workspaces in
> scope. See [audit003.md](audit003.md) for the current comparison and
> recommendations before implementation.

## Motivation

PapyrWM currently has one infinite ribbon. With more than ~6 windows,
navigation becomes chaotic — the user must scroll past dozens of strips
to find the one they want. Virtual workspaces (desktops) are the standard
solution used by every mainstream WM (i3, sway, dwm, bspwm, openbox).

Each workspace has its **own independent ribbon** — switching workspaces
swaps the entire set of windows, camera position, and width ratios.

## Design

### Data model

```go
// Workspace holds the full state of one virtual desktop.
type Workspace struct {
    Windows          []xproto.Window
    FocusIdx         int
    widthRatioIdx    int                         // global default for new windows
    winWidthRatioIdx map[xproto.Window]int       // per-window ratio overrides
}

// PapyrWM gains:
type PapyrWM struct {
    // ... existing fields ...
    Workspaces    [10]Workspace  // fixed 10 workspaces (0–9)
    CurrentWS     int            // active workspace index (0–9)
}
```

### Helper: current workspace

```go
func (wm *PapyrWM) ws() *Workspace {
    return &wm.Workspaces[wm.CurrentWS]
}
```

All existing code that reads `wm.Windows`, `wm.FocusIdx`, `wm.widthRatioIdx`,
or `wm.winWidthRatioIdx` is updated to use `wm.ws().Windows`, etc.

### Key decisions

| Decision | Rationale |
|---|---|
| Fixed 10 workspaces | Simpler than dynamic. Matches i3/dwm convention. `Super+0` = workspace 10 (index 9). |
| Per-workspace independent ribbon | Each workspace has its own window list, focus index, and width ratios. Switching workspaces does not affect other workspaces. |
| No window migration across workspaces (v1) | `Super+Shift+N` to move window to workspace N can be added in v1.1. |
| Workspace state saved in session | `session.json` gains a `current_ws` field and per-workspace window lists. |
| Empty workspaces shown in pager | All 10 workspaces are always reported via EWMH, even if empty. |
| Workspace switching without animation | Instant switch — camera re-centers on the new workspace's focused window. |

### Keybindings

| Shortcut | Action |
|---|---|
| `Super+1` – `Super+9` | Switch to workspace 1–9 |
| `Super+0` | Switch to workspace 10 |
| `Super+Shift+1` – `Super+Shift+0` | Move focused window to workspace N (future — v1.1) |

### Config

```json
{
  "workspaces": 10,
  "keys": {
    "workspace_1": "Mod4-1",
    "workspace_2": "Mod4-2",
    "workspace_3": "Mod4-3",
    "workspace_4": "Mod4-4",
    "workspace_5": "Mod4-5",
    "workspace_6": "Mod4-6",
    "workspace_7": "Mod4-7",
    "workspace_8": "Mod4-8",
    "workspace_9": "Mod4-9",
    "workspace_10": "Mod4-0"
  }
}
```

The `workspaces` config key sets the count (default 10, min 1, max 32).

### EWMH integration

| Atom | Value |
|---|---|
| `_NET_NUMBER_OF_DESKTOPS` | `workspaces` config value (default 10) |
| `_NET_CURRENT_DESKTOP` | `wm.CurrentWS` (0-indexed) |
| `_NET_DESKTOP_NAMES` | UTF-8 strings: `"1"`, `"2"`, …, `"10"` |
| `_NET_WM_DESKTOP` | Set per-window to `wm.CurrentWS` at map time |
| `_NET_DESKTOP_VIEWPORT` | Updated on workspace switch (new camera position) |

### switchWorkspace(n int) procedure

```go
func (wm *PapyrWM) switchWorkspace(n int) {
    if n < 0 || n >= len(wm.Workspaces) {
        return
    }
    if n == wm.CurrentWS {
        return // already on this workspace
    }
    wm.debugf("Workspace: %d → %d", wm.CurrentWS, n)
    // Unmap all windows on the old workspace.
    for _, winID := range wm.ws().Windows {
        if f, ok := wm.Frames[winID]; ok {
            xproto.UnmapWindow(wm.X.Conn(), f.FrameID)
        } else {
            xproto.UnmapWindow(wm.X.Conn(), winID)
        }
    }
    wm.CurrentWS = n
    // Remap all windows on the new workspace.
    for _, winID := range wm.ws().Windows {
        if f, ok := wm.Frames[winID]; ok {
            xproto.MapWindow(wm.X.Conn(), f.FrameID)
        }
    }
    // Update EWMH.
    wm.updateDesktopHints()
    wm.Relayout()
}
```

### Implementation plan

1. **Define `Workspace` struct** — `workspace.go`, extracted from current `PapyrWM` fields.
2. **Add `Workspaces [10]Workspace` and `CurrentWS int`** to `PapyrWM` struct.
3. **Add `ws() *Workspace` helper** and update all read sites.
4. **Refactor `Relayout()`** — iterate `wm.ws().Windows` instead of `wm.Windows`.
5. **Refactor navigation** — `ScrollLeft/Right/CycleWidth/animateTo` use `wm.ws().*`.
6. **Add `switchWorkspace(n int)`** — map/unmap windows, update EWMH.
7. **Wire keybindings** in `main()` — 10 keybinding handlers or a loop.
8. **Update `config.go`** — `workspaces` key, 10 keybinding defaults.
9. **Update `session.go`** — per-workspace save/restore, `current_ws` field.
10. **Update tests** — workspace-aware `newTestWM()`, test switching.
11. **Update `README.md`** and `AGENTS.md`.

### Files touched

| File | Change |
|---|---|
| `workspace.go` | New file — `Workspace` struct, `ws()` helper, `switchWorkspace()` |
| `main.go` | Struct changes, keybinding wiring (10 handlers or loop) |
| `layout.go` | `Relayout()` and math helpers use `wm.ws()` |
| `config.go` | `ConfigWorkspaces` type, 10 keybinding defaults |
| `session.go` | Per-workspace save/restore, `current_ws` field |
| `main_test.go` | Workspace-aware test helpers, switch tests |
| `AGENTS.md` | Workspace development guide |
| `README.md` | Updated keybinding table, workspace documentation |

### Risks

- **Session restore complexity** — multi-workspace session restore must handle windows mapping to wrong workspaces. Mitigation: restore all windows on workspace 0, then move them to their saved workspaces after all have mapped.
- **Focus follows workspace** — switching workspaces focuses the saved `FocusIdx`. If that window was closed between switches, clamp to 0.
- **Memory** — 10 workspaces × N windows is trivial. Even 1000 windows is <1MB of Go structs.
- **MapRequest routing** — new windows always map to the current workspace. This is correct behavior (the user is looking at that workspace).
- **Frame visibility** — frames from the old workspace must be unmapped on switch. Our per-window frame tracking (`wm.Frames` map) makes this straightforward.

### Depends on

- A1 (code extraction) — keeps `main.go` manageable after adding workspace logic.
- A6 (Executor interface) — session restore uses `wm.Exec.Exec()`.

## Related

- [audit003.md](audit003.md) — revised 1.0 scope and source-backed niri comparison
- [niri-comparison.md](niri-comparison.md) — detailed pinned-source notes
- [mega_plan.md](mega_plan.md) — roadmap phases A1/A6 referenced above
- [paperwm-concepts.md](paperwm-concepts.md) — PaperWM concepts behind workspaces
- [ipc_plan.md](ipc_plan.md) — IPC commands workspaces would extend
