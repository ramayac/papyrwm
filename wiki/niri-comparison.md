---
id: niri-comparison
title: Niri comparison and proposed 1.0 scope
type: concept
lifecycle: current
description: "Source-backed niri comparison and proposed PapyrWM 1.0 scope for workspaces, fullscreen and a minimap."
created: "2026-10-24"
updated: "2026-10-30"
tags: [architecture, comparison, roadmap]
sources:
  - file: internal/wm/layout.go
  - file: internal/wm/wm_fullscreen.go
  - file: internal/wm/main.go
  - file: internal/wm/ipc.go
---
# Niri comparison and proposed 1.0 scope

The user's confirmed 1.0 scope and audit findings are summarized in
[audit003.md](audit003.md). That audit supersedes preliminary recommendations
on workspace count, move-window scope, minimap presentation and fullscreen
policy below; this page remains the detailed source-reference companion.

## Scope and evidence

Inspected niri revision
[`e19df12cf81ffe805609fee497da1a097066ad2f`](https://github.com/niri-wm/niri/tree/e19df12cf81ffe805609fee497da1a097066ad2f)
and PapyrWM revision `06531d764edd286b719dcaef5fba792ef03a57d4`.
This is a source comparison, not a runtime evaluation of niri or an
implementation of the recommendations below.

The shared concept is **scrollable tiling**: arrange windows horizontally in
layout coordinates and move a viewport over them. Niri organizes tiles into
columns, potentially with multiple windows per column; PapyrWM deliberately
uses one window per ribbon position. Neither a Wayland port nor the complete
niri feature set is needed for PapyrWM 1.0.

## Concept comparison

Source labels link to the pinned niri implementation in the next section.

| Concept | Niri implementation | PapyrWM today | Proposed action |
|---|---|---|---|
| Horizontal ribbon and camera | A `ScrollingSpace` owns columns and a scalar `ViewOffset` with static, animated and gesture states [N1]. | `ribbonX`, `cameraTarget` and `cameraX` already implement this model in [layout.go](../internal/wm/layout.go). | Keep the current model; no layout-engine rewrite. |
| Focus visibility | Fit-to-view and centered camera policies; `Never`, `Always` and `OnOverflow` centering [N2]. | Always centers the focused window. | Preserve centering for 1.0. Optional minimal-pan navigation is a later enhancement, not a prerequisite. |
| Width presets | Proportional or fixed widths, preset cycling and manual sizing [N3]. | Configurable proportional presets and independent per-window indices. | Already substantially aligned. Fixed-pixel widths and smarter cycling can wait. |
| Workspace ownership | Each workspace owns its scrolling/floating layout; stable workspace identity [N4]. | Ribbon, focus, width defaults, animation and fullscreen are WM-global. Workspaces are only planned. | Extract workspace-owned ribbon/focus/width/fullscreen state; keep X resources and the client registry WM-global. |
| Workspace lifecycle | Dynamic workspaces, a spare empty workspace at the end, and cleanup of eligible empty unnamed workspaces [N5]. | Older plan proposes fixed numbered workspaces. | Start with fixed numbered workspaces. Borrow state isolation, not automatic creation/deletion. |
| Moving windows between workspaces | First-class layout operation, alongside workspace navigation [N4, N5]. | Older plan defers movement until 1.1. | Recommend movement in 1.0: workspace switching alone cannot reorganize existing applications. |
| Fullscreen and full-width | Distinct normal/maximized/fullscreen sizing; normal width remains available for restoration; camera offset can be saved [N6]. | Application-requested EWMH fullscreen exists; layout removes frame extents/gaps. Directional navigation exits it. No dedicated fullscreen key or IPC command. | Complete controls and transitions rather than implement fullscreen from scratch. Full-width-with-decorations is separate and optional. |
| Overview / minimap | Transient zoomed-out live workspace rendering with animated/gesture progress [N7]. | No current minimap; previous root-drawn position bar was removed after race problems. | Build a schematic X11 minimap, not a live compositor overview. |
| IPC and identity | Stable IDs distinct from workspace ordering; snapshots plus incremental event streams [N8]. | Read-only immutable atomic snapshot; mutating requests dispatched onto the event loop. | Extend the existing snapshot with workspace and layout metadata. Do not add an event-stream subsystem just for an internal minimap. |
| Transition testing | Central layout invariants plus generated operation sequences [N9]. | Pure layout tests, race tests, Xvfb tests and geometry/screenshot metadata helpers. | Add state-transition invariants and bounded Go fuzz tests, then verify real X visibility/focus under Xvfb. |

## Proposed implementation order

These are recommendations for the stated workspaces/fullscreen/minimap goal,
not approved new runtime behavior or a replacement for a detailed feature plan.

### 1. Workspace ownership and visibility

- Use a count-sized workspace slice, defaulting to ten if retaining the
  existing plan's configuration. The old `[10]Workspace` sketch conflicts
  with its proposed configurable range of 1..32.
- Each workspace owns window order, focused window, width default/overrides
  and fullscreen selection. Keep frame/client lookup global so destroy,
  property and withdrawal events can find clients on inactive workspaces.
- With the current always-centered policy, the resting camera is derived
  from focus and widths; no independently persisted pan offset is necessary.
  Cancel the active animation generation on switch. If free panning is added,
  its offset becomes workspace-owned too.
- Centralize visibility decisions: a client is visible only if its workspace
  is active and fullscreen policy permits it. A collapse/minimize state must
  be respected according to PapyrWM's existing semantics, not confused with
  workspace hiding.
- WM-initiated unmaps must not be interpreted as client withdrawal. Reuse
  the existing suppression mechanism, verify the actual frame/client event
  path, and test repeated switches. The older plan's pseudocode is not
  sufficient as-is.
- Add switch and move-focused-window actions through keybindings and IPC.
  Retain numbered identity for fixed workspaces; separate identity from
  display order if reordering or dynamic workspaces are added later.
- Publish all managed clients in `_NET_CLIENT_LIST`, not just the active
  ribbon. Implement `_NET_NUMBER_OF_DESKTOPS`, `_NET_CURRENT_DESKTOP`,
  `_NET_DESKTOP_NAMES`, per-client `_NET_WM_DESKTOP`, and desktop-switch/move
  requests. Workarea/viewport arrays must match the desktop count.
- Version the session format, accept old single-ribbon saves as workspace 1,
  and match restored clients to saved workspace/order/width records as they
  arrive. Do not expose every restored client on workspace 1 temporarily.
- Before supporting count reductions on reload, define where occupied removed
  workspaces go; reject an unsupported reduction explicitly rather than
  dropping clients.

**Acceptance:** switching A -> B -> A preserves order, focus and widths;
moving/closing a client cannot duplicate or orphan it; closing an inactive
client updates its owning workspace; expected unmaps do not unmanage clients;
old and new session formats restore deterministically within existing
WM_CLASS-matching limitations.

### 2. Complete fullscreen

The current [fullscreen handler](../internal/wm/wm_fullscreen.go) already
processes EWMH add/remove/toggle requests. It is not a missing feature.

- Add a configurable fullscreen action and CLI/IPC support.
- Keep normal width/order as the source of truth while fullscreen overrides
  rendered geometry. On exit, recompute from current screen/theme dimensions;
  do not restore stale pixel rectangles.
- Make fullscreen workspace-local and route exits, client destruction,
  movement and workspace changes through the same visibility transition.
  Recommend preserving the fullscreen selection while its workspace is
  inactive; returning to it restores fullscreen.
- Preserve the existing behavior that directional focus exits fullscreen
  unless a separately agreed behavior change is made.
- Validate that requests target managed clients, preserve unrelated
  `_NET_WM_STATE` atoms, and test replacement/duplicate requests.
- The current mutating IPC transport embeds only 16 command bytes and no
  structured arguments. Workspace actions and a fullscreen action need a
  deliberate payload design, such as a typed pending request keyed by the
  existing request ID; do not rely on truncated command strings.

**Acceptance:** enter/exit repeatedly, close the fullscreen client, switch
workspaces, move a fullscreen client, resize the display and reload the theme;
peers become visible when appropriate and normal width/order survive.
Include application-originated requests and real frame/client geometry.

### 3. Schematic minimap

Niri's overview is inspiration for orientation, not an implementation template.
PapyrWM does not own composited window buffers to render smaller.

- Recommend a toggleable schematic overlay for 1.0: width-proportional window
  rectangles, focused-window highlight, active viewport outline, workspace
  label and click-to-focus. No live thumbnails or drag-and-drop requirement.
  Persistent versus auto-hide presentation remains a UX decision.
- Derive geometry from the same outer widths, gaps and camera coordinates as
  layout; share drawing and hit-test transforms. Handle negative camera
  positions, empty/single-window ribbons and very long ribbons explicitly.
- Use a dedicated override-redirect X window, not root-window painting.
  Follow [theme_picker.go](../internal/wm/theme_picker.go) for creation,
  expose handling, resource cleanup and root visual/depth selection, but do
  not copy its modal keyboard grab into a non-modal minimap.
- Draw, map/unmap and release X resources on the event loop. If auto-hide is
  chosen, timers only post messages; generation tokens make expired messages
  harmless after refresh, destruction or shutdown.
- Hide the minimap during fullscreen; theme changes use the resolved palette.
  Any labels go through the existing text renderer and font lifecycle.
- Keep it internal initially. Extend IPC snapshots for external tools if
  useful, but an internal overlay need not poll its own IPC socket.

**Acceptance:** rectangle order/relative widths and viewport match layout
metadata; clicks choose the intended client; empty/long ribbons work;
workspace switches and theme/font reloads redraw correctly; fullscreen hides
it; repeated show/hide and stale timeout events do not leak resources or race.
Verify core/TrueType labels and screenshot artifacts if labels are rendered.

## Keep outside the 1.0 gate

Dynamic workspaces, stacked/tabbed columns, floating layouts, multi-monitor
workspace migration, live thumbnails, overview zoom, touchpad gestures,
full-width/maximize modes and IPC event subscriptions are not needed to finish
the three stated goals. In particular, borrowing niri's layout ideas does not
require borrowing its Rust/Smithay/Wayland rendering stack.

## Pinned niri source references

- **N1:** [`ViewOffset`, scrolling.rs](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/scrolling.rs#L114).
- **N2:** [camera policy dispatch](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/scrolling.rs#L580) and [`compute_new_view_offset`](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/scrolling.rs#L5606).
- **N3:** [`ColumnWidth`](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/scrolling.rs#L262) and [`toggle_width`](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/scrolling.rs#L4945).
- **N4:** [`Workspace`](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/workspace.rs#L47) and [`WorkspaceId`](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/workspace.rs#L124).
- **N5:** [`clean_up_workspaces` and workspace insertion/removal](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/monitor.rs#L650).
- **N6:** [`SizingMode`](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/mod.rs#L124), [preserved normal column width](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/scrolling.rs#L179) and [view-offset restoration](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/scrolling.rs#L1399).
- **N7:** [`OverviewProgress`](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/mod.rs#L553), [overview actions](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/mod.rs#L4642) and [workspace overview render geometry](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/monitor.rs#L1469).
- **N8:** [workspace IPC identity](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/niri-ipc/src/lib.rs#L1459), [events](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/niri-ipc/src/lib.rs#L1629) and [cross-event consistency caveat](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/niri-ipc/src/state.rs#L29).
- **N9:** [generated layout operations](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/tests.rs#L408) and [`verify_invariants`](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/src/layout/mod.rs#L2435).

Niri declares [GPL-3.0-or-later](https://github.com/niri-wm/niri/blob/e19df12cf81ffe805609fee497da1a097066ad2f/Cargo.toml#L12);
PapyrWM is MIT. Use independently implemented concepts, not copied niri source
or comments. Adopting GPL-covered implementation would require a separate
licensing review, not an assumption that the result remains MIT-only.

## Related

- [Workspace plan](workspaces_plan.md): older starting design; recommendations
  here identify changes to consider before implementation.
- [Removed minimap](minimap.md): historical failure and original position bar.
- [IPC](ipc_plan.md): current control transport and snapshots.
- [Lessons](lessons.md): event-loop and resource-lifecycle pitfalls.
- [X11 decision](wontdo.md): protocol scope remains unchanged.
