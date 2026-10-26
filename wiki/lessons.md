---
id: lessons
title: Lessons Learned
type: concept
lifecycle: current
description: "Bugs found during development, their root causes and fixes."
created: "2026-08-02"
updated: "2026-10-26"
tags: [lessons, debugging]
---
# Lessons Learned

Bugs discovered, root causes, and fixes during PapyrWM development.
Entries keep their numbers. #1 to #29 run from newest to oldest by date;
#30 and later were appended in the order they were written.

`**Files:**` lines name files in `internal/wm/`. Some code has since moved to
`wm_animation.go` (animation, slide) and `wm_lifecycle.go` (close, quit, clear
session); see the [repo map](prologue/repo-map.md).
**Update:** notes mark text that no longer matches the code.

> **Related:** [`fixplan.md`](fixplan.md) — planned fixes and enhancements · [`frame-decorations.md`](frame-decorations.md) — frame decoration design · [`colors.md`](colors.md) — colour parsing fix

---

## Summary

| # | Date | Bug / Issue | Root Cause | Fix |
|---|---|---|---|---|
| 1 | 2026-08-08 | `sendDeleteWindow` atom decoding | Iterated bytes over 32-bit atom property | `xgb.Get32` in 4-byte strides with `Format==32` guard |
| 2 | 2026-08-08 | Double frame destruction | `removeWindow` + event handlers both calling `destroyFrame` | Frame lifecycle owned exclusively by event handlers |
| 3 | 2026-08-06 | Slide buttons panned instead of reordering | Handlers called `ScrollLeft/Right` instead of swapping | `slideWindowLeft/Right` methods |
| 4 | 2026-08-06 | Click-to-focus hit wrong window during animation | `cameraX()` re-queried per window in loop | Snapshot `cameraX()` once before the loop |
| 5 | 2026-08-06 | Checkerboard fragile — relied on BackPixel | Only drew set bits; unset relied on window attribute | Fill bg first with `PolyFillRectangle`, then draw set bits |
| 6 | 2026-08-06 | CopyPlane depth mismatch (BadMatch) | Depth-1 pixmap → depth-24 window | Native X11 primitives (`PolyFillRectangle`, `PolySegment`) |
| 7 | 2026-08-06 | 32-bit visuals: transparent borders | 24-bit colour has alpha=0x00 on ARGB visuals | `parseHexColour` prepends `0xFF` alpha |
| 8 | 2026-08-06 | Frame sub-windows vs direct drawing | Sub-windows had separate bg pixels, visual seams | Direct drawing + coordinate hit detection |
| 9 | 2026-08-04 | Closing windows leaves empty ghost spaces | Unmap/Destroy hooks on root, not child windows | Per-window event hooks + `SubstructureNotify` mask |
| 10 | 2026-08-04 | Session loses custom window widths | `SavedWindow` only serialized Class+Exec | `WidthRatioIdx` field + `pendingRestoredWindows` queue |
| 11 | 2026-08-03 | Re-entrant mutex deadlock | `animateTo` locked `animMu` then called `cameraX()` which locks again | Split into `cameraX()` wrapper + `cameraXLocked()` helper |
| 12 | 2026-08-03 | Animation data races | Background goroutine called `Relayout` directly | `PAPYRWM_ANIM_TICK` ClientMessage back to main thread |
| 13 | 2026-08-03 | Animation lag from sync X11 roundtrips | `windowExists()` `.Reply()` per window per frame | Async error handler; removed `windowExists` |
| 14 | 2026-08-03 | No focus on IDEs/Wine (ICCCM) | Only `SetInputFocus`, no `WM_TAKE_FOCUS` | Send `WM_TAKE_FOCUS` ClientMessage |
| 15 | 2026-08-03 | Dialogs tiled as full columns | No `WM_TRANSIENT_FOR` check | `isTransient()` floats dialogs |
| 16 | 2026-08-03 | ClientMessage not delivered | Sent with `EventMaskNoEvent` | Use `SubstructureRedirect` + synchronous initial relayout |
| 17 | 2026-08-03 | Pointer freezing on mouse bindings | `sync=true` without `AllowEvents` call | `sync=false` on scroll/drag; `AllowReplayPointer` on click |
| 18 | 2026-08-03 | Mocking process spawning in tests | Session restore executed live binaries | `Spawn` function hook on struct. Update: now the `Executor` interface (`wm_spawn.go`) |
| 19 | 2026-08-02 | Frozen pointer: can't click buttons | Synchronous pointer grabs without replay/allow events | Use async handlers where possible; use `AllowReplayPointer` when sync grab is required |
| 20 | 2026-08-02 | Input freeze from minimap | Timer goroutine data race on `wm.Windows` | Removed minimap |
| 21 | 2026-08-02 | Scroll breaks WM from GC leak | N GCs/frame, never freed | Cached GCs (then minimap removed) |
| 22 | 2026-08-02 | Steam locks WM (BadWindow storm) | `Relayout` configures destroyed windows | `windowExists()` guard (later replaced with async error handler) |
| 23 | 2026-08-02 | Stuck pointer grab | Super released before mouse during drag | Bare `1` safety-net release handler |
| 24 | 2026-08-02 | dmenu broken | Tiling override-redirect windows | `isOverrideRedirect()` check |
| 25 | 2026-08-02 | No quit / no session reset | Missing lifecycle keybindings | 3 new keybindings (quit, clear, close) |
| 26 | 2026-08-02 | No click-to-focus | No `ButtonPress` handler for bare clicks | Bare `1` press handler |
| 27 | 2026-08-02 | EOF spam on X death | No connection-dead guard for goroutines | `xDead atomic.Bool` |
| 28 | 2026-08-02 | Build fails (undefined atoms) | Atoms not pre-defined in xgb | `internAtom()` at startup |
| 29 | 2026-08-02 | Config partial override breaks new keys | New keys missing defaults in existing configs | Additive config: `json.Unmarshal` on top of `DefaultConfig()` |
| 30 | 2026-10-16 | Nil `Exec` interface panic at startup | `PapyrWM` struct literal in `main()` left `Exec` unset | `newWM()` constructor wires `OSExecutor{}` |
| 31 | 2026-10-16 | Client windows destroyed when the WM crashes | Reparented clients not in the X11 save-set | `ChangeSaveSet` insert before reparent, delete on destroy |
| 32 | 2026-10-16 | 32-bit (ARGB) clients not framed (`BadMatch`) | Depth-32 frame under a depth-24 root lacked `CwBorderPixel` | Pass `CwBorderPixel` and check the `CreateWindow` error |
| 33 | 2026-10-16 | `concurrent map read and map write` from IPC queries | IPC goroutines took `stateMu.RLock()`; event loop never took the write lock | Removed `stateMu`; lock-free `ipcSnapshot` via `atomic.Pointer` |
| 34 | 2026-10-17 | `BadPixmap` in `ChangeGC` after theme reload | Stipple GC values supplied out of mask-bit order | Order: background, fill style, stipple; clear the bitmap first |
| 35 | 2026-10-17 | Theme geometry must include fullscreen and mapping state | Drawing, hit-testing, client geometry and ConfigureNotify need one source of extents; repeated collapsed layouts miscounted unmap suppression | Shared extents; zero `_NET_FRAME_EXTENTS` in fullscreen; track client mapping; prepare fonts before theme commit |
| 36 | 2026-10-17 | Copy-pasted tables drift silently | Mock colour table duplicated; indigo and violet added to one copy | Single sources (`internal/mockcolors`, style constants, binding tables); checks fail on a miss |

---

## 1. `sendDeleteWindow` Atom Decoding: Never Iterated Bytes (2026-08-08)

**Symptom:** Closing any window (Super+Shift+C, frame ✕ button, Quit,
ClearSession) always force-killed the client via `KillClient` instead of
sending a graceful `WM_DELETE_WINDOW` request. Applications had no
opportunity to save state — editors lost work, browsers lost tabs.

**Root cause:** `sendDeleteWindow` checked for `WM_DELETE_WINDOW` in the
window's `WM_PROTOCOLS` property by iterating over `reply.Value` with
`for _, atom := range reply.Value`. But `reply.Value` is `[]byte` — raw
bytes — and each atom in an `ATOM`-typed property occupies **4 bytes**.
The `range` loop iterated single bytes (values 0–255), which could never
match a full `xproto.Atom` (uint32). The WM_DELETE_WINDOW check always
failed, and every close fell through to `KillClient`.

**Fix:** Check `reply.Format == 32` and iterate in 4-byte strides using
`xgb.Get32`:

```go
if reply.Format == 32 {
    for i := 0; i+4 <= len(reply.Value); i += 4 {
        atom := xproto.Atom(xgb.Get32(reply.Value[i:]))
        if atom == wm.wmDeleteWindowAtom {
            // send WM_DELETE_WINDOW
        }
    }
}
```

**Lesson:** X11 properties with type `ATOM` return 32-bit values in the
raw `[]byte` reply. Always respect `reply.Format` and decode with
proper stride. Never `range` over raw atom property bytes — the byte
and the atom are not the same thing.

**Update:** `sendDeleteWindow` is now in `wm_lifecycle.go`. The stride check is the pure function `hasProtocolAtom`, covered by `wm_lifecycle_test.go`.

**Files:** `internal/wm/main.go`

---

## 2. Double Frame Destruction on Window Removal (2026-08-08)

**Symptom:** Async X errors (`BadWindow`) appeared in the debug log when
windows closed — `destroyFrame` was called twice for the same frame.

**Root cause:** `removeWindow()` called `destroyFrame()` directly, AND
the `DestroyNotify`/`UnmapNotify` event handlers also called
`destroyFrame()`. Since `removeWindow` was invoked FROM those handlers,
the frame was destroyed, then the handler (still running) called
`destroyFrame` again on the now-destroyed window.

**Fix:** Removed the `destroyFrame` call from `removeWindow()`. Frame
cleanup is now exclusively handled by the event handlers. The
`removeWindow()` function only manages the `wm.Windows` slice and
associated index tracking.

**Lesson:** Have one owner for each resource. If event handlers already
manage frame lifecycle, don't duplicate the cleanup in helper functions
that the handlers call.

**Files:** `internal/wm/main.go`

---

## 3. Slide Buttons Panned Instead of Reordering (2026-08-06)

**Symptom:** Clicking the bottom-left (◄) or bottom-right (►) frame button
panned the camera left/right instead of actually moving the window in the
ribbon.

**Root cause:** The button handlers called `ScrollLeft()` / `ScrollRight()`,
which only change `FocusIdx` and animate the camera. They don't modify the
window order in `wm.Windows`.

**Fix:** Added `slideWindowLeft(clientID)` and `slideWindowRight(clientID)`
methods that find the window's index, swap it with its neighbor, update
`FocusIdx`, and animate to the new position.

**Lesson:** Frame buttons that say "slide" should actually slide the window,
not just pan the view. Semantics matter — the button icons (arrows) suggest
movement of the window itself, not the camera.

**Files:** `internal/wm/frame.go`, `internal/wm/main.go`

---

## 4. Click-to-Focus Hit Wrong Window During Animation (2026-08-06)

**Symptom:** Clicking on a window (e.g. Konsole) sometimes focused the wrong
window (e.g. KCalc). The hit test in `findWindowIndexAt` returned an
incorrect index.

**Root cause:** `findWindowIndexAt` called `windowScreenX(i)` for each window,
and each call independently invoked `cameraX()`. The animation goroutine
could update `animCameraX` between two `windowScreenX` calls, making the hit
test use inconsistent camera positions for different windows.

**Fix:** Capture `cameraX()` once at the top of `findWindowIndexAt` and reuse
the same value for all windows. Also expanded the hit area to include the
frame border width (`buttonSize × 2`) when a frame exists, so clicks on the
visible frame border correctly register as hits on that window.

**Lesson:** When computing screen positions for multiple items in a loop,
snapshot any mutable state (camera offset, animation values) once before the
loop. Don't re-query it per-item — the answer may change mid-loop from a
concurrent goroutine.

**Update:** `findWindowIndexAt` now tests the outer frame width (`windowOuterWidth`). The `buttonSize × 2` hit area is gone.

**Files:** `internal/wm/layout.go`

---

## 5. Checkerboard Pattern Fragile — Relied on Window BackPixel (2026-08-06)

**Symptom:** The checkerboard pattern on unfocused window frames appeared
inconsistently dimmed or showed the wrong colours, especially during expose
events and rapid focus changes.

**Root cause:** `drawCheckerboard()` received a `bg` (background colour)
parameter but completely ignored it. The function only drew the "set" bits
of the checkerboard pattern with `col`. The "unset" bits relied on the
frame window's `BackPixel` attribute showing through. But `BackPixel` is set
separately in `Relayout()` via `ChangeWindowAttributes`, which could race
with expose-driven redraws — the checkerboard would briefly show with a
stale or default background colour.

**Fix:** `drawCheckerboard()` now fills the entire region with `bg` first
(via `PolyFillRectangle`), then draws the set-bit squares with `col` on top.
The checkerboard is now self-contained — it doesn't depend on the window's
`BackPixel` at all.

**Lesson:** Never rely on a window's `BackPixel` for drawing that must be
consistent. Always explicitly fill the background you want. Implicit
dependencies on X11 window attributes create fragile, timing-sensitive
visuals.

**Update:** `drawCheckerboard()` now makes one opaque stipple fill, with `bg` set as the GC background (see lessons 6 and 34).

**Files:** `internal/wm/frame.go`

---

## 6. CopyPlane Depth Mismatch: BadMatch on Frame Drawing (2026-08-06)

**Symptom:** Frame decorations showed as solid colour with no buttons or
checkerboard pattern. Debug log showed `BadMatch` errors at `MajorOpcode: 42`
(`CopyPlane`).

**Root cause:** `CopyPlane` requires source and destination drawables to have
the **same depth**. We were copying from a depth-1 pixmap (XBM bitmap) to a
depth-24/32 frame window. The X11 protocol rejects this with `BadMatch`.

**Fix:** Replaced the entire `CopyPlane`-based bitmap pipeline with native
X11 drawing primitives that work at any depth:

- Checkerboard -> native fills initially; now a reusable depth-1 stipple and
  one opaque stipple fill per strip
- Minimize dash → `PolyFillRectangle`
- Close X → `PolySegment` (two diagonal lines)
- Left/Right arrows → `PolySegment`

**Lesson:** `CopyPlane` is only safe when source and destination have
matching depths. For cross-depth drawing, use X11 primitives
(`PolyFillRectangle`, `PolySegment`, `PolyLine`) directly on the window.
No pixmaps, no GC manipulation, no depth worries.

**Files:** `internal/wm/frame.go`

---

## 7. 32-bit Visuals: Transparent Borders with 24-bit Colours (2026-08-06)

**Symptom:** Window borders/frames appeared black (invisible) on applications
using 32-bit (ARGB) visuals, even though the config specified gold
(`FFD700`).

**Root cause:** 32-bit X11 visuals use ARGB pixel format. A 24-bit colour
like `0x00FFD700` has the alpha byte set to `0x00` — fully transparent.
The X server rendered the borders as completely see-through.

**Fix:** Modified `parseHexColour()` to always prepend `0xFF` (fully opaque)
to the parsed value:

```go
return 0xFF000000 | uint32(v), nil
```

This ensures colours render opaque on both 24-bit and 32-bit visuals.

**Lesson:** Always set alpha to `0xFF` when targeting X11 visuals with
alpha channels. 24-bit hex colours silently become transparent on 32-bit
visuals if the alpha byte isn't explicitly set.

**Files:** `internal/wm/config.go`

---

## 8. Frame Sub-windows vs Direct Drawing (2026-08-06)

**Symptom:** Button sub-windows (separate X11 child windows for each corner
button) created visual seams — buttons appeared "pasted on top" of the
frame rather than as part of it. Five windows per frame (frame + 4 buttons)
created unnecessary X11 overhead and made the frame and button backgrounds
visually disjoint.

**Root cause:** Sub-windows have their own background pixels and stacking
order, making them look like separate UI elements rather than integrated
parts of the frame.

**Fix:** Eliminated all button sub-windows. Buttons are now drawn directly
on the frame window using X11 primitives. Hit detection uses coordinate
checks on the frame's `ButtonPress` event:

```go
xevent.ButtonPressFun(func(...) {
    switch {
    case bx < bs16 && by < bs16:      wm.toggleMinimize(f)
    case bx >= fw-bs16 && by < bs16:  wm.sendDeleteWindow(f.ClientID)
    case bx < bs16 && by >= fh-bs16:  wm.slideWindowLeft(f.ClientID)
    case bx >= fw-bs16 && by >= fh-bs16: wm.slideWindowRight(f.ClientID)
    }
}).Connect(wm.X, frameID)
```

**Lesson:** Direct drawing + coordinate hit detection is simpler, faster,
and visually cleaner than sub-windows for small UI elements. One window
per frame is the right architecture.

**Update:** the fixed corner checks above are gone. Hit testing uses the shared theme layout (`frameHit`, see lesson 35).

**Files:** `internal/wm/frame.go`

---

## 9. Closing Windows Leaves Empty Spaces (2026-08-04)

**Symptom:** When a window (e.g. kcalc) is closed, the window manager does not immediately pan the camera to center the newly focused window, leaving a large "empty ghost space" where the old window was. Furthermore, the terminal gets spammed with `BadWindow` errors.

**Root cause:** `xgbutil`'s `UnmapNotify` and `DestroyNotify` callbacks are dispatched strictly based on the ID of the window that was unmapped/destroyed (`e.Window`). The window manager originally attached these hooks to the root window (`root.Id`), which meant the window manager was *never* actually notified when a client window like kcalc closed. Because the window manager was unaware, the window remained in `wm.Windows`, leading to blank gaps on the screen and thousands of `BadWindow` errors as the layout loop tried to configure the dead window.

**Fix:**
1. Bound `EventMaskSubstructureNotify` to the root window so the window manager listens to child removals at the X server level.
2. Attached `UnmapNotifyFun` and `DestroyNotifyFun` directly to the client windows (`e.Window`) when they are first mapped instead of `root.Id`.
3. Tracked `wm.eventHooksAttached` to guarantee teardown events are only bound exactly once per window (to avoid duplicated bindings if an app toggles mapping multiple times).
4. Ensured that when a window is removed successfully, the layout correctly triggers `animateTo(wm.FocusIdx)` to scroll gracefully.

**Lesson:** In X11/xgbutil, `UnmapNotify` and `DestroyNotify` callbacks must be attached to the specific child window generating the event, not the root window, even if the root window is listening to substructure events.

**Update:** `eventHooksAttached` was removed. `manageWindow` (`main.go`) now attaches the `UnmapNotify` and `DestroyNotify` hooks.

**Files:** `internal/wm/main.go`

---

## 10. Session Save Loses Custom Window Widths (2026-08-04)

**Symptom:** When cycling through different window widths (e.g. 50% -> 75% -> 25%) and then saving the session, restoring the session resets all windows to the default 50% width.

**Root cause:** The `SavedWindow` struct used for JSON serialization only captured the window `Class` and `Exec` properties. The `WidthRatioIdx` (which tracks the custom width state for each window in `wm.winWidthRatioIdx`) was completely ignored. 

**Fix:**
- Added a `WidthRatioIdx` pointer field to `SavedWindow` (using `omitempty`).
- During `SaveSession`, we now pull each window's current width ratio index and save it in the JSON file.
- During `LoadSession`, the loaded windows are cached into a `pendingRestoredWindows` queue. 
- As windows issue `MapRequest` events, we use `icccm.WmClassGet` to match the incoming window class against the pending restored windows list, popping it from the queue and correctly re-applying the custom `WidthRatioIdx`.

**Lesson:** Window state consists of more than just the binary executed. Ephemeral window-manager state (like custom tiled widths or ratios) must be properly serialized and then asynchronously re-associated using X11 window properties (like `WM_CLASS`) when the apps re-map themselves.

**Files:** `internal/wm/session.go`, `internal/wm/main.go`, `internal/wm/main_test.go`

---

## 11. Re-entrant Mutex Deadlock (2026-08-03)

**Symptom:** Integration tests and animations hang permanently.

**Root cause:** `animateTo` locks `wm.animMu` and then invokes `wm.cameraX()`. However, `wm.cameraX()` was *also* locking `wm.animMu`. Since Go's `sync.Mutex` is non-reentrant, this immediately led to a permanent self-deadlock.

**Fix:** Separated `cameraX()` into an exported lock-wrapping method and an internal unexported helper `cameraXLocked()`. The caller `animateTo` now calls `cameraXLocked()` directly while holding the lock.

**Lesson:** Never call a lock-acquiring method from a block of code where that same lock is already held. Implement a `Locked` or unexported helper suffix pattern for internal locking safety.

**Files:** `internal/wm/layout.go`, `internal/wm/main.go`

---

## 12. Background State Mutation Data Race (2026-08-03)

**Symptom:** Random crashes and memory corruption errors during scroll animations when windows are opened or closed.

**Root cause:** Scroll animations were driven by a background goroutine from the `anim` package. This goroutine was directly calling `Relayout()` on a separate thread, which read, pruned, and modified the `wm.Windows` slice concurrently with the main X11 event thread (which processes mapping and unmapping events).

**Fix:** Animation ticks are no longer processed on background threads. The animation goroutine updates only the camera coordinates inside a protected block, then issues a custom `PAPYRWM_ANIM_TICK` ClientMessage back to the main thread via the X server. The main loop intercepts this event and invokes `Relayout()` strictly sequentially.

**Lesson:** Keep layout state mutations and X11 interactions bound sequentially to a single main thread. Use ClientMessages to signal background events safely.

**Files:** `internal/wm/main.go`

---

## 13. Synchronous X11 Roundtrips during Animations (2026-08-03)

**Symptom:** Stuttering, low framerates, and heavy input lag during scroll animations.

**Root cause:** To prevent `BadWindow` errors on fast-dying windows, `Relayout` was calling `windowExists()`, which made a synchronous `GetWindowAttributes().Reply()` roundtrip call for *every* window on *every* single frame (60fps). This completely blocked the rendering thread.

**Fix:** Removed the `windowExists()` check entirely from the hot layout loop. Unmaps and destroys are cleanly tracked via `UnmapNotify`/`DestroyNotify` events, and trailing `BadWindow` error events are handled asynchronously without thread blocking by registering an asynchronous `xevent.ErrorHandlerSet()` handler.

**Lesson:** Never make synchronous blocking X11 roundtrips (like `.Reply()`) inside high-frequency animation tick loops. Rely on event notifications for tracking, and let errors fall through to asynchronous handlers.

**Files:** `internal/wm/layout.go`, `internal/wm/main.go`

---

## 14. ICCCM Globally Active Focus Compliance (2026-08-03)

**Symptom:** Globally active applications like Java IDEs (IntelliJ, PyCharm) or certain Wine/Proton games would ignore keyboard input or lose focus immediately.

**Root cause:** PapyrWM used only `SetInputFocus` to force keyboard focus. Under ICCCM specifications, globally active apps expect the Window Manager to send a `WM_TAKE_FOCUS` ClientMessage when focused, and will otherwise fail to receive inputs.

**Fix:** Added interning of `WM_TAKE_FOCUS` at startup, and updated `focusWindow` to send a `WM_TAKE_FOCUS` client message to the target window in addition to calling `Focus()`.

**Lesson:** Strict protocol compliance (ICCCM/EWMH) is required for interoperability with multi-platform desktop runtimes (Java/Wine).

**Files:** `internal/wm/main.go`, `internal/wm/layout.go`

---

## 15. Floating Dialogs and Popups (2026-08-03)

**Symptom:** Settings popups, "Save As" file dialogs, and secondary dialog windows were stretched and tiled as full-height columns inside the horizontal ribbon.

**Root cause:** PapyrWM tiled any mapping window that was not explicit `override_redirect`.

**Fix:** Implemented `isTransient()` check using `icccm.WmTransientForGet`. Windows possessing transient parents (standard dialog boxes) are now mapped as floating dialogs centered on screen instead of being tiled in the ribbon.

**Lesson:** Modern apps utilize standard transient hints to designate secondary dialogs. Tile only top-level primary workspace clients.

**Update:** transient windows are only mapped (and the theme picker is raised). The WM does not move or centre them.

**Files:** `internal/wm/main.go`

---

## 16. ClientMessage Delivery and Stacking Bug (2026-08-03)

**Symptom:** Windows mapped by the window manager are stacked directly on top of each other at coordinates (0, 0), instead of being arranged side-by-side in a horizontal ribbon.

**Root cause:** To resolve a concurrent data race, the animation loop was moved to post an asynchronous X11 `PAPYRWM_ANIM_TICK` ClientMessage back to the main thread. However, the message was sent to the root window using an event mask of `xproto.EventMaskNoEvent`. According to the X11 protocol specification, sending a ClientMessage to the root window with `EventMaskNoEvent` sends it to the client that created the root window (the X server itself), not to our window manager client. Because of this, the `PAPYRWM_ANIM_TICK` was never delivered, `Relayout()` was never called during animations or mapping, and windows never received their calculated horizontal coordinates, causing them to stack on top of each other at 0, 0.

**Fix:**
- Updated the ClientMessage dispatch in `postAnimTick()` to send events with the `xproto.EventMaskSubstructureRedirect` mask, which our window manager listens to on the root window.
- Added a synchronous `wm.Relayout()` call inside `animateTo()` immediately on the main thread so that windows are positioned at their target coordinates instantly at the start of any mapping or transition event.

**Lesson:** In X11, sending an event to the root window with `EventMaskNoEvent` will not deliver it to listeners. Always specify an event mask that your target client (in this case, our window manager) has explicitly selected on that window.

**Files:** `internal/wm/main.go`

---

## 17. Synchronous Pointer Freezing on Mouse Bindings (2026-08-03)

**Symptom:** After clicking complex Qt/KDE applications (such as Dolphin) or scrolling, windows get stuck, mouse clicks stop working, and input appears completely frozen.

**Root cause:** Mouse wheel bindings (`Mod4-5`, `Mod4-4`, `bare-5`, `bare-4`) and drag bindings (`Mod4-1`) were registered with `sync=true` in `mousebind.Connect(..., sync=true, grab=true)`. When `sync=true` is used without explicitly calling `xproto.AllowEvents(..., AllowAsyncPointer)`, X11 freezes the pointer queue on the X server waiting for event acknowledgment. For passive click-to-focus on child client windows, `sync=true` with `grab=true` requires calling `xproto.AllowEvents(..., AllowReplayPointer)` to thaw the pointer queue and pass the click event through to the underlying application window (e.g., Dolphin).

**Fix:**
- Updated mouse scroll and drag handlers to use `sync=false` (`mousebind.Connect(..., sync=false, grab=true)`), allowing pointer events to process asynchronously without freezing the server queue.
- Updated the click-to-focus handler to use a passive synchronous grab (`sync=true`, `grab=true`) paired with `xproto.AllowEvents(X.Conn(), xproto.AllowReplayPointer, 0)`. This guarantees focus updates while immediately thawing the server queue and replaying the click to client application windows like Dolphin.

**Lesson:** Never use `sync=true` on passive mouse handlers unless you explicitly call `xproto.AllowEvents(AllowReplayPointer)` or `xproto.AllowEvents(AllowAsyncPointer)` inside the handler. Otherwise, the X server pointer queue remains frozen, causing windows to lock up.

**Files:** `internal/wm/main.go`

---

## 18. Mocking Process Spawning in Isolation Tests (2026-08-03)

**Symptom:** Combined unit and integration tests attempted to spawn real binaries (like `konsole` or `firefox`) on the developer's local machine during workspace restoration tests.

**Fix:** Decoupled executable launching by introducing an `Executor` interface on `PapyrWM` (`wm.Exec`), defaulting to `OSExecutor{}` and mocked in tests with `mockExecutor{}`.

**Lesson:** Never let tests invoke external host environment binaries unless testing actual launch integration. Always mock side-effect operations like file executions.

**Files:** `internal/wm/wm_spawn.go`, `internal/wm/main.go`, `internal/wm/session.go`, `internal/wm/main_integration_test.go`

---

## 19. Frozen Pointer: Can't Click Buttons/Menus (2026-08-02)

**Symptom:** Clicking on a window focused it, but clicking on buttons, menus,
or calculator keys (kcal) had no effect. The buttons *highlighted* on hover
(EnterNotify worked) but *clicks never reached the app*.

**Root cause:** Earlier click-to-focus handlers used synchronous grabs without
proper pointer replay handling. A synchronous grab (`sync=true`) makes xgbutil
request `pointerMode=Synchronous`; without replay/allow-events semantics this
**freezes** the pointer. When the button is
pressed:

1. Our handler runs (focus changes)
2. The pointer is frozen — X11 queues the event but does NOT deliver it to
   the child window
3. The pointer stays frozen until `XAllowEvents(ReplayPointer)` is called
4. If `XAllowEvents(..., AllowReplayPointer)` is not called for the sync grab,
   the pointer never thaws
5. Every subsequent click is silently queued and
   never reaches the application

**Why buttons still highlighted:** `EnterNotify`/`LeaveNotify` events are *not*
affected by pointer freeze — only button events are. So hovering worked,
clicking didn't.

**Fix:** Moved to explicit semantics:
- Use `sync=false` for passive/non-grabbing handlers.
- Keep click-to-focus as a sync grab only when paired with `AllowReplayPointer`.

```go
// Passive handlers:
.Connect(X, root.Id, "1", false, false)

// Click-to-focus sync grab (requires replay):
.Connect(X, root.Id, "1", true, true)
xproto.AllowEvents(X.Conn(), xproto.AllowReplayPointer, 0)
```

**Lesson:** Treat `sync=true` as an advanced tool: only use it when you also
handle replay/allow-events explicitly. Otherwise prefer `sync=false`.

**Files:** `internal/wm/main.go`

---

## 20. Minimap Data Race → Input Freeze (2026-08-02)

**Symptom:** With minimap enabled, after interacting with windows (opening/closing
while minimap visible), the mouse cursor turns into an X and all input stops
(keyboard + mouse). Even `Super+Shift+C` (close window) and `Super+Shift+Q`
(quit) don't work.

**Root cause:** The minimap timer (`time.AfterFunc`) spawned a goroutine that
called `Relayout()` 1.5s after the last scroll. This goroutine read `wm.Windows`
concurrently with the main event loop, which was mutating it via `removeWindow()`
and `MapRequest` appends. No mutex protected the slice.

Additionally, `drawMinimap()` drew directly on the root window with
`PolyFillRectangle`. The GC creation used `GcGraphicsExposures`, and multiple
concurrent `Relayout()` calls from the timer goroutine + animation goroutine +
event loop could exhaust X server resources or generate unexpected events.

**Fix:** Removed the minimap entirely. If re-implemented:
- Need a `sync.RWMutex` around `wm.Windows` access
- Should not draw from a timer goroutine — use a dedicated goroutine with
  a channel instead
- GCs must be created once at startup, not lazily

**Files:** `internal/wm/layout.go`, `internal/wm/main.go`, `internal/wm/config.go`

---

## 21. Minimap GC Leak (2026-08-02)

**Symptom:** After a few scrolls with multiple windows open, all X operations
fail — windows can't be moved, keybindings stop working.

**Root cause:** `drawMinimap()` created a brand-new X server GC (via
`xproto.NewGcontextId` + `xproto.CreateGC`) for **every window on every frame**
and never freed them. During a 180ms animation at 60fps with 5 windows:
`11 frames × 5 windows = 55 GCs leaked per scroll`. The X server GC limit
(typically ~65535) was exhausted, after which all X requests were rejected.

**Fix:** Cached 2 GCs (active/inactive colors) on the struct, created once,
reused forever. Removed later when minimap was deleted entirely.

**Lesson:** Always `FreeGC` or cache. One-shot X resources in animation
loops will exhaust the server.

**Files:** `internal/wm/layout.go`

---

## 22. BadWindow Storm (2026-08-02)

**Symptom:** Opening Steam (or any complex app with splash screens) floods
stderr with repeating BadWindow errors and locks up the WM:

```
[xgbutil] BadWindow {BadValue: 27262998, MajorOpcode: 12}
[xgbutil] BadWindow {BadValue: 27262998, MajorOpcode: 12}
[xgbutil] BadWindow {BadValue: 27262998, MajorOpcode: 2}
```

**Root cause:** `Relayout()` iterated `wm.Windows` and blindly called
`ConfigureWindow` (major opcode 12) and `ChangeWindowAttributes` (opcode 2)
on every window ID. Apps like Steam create temporary windows (splash screens,
login dialogs) that are mapped → added to the list → immediately destroyed
by the app. The `UnmapNotify` removes them from the list, but if `Relayout()`
runs between the destroy and the notify, it hits stale IDs. Each animation
frame (~11 per 180ms animation) generates 3 errors per dead window.

**Fix:** Added `windowExists()` check before configuring each window. Uses
`GetWindowAttributes().Reply()` which returns a synchronous error (not an X
error event) for destroyed windows. Dead windows are silently skipped and
pruned from `wm.Windows`. Also clamps `FocusIdx` after pruning.

```go
func (wm *PapyrWM) windowExists(winID xproto.Window) bool {
    _, err := xproto.GetWindowAttributes(wm.X.Conn(), winID).Reply()
    return err == nil
}
```

**Lesson:** Never assume a window ID is still valid. X11 is asynchronous — a
window can be destroyed between MapRequest and your next X call.

**Update:** `windowExists()` was removed in lesson 13. The async error handler replaced it.

**Files:** `internal/wm/layout.go`

---

## 23. Stuck Pointer Grab (2026-08-02)

**Symptom:** Mouse cursor turns into an X, can't click anything, WM becomes
unresponsive to mouse input.

**Root cause:** The drag-to-reorder handler used `XGrabButton` on `Mod4-1`
(Super + left click). X11 starts an active pointer grab when the button is
pressed with the modifier. The grab is released when the matching
`ButtonRelease` handler fires. But the release handler was bound to `Mod4-1`
only. If the user released Super **before** releasing the mouse button, the
release event was bare `1` (no modifier) — the `Mod4-1` handler never fired,
`IsDragging` stayed `true`, and the active grab was never released. The X
cursor is the default grab cursor.

**Fix:** Added a safety-net `ButtonRelease` handler on bare `1` (no modifier)
that also clears `IsDragging`. The Super+Click drag still works normally,
but even if Super is released early, the grab is properly terminated.

```go
// Safety net: clear drag state on ANY button-1 release
mousebind.ButtonReleaseFun(func(...) {
    wm.IsDragging = false
}).Connect(X, root.Id, "1", false, true)
```

**Lesson:** Always handle the "modifier released first" case with grabs.
X11 grabs are modal — the modifier combo must match exactly on both press
and release.

**Update:** the safety net is now a plain `xevent.ButtonReleaseFun` on the root window (`main.go`) that clears `IsDragging`, not a `mousebind` handler.

**Files:** `internal/wm/main.go`

---

## 24. dmenu Broken by Tiling Override-Redirect Windows (2026-08-02)

**Symptom:** `dmenu_run` works once, but after launching an app from it,
pressing `Super+D` again does nothing — dmenu doesn't appear.

**Root cause:** PapyrWM tiled **every** window that issued a MapRequest,
including `override_redirect` windows like dmenu. When dmenu mapped itself,
PapyrWM called `MoveResize()` on it, forcing dmenu into the paper-strip
layout (50% screen width, full height). This broke dmenu's UI (it expects
to be a thin bar at the top of the screen). After dmenu was killed, its
state was corrupted and subsequent launches failed.

**Fix:** Added `isOverrideRedirect()` check in the MapRequest handler. Windows
with the `override_redirect` flag are mapped (so they appear) but NOT added
to `wm.Windows` — they float freely without being tiled.

```go
if wm.isOverrideRedirect(e.Window) {
    xwindow.New(X, e.Window).Map()
    return  // don't tile
}
```

**Lesson:** Not all windows are regular application windows. Override-redirect
windows (dmenu, rofi, tooltips, popups) must be mapped but not managed.

**Files:** `internal/wm/main.go`

---

## 25. No Quit / No Session Reset (2026-08-02)

**Symptom:** No way to exit PapyrWM from within the WM. Had to kill the
process from another terminal. No way to clear all windows and start fresh.

**Root cause:** Missing keybindings for essential WM lifecycle operations.

**Fix:** Added three new keybindings:
- `Super+Shift+Q` — quit (saves session first, then `os.Exit(0)`)
- `Super+Shift+Delete` — clear session (sends `WM_DELETE_WINDOW` to all
  windows, deletes `session.json`, resets to blank slate)
- `Super+Shift+C` — close focused window (sends `WM_DELETE_WINDOW` to the
  active window, falls back to `KillClient` if the window doesn't support it)

WM_DELETE_WINDOW requires interning `WM_PROTOCOLS` and `WM_DELETE_WINDOW`
atoms at startup and checking each window's supported protocols.

**Update:** `Quit()` no longer calls `os.Exit(0)`. It saves the session, sends `WM_DELETE_WINDOW` to all windows, then closes the X connection (after a 2 s grace period if windows remain; `wm_lifecycle.go`).

**Files:** `internal/wm/main.go`, `internal/wm/config.go`

---

## 26. Missing Click-to-Focus (2026-08-02)

**Symptom:** Clicking on a window didn't focus it. Only keyboard navigation
(Super+H/L) changed focus. Violated user expectation for mouse interaction.

**Root cause:** PapyrWM had no `ButtonPress` handler for bare mouse clicks.
Focus was keyboard-only.

**Fix:** Added a bare `ButtonPress` handler on button `1` (no modifier, no grab)
that calls `focusAndAnimate()`. The click passes through to the window (no
grab) and the WM also updates its focus state.

```go
mousebind.ButtonPressFun(func(...) {
    clickIdx := wm.findWindowIndexAt(e.RootX)
    if clickIdx != -1 && clickIdx != wm.FocusIdx {
        wm.focusAndAnimate(clickIdx)
    }
}).Connect(X, root.Id, "1", false, true)
```

**Update:** click-to-focus is now a synchronous grab that calls `AllowReplayPointer` (lessons 17 and 19). The snippet above is the first version.

**Files:** `internal/wm/main.go`

---

## 27. X Connection Death Handling (2026-08-02)

**Symptom:** When the X server died (Xephyr killed, display manager restart),
PapyrWM spewed 10+ `[xgbutil] xwindow.go:348: EOF` errors and continued
trying to make X calls on the dead connection.

**Root cause:** `Relayout()` and the `animateTo` goroutine kept calling X11
functions after the connection died. `xevent.Main()` returns when the
connection dies, but in-flight goroutines continued to run.

**Fix:** Added `xDead atomic.Bool` to the struct. Set to `true` after
`xevent.Main()` returns. `Relayout()`, `drawMinimap()`, `animateTo()`, and
the minimap timer callback all check `xDead` before making X calls. The
`animateTo` goroutine checks it in its loop and exits early.

```go
xevent.Main(X)
wm.xDead.Store(true)
log.Println("X connection closed — shutting down.")
```

**Lesson:** Always have a "connection dead" flag for async goroutines that
make X calls. `atomic.Bool` is the right choice — it's lock-free and
visible across goroutines.

**Update:** `drawMinimap()` and the minimap timer were removed (lessons 20 and 21).

**Files:** `internal/wm/main.go`, `internal/wm/layout.go`

---

## 28. WM_DELETE_WINDOW Requires Atom Interning (2026-08-02)

**Symptom:** Build failed with `undefined: xproto.AtomWmProtocols` and
`undefined: xproto.AtomWmDeleteWindow`.

**Root cause:** The xgb library does not pre-define ICCCM atoms as constants.
They must be interned at runtime via `xproto.InternAtom`.

**Fix:** Added `internAtom()` helper and cached `wmProtocolsAtom` and
`wmDeleteWindowAtom` on the struct at startup. Used these cached atoms
in `sendDeleteWindow()` for both `CloseFocusedWindow` and `ClearSession`.

```go
func internAtom(X *xgbutil.XUtil, name string) xproto.Atom {
    reply, _ := xproto.InternAtom(X.Conn(), false, uint16(len(name)), name).Reply()
    return reply.Atom
}
```

**Lesson:** Always check whether X11 atoms need to be interned. xgb only
pre-defines a small set of built-in atoms. ICCCM/EWMH atoms must be interned.

**Files:** `internal/wm/main.go`

---

## 29. Config Partial Override Must Keep Defaults (2026-08-02)

**Symptom:** Adding new config keys (quit, clear_session, close_window,
cycle_width, minimap_duration_ms) without defaults broke users with
existing config.json files.

**Fix:** All new config keys have zero-value-safe defaults. `json.Unmarshal`
on a partial config preserves zero-valued fields from `DefaultConfig()`.
No migration needed — old configs work with new PapyrWM builds.

**Lesson:** Config is additive. Never remove or rename keys. Add new keys
with safe zero-value defaults. Use `json.Unmarshal` on top of `DefaultConfig()`
to fill in missing fields.

**Update:** `minimap_duration_ms` was removed with the minimap (lessons 20 and 21).

**Files:** `internal/wm/config.go`

---

## 30. Nil Exec Interface Panic at Startup (2026-10-16)

**Symptom:** Nil-pointer/interface panic whenever PapyrWM launches a terminal, runner, autostart entry, or restores a session (`wm.Exec.Exec(...)`).

**Root cause:** `main.go` built `PapyrWM` struct literal without initializing `Exec`. Unit tests missed the bug because test fixtures always injected `mockExecutor{}` explicitly.

**Fix:** Extracted `newWM()` constructor function that explicitly initializes `Exec: OSExecutor{}` and standard defaults.

**Lesson:** Avoid struct literals in `main()` for types with interface fields. Constructors ensure production defaults are consistently wired.

**Files:** `internal/wm/main.go`, `internal/wm/crash_test.go`

---

## 31. Missing Save-Set on Reparenting (2026-10-16)

**Symptom:** If the window manager exits unexpectedly or crashes, all client windows are destroyed by the X server instead of returning to the root window.

**Root cause:** Frame creation reparented client windows into frames without adding them to the client save-set (`ChangeSaveSet`). Under X11, reparented subwindows of a destroyed window are destroyed unless registered in the save-set.

**Fix:** Added `xproto.ChangeSaveSet(..., SetModeInsert, clientID)` before reparenting in `createFrame`, and `SetModeDelete` upon deliberate destruction in `destroyFrame`.

**Lesson:** Every reparenting window manager must register client windows in the X11 save-set immediately before reparenting them into decoration frames.

**Files:** `internal/wm/frame.go`, `internal/wm/crash_integration_test.go`

---

## 32. 32-bit (ARGB) Client Frame BadMatch (2026-10-16)

**Symptom:** Applications using 32-bit ARGB visuals fail to be framed or fail silently.

**Root cause:** When creating a frame window with depth 32 (matching an ARGB client) on a root window of depth 24, X11 requires `CwBorderPixel` in `CreateWindow`; otherwise it returns a `BadMatch` error. The previous call did not pass `CwBorderPixel` and did not check errors.

**Fix:** Included `CwBorderPixel` (with value 0) in `CreateWindowChecked` and verified the call returns no error.

**Lesson:** In X11, creating windows whose depth differs from their parent requires explicitly supplying `CwBorderPixel` and matching colormaps to avoid protocol `BadMatch` errors.

**Files:** `internal/wm/frame.go`, `internal/wm/crash_integration_test.go`

---

## 33. Concurrent IPC Map Read/Write Data Race (2026-10-16)

**Symptom:** `fatal error: concurrent map read and map write` when querying `list-windows` or `get-focused` while windows are mapping, resizing, or closing.

**Root cause:** IPC queries ran on background goroutines and took `stateMu.RLock()`, but the main event loop never acquired `stateMu.Lock()` when modifying `wm.Windows`, `winWidthRatioIdx`, or `FocusIdx`.

**Fix:** Removed `stateMu` completely. The event loop now publishes an immutable `ipcSnapshot` via `atomic.Pointer[ipcSnapshot]` at the end of each `Relayout()`. IPC reader queries read this snapshot with zero locks, eliminating data races entirely.

**Lesson:** Avoid shared read-write mutexes between an asynchronous event loop and background server goroutines. Immutable snapshots published via atomic pointers provide safe, lock-free queries.

**Files:** `internal/wm/ipc.go`, `internal/wm/main.go`, `internal/wm/layout.go`, `internal/wm/ipc_test.go`



## 34. Theme Reload Exposed Stipple GC Ordering

**Symptom:** Managed-frame tests switching from `win31` to `papyr` reported
`BadPixmap` in ChangeGC, even though unframed configuration tests passed.

**Root cause:** X11 GC value arrays follow ascending mask-bit order. The old
array supplied stipple before fill style, so the server interpreted fill-style
value 2 as a pixmap ID. The newly allocated stipple also had undefined unset
bits.

**Fix:** Supply background, fill style, then stipple; explicitly clear the
bitmap before drawing set bits. Opaque stipple fill paints both colors.

**Lesson:** Test actual managed frames and drain asynchronous X errors. A
configuration-only layout test cannot prove decoration rendering works.

**Files:** [frame.go](../internal/wm/frame.go),
[theme_integration_test.go](../internal/wm/theme_integration_test.go).

## 35. Theme Geometry Must Include Fullscreen and Mapping State

The retro implementation shares extents between drawing, hit-testing, client
geometry and root-relative ConfigureNotify. `_NET_FRAME_EXTENTS` is published
on the client, not its frame, and becomes zero in fullscreen. Expose repaint
is necessary even when an animation tick skips explicit redraw.

Repeated minimized layouts must not increment unmap suppression without
actually unmapping a mapped client. Track client mapping transitions, show the
client temporarily in fullscreen, and restore its collapsed state on exit.
Core-font titles are prepared before live theme commit; a failed fit preserves
the previous theme rather than applying half of a configuration.

**Files:** [frame.go](../internal/wm/frame.go), [title.go](../internal/wm/title.go),
[config_reload.go](../internal/wm/config_reload.go),
[theme_integration_test.go](../internal/wm/theme_integration_test.go).

## 36. Copy-Pasted Tables Drift Silently

The mock colour table existed in both `papyr-mock` and the tests. Indigo and
violet were added to only one copy, so those windows rendered grey and a
log-only check passed anyway. A `dupl` sweep also found three copies of the
`GetImage` pixel decoder, three root ClientMessage listeners, mirrored
drag-swap branches, eleven hand-written keybinding blocks, raw style strings,
and repeated test setup.

These now each have a single source: `internal/mockcolors`, the style
constants, `userConfigDir()`, the binding tables, one ClientMessage
dispatcher, `unmanage()`, `grabRoot`/`pixelAt`, `startMockDesktop`,
`xvfbWidth`/`xvfbHeight`, table-driven tests and `MATRIX_TESTS`. Checks that
compare against a shared table must fail, not log, on a miss.

**Files:** [mockcolors.go](../internal/mockcolors/mockcolors.go),
[main.go](../internal/wm/main.go), [config_reload.go](../internal/wm/config_reload.go),
[integration_artifacts_test.go](../internal/wm/integration_artifacts_test.go),
[AGENTS.md](../AGENTS.md).
