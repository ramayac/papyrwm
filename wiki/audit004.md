---
id: audit004
title: "Audit 004: Interaction polish and product evidence"
type: concept
lifecycle: current
description: "Assessment of PapyrWM's implemented interactions, polish opportunities, and privacy-respecting ways to gather product evidence."
created: "2026-10-24"
updated: "2026-10-30"
tags: [audit, interaction, roadmap, niri]
sources:
  - file: internal/wm/layout.go
  - file: internal/wm/wm_animation.go
  - file: internal/wm/config.go
  - file: internal/wm/ipc.go
  - file: internal/wm/frame.go
---
# Audit 004: Interaction polish and product evidence

## Summary

PapyrWM already implements its defining interaction loop: a horizontal ribbon,
focused-window camera centering, per-window width presets, animated
navigation, click-to-focus and drag-to-reorder. It also has a live theme
picker, session persistence, fullscreen handling and an IPC snapshot.

Niri suggests useful alternatives and engineering patterns, but PapyrWM
should not copy its broader compositor feature set. The best opportunities
are bounded improvements to existing interactions, evaluated against the
project's intentional always-centered ribbon model. The immediate 1.0 priority
remains correct workspaces and the schematic minimap, as set out in
[audit003.md](audit003.md). The polish ideas below are candidates, not
committed 1.0 scope.

## Current feature baseline

| Implemented capability | PapyrWM behavior | Source |
|---|---|---|
| Ribbon camera | Focus changes animate the camera to center the focused window. | [layout.go](../internal/wm/layout.go), [wm_animation.go](../internal/wm/wm_animation.go) |
| Width adjustment | Configurable proportional presets; each window retains its own ratio index; cycle wraps through the list. | [layout.go](../internal/wm/layout.go), [cyclic-width.md](cyclic-width.md) |
| Navigation | Keyboard and wheel navigation move by one window and clamp at ribbon edges. | [main.go](../internal/wm/main.go), [keyboard-mappings.md](keyboard-mappings.md) |
| Reordering | Frame controls and Super-drag swap adjacent ribbon positions. | [wm_animation.go](../internal/wm/wm_animation.go), [keyboard-mappings.md](keyboard-mappings.md) |
| Focus | Click-to-focus and focus changes routed through ICCCM input/WM_TAKE_FOCUS handling. | [layout.go](../internal/wm/layout.go), [main.go](../internal/wm/main.go) |
| Fullscreen | Handles application-originated EWMH fullscreen state and lays out the client to fill the screen. | [wm_fullscreen.go](../internal/wm/wm_fullscreen.go), [layout.go](../internal/wm/layout.go) |
| Theme selection | Override-redirect live picker with keyboard navigation and transactional configuration changes. | [theme_picker.go](../internal/wm/theme_picker.go) |
| IPC state | Concurrent readers consume an immutable atomic snapshot; mutations are dispatched to the event loop. | [ipc.go](../internal/wm/ipc.go), [ipc_plan.md](ipc_plan.md) |
| Session | Saves window class, command, order, focus and width ratio for restoration. | [session.go](../internal/wm/session.go) |

This baseline matters: the right comparison is not “which niri feature is
missing?” but “does an alternative make PapyrWM's existing interaction
clearer without weakening the ribbon model?”

## Polish candidates

| Candidate | What could improve | Trade-off / risk | Recommendation |
|---|---|---|---|
| Pan only when needed | Keep the focused window's current screen position if it remains fully visible; pan only when focus would clip it. Niri exposes never/always/on-overflow centering policies. | Changes a defining always-center behavior and affects navigation expectations, tests and minimap viewport. | **Experiment only as an opt-in policy.** First compare the two behaviors with real users; retain always-center as default unless evidence supports a change. |
| Reverse width cycling | A reverse action would let users undo a width change without cycling around the entire preset list. | Adds a keybinding/config field and needs clear behavior with custom ratio lists. | **Good small candidate** if users report this friction. Add a focused-window-only action symmetric with `CycleWidth`. |
| Next wider/narrower preset | Choose the nearest configured width above/below the current effective size, similar to niri's size-aware preset cycling. | PapyrWM currently selects discrete presets and does not provide arbitrary manual resizing, so this could be needless complexity. | **Defer.** Prefer reverse cycling; revisit only if free/manual sizing is introduced. |
| Drag edge auto-scroll | Continue scrolling the ribbon when dragging near a screen edge, making distant reorder operations easier. | Requires pointer-motion-driven scrolling, careful animation cancellation, drag threshold behavior and boundary tests. | **Evidence-gated.** Observe whether reordering near the ends is a recurring pain point before implementing. |
| Animation feel | Rapid focus changes, width changes and screen-size changes can interrupt an in-flight pan. | Tuning easing/duration without feedback risks making navigation feel less responsive or more distracting. | **Test transitions and gather feedback first.** Preserve generation-based cancellation; add instrumentation only if diagnosing a concrete issue. |
| Workspace-aware IPC | Once workspaces exist, expose current workspace and membership in the existing snapshot. | Current mutating ClientMessage packs a short command name without structured arguments. | **Implement with workspaces.** Keep atomic snapshots; avoid an event-stream redesign unless external clients demonstrate a need. |
| Fullscreen controls/policy | Keyboard control and exact behavior across workspace changes may be useful. | Fullscreen already responds to EWMH requests; workspace interaction behavior is not yet decided. | **Preserve current behavior for 1.0.** Resolve policy after workspace lifecycle is designed; see [audit003.md](audit003.md). |

## Evidence to gather before changing behavior

### Ask about outcomes, not feature labels

In manual testing, record whether people:

- want the newly focused window centered even when it was already visible;
- lose track of focus when the camera moves;
- cycle through multiple width presets just to undo a size change;
- need repeated focus/navigation steps to reorder a window near a ribbon end;
- find the current animation helpful or slower than direct movement.

These questions distinguish an observed problem from a feature suggestion.
Do not assume niri's configurable policy is automatically right for PapyrWM.

### Local diagnostics, not remote telemetry

PapyrWM already offers opt-in local debug logging. If a concrete usability
question remains, consider adding narrowly scoped debug messages for
navigation direction, camera travel distance, animation interruption, width
preset changes and drag swaps. Keep this:

- local and opt-in, using the existing debug-log lifecycle;
- free of window titles, application commands, WM_CLASS values or other
  identifying client data;
- diagnostic rather than a persistent user-activity history;
- tied to a specific question, with removal or reduced verbosity when the
  question is answered.

Do not add remote telemetry, background uploads or a new analytics store for
these feature decisions. Manual observation and reproducible interaction tests
are sufficient initially.

### Measure technical behavior separately

Use tests and local timing only for engineering questions:

- camera target and final position match after normal and interrupted pans;
- layout remains correct after ratio changes and screen resize;
- pointer hit-testing matches window rectangles during stable states;
- event-loop X operations remain ordered and do not race;
- IPC snapshots remain consistent under concurrent reads.

These measurements can show correctness and latency, but do not by themselves
establish which interaction users prefer.

## Suggested priority

1. **Workspace correctness first.** Follow [test001.md](test001.md) and the
   confirmed workspace scope in [audit003.md](audit003.md).
2. **Preserve existing interactions** while adding workspace state: width
   follows its window, focus remains valid, and fullscreen behavior does not
   regress.
3. **Try reverse width cycling** if user feedback confirms width undo is
   awkward; keep it small and configurable.
4. **Evaluate focus-pan policy as an optional experiment**, not a default
   change.
5. **Add drag edge auto-scroll only if observed need justifies its interaction
   and event-loop complexity.**
6. **Keep IPC narrow:** add workspace metadata alongside workspace work; defer
   streaming subscriptions absent a real consumer.

## Related

- [Audit 003](audit003.md) — niri comparison and 1.0 feature boundary.
- [Niri source comparison](niri-comparison.md) — pinned source details.
- [Test plan 001](test001.md) — state-transition and integration coverage.
- [Cyclic widths](cyclic-width.md) — current per-window preset behavior.
- [Keyboard and mouse mappings](keyboard-mappings.md) — current navigation
  and reordering interactions.
- [IPC plan](ipc_plan.md) — current snapshot and mutation transport.
- [Lessons](lessons.md) — event-loop and concurrency failures to avoid.
