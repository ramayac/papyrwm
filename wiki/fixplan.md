# PapyrWM Fix and Enhancement Plan

This document outlines a detailed, step-by-step remediation plan to address concurrency bugs, performance bottlenecks, protocol compliance gaps, debugging limitations, and test suite deficiencies in PapyrWM.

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

### 2.4 Multi-Monitor & Resolution Hotplugging
* **Problem:** Screen resolution is queried once at WM startup.
* **Impact:** Plugging in an external monitor or changing VM resolution leaves screen dimensions outdated and breaks window positioning.
* **Fix:**
  - Listen for XRandR `RRScreenChangeNotify` events.
  - Dynamically update `wm.ScreenWidth` and `wm.ScreenHeight` and trigger `Relayout()`.

---

## 3. Debugging & Diagnostics Improvements

### 3.1 Stack Trace Recovery in Debug Log ✅
* **Problem:** Panics dump to `stderr`, which is lost when PapyrWM is started by a display manager (e.g., LightDM, GDM).
* **Fix:** Add a `recover()` defer block in `main()` to trap panics and log the full stack trace to `~/.config/papyrwm/debug.log` before terminating.
* **Done:** `recover()` with `debug.Stack()` wired in `main()`.

### 3.2 State Inspection Tool / IPC Mechanism 🔲
* **Problem:** No way to query the internal state of the running window manager at runtime.
* **Fix:** Implement a simple UNIX domain socket or FIFO interface (`~/.config/papyrwm/ipc.sock`) allowing CLI queries for active window list, focus index, and current camera offset.

---

## 4. Test Suite Enhancements

### 4.1 Mocking Process Execution ✅
* **Problem:** `LoadSession()` in integration tests attempts to run real binaries via `spawn()`.
* **Fix:** Abstract binary spawning into a mockable `Executor` interface so tests do not launch unexpected processes on the host machine.
* **Done:** `Spawn` function hook on `PapyrWM` struct; tests set it to a no-op mock.

### 4.2 Window Geometry Assertions in Integration Tests 🔲
* **Problem:** Integration tests only check if calling `Relayout()` runs without panicking.
* **Fix:** Update `main_integration_test.go` to query window geometries via `win.GetGeometry()` and assert that:
  - Window X coordinates match calculated screen positions (`windowScreenX`).
  - Active and inactive window border pixels match config values.
  - Gaps and borders match configured pixel widths.

### 4.3 Keybinding and Drag-to-Reorder Unit Tests 🔲
* **Fix:** Add table-driven unit tests for input event dispatching and window reordering math in `main_test.go`.

---

## Execution Order

1. ~~Step 1: Fix thread safety in `animateTo()` and add `go test -race` to Makefile.~~ ✅
2. ~~Step 2: Refactor X11 error handling & remove synchronous `windowExists()` roundtrips.~~ ✅
3. ~~Step 3: Implement ICCCM `WM_TAKE_FOCUS` and EWMH properties (`_NET_ACTIVE_WINDOW`, `_NET_CLIENT_LIST`).~~ ✅
4. ~~Step 4: Implement `WM_TRANSIENT_FOR` dialog floating.~~ ✅
5. Step 5: Add process execution mocking and geometry assertions to `main_integration_test.go`. ✅ (mocking) / 🔲 (geometry assertions)
6. Step 6: Update `README.md` and documentation with protocol and test updates. ✅

## See also

- [`lessons.md`](lessons.md) — bugs discovered, root causes, and fixes
- [`implementation_plan.md`](implementation_plan.md) — frame decoration implementation
- [`paperwm-concepts.md`](paperwm-concepts.md) — concept evaluation and deferred features
