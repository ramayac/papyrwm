---
status: current
description: "Go and X11 codebase audit (P1 bugs, P2 60fps/X11 perf, P3 RTT cleanup, P4 simplification and palette collapse) — implemented."
created: 2026-11-20
updated: 2026-11-20
tags: [audit, performance, x11, simplicity]
references: ["source:anim/anim.go", "source:internal/wm/main.go", "source:internal/wm/layout.go", "source:internal/wm/frame.go", "source:internal/wm/theme_draw.go", "source:internal/wm/text.go", "source:internal/wm/ipc.go", "source:internal/wm/wm_fullscreen.go", "source:internal/wm/wm_lifecycle.go"]
---
# Audit 005: Go & X11 Optimization and Simplicity

## Summary

A full Go and X11 audit of PapyrWM (~4,200 LOC production code) focused on
eliminating subtle concurrency/X11 bugs, reducing 60fps panning traffic and
synchronous round-trips, and simplifying internal structure ahead of 1.0
workspaces ([functional_core_plan.md](functional_core_plan.md)). All four phases below are implemented
and verified with `go vet`, `-race` unit tests, and the Xvfb integration suite.

## Delivered Changes

### P1 — Bug & Concurrency Fixes

- **Unified unmap suppression & fixed fullscreen leak:** Removed
  `Frame.ignoreUnmap` and unified suppression in `wm.suppressUnmap` keyed by
  client window ID. Fixed [wm_fullscreen.go](../internal/wm/wm_fullscreen.go)
  which previously incremented `f.ignoreUnmap` when unmapping `f.FrameID`
  (which does not emit `UnmapNotify` for `f.ClientID`, causing subsequent real
  client unmaps to be swallowed).
- **Animation ticker cleanup:** Added idempotent `Tween.Stop()` to
  [anim.go](../anim/anim.go) and `defer tw.Stop()` in
  [wm_animation.go](../internal/wm/wm_animation.go) so interrupted pans release
  their 16ms ticker and goroutine immediately.
- **Removed `fsync` from event loop:** Dropped `wm.debugFile.Sync()` in
  `debugf` ([main.go](../internal/wm/main.go)) so `--debug` no longer stalls
  X11 event handling.
- **IPC server lifecycle:** Stored `socketPath` on `IPCServer`, made `Stop()`
  zero-arg and idempotent, and added `defer s.Stop()` in `Run()`.
- **Safer `ClearSession`:** Preserved live windows' width ratios until
  `removeWindow` actually closes them, while pruning stale entries and clearing
  fullscreen cleanly ([wm_lifecycle.go](../internal/wm/wm_lifecycle.go)).

### P2 — 60fps & X11 Rendering Optimizations

- **Tear-free O(N) `applyGeometry` + move-only `resizeFrame`:** Snapshotted
  `cameraX()` once per frame and accumulated `ribbonX` in O(N)
  ([layout.go](../internal/wm/layout.go)). `resizeFrame` now tracks `f.extents`
  and skips client `MoveResize` and `_NET_FRAME_EXTENTS` property writes during
  move-only camera pans ([frame.go](../internal/wm/frame.go)).
- **Batched frame drawing:** Eliminated the synchronous `CreateGCChecked`
  round-trip in `redrawRetroFrame` and batched same-color rectangles into single
  `PolyFillRectangle` calls ([theme_draw.go](../internal/wm/theme_draw.go)).
  Consolidated `papyr` redraws from 9 GCs to 1 GC and a single 4-strip stipple
  fill ([frame.go](../internal/wm/frame.go)).
- **Hoisted pixel mask math:** Precomputed R/G/B shift and bit-width once per
  `encodeZPixmap` call instead of scanning bit masks per pixel
  ([text.go](../internal/wm/text.go)).
- **Fast `Quit()` exit:** When all windows close before the 2-second grace
  timer, `removeWindow` stops `quitTimer` and exits immediately.

### P3 — X11 Round-Trip Cleanup

- **Deduplicated `GetWindowAttributes`:** `manageWindow` fetches attributes
  once and passes them to `createFrameWithAttrs` (3 RTTs → 1).
- **Short-circuited `refreshTitle`:** Skips `WM_NAME` and `WM_CLASS` queries
  when `_NET_WM_NAME` is present ([title.go](../internal/wm/title.go)).
- **Pipelined `internAtoms`:** Sends all 16 `InternAtom` cookies before waiting
  for replies (16 RTTs → 1).

### P4 — Simplification & 1.0 Prep

- **Collapsed legacy color fields:** Removed `PapyrWM.BgColor`, `BorderActive`,
  and `BorderInactive`; all callers now read `wm.decorationTheme().Palette`.
- **`reqID`-only IPC `ClientMessage`:** Stored `ipcCall{cmd, reply}` in
  `ipcPending` and sent only `reqID` in `Data32[0]`, deleting 16-byte command
  packing/unpacking and moving all IPC helpers into
  [ipc.go](../internal/wm/ipc.go).
- **Cohesive `PapyrWM` sub-structs & slimmer `Run()`:** Grouped fields into
  embedded value structs (`wmRestoreState`, `wmDragState`, `wmAnimState`,
  `wmAtoms`, `wmIPCState`) and extracted `initEWMH`, `connectRootEvents`, and
  `initStartupTheme`.
- **DRY hygiene:** `fillConfigDefaults` reuses `DefaultConfig()`; `ThemePicker`
  joined the `registerBindings` key table with error logging for all keys;
  extracted shared `writeFileAtomic` for both config and session saves.

## Related Pages

- [functional_core_plan.md](functional_core_plan.md) — Functional Core / Imperative Shell architecture and multi-workspaces.
- [lessons.md](lessons.md) — Historical bugs and X11 lessons learned.
