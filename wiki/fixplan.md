---
id: fixplan
title: PapyrWM Fix and Enhancement Plan
type: concept
lifecycle: legacy
description: "Historical fix and enhancement plan; tracking moved to docker_audit_plan.md."
created: "2026-08-03"
updated: "2026-10-16"
tags: [plan, historical]
---

> ⚠️ **STATUS: LEGACY** — Historical context. Do not treat as current behavior.

# PapyrWM Fix and Enhancement Plan

This document outlines a detailed, step-by-step remediation plan to address concurrency bugs, performance bottlenecks, protocol compliance gaps, debugging limitations, and test suite deficiencies in PapyrWM.
This page is historical; current execution tracking lives in [`docker_audit_plan.md`](docker_audit_plan.md).

> **Status key:** ✅ Done &nbsp; 🔲 Planned

---

## 1. Concurrency & Performance Fixes

### 1.1 Thread-Safe Event Loop Alignment (Data Race Fix) ✅
* **Problem:** `animateTo()` spawns a background goroutine that repeatedly calls `wm.Relayout()` at ~60fps. `Relayout()` reads, prunes, and modifies `wm.Windows` and `wm.FocusIdx` on a background thread while the main `xevent.Main` event loop concurrently handles `MapRequest`, `UnmapNotify`, and `DestroyNotify` events on the same slice.
* **Impact:** Go data races leading to memory corruption, segmentation faults, or "index out of range" panics when windows open or close during scrolling.
* **Fix:**
  - Redesign animation updates so the background goroutine updates only the camera position (`wm.animCameraX`) protected by `wm.animMu`.
  - Send a custom client event or signal over a channel to the main thread event loop to invoke `Relayout()` strictly on the main thread.
  - Verify thread safety using `go test -race ./...`.
* **Done:** Animation goroutine now posts `PAPYRWM_ANIM_TICK` ClientMessage to main thread; `Relayout()` runs only on the event loop.

### 1.2 High-Performance Asynchronous Error Handling ✅
* **Problem:** To prevent `BadWindow` errors on destroyed windows, `Relayout()` calls `windowExists()` for *every window on every animation frame*. `windowExists()` issues synchronous `GetWindowAttributes().Reply()` calls to X11, blocking the thread $60 \times N$ times per second.
* **Impact:** Severe animation stutter and input lag when multiple windows are open.
* **Fix:**
  - Remove `windowExists()` synchronous checks from the layout loop.
  - Rely on `UnmapNotify` and `DestroyNotify` to remove dead windows.
  - Set up an asynchronous X11 error handler using `xevent.ErrorHandlerSet` (or custom error handler on `xgb`) to silently catch and discard `BadWindow` errors resulting from `ConfigureWindow` or `ChangeWindowAttributes` on stale window IDs.
* **Done:** `windowExists()` removed; `xevent.ErrorHandlerSet` installed; Unmap/Destroy hooks per-window.

---

## 2. Architectural Gaps & Protocol Compliance

### 2.1 EWMH (Extended Window Manager Hints) Support ✅
* **Problem:** PapyrWM lacks EWMH hints, preventing panels, status bars, and window switchers (e.g., Polybar, Rofi, Waybar) from interacting with the WM.
* **Impact:**
  - Taskbars and quick switchers cannot display active windows or client lists.
  - Fullscreen toggles (`_NET_WM_STATE_FULLSCREEN`) in web browsers and video players do not work.
* **Fix:**
  - Integrate `github.com/jezek/xgbutil/ewmh`.
  - Register `_NET_SUPPORTED` atoms at startup.
  - Update `_NET_ACTIVE_WINDOW` and `_NET_CLIENT_LIST` properties in `Relayout()` whenever focus or window list changes.
* **Done:** `ewmh.SupportedSet`, `ewmh.ActiveWindowSet`, `ewmh.ClientListSet` all wired in `Relayout()`.

### 2.2 ICCCM Focus Protocol Compliance (`WM_TAKE_FOCUS`) ✅
* **Problem:** PapyrWM forces focus on windows by calling `SetInputFocus` directly.
* **Impact:** Breaks input in "Globally Active" windows (e.g., Java Swing apps like IntelliJ/PyCharm, Wine/Proton games) that expect a `WM_TAKE_FOCUS` ClientMessage.
* **Fix:**
  - Inspect `WM_PROTOCOLS` at mapping time.
  - If `WM_TAKE_FOCUS` is present in the window's protocols, send a `WM_TAKE_FOCUS` ClientMessage in addition to or in place of calling `SetInputFocus`.
* **Done:** `wmTakeFocusAtom` interned; `focusWindow()` sends `WM_TAKE_FOCUS` ClientMessage.

### 2.3 Transient Window / Dialog Handling (`WM_TRANSIENT_FOR`) ✅
* **Problem:** PapyrWM tiles all non-override-redirect windows as full-height columns in the 1D ribbon.
* **Impact:** "Save As" file dialogs, settings windows, and popups are expanded into full-screen height columns, breaking layout usability.
* **Fix:**
  - Check for the `WM_TRANSIENT_FOR` property during `MapRequest`.
  - Keep transient/dialog windows floating above their parent window centered on screen rather than inserting them into `wm.Windows`.
* **Done:** `isTransient()` check in MapRequest; transient windows mapped floating.

### 2.4 Multi-Monitor & Resolution Hotplugging ✅
* **Problem:** Screen resolution is queried once at WM startup.
* **Impact:** Plugging in an external monitor or changing VM resolution leaves screen dimensions outdated and breaks window positioning.
* **Fix:**
  - Listen for XRandR `RRScreenChangeNotify` events.
  - Dynamically update `wm.ScreenWidth` and `wm.ScreenHeight` and trigger `Relayout()`.
* **Done:** Root window `ConfigureNotify` listener (triggered by RandR changes) updates screen dimensions and relayouts.

### 2.5 EWMH `_NET_WM_STATE_FULLSCREEN` Support ✅
* **Problem:** Applications cannot toggle fullscreen mode (F11 in browsers, video players).
* **Fix:** Intern `_NET_WM_STATE` and `_NET_WM_STATE_FULLSCREEN` atoms. Handle `_NET_WM_STATE` ClientMessage events.
* **Done:** `handleNetWMState()` wired; atoms interned at startup.

### 2.6 `sendDeleteWindow` Atom Decoding Bug ✅
* **Problem:** `WM_DELETE_WINDOW` was never detected due to byte-level iteration over a 32-bit atom property. Every close request force-killed the client.
* **Fix:** Decode `reply.Value` with `xgb.Get32` in 4-byte strides, respecting `reply.Format == 32`.
* **Done:** See [lesson 1 in `lessons.md`](lessons.md#1-senddeletewindow-atom-decoding-never-iterated-bytes-2026-08-08).

### 2.7 Double Frame Destruction on Window Removal ✅
* **Problem:** `removeWindow()` and event handlers both called `destroyFrame()`, causing async BadWindow errors.
* **Fix:** `removeWindow()` no longer touches frame state. Frame lifecycle ownership rests exclusively with the event handlers.
* **Done:** See [lesson 2 in `lessons.md`](lessons.md#2-double-frame-destruction-on-window-removal-2026-08-08).

### 2.8 Graceful Quit with Timeout ✅
* **Problem:** `Quit()` sent `WM_DELETE_WINDOW` and immediately called `os.Exit(0)` without waiting for windows to close.
* **Fix:** Added 2-second timeout after sending close requests before killing the X connection.
* **Done:** `time.Sleep(2 * time.Second)` added in `Quit()`.

### 2.9 Configurable Mouse Bindings ✅
* **Problem:** Mouse bindings (scroll-wheel, drag-to-reorder, click-to-focus) were hardcoded.
* **Fix:** Added `ConfigMouse` struct with `scroll_right`, `scroll_left`, `drag_reorder`, `click_to_focus` fields. Defaults preserved.
* **Done:** `config.go` → `ConfigMouse`, `main.go` → all mousebind.Connect calls reference `cfg.Mouse.*`.

### 2.10 Config Validation ✅
* **Problem:** Invalid colour strings and keybinding strings were silently accepted.
* **Fix:** Colour strings validated via `parseHexColour` at load time; invalid values fall back to defaults with log warnings. Mouse binding defaults ensured for empty config values.
* **Done:** `loadConfig()` now validates colours and mouse bindings.

### 2.11 `--version` Flag ✅
* **Fix:** Added `--version` flag printing "PapyrWM version 1.0.0".
* **Done:** `main.go` flag definition and handler.

### 2.12 Session Restore Exec Resolution ✅
* **Problem:** Session restore used `strings.ToLower(WM_CLASS)` as the exec command — unreliable for apps where class ≠ binary name.
* **Fix:** Added `resolveExec()` which tries `_NET_WM_PID` → `/proc/PID/comm`, falling back to `WM_CLASS` lowercased.
* **Done:** `session.go` → `resolveExec()`.

---

## 3. Debugging & Diagnostics Improvements

### 3.1 Stack Trace Recovery in Debug Log ✅
* **Problem:** Panics dump to `stderr`, which is lost when PapyrWM is started by a display manager (e.g., LightDM, GDM).
* **Fix:** Add a `recover()` defer block in `main()` to trap panics and log the full stack trace to `~/.config/papyrwm/debug.log` before terminating.
* **Done:** `recover()` with `debug.Stack()` wired in `main()`.

### 3.2 State Inspection Tool / IPC Mechanism ✅
* **Problem:** No way to query the internal state of the running window manager at runtime.
* **Fix:** Implement a simple UNIX domain socket or FIFO interface (`~/.config/papyrwm/ipc.sock`) allowing CLI queries for active window list, focus index, and current camera offset.
* **Done:** `ipc.go` + `papyrwm-ctl` provide list/get-focused and mutating commands routed through the main event loop.

---

## 4. Test Suite Enhancements

### 4.1 Mocking Process Execution ✅
* **Problem:** `LoadSession()` in integration tests attempts to run real binaries via `spawn()`.
* **Fix:** Abstract binary spawning into a mockable `Executor` interface so tests do not launch unexpected processes on the host machine.
* **Done:** `Spawn` function hook on `PapyrWM` struct; tests set it to a no-op mock.

### 4.2 Go Race Detector in CI ✅
* **Problem:** `make test` did not include `-race` flag.
* **Fix:** Added `-race` to `go test` in Makefile. Added separate `make race` target. Added `go mod verify` target.
* **Done:** Makefile updated.

### 4.3 Window Geometry Assertions in Integration Tests ✅
* **Problem:** Integration tests only check if calling `Relayout()` runs without panicking.
* **Fix:** Update `main_integration_test.go` to query window geometries via `win.GetGeometry()` and assert that:
  - Window X coordinates match calculated screen positions (`windowScreenX`).
  - Active and inactive window border pixels match config values.
  - Gaps and borders match configured pixel widths.
* **Done:** Integration helpers now assert ribbon order/position and visual expectations for mapped mock clients.

### 4.4 Keybinding and Drag-to-Reorder Unit Tests 🔲
* **Fix:** Add table-driven unit tests for input event dispatching and window reordering math in `main_test.go`.

---

## Execution Order

1. ~~Step 1: Fix thread safety in `animateTo()` and add `go test -race` to Makefile.~~ ✅
2. ~~Step 2: Refactor X11 error handling & remove synchronous `windowExists()` roundtrips.~~ ✅
3. ~~Step 3: Implement ICCCM `WM_TAKE_FOCUS` and EWMH properties (`_NET_ACTIVE_WINDOW`, `_NET_CLIENT_LIST`).~~ ✅
4. ~~Step 4: Implement `WM_TRANSIENT_FOR` dialog floating.~~ ✅
5. Step 5: Add process execution mocking and geometry assertions to `main_integration_test.go`. ✅
6. Step 6: Update `README.md` and documentation with protocol and test updates. ✅
7. Step 7: Implement `_NET_WM_STATE_FULLSCREEN` and XRandR hotplug. ✅
8. Step 8: Fix `sendDeleteWindow` atom decoding bug, double-destroy, graceful quit, configurable mouse, session restore exec, config validation, `--version`, `ClearSession` reset, `defaultWidthRatios` rename. ✅

## See also

- [`lessons.md`](lessons.md) — bugs discovered, root causes, and fixes
- [`frame-decorations.md`](frame-decorations.md) — frame decoration implementation
- [`paperwm-concepts.md`](paperwm-concepts.md) — concept evaluation and deferred features
