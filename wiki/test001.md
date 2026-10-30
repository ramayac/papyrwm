---
id: test001
title: "Test Plan 001: Invariants and generated state transitions"
type: concept
lifecycle: planned
description: "Test plan for PapyrWM state transitions, layout properties and X11 integration, informed by niri's invariant-driven tests."
created: "2026-10-24"
updated: "2026-10-30"
tags: [testing, plan, workspaces, layout]
sources:
  - file: internal/wm/main_test.go
  - file: internal/wm/main_integration_test.go
  - file: internal/wm/layout_metadata_integration_test.go
  - file: internal/wm/theme_integration_test.go
---
# Test Plan 001: Invariants and generated state transitions

> Planned — not yet implemented.

## Purpose

Niri's layout tests apply generated sequences of user-visible operations and
check structural invariants throughout each sequence. This plan adapts that
testing technique to PapyrWM's Go/X11 architecture. It does not propose copying
niri's implementation or adding a property-testing dependency.

PapyrWM already has broad example-based unit tests, a Go fuzz target for image
tiling, Xvfb integration tests, and live geometry metadata assertions. The
goal is to cover combinations of operations and state invariants while keeping
pure state tests fast and deterministic and testing X protocol behavior in
Xvfb.

The plan aligns with the 1.0 direction in [audit003.md](audit003.md):
configurable numbered workspaces (default five), moving windows between them,
preserving existing fullscreen behavior, and a manually toggled schematic
minimap.

## Principles

- Check invariants after every operation, not only at the end of a long test.
- Keep model/state-machine tests free of X connections, goroutines, sleeps and
  process-global environment changes.
- Use deterministic operation sequences as ordinary tests first. Promote the
  pure sequence runner to Go fuzzing once its state model and invariants are
  stable.
- Bound generated input: cap workspaces, clients and operation count so fuzz
  executions remain fast and memory use stays predictable.
- Keep X-dependent claims in Xvfb integration tests. A pure model cannot prove
  a frame or client was actually unmapped or that an EWMH property was sent.
- Reuse `startMockDesktop`, `themePump`, `assertLayoutClean`,
  `collectLayoutMetadata`, `pixelAt` and existing screenshot helpers rather
  than creating parallel test infrastructure.
- Avoid sleeps to wait for X events. Pump/drain events with the established
  test helpers; use a bounded timeout only to prevent a hung integration test.

## Test layers and sequence

### Stage 0 — Characterize existing behavior

Before refactoring layout or fullscreen:

1. Keep the existing table-driven layout, focus-clamping, session, theme and
   fullscreen tests passing.
2. Add a focused test for `_NET_WM_STATE` message dispatch covering ADD,
   REMOVE, TOGGLE, unrelated state atoms and unmanaged/unknown windows.
3. Verify fullscreen geometry and restoration through the real client-message
   path in Xvfb, not only by calling `setFullscreen` directly.
4. Record current directional-navigation behavior while fullscreen as the
   compatibility expectation for 1.0.

The tests should clarify EWMH state-property semantics before tightening
assertions about preserving unrelated atoms. If the existing behavior is
incorrect, make the expected spec-compliant behavior explicit and fix it
alongside the test rather than cementing the bug as a contract.

### Stage 1 — Pure geometry property tests

Add a bounded `FuzzLayoutGeometry` target beside layout unit tests. Decode
inputs into screen dimensions, gap, border width, valid width ratios, window
count, and focus index. Seed it with:

- zero windows and one window;
- focus at either end and in the middle;
- minimum and maximum supported screen sizes;
- non-default ratios, including very narrow and very wide windows;
- minimized/framed and unframed cases where the helper contract allows them.

For valid generated cases, assert:

- widths and outer sizes are positive and stay within configured safety bounds;
- ribbon positions are cumulative and monotonically non-decreasing;
- a focused window's center agrees with the camera target (within the
  documented integer-rounding tolerance);
- screen position and inverse hit-testing agree for points inside each
  window's outer rectangle, including boundary pixels;
- empty/out-of-range cases do not panic or produce invalid indices.

Use generated dimensions that are validated before constructing WM state.
Fuzz inputs that do not satisfy preconditions should be skipped or normalized
by a pure helper, not allowed to trigger unrelated invalid configurations.

### Stage 2 — Workspace state-machine sequences

Once workspace state and actions exist, implement one pure operation runner
and one centralized invariant checker. Prefer a small explicit operation
type over test cases that mutate internal fields directly.

Initial operations:

- add/manage a unique client on the current workspace;
- switch to a workspace, including invalid indices;
- move the focused client to another workspace;
- close/remove a client, including an unknown ID;
- focus left/right at either ribbon edge;
- cycle the focused client's width preset;
- reorder adjacent clients if reorder is part of the implemented public
  behavior.

After **every** operation, check:

1. Current workspace index is in range.
2. Each managed client occurs exactly once across all workspace ribbons.
3. No workspace ribbon contains duplicate client IDs.
4. Every non-empty workspace has a valid focused index; the empty-workspace
   focus representation follows one documented convention.
5. Per-window width entries refer only to clients owned by that workspace
   and have valid preset indices.
6. Removing a client removes its membership and width state; moving a client
   removes it from the source before it is added to the destination.
7. Invalid switch/move/close requests do not corrupt state.
8. Fullscreen ownership, if represented in the model, refers to a managed
   client and a valid workspace. Do not assert unresolved policy such as
   whether fullscreen is retained while its workspace is inactive.

Start with fixed, hand-authored sequences for edge cases, then add
deterministic pseudo-random sequences with recorded seeds. Once the pure
runner is stable, expose it through Go's built-in `testing.F` fuzzing with
bounded operation decoding. Keep each discovered failure as a minimized
regression seed.

Suggested explicit sequences include:

- A -> B -> A switch while each workspace has different order, focus and
  width ratios;
- move the only client off a workspace, then add a new client there;
- move the focused client to the current workspace (defined no-op or error);
- move first, middle and last clients; close the source's focused client;
- close an inactive-workspace client, then return to that workspace;
- invalid workspace index and unknown client ID between valid operations;
- cycle width, move client, switch away/back, and confirm the ratio follows
  that client.

### Stage 3 — Xvfb workspace visibility and EWMH tests

Use two or more real X clients managed by the WM and inspect both frame and
client mapping state as appropriate for reparenting. Do not infer visibility
only from the model.

Cover:

- switch A -> B -> A repeatedly and assert the expected clients are viewable
  only on the active workspace;
- ensure WM-generated unmaps are suppressed and do not remove a client from
  its workspace;
- destroy or withdraw a client while its workspace is inactive and verify
  global frame maps and workspace membership are cleaned up;
- move a client between workspaces, checking membership, frame identity,
  focus behavior and `_NET_WM_DESKTOP`;
- verify `_NET_NUMBER_OF_DESKTOPS`, `_NET_CURRENT_DESKTOP`,
  `_NET_DESKTOP_NAMES`, `_NET_CLIENT_LIST` and active-window state after
  switch/add/move/close;
- verify session restore preserves workspace, order, focus and width, and
  accepts the existing single-ribbon session format;
- test workspace-count reload boundaries. If shrinking across occupied
  workspaces is unsupported, assert an explicit error and unchanged state.

Call `assertLayoutClean` after active-workspace relayouts and use
`collectLayoutMetadata` when a geometry failure needs diagnosis. Assertions
should account for inactive clients being intentionally unmapped.

### Stage 4 — Fullscreen transition integration

With managed framed clients, send actual `_NET_WM_STATE` ClientMessages and
pump the WM event loop. Cover:

- ADD, REMOVE, TOGGLE-on and TOGGLE-off;
- duplicate ADD/REMOVE requests and requests for unmanaged clients;
- fullscreen client fills the screen with no decoration or gap, and peers
  return to their expected mapping state on exit;
- navigation exits fullscreen exactly as current 1.0 behavior specifies;
- close/destroy of the fullscreen client clears the marker and leaves
  remaining clients usable;
- screen-size change and theme reload while fullscreen, followed by exit,
  restore geometry using current layout metrics rather than stale pixels;
- unrelated `_NET_WM_STATE` atoms remain correct according to the agreed
  EWMH behavior.

If workspace policy remains undecided, isolate the test cases for switching
away from a fullscreen workspace and do not silently encode one policy.

### Stage 5 — Minimap geometry and X11 lifecycle

Keep geometry math independently testable:

- layout window rectangles map to ordered, non-overlapping overlay blocks;
- widths remain proportional after scaling and rounding;
- viewport bounds track the camera and stay clipped within the minimap;
- hit-testing a block maps back to the intended window;
- empty, single-window, very long ribbon and narrow overlay cases are safe.

Then add a small Xvfb integration test for manual toggle, expose/redraw,
click-to-focus, workspace change, fullscreen visibility, repeated
show/hide, and cleanup on shutdown. Assert overlay resources are destroyed and
event handlers detached. Do not use direct root-window drawing or timer
goroutines in the test implementation. Capture screenshots only through the
shared artifact helpers if visual review is necessary.

### Stage 6 — IPC snapshot and session validation

Keep the existing concurrent IPC hammer test. Extend the immutable snapshot
tests to verify workspace ID/index, current workspace, focus and client
membership. For mutations, verify that argument-bearing switch/move requests
run on the event loop and return explicit errors for invalid indices or
missing focused clients. Preserve atomic snapshot reads while mutations occur.

For sessions, use table-driven fixtures for:

- old unversioned single-workspace files;
- new valid multi-workspace files;
- empty workspace lists;
- invalid current workspace/focus indices;
- unknown workspace assignments and malformed width indices;
- partial application restore where some saved clients never map.

Invalid data must be handled using the repository's established logging/error
behavior; it must not silently lose or duplicate clients.

## Shared invariant checker

Keep the checker pure where possible and report the operation index and
sequence on failure. It should accept the model/state needed for ownership
checks and should not query X. Example conceptual checks:

```text
current workspace is within configured range
each managed client has exactly one workspace owner
no workspace contains duplicate clients
focus is valid for each non-empty workspace
width overrides belong to that workspace's clients
fullscreen references a managed client (policy-specific visibility excluded)
```

The Xvfb integration tests separately verify that model ownership agrees with
actual mapping, focus and EWMH properties.

## Running and maintaining the tests

- Fast deterministic unit tests: `make test`.
- Race-sensitive IPC/state changes: `make race`.
- X protocol, EWMH and overlay behavior: `make test-integration`.
- Fuzzing: run the relevant Go fuzz target for a bounded duration locally and
  retain minimized corpus entries for discovered regressions.
- Include new integration selectors in `MATRIX_TESTS` only when they are
  stable and suitable for the configuration matrix.
- Never make ordinary CI depend on unbounded fuzz duration or screenshots
  unless the existing matrix/artifact target explicitly selects them.

## Related

- [Niri audit](audit003.md) — findings that motivate state-transition tests.
- [Niri source comparison](niri-comparison.md) — pinned source reference for
  generated operations and layout invariants.
- [Workspace plan](workspaces_plan.md) — planned feature state to validate.
- [Removed minimap](minimap.md) — prior race-related failure and historical
  design.
- [Wiki lint workflow](operations/lint.md) — validation of this page and its
  catalog links.
