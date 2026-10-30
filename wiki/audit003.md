---
id: audit003
title: "Audit 003: Niri concepts and PapyrWM 1.0"
type: concept
lifecycle: current
description: "Audit of niri concepts that overlap with PapyrWM and recommendations for the 1.0 workspace, fullscreen and minimap scope."
created: "2026-10-24"
updated: "2026-10-30"
tags: [audit, niri, roadmap]
sources:
  - file: internal/wm/layout.go
  - file: internal/wm/wm_fullscreen.go
  - file: internal/wm/ipc.go
  - file: internal/wm/theme_picker.go
---
# Audit 003: Niri concepts and PapyrWM 1.0

## Summary

Niri is a useful conceptual comparison for PapyrWM's horizontally scrolling
window layout, but it is a Wayland compositor with a much broader rendering
and interaction model. PapyrWM already shares the core horizontal camera and
width-preset ideas. The most useful transferable ideas are explicit
workspace-owned state, preserving normal sizing state while fullscreen
overrides presentation, and testing state transitions against invariants. The
proposed PapyrWM test layers and invariants are detailed in
[test001.md](test001.md).
For opportunities to polish PapyrWM's already implemented interactions and
gather user-centered evidence, see [audit004.md](audit004.md).

For PapyrWM 1.0, focus on workspaces and a lightweight schematic minimap.
Fullscreen handling already exists for application-requested EWMH changes;
preserve it while workspace behavior is developed. Do not adopt niri's live
compositor overview, dynamic workspace lifecycle, or protocol stack.

This audit reflects the user-confirmed direction:

- Workspaces have a configurable count, default **5**.
- Moving the focused window between workspaces is in scope.
- The minimap is a schematic overlay with a manual toggle, not auto-hide.
- New fullscreen policy decisions are deferred; keep current behavior for 1.0.
- Changing directional navigation while fullscreen is post-1.0.

## Comparison

The niri details below refer to pinned revision
[`e19df12cf81ffe805609fee497da1a097066ad2f`](https://github.com/niri-wm/niri/tree/e19df12cf81ffe805609fee497da1a097066ad2f).
The PapyrWM inspection was at `06531d764edd286b719dcaef5fba792ef03a57d4`.
See [niri-comparison.md](niri-comparison.md) for the detailed source map and
references.

| Concept | Niri | PapyrWM today | Audit finding / 1.0 recommendation |
|---|---|---|---|
| Horizontal scrolling layout | Columns in a scrolling space; a scalar view offset pans the layout. | A 1D ribbon; `ribbonX`, `cameraTarget`, and `cameraX` pan to center the focused window ([layout.go](../internal/wm/layout.go)). | **Already aligned.** Keep PapyrWM's simpler one-window-per-position layout; no rewrite is warranted. |
| Focus and width | Fit/center policies and fixed or proportional column widths with presets. | Focused window is centered; configurable proportional width presets with per-window ratios. | **Already aligned enough for 1.0.** Optional fit-to-view behavior and fixed-pixel widths can wait. |
| Workspace state | Each workspace owns its own scrolling layout and related state. | Window ribbon, focus and width state are global; workspaces are only described in an older plan ([workspaces_plan.md](workspaces_plan.md)). | **Core 1.0 gap.** Make ribbon order, focus and width state workspace-owned, while client/frame lookup stays global. |
| Workspace lifecycle | Dynamic workspaces maintain empty-workspace invariants and stable IDs. | No workspace runtime yet; older draft assumes a fixed ten and defers moving clients. | **Keep 1.0 simpler.** Configurable count (default 5), numbered workspaces, switch and move-focused-window actions. Do not auto-create/delete workspaces. |
| Fullscreen and restoration | Normal, maximized and fullscreen are separate sizing modes; normal width remains available under an override. | EWMH fullscreen add/remove/toggle is implemented in [wm_fullscreen.go](../internal/wm/wm_fullscreen.go); there is no dedicated user toggle command. | **Not a missing base feature.** Preserve behavior during refactoring; revisit policy/controls separately after workspace semantics are clearer. |
| Overview and minimap | Overview is an animated zoom of live workspace content rendered by the compositor. | Previous root-drawn minimap was removed after event-loop races ([minimap.md](minimap.md)). | **Different implementations.** Build a schematic X11 overlay, not scaled live windows or a root-window drawing callback. |
| IPC | Stable workspace IDs, initial snapshots and incremental state events. | Unix socket; immutable atomic read snapshots and mutating commands posted to the event loop ([ipc.go](../internal/wm/ipc.go)). | Extend PapyrWM's snapshot and event-loop command path for workspace operations; a full event stream is unnecessary for an internal minimap. |
| State-transition tests | Central invariants and generated operation sequences exercise layout changes. | Unit and Xvfb integration tests already exercise layout, geometry and lifecycle. | Add workspace ownership/visibility invariants and bounded generated operation sequences using PapyrWM's existing test patterns. |

## Findings and actions

### Finding 1 — Keep the camera model; isolate workspace state

The ribbon/camera is already PapyrWM's central layout model and is conceptually
close to niri's scrolling view. Workspaces should contain independent window
order, focused window and width defaults/overrides. Preserve global maps from
client IDs to frames and lifecycle state so events for clients on inactive
workspaces still resolve correctly.

Workspace switching should have one visibility transition that applies
workspace membership, minimization and fullscreen rules. In particular,
manager-initiated unmaps must not be mistaken for client withdrawal. Use the
existing unmap-suppression approach carefully and verify the actual
frame/client event path in Xvfb tests.

### Finding 2 — Include moving a window in the workspace feature

Switch-only workspaces cannot reorganize a running session. Support moving the
focused client to a numbered workspace as part of 1.0, updating both workspace
lists and the client's `_NET_WM_DESKTOP` property. Define focus after the move
and behavior when the source workspace becomes empty.

Expose the configurable workspace count consistently through configuration,
keybindings, EWMH desktop metadata and the CLI. Avoid the old plan's fixed
`[10]Workspace` representation, which conflicts with a configurable count.
When reloading to a lower count, do not silently drop clients: reject the
change or define and test an explicit migration policy.

### Finding 3 — Complete workspace/EWMH and session integration

Publish all managed clients, including clients on inactive workspaces. Keep
`_NET_NUMBER_OF_DESKTOPS`, `_NET_CURRENT_DESKTOP`, `_NET_DESKTOP_NAMES`,
`_NET_WM_DESKTOP` and desktop switching/move requests consistent with the
configured count.

Version workspace-aware session data and retain compatibility with today's
single-ribbon session format. Restore clients directly to their saved
workspace/order/width instead of briefly exposing all clients on one
workspace. If workspaces remain fixed and numbered in 1.0, their indices can
be stable identities; a future reorderable model should separate persistent
identity from display position.

### Finding 4 — Treat fullscreen as existing behavior to preserve

PapyrWM already handles application-originated `_NET_WM_STATE_FULLSCREEN`
requests and lays out the fullscreen client over the screen. The proposed
workspace work must not accidentally make the single global fullscreen marker
incompatible with inactive workspaces. For now, keep current user-visible
fullscreen/navigation behavior; settle workspace-switch and fullscreen
interaction policy before implementing any change.

Do not copy fullscreen geometry as a saved pixel rectangle. The normal ribbon
width and current layout should remain authoritative, so leaving fullscreen
recomputes from the present screen and theme metrics.

### Finding 5 — Implement a schematic minimap, not niri overview

Niri can scale live content because it owns the compositor/render path.
PapyrWM is an X11 reparenting window manager, so a live-thumbnail overview
would add substantially different capture/rendering machinery. The 1.0 target
should instead be a manually toggled schematic containing:

- one width-proportional block per window, in ribbon order;
- a focused-window marker and viewport outline;
- click-to-focus using the same layout-to-overlay transform as drawing.

Use a dedicated override-redirect window rather than painting on the root
window. Keep creation, drawing, click handling, and cleanup on the X event
loop. The existing [theme picker](../internal/wm/theme_picker.go) is a useful
resource-lifecycle example, but the minimap should be non-modal. Do not add
auto-hide timers for the initial version.

### Finding 6 — Reuse PapyrWM's event-loop IPC pattern and test boundaries

Workspace mutations belong on the main event loop; concurrent query clients
can consume an immutable published snapshot. The current command transport
packs only a short command name, so argument-bearing workspace actions need a
structured payload or another explicit request mechanism rather than
truncating command strings.

Test state invariants as well as individual commands: each managed client
belongs to exactly one workspace; active focus is valid or empty; inactive
clients are not viewable; switching away and back preserves order/focus/width;
moving or destroying a client does not leave stale references. Then verify
mapping, focus and desktop properties with Xvfb.

## Suggested 1.0 boundary

| Include | Defer |
|---|---|
| Configurable numbered workspaces, default 5 | Dynamic workspace creation/deletion |
| Switch workspace and move focused window | Multi-monitor migration |
| Workspace-aware EWMH metadata and session persistence | Reorderable workspace identities |
| Existing fullscreen behavior with regression coverage | New fullscreen navigation policy |
| Manually toggled schematic minimap | Live thumbnails, zoom overview, touch gestures |
| Event-loop-owned X operations and focused tests | Full IPC event subscription stream |

## Licensing and implementation boundary

Niri is GPL-3.0-or-later; PapyrWM is MIT. Use general architectural concepts
and independently implement them in PapyrWM's existing Go/X11 architecture.
Do not copy niri source code, comments or implementation text into the
project. This audit summarizes behavior and points to upstream sources; it
does not recommend a code port.

## Related

- [Niri source comparison](niri-comparison.md) — pinned implementation details.
- [Test plan 001](test001.md) — detailed state-transition, fuzz and Xvfb
  integration testing plan.
- [Audit 004](audit004.md) — polish opportunities and local product evidence.
- [Workspace plan](workspaces_plan.md) — older design notes; this audit records
  the revised default count and move-window scope.
- [Removed minimap](minimap.md) — previous design and race-related removal.
- [IPC plan](ipc_plan.md) — current socket and snapshot architecture.
- [X11 decision](wontdo.md) — protocol scope remains unchanged.
