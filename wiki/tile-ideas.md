---
status: current
description: "Source-backed inspection of isene/tile covering transferable X11/UX ideas, compositing, and multi-monitor design for PapyrWM."
created: 2026-11-22
updated: 2026-11-22
tags: [comparison, architecture, ideas, x11, multimonitor, compositing]
references: ["external:https://github.com/isene/tile", "source:internal/wm/floating.go", "source:internal/wm/floating_test.go", "source:internal/wm/floating_integration_test.go", "source:internal/wm/main.go", "source:internal/wm/workspace_ops.go", "source:internal/wm/layout.go", "source:internal/wm/theme_picker.go", "source:internal/wm/wm_lifecycle.go", "source:internal/wm/wm_spawn.go", "source:internal/wm/config.go", "source:internal/wm/frame.go"]
---
# Insights & Transferable Ideas from `isene/tile`

## Scope and Evidence

Inspected [`isene/tile`](https://github.com/isene/tile) at revision
[`8089393aaaebc783c752920d1e0fe64746d188ba`](https://github.com/isene/tile/tree/8089393aaaebc783c752920d1e0fe64746d188ba)
(`v0.1.91`, `tile.asm`, `strip.asm`, `PLAN.md`, `CLAUDE.md`, `tilerc.example`,
`ws0`, `gen_strip_glyphs.py`, `test/run.sh`, `test/xwin.c`) alongside PapyrWM at
revision `66bc163511756183e920b6b043cd289c00b3f4d3`.

Idea #1 (three-pass floating/transient classification & workspace-following
dialogs) is now **implemented** in [floating.go](../internal/wm/floating.go);
all remaining transferable ideas are sequenced into a concrete implementation
plan in [tile_inspired_roadmap.md](tile_inspired_roadmap.md).

## Architectural Contrast

`tile` and PapyrWM share the same philosophical core — minimalist, single-threaded,
zero-CGo/zero-toolkit, daily-driver **X11** window managers — while making
deliberately opposite choices in layout and implementation:

| Dimension | `isene/tile` | PapyrWM |
|---|---|---|
| **Layout metaphor** | Strict tiler (`TABBED`, `SPLIT_H`, `SPLIT_V`, `MASTER`), no frames | 1D infinite horizontal ribbon with camera panning & retro reparenting frames |
| **Stack** | Pure x86\_64 NASM assembly (`~15.4k` LOC `tile.asm` + `~6.6k` LOC `strip.asm`), raw X11 wire protocol over Unix socket, no libc | Pure Go (`CGO_ENABLED=0`, `jezek/xgb` + `jezek/xgbutil`, ≤ 3 direct modules), Functional Core / Imperative Shell |
| **IPC / status bar** | Root X11 properties (`_NET_CURRENT_DESKTOP`, `_TILE_BAR_STATE`) + companion `strip` bar with XEMBED tray | Unix-socket JSON IPC (`papyrwm-ctl`) with lock-free atomic snapshot + planned minimalist [workspace indicator](workspace_indicator_plan.md) |
| **Compositing** | Non-compositing; delegates to external `picom` (uses X RENDER only for 2D A8 glyph text on overlays/bar) | Non-compositing; frames match per-client ARGB visuals/colormaps so external `picom` works out of the box |
| **Multi-monitor** | RandR 1.5 `RRGetMonitors` + Xinerama fallback, live hotplug (`RRScreenChangeNotify`), per-output workspace pinning | Single-monitor today; `github.com/jezek/xgb/randr` is already in our dependency tree if expanded later |
| **Testing** | Fault-driven shell regression suite (`test/run.sh`) on an in-memory framebuffer X server (`frame`) | Pure unit tests, `testing.F` state-machine fuzzing, race-checked Xvfb behavioral oracle & screenshot matrix |

---

## Tier 1 — High-Value "Eureka" Ideas for PapyrWM

### 1. Three-Pass Floating/Transient Classification, Workspace-Following Dialogs & Menu Focus Discipline — ✅ Implemented

**In `tile`** (`tile.asm:3033-3273`, `6656-7072`):
`tile` learned the hard way that checking `WM_TRANSIENT_FOR` alone breaks modern
GTK/Qt/Electron apps. It classifies windows across `WM_TRANSIENT_FOR`,
`_NET_WM_WINDOW_TYPE`, fixed-size `WM_NORMAL_HINTS` (`min == max`), and tiny
helper windows, splitting floating windows into focus-receiving dialogs (which
follow their parent's workspace and restore focus on close) vs. focus-safe popup
menus/tooltips (mapped without `SetInputFocus` so Chromium/Electron parents
never dismiss context menus on `FocusOut`).

**Implemented in PapyrWM:** [floating.go](../internal/wm/floating.go),
[floating_test.go](../internal/wm/floating_test.go), and
[floating_integration_test.go](../internal/wm/floating_integration_test.go):
- Single pipelined X11 round-trip (`inspectWindowKind`) reading `GetGeometry`,
  `WM_TRANSIENT_FOR`, `_NET_WM_WINDOW_TYPE`, `WM_NORMAL_HINTS`, and
  `WM_CLIENT_LEADER`.
- Pure `classifyWindow` handling `InputOnly`/override-redirect/`DOCK`/`DESKTOP`
  passthrough, `MENU`/`POPUP_MENU`/`DROPDOWN_MENU`/`NOTIFICATION`/`TOOLTIP`/
  `COMBO`/`DND` no-focus-steal popups (checked *before* `WM_TRANSIENT_FOR` so
  Electron menus with a transient parent still take the popup path),
  `DIALOG`/`UTILITY`/`TOOLBAR`/`SPLASH`/`WM_TRANSIENT_FOR`/fixed-size dialogs,
  and tiny self-referencing group-leader helpers (`WM_CLIENT_LEADER == self` and
  `<= 10×10 px`, avoiding false positives on minimal test windows).
- Dialogs are centered via pure `centerDialogRect` before `MapWindow`, raised,
  given focus, hidden/restored across `SwitchWorkspace` / `setFullscreen` /
  `MoveFocusedToWorkspace` / `resizeWorkspaces`, targeted by `CloseFocusedWindow`
  when focused, and restore keyboard focus to the previous window on dismissal.

---

### 2. Smart Workspace Cycling (`next-populated` / `prev-populated`) & Auto Back-and-Forth

**In `tile`** (`tile.asm:9077-9084`, `9148-9215`, `2885-2891`):
- `workspace next-populated` / `prev-populated` walks only workspaces containing
  at least one window (wrapping around; no-op if only the current workspace is
  populated), while direct `Mod4+1..0` still jumps to any workspace including
  empty ones.
- Pressing `Mod4+N` while already on workspace `N` jumps back to `prev_ws`
  (i3-style auto back-and-forth) — **for interactive keybinds only**. EWMH
  `_NET_CURRENT_DESKTOP` pager requests explicitly skip back-and-forth
  (`tile.asm:2885-2891`, verified by `test/run.sh` `v0.1.70`) so tools like
  `xdotool windowactivate` asking for the already-visible workspace do not
  bounce away.

**Planned in:** Phase T1 of [tile_inspired_roadmap.md](tile_inspired_roadmap.md).

---

### 3. Cold-Until-Opened Keyboard Overlays: Window Overview ("HyperList") & Live Searchable Key Reference

**In `tile`** (`tile.asm:12721-14811`, `README.md:162-200`):
`tile` implements two full-screen keyboard overlays sharing **one** lazily
created override-redirect window (`overview_window_id`) and **zero** background
polling when closed ("cold until opened"):

- **`overview` (HyperList window switcher)**: Walks workspaces `1..N`, emits
  `WS N` headers and indented `class: title` rows (using a 300 ms wall-clock
  budget `ov_build_deadline` so stalled property reads degrade gracefully).
  Navigating with `j`/`k`/arrows/`Home`/`End`/`PgUp`/`PgDn` and pressing `Enter`
  jumps directly to a workspace or focuses that exact window on its workspace.
- **`keys` (Live searchable key reference)**: Reuses the same overlay window.
  Populates rows live from the current config on open, flows sections into
  columns without splitting a section mid-column when it fits, supports
  **type-to-search** (matching rows stay bright, non-matching fade), and uses
  `Tab` to flip between human descriptions and raw action/command strings.
- **Grab-restoration lesson (`tile.asm:14608-14612`, `test/run.sh` `v0.1.90`)**:
  Passive-grabbing overlay keys with `AnyModifier` and ungrabbing them on close
  accidentally ungrabs the WM's own `Mod4+Return`/`Mod4+Down` binds on Xorg.
  Active `GrabKeyboard` avoids this completely (which PapyrWM's
  [theme_picker.go](../internal/wm/theme_picker.go) already uses!).

**PapyrWM advantage:** PapyrWM already has the theme-native, core/TrueType,
active-grab overlay in [theme_picker.go](../internal/wm/theme_picker.go) *and*
caches live `Frame.Title` on every window (zero X11 round-trips required!).

**Planned in:** Phase T2 of [tile_inspired_roadmap.md](tile_inspired_roadmap.md).

---

### 4. EWMH Pager Interop (`_NET_CURRENT_DESKTOP` & `_NET_ACTIVE_WINDOW`) + Map-Before-Unmap Switching

**In `tile`** (`tile.asm:2861-2945`, `9104-9122`, `2973-2989`):
- **Pager `ClientMessage`s**: Handling root `_NET_CURRENT_DESKTOP` (0-based) and
  `_NET_ACTIVE_WINDOW` lets `wmctrl -s` / `wmctrl -ia`, `rofi -show window`,
  external panels, and desktop notifications jump cleanly to any workspace or
  window without synthetic keystrokes.
- **Map-Before-Unmap workspace switch (`tile.asm:9104-9122`)**: Maps/lays out
  the destination workspace's windows **before** unmapping the old workspace's
  windows in a single flush, eliminating the 1-frame desktop-background flash.
- **Cross-workspace re-map guard (`tile.asm:2973-2989`, `test/run.sh` `v0.1.82`)**:
  Re-map requests from already-managed clients on inactive workspaces do not
  leak onto the active workspace.

**Planned in:** Phase T1 of [tile_inspired_roadmap.md](tile_inspired_roadmap.md).

---

### 5. Context-Aware Spawning (`exec-here`: Open Terminal in Focused Window's CWD)

**In `tile`** (`tile.asm:10095-10363`, `tilerc.example:22-27`):
`exec-here` resolves the focused terminal's shell PID, parses `/proc/<pid>/stat`
field 8 (`tpgid` — scanning right-to-left for the **last** `)` so `comm` names
containing parentheses don't break parsing!), calls `readlink("/proc/<tpgid>/cwd")`,
and spawns the new command in that directory, falling back seamlessly to plain
`exec` if lookup fails.

**Planned in:** Phase T3 of [tile_inspired_roadmap.md](tile_inspired_roadmap.md).

---

### 6. Declarative Window Rules (`assign` / `skip`) & Cross-Workspace Stash (Scratchpad)

**In `tile`** (`tilerc.example:197-222`, `tile.asm:7077-7216`, `15244-15334`):
- `assign <class> <ws>`: routes new windows by `WM_CLASS` straight onto a
  designated workspace (without yanking focus if inactive).
- `skip <class>`: maps normal top-level utilities (e.g. CopyQ clipboard popup)
  without managing or framing them.
- `stash` / `unstash` (+ `stash-on-map <class>`): a small LIFO stack of unmapped
  windows that can be summoned onto *whichever* workspace is currently active —
  distinct from PapyrWM's in-ribbon collapse-to-strip minimize.

**Planned in:** Phase T3 of [tile_inspired_roadmap.md](tile_inspired_roadmap.md).

---

## Compositing & Multi-Monitor Inspection

### Does `tile` Implement Compositing?

**No.** `tile` never calls `XComposite`, `XDamage`, or `XFixes` and does not
composite windows. It delegates all compositing (transparency, shadows, vsync,
animations) to an external compositor via autostart
(`exec picom --config ~/.config/picom/picom.conf` in `PLAN.md:113, 488, 588`).

What `tile` and `strip` *do* use is the **X RENDER** extension
(`RENDER_COMPOSITE_GLYPHS32`, `tile.asm:109, 722`, `strip.asm:323-336, 2543-3040`)
strictly as a 2D client-side text renderer: they upload a build-time A8 alpha
glyph atlas (`gen_strip_glyphs.py` → `strip_glyphs.inc`) and composite glyphs
with an ARGB32 solid pen picture onto their own bar/overlay windows. That is
antialiased 2D drawing, not desktop compositing.

#### Compositing Usability Takeaways for PapyrWM

1. **Keep PapyrWM non-compositing:** Delegating compositing to `picom` keeps
   PapyrWM simple, dependency-free, and fast (same philosophy as `tile` and
   [wontdo.md](wontdo.md)).
2. **Preserve per-client ARGB frame matching:** PapyrWM already goes *further*
   than `tile` by matching each client's depth, visual, and colormap in
   `createFrame()` ([frame.go](../internal/wm/frame.go)), so 32-bit ARGB
   terminals/apps render cleanly under `picom`.
3. **Tag PapyrWM's own overlay windows for `picom` rules:** Setting `WM_CLASS`
   (`"papyrwm"`), `_NET_WM_NAME`, and appropriate `_NET_WM_WINDOW_TYPE`
   (`_POPUP_MENU` / `_DOCK` / `_NOTIFICATION`) on `theme_picker.go`, the planned
   [workspace indicator](workspace_indicator_plan.md), and future overlays lets
   `picom` users control shadows, blur, and fade rules cleanly without affecting
   managed clients.
4. **Flicker-free transitions with or without a compositor:** Mapping the target
   workspace before unmapping the old workspace (and positioning dialogs before
   mapping, now live in [floating.go](../internal/wm/floating.go)) eliminates
   single-frame flashes on both bare Xorg and composited `picom` desktops.

---

### How Does `tile` Implement Multi-Monitor?

`tile` implements a pragmatic, battle-tested X11 multi-monitor layer in ~750
lines of assembly (`tile.asm:5203-5995`, `4004-4040`, `9089-9122`, `3131-3184`;
companion bar `strip.asm:4318-4471`):

1. **Three-tier output discovery (`discover_outputs`, `tile.asm:5550-5615`):**
   - **Primary: RandR 1.5 `RRGetMonitors(get_active=1)` (`tile.asm:5393-5544`).**
     Critically preferred over Xinerama because Xorg's Xinerama misses
     DisplayPort MST child connectors behind USB-C/Thunderbolt docks
     (reporting `outputs=1` under Xinerama while `xrandr` sees `2`).
   - **Fallback: Xinerama `QueryScreens` (`tile.asm:5297-5391`).** Covers older
     X servers and nested dual-screen testing via `Xephyr +xinerama -screen WxH -screen WxH`.
   - **Final fallback:** Single virtual output `(0, 0, ScreenWidth, ScreenHeight)`.
2. **Live hotplug without restart (`randr_setup` + `rediscover_outputs`, `tile.asm:5687-5962`):**
   - Subscribes to `RRScreenChangeNotifyMask` on root.
   - On plug/unplug/resize, re-runs monitor discovery, resets default pins,
     re-applies user `pin` overrides (**clamping** any index `>= output_count`
     back to output `0` so an unplugged monitor never strands a workspace!),
     preserves `current_ws` visibility on its now-pinned output
     (`tile.asm:5924-5935`), resizes the bar to output 0, and re-flows every
     visible workspace.
3. **Workspace-to-Output Pinning (`ws_pinned_output[]` + `output_current_ws[]`):**
   - By default, workspaces `1..9` live on output `0` and workspace `10`
     auto-pins to output `1` whenever ≥ 2 monitors exist; users customize via
     `pin <ws> <output_index>`.
   - Each output maintains its own `output_current_ws[out]`. Switching to a
     workspace pinned to output `1` **leaves output `0`'s visible workspace
     untouched** (`tile.asm:9089-9115`).
   - Every layout calculation (`configure_client_for_workspace`) and dialog
     centering (`tile.asm:3131-3184`) operates inside the active workspace's
     pinned output rectangle `(ox, oy, ow, oh)`, preventing dialogs from
     splitting 85/15 across the bezel between monitors!
   - *(Note: `PLAN.md:310, 600` discussed workspace mirroring across outputs,
     but it was never implemented in `tile.asm` — per-output workspace pinning
     proved sufficient for daily use.)*

#### Multi-Monitor Usability Takeaways for PapyrWM

PapyrWM is single-monitor today, and **does not need to rush multi-monitor**,
but `tile`'s design gives us two high-value wins:

1. **Zero-cost architectural readiness now:** Keeping viewport geometry as a
   pure `OutputRect{X, Y, W, H}` (already mirrored by `centerDialogRect` and
   `LayoutParams`) ensures all layout, dialog centering, and overlay placement
   code stays screen-origin-agnostic.
2. **Clean, zero-dependency future path:** `github.com/jezek/xgb/randr` is
   **already bundled inside PapyrWM's existing `github.com/jezek/xgb` module**
   (0 new dependencies, 0 CGo). Because PapyrWM's Functional Core
   ([functional_core_plan.md](functional_core_plan.md)) isolates each workspace's
   ribbon into a pure `*Workspace`, supporting multi-monitor later maps 1:1 onto
   `tile`'s model:
   - Query `randr.GetMonitors(conn, root, true)` (fallback: single root rect).
   - Pin each `*Workspace` to an output index (with unplug clamping to output `0`).
   - Track `ActiveWSByOutput []int` + focused output, running each output's
     independent horizontal ribbon inside its own `(ox, oy, ow, oh)` viewport
     (and clipping/off-screen-hiding frames so ribbons on adjacent monitors
     never bleed across the monitor boundary!).
   - Documented as optional Phase T5 in [tile_inspired_roadmap.md](tile_inspired_roadmap.md).

---

## Tier 2 — Operational Resilience & Workspace Indicator Refinements

### 7. Seamless In-Place Restart (`execve`), EWMH Adoption & Soft Recovery (`gather` / `SIGHUP`)

**In `tile`** (`tile.asm:2091-2555`, `8376-8895`):
- **In-place restart (`action_restart`)**: Drops `SubstructureRedirectMask` and
  syncs (`GetInputFocus`) before `execve` so the replacement WM never races the
  outgoing process (`test/run.sh` `v0.1.75`); resolves `readlink("/proc/self/exe")`
  stripping any trailing `" (deleted)"` so a freshly rebuilt binary on disk is
  loaded instead of the stale inode; passes `--no-autostart`; keeps `x11_fd`
  open across failed `execve` attempts so a failure never kills the session.
- **Workspace-preserving adoption (`adopt_existing_windows`)**: Reads
  `_NET_CURRENT_DESKTOP` on root and `_NET_WM_DESKTOP` on every adopted child
  (including unmapped windows from inactive workspaces).
- **Soft recovery without restart**: `action_gather` (`tile.asm:8743`) sweeps
  tracked windows with `GetGeometry` to drop ghosts then runs idempotent adopt;
  `action_recover` on `SIGHUP` (`tile.asm:8376`) calls `UngrabKeyboard` +
  `UngrabPointer` (instant un-wedging if a modal grab ever stuck) and reaps
  orphans whose `_NET_WM_PID` no longer exists in `/proc`.

**Planned in:** Phases T1 & T4 of [tile_inspired_roadmap.md](tile_inspired_roadmap.md).

---

### 8. Visual Rhythm & Bar Craft (Informs `workspace_indicator_plan.md`)

**In `tile`** (`tile.asm:14820-15232`, `strip.asm:6178-6350`, `ws0`):
- **Grouped workspace cadence (`[1 2 3] · [4 5 6] · [7 8 9] · [0]`)**: Wider
  group gaps every 3 workspaces make up to 10 workspaces scannable at a glance.
- **Three-state + schematic ribbon strip**: Empty = outline, populated inactive
  = dimmed fill, active = full fill (+ optional 1px active outline), followed by
  a compact separator and a row of small squares representing the active
  workspace's windows (active bright, siblings dimmed).
- **Zero-polling external consumers**: `ws0` watches `xprop -root -spy _NET_ACTIVE_WINDOW`
  for event-driven updates without polling.

**Planned in:** Phase T4 of [tile_inspired_roadmap.md](tile_inspired_roadmap.md)
as a refinement to [workspace_indicator_plan.md](workspace_indicator_plan.md).

---

## Tier 3 — Subtle X11 & Testing Engineering Lessons

1. **MRU Focus Return on Window Close (`ws_prev_xid`, `tile.asm:7725-7747`, `v0.1.88`)**:
   Remembering the previously focused window per workspace so closing a
   short-lived popup/tool returns focus to the window the user was actually on.
2. **Deferred Workspace Switch (`_TILE_OPEN_ON`, `tile.asm:2893-2909`, `3301-3315`, `3410-3417`, `v0.1.83`)**:
   Recording `(pid, targetWS)` and switching workspaces only when that client's
   `MapRequest` arrives avoids flashing empty desktop background while the app
   starts.
3. **Flicker-Break Ring for Geometry-Fighting Clients (`recent_unmap_*`, `tile.asm:2991-3031`, `7575-7686`)**:
   Detects rapid unmap→remap cycles on the same XID within 1.5 s and routes the
   repeat map to floating — purging entries on `DestroyNotify` (preventing
   XID-reuse false positives) and bypassing within 500 ms of a user spawn.
4. **D-Bus Isolation in Integration Tests (`test/run.sh:10-12, 26-27`)**:
   Unsetting `DBUS_SESSION_BUS_ADDRESS` alone is **not** enough — libraries fall
   back to `$XDG_RUNTIME_DIR/bus`. Setting both `XDG_RUNTIME_DIR=<tmp>` and
   `DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent` completely isolates tests
   from the host session.
5. **Synthetic `ConfigureNotify` Gating (`tile.asm:4092-4121`)**:
   Emitting synthetic `ConfigureNotify` only on actual size/position change
   prevents Firefox from interpreting repeated notifications as a resize storm
   (PapyrWM already enforces this via `resizeFrame` diffing in
   [frame.go](../internal/wm/frame.go)).
6. **Pre-Baked A8 Glyph Atlas vs. Runtime TrueType (`gen_strip_glyphs.py`, `strip.asm:2543-3040`)**:
   PapyrWM's pure-Go runtime rasterizer in [text.go](../internal/wm/text.go)
   (`golang.org/x/image` + `PutImage` text-band upload) is strictly more
   flexible (arbitrary user fonts/sizes via `config.json`, no X RENDER
   requirement) and should be kept.

---

## What Not to Borrow (Out of Scope for PapyrWM)

| `tile` concept | Why PapyrWM should skip it |
|---|---|
| Pure assembly / raw X11 wire framing (`read_reply_or_queue`, manual reply tail draining) | `jezek/xgb` already multiplexes replies, events, and sequence numbers safely in pure Go (`CGO_ENABLED=0`). |
| Strict tiling modes (`TABBED`, `SPLIT_H`, `SPLIT_V`, `MASTER`) & frameless windows | PapyrWM's core identity is the 1D horizontal scrollable ribbon with retro reparenting frames ([frame-decorations.md](frame-decorations.md)). |
| Bundled status bar (`strip`), XEMBED system tray, `/proc` hardware monitors | Outside PapyrWM's minimalist WM scope; better served by EWMH/IPC interop with external bars + [workspace_indicator_plan.md](workspace_indicator_plan.md). |
| Raw `signalfd4` inside a hand-rolled `poll()` loop | Go's `os/signal` goroutine forwarding a `ClientMessage` to `xevent.Main()` already preserves PapyrWM's single-event-loop invariant cleanly. |

---

## Related Pages

- [tile_inspired_roadmap.md](tile_inspired_roadmap.md) — Phased implementation & test plan for all remaining features from this inspection.
- [functional_core_plan.md](functional_core_plan.md) — Functional Core / Imperative Shell and multi-workspace architecture.
- [workspace_indicator_plan.md](workspace_indicator_plan.md) — Planned minimalist workspace indicator overlay.
- [keyboard-mappings.md](keyboard-mappings.md) — Current key/mouse bindings.
- [ipc_plan.md](ipc_plan.md) — Unix-socket IPC and `papyrwm-ctl` commands.
- [frame-decorations.md](frame-decorations.md) — Reparenting frames and core/TrueType text rendering.
- [lessons.md](lessons.md) — Historical X11 bugs and guardrails in PapyrWM.
- [wontdo.md](wontdo.md) — Why PapyrWM stays on X11.
