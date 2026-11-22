---
status: current
description: "Source-backed inspection of isene/tile and transferable concepts, X11 insights, and eureka ideas for PapyrWM."
created: 2026-11-22
updated: 2026-11-22
tags: [comparison, architecture, ideas, x11]
references: ["external:https://github.com/isene/tile", "source:internal/wm/main.go", "source:internal/wm/workspace_ops.go", "source:internal/wm/layout.go", "source:internal/wm/theme_picker.go", "source:internal/wm/wm_lifecycle.go", "source:internal/wm/wm_spawn.go", "source:internal/wm/config.go"]
---
# Insights & Transferable Ideas from `isene/tile`

## Scope and Evidence

Inspected [`isene/tile`](https://github.com/isene/tile) at revision
[`8089393aaaebc783c752920d1e0fe64746d188ba`](https://github.com/isene/tile/tree/8089393aaaebc783c752920d1e0fe64746d188ba)
(`v0.1.91`, `tile.asm`, `strip.asm`, `PLAN.md`, `CLAUDE.md`, `tilerc.example`,
`ws0`, `gen_strip_glyphs.py`, `test/run.sh`, `test/xwin.c`) alongside PapyrWM at
revision `66bc163511756183e920b6b043cd289c00b3f4d3`.

This is a **source-backed design inspection** — no runtime code in PapyrWM is
changed here.

## Architectural Contrast

`tile` and PapyrWM share the same philosophical core — minimalist, single-threaded,
zero-CGo/zero-toolkit, daily-driver **X11** window managers — while making
deliberately opposite choices in layout and implementation:

| Dimension | `isene/tile` | PapyrWM |
|---|---|---|
| **Layout metaphor** | Strict tiler (`TABBED`, `SPLIT_H`, `SPLIT_V`, `MASTER`), no frames | 1D infinite horizontal ribbon with camera panning & retro reparenting frames |
| **Stack** | Pure x86\_64 NASM assembly (`~15.4k` LOC `tile.asm` + `~6.6k` LOC `strip.asm`), raw X11 wire protocol over Unix socket, no libc | Pure Go (`CGO_ENABLED=0`, `jezek/xgb` + `jezek/xgbutil`, ≤ 3 direct modules), Functional Core / Imperative Shell |
| **IPC / status bar** | Root X11 properties (`_NET_CURRENT_DESKTOP`, `_TILE_BAR_STATE`) + companion `strip` bar with XEMBED tray | Unix-socket JSON IPC (`papyrwm-ctl`) with lock-free atomic snapshot + planned minimalist [workspace indicator](workspace_indicator_plan.md) |
| **Testing** | Fault-driven shell regression suite (`test/run.sh`) on an in-memory framebuffer X server (`frame`) | Pure unit tests, `testing.F` state-machine fuzzing, race-checked Xvfb behavioral oracle & screenshot matrix |

Because `tile` has been daily-driven on real X11 desktops (Firefox, GIMP,
Discord, Slack, Electron, LibreOffice, GTK/Qt) without any toolkit hiding X11
edge cases, its source is full of hard-won X11 protocol insights and clean UX
primitives that transfer directly to PapyrWM's ribbon model.

---

## Tier 1 — High-Value "Eureka" Ideas for PapyrWM

### 1. Three-Pass Floating/Transient Classification, Workspace-Following Dialogs & Menu Focus Discipline

**In `tile`** (`tile.asm:3033-3273`, `6656-7072`):
`tile` learned the hard way that checking `WM_TRANSIENT_FOR` alone breaks modern
GTK/Qt/Electron apps. It uses a three-pass classifier plus a tiny-helper filter
and splits floating windows into two distinct behavioural classes:

1. **Tiny-helper filter (`< 100×100 px`)** on both `MapRequest` and
   `adopt_existing_windows` (`tile.asm:2354-2386`, `3033-3079`): maps the window
   without tracking/framing it, preventing Firefox/GTK `10×10` group-leader
   windows and `1×1` clipboard/IME shims from polluting the workspace as ghost
   windows.
2. **Pass 1 (`WM_TRANSIENT_FOR`) + Pass 2 (`_NET_WM_WINDOW_TYPE`) + Pass 3 (`WM_NORMAL_HINTS` fixed-size `PMinSize & PMaxSize` with `min == max`)**
   (`tile.asm:6656-6877`): catches ICCCM dialogs, EWMH dialogs/utilities, and
   unmarked fixed-size popups (e.g., updaters/preference panels) that fight
   WM-imposed sizing.
3. **Two floating behaviours**:
   - **Dialogs (`WM_TRANSIENT_FOR`, `DIALOG`, `UTILITY`, `TOOLBAR`, `SPLASH`, fixed-size)**:
     centered on the usable viewport before mapping (preventing GTK/Zenity
     dialogs from spawning at `(0,0)`), raised, given keyboard focus (preventing
     GTK modal deadlocks), and tracked in a small `dlg_xids[]` table bound to
     their parent's workspace (`dlg_track` / `dlg_hide_ws` / `dlg_show_ws`) so
     switching workspaces hides and restores dialogs with their parent. When
     dismissed (`UnmapNotify` / `DestroyNotify`), `transient_dismiss_check`
     restores keyboard focus to the previous window (`tile.asm:6884-6909`).
   - **Menus & Popups (`MENU`, `POPUP_MENU`, `DROPDOWN_MENU`, `NOTIFICATION`, `TOOLTIP`)**:
     mapped verbatim with **no `SetInputFocus` and no raise** (`tile.asm:3247-3272`).
     Stealing focus sends `FocusOut` to Chromium/Electron parents, causing
     right-click context menus to flash for one frame and vanish.

**PapyrWM today:** `isTransient()` in [main.go](../internal/wm/main.go) only
checks `WM_TRANSIENT_FOR`, does not inspect `_NET_WM_WINDOW_TYPE` or fixed-size
`WM_NORMAL_HINTS`, does not filter tiny helper windows, does not center/focus
dialogs or restore focus on dismissal, and leaves dialogs visible across
workspace switches.

**Transferable action:** Expand `isTransient` into a small pure classifier
(normal / dialog / popup-menu / tiny-helper), track active dialogs per workspace
for hide/show on `SwitchWorkspace`, center dialogs before mapping, and restore
focus on dismissal. **High impact, low complexity (~150 LOC).**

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

**PapyrWM today:** `SwitchWorkspace` in [workspace_ops.go](../internal/wm/workspace_ops.go)
returns `false` when `targetIdx == wm.ActiveWS` and has no populated-only
cycling action or `prevWS` history.

**Transferable action:** Add `PrevWS int` on `PapyrWM` (or a pure multi-workspace
helper) with optional `workspace_next_populated`, `workspace_prev_populated`,
and `workspace_back_and_forth` actions in [keyboard-mappings.md](keyboard-mappings.md)
and [ipc_plan.md](ipc_plan.md), keeping `SwitchWorkspace(targetIdx)` idempotent
for EWMH/IPC callers. **High daily-driver payoff, tiny pure-Go diff.**

---

### 3. Cold-Until-Opened Keyboard Overlays: Window Overview ("HyperList") & Live Searchable Key Reference

**In `tile`** (`tile.asm:12721-14811`, `README.md:162-200`):
`tile` implements two full-screen keyboard overlays sharing **one** lazily
created override-redirect window (`overview_window_id`) and **zero** background
polling when closed ("cold until opened"):

- **`overview` (HyperList window switcher)**: On open, walks workspaces `1..N`,
  emits `WS N` headers and indented `class: title` rows (using a **300 ms
  wall-clock budget** `ov_build_deadline` so stalled property reads degrade to
  `(window)` instead of wedging the WM). Navigating with `j`/`k`/arrows/`Home`/
  `End`/`PgUp`/`PgDn` and pressing `Enter` jumps directly to a workspace (on a
  header) or focuses that exact window on its workspace (on a client row).
- **`keys` (Live searchable key reference)**: Reuses the same overlay window.
  Populates rows live from the current config on open (so rebound keys are
  always accurate), flows sections into columns without splitting a section
  mid-column when it fits, supports **type-to-search** (matching rows stay
  bright, non-matching fade), and uses `Tab` to flip between human descriptions
  and raw action/command strings.
- **Grab-restoration lesson (`tile.asm:14608-14612`, `test/run.sh` `v0.1.90`)**:
  Passive-grabbing overlay keys with `AnyModifier` and ungrabbing them on close
  accidentally ungrabs the WM's own `Mod4+Return`/`Mod4+Down` binds on Xorg.
  Active `GrabKeyboard` avoids this completely (which PapyrWM's
  [theme_picker.go](../internal/wm/theme_picker.go) already uses!).

**PapyrWM today:** PapyrWM already has a battle-tested, theme-native,
core-and-TrueType override-redirect overlay with active keyboard grab in
[theme_picker.go](../internal/wm/theme_picker.go), and already caches live
window titles on every `Frame.Title` (meaning an overview needs **zero** X11
property round-trips!).

**Transferable action:** Reuse `theme_picker.go`'s overlay mechanics to add:
1. A cross-workspace **Window Switcher / Ribbon Overview** (solving the classic
   PaperWM problem of finding an off-screen window 6 strips away or on another
   workspace without scrolling blindly).
2. A live **Keybindings Cheat-Sheet** generated directly from `wm.Cfg.Keys` /
   `wm.Cfg.Mouse` + workspace binds with type-to-filter search.

---

### 4. EWMH Pager Interop (`_NET_CURRENT_DESKTOP` & `_NET_ACTIVE_WINDOW`) + Map-Before-Unmap Switching

**In `tile`** (`tile.asm:2861-2945`, `9104-9122`, `2973-2989`):
- **Pager `ClientMessage`s**: Handling root `_NET_CURRENT_DESKTOP` (0-based) and
  `_NET_ACTIVE_WINDOW` lets `wmctrl -s` / `wmctrl -ia`, `rofi -show window`,
  external panels, and desktop notifications jump cleanly to any workspace or
  window without synthetic keystrokes.
- **Map-Before-Unmap workspace switch (`tile.asm:9104-9122`)**: Maps/lays out
  the destination workspace's windows **before** unmapping the old workspace's
  windows in a single flush, so the destination covers the old workspace before
  removal and eliminates the 1-frame desktop-background flash.
- **Cross-workspace re-map guard (`tile.asm:2973-2989`, `test/run.sh` `v0.1.82`)**:
  When an already-managed client on an inactive workspace issues a second
  `MapRequest`, `tile` routes it through workspace layout instead of blindly
  mapping it on top of the active workspace. (PapyrWM's `manageWindow` already
  returns early on existing windows, which prevents re-tracking, though an
  explicit Xvfb regression test is worth adding.)

**PapyrWM today:**
- `connectRootEvents()` in [main.go](../internal/wm/main.go) handles
  `animTickAtom`, `ipcCommandAtom`, and `_NET_WM_STATE`, but **not**
  `_NET_CURRENT_DESKTOP` or `_NET_ACTIVE_WINDOW` `ClientMessage`s.
- `SwitchWorkspace` in [workspace_ops.go](../internal/wm/workspace_ops.go) calls
  `wm.unmapWorkspace(oldWS)` *before* mapping/relayouting `targetIdx`.

**Transferable action:** Add `_NET_CURRENT_DESKTOP` and `_NET_ACTIVE_WINDOW`
cases to the single `ClientMessageFun` dispatcher in `connectRootEvents()`
(switching workspace if needed and calling `focusAndAnimate`), and reorder
`SwitchWorkspace` to map/layout the destination workspace before unmapping
`oldWS`. **Very small diff, immediate polish + third-party tool compatibility.**

---

### 5. Context-Aware Spawning (`exec-here`: Open Terminal in Focused Window's CWD)

**In `tile`** (`tile.asm:10095-10363`, `tilerc.example:22-27`):
`exec-here` resolves the focused terminal's shell PID, parses `/proc/<pid>/stat`
field 8 (`tpgid` — scanning right-to-left for the **last** `)` so `comm` names
containing parentheses don't break parsing!), calls `readlink("/proc/<tpgid>/cwd")`,
and spawns the new command in that directory, falling back seamlessly to plain
`exec` if lookup fails.

**PapyrWM today:** [wm_spawn.go](../internal/wm/wm_spawn.go) spawns terminals in
the WM's inherited working directory only.

**Transferable action:** Add a `terminal_here` binding (or `spawn-here` IPC
command) that reads `_NET_WM_PID` on the focused client, resolves the active
foreground child process via `/proc/<pid>/task/*/children` + `tpgid`, reads
`/proc/<target>/cwd`, and sets `cmd.Dir` in `OSExecutor` (falling back to home
on failure). Fits PapyrWM's "open a sibling terminal beside the current one on
the ribbon" workflow naturally, in ~45 LOC of pure Go stdlib.

---

### 6. Declarative Window Rules (`assign` / `skip`) & Cross-Workspace Stash (Scratchpad)

**In `tile`** (`tilerc.example:197-222`, `tile.asm:7077-7216`, `15244-15334`):
- `assign <class> <ws>`: routes new windows by `WM_CLASS` straight onto a
  designated workspace (without yanking focus if that workspace is inactive).
- `skip <class>`: maps normal top-level utilities (e.g. CopyQ clipboard popup)
  without managing or framing them.
- `stash` / `unstash` (+ `stash-on-map <class>`): a small LIFO stack of unmapped
  windows that can be summoned onto *whichever* workspace is currently active —
  a clean, minimal scratchpad distinct from PapyrWM's in-ribbon
  collapse-to-strip minimize.

**PapyrWM today:** `manageWindow` already reads `WM_CLASS` for session restore
([per_workspace_session_plan.md](per_workspace_session_plan.md)), and frames
support in-ribbon minimize-to-strip, but there are no user-defined
`window_rules` in [config.go](../internal/wm/config.go) and no cross-workspace
scratchpad.

**Transferable action:** Add an optional `"rules"` list to `config.json` matching
`WM_CLASS` (assigning `workspace`, initial `width_ratio`, or `float`/`skip`),
reusing the exact `icccm.WmClassGet` call already in `manageWindow`. Consider
an optional LIFO `stash`/`unstash` queue as a follow-up if scratchpad workflows
become requested.

---

## Tier 2 — Operational Resilience & Workspace Indicator Refinements

### 7. Seamless In-Place Restart (`execve`), EWMH Adoption & Soft Recovery (`gather` / `SIGHUP`)

**In `tile`** (`tile.asm:2091-2555`, `8376-8895`):
- **In-place restart (`action_restart`)**:
  1. Drops `SubstructureRedirectMask` and syncs (`GetInputFocus`) *before*
     `execve` so the replacement WM never races the outgoing process for the
     redirect claim (`test/run.sh` `v0.1.75`).
  2. Resolves `readlink("/proc/self/exe")` and strips any trailing
     `" (deleted)"` suffix so a rebuilt binary on disk is executed instead of
     the stale unlinked inode (`tile.asm:8821-8860`).
  3. Passes `--no-autostart` to avoid duplicating autostart apps.
  4. Never closes `x11_fd` prior to `execve`; if all `execve` attempts fail,
     the running WM stays alive instead of dropping the user to the display
     manager.
- **Workspace-preserving adoption (`adopt_existing_windows`)**: Reads
  `_NET_CURRENT_DESKTOP` on root and `_NET_WM_DESKTOP` on every adopted child
  (including **unmapped** non-tiny windows from inactive workspaces!) so live
  restarts preserve every window's workspace assignment.
- **Soft recovery without restart**:
  - `action_gather` (`tile.asm:8743`): sweeps tracked windows with
    `GetGeometry` to drop "ghost" entries whose close events were missed, then
    runs idempotent `adopt_existing_windows` to recapture stray top-levels.
  - `action_recover` on `SIGHUP` (`tile.asm:8376`): calls `UngrabKeyboard` +
    `UngrabPointer` (instantly un-wedging stuck grabs from crashed modals) and
    reaps orphaned windows whose `_NET_WM_PID` no longer exists in `/proc`.

**PapyrWM today:** `adoptExistingWindows()` in [main.go](../internal/wm/main.go)
only adopts `MapStateViewable` windows and places them all onto `ActiveWS`,
ignoring `_NET_WM_DESKTOP` and `_NET_CURRENT_DESKTOP`. [wm_lifecycle.go](../internal/wm/wm_lifecycle.go)
supports `Quit` (closes all windows) and `reload` (config only), but no
in-place `restart`, `gather`, or `SIGHUP` ungrab recovery.

**Transferable action:**
- Update `adoptExistingWindows()` to respect existing `_NET_CURRENT_DESKTOP` and
  per-window `_NET_WM_DESKTOP` (small, clean win even before full restart).
- Add a `papyrwm-ctl recover` / `SIGHUP` handler that ungrabs stuck
  keyboard/pointer grabs and reconciles `Frames`/`Workspaces` against live X
  windows.
- If in-place `restart` is added later, un-reparent all framed clients back to
  root (`SaveSet` + `ReparentWindow` + `DestroyWindow(frame)`), drop
  `SubstructureRedirectMask`, sync, and `syscall.Exec` with `--no-autostart`.

---

### 8. Visual Rhythm & Bar Craft (Directly Relevant to `workspace_indicator_plan.md`)

**In `tile`** (`tile.asm:14820-15232`, `strip.asm:6178-6350`, `ws0`):
- **Grouped workspace cadence (`[1 2 3] · [4 5 6] · [7 8 9] · [0]`)**: Inserting
  a slightly wider `WS_GROUP_GAP` every 3 workspaces makes up to 10 workspaces
  instantly scannable without reading digits.
- **Three-state + schematic ribbon strip**: Empty workspaces render as outlines,
  populated inactive as dimmed fills, active as full-intensity fill (with an
  optional 1px active outline) — followed by a compact vertical separator and a
  row of small squares showing the windows on the active workspace (active
  window bright, siblings dimmed).
- **Zero-polling external consumers**: `ws0` demonstrates watching
  `xprop -root -spy _NET_ACTIVE_WINDOW` for event-driven updates without polling;
  `tile` publishes `_TILE_BAR_STATE` (populated counts, active window index,
  total count) in a single atomic root property so `strip` needs no socket IPC.

**Relevance to PapyrWM:** [workspace_indicator_plan.md](workspace_indicator_plan.md)
is currently `planned`. Adopting `tile`'s 3-cell visual grouping (when
`wsCount > 5`) and adding an optional compact **ribbon pips** segment next to
the workspace cells (showing window positions along the active ribbon, with the
focused window highlighted) would give PapyrWM both a workspace indicator and a
miniature schematic ribbon map in one tiny, theme-native overlay!

---

## Tier 3 — Subtle X11 & Testing Engineering Lessons

These are smaller protocol and harness nuggets from `tile.asm` and `test/run.sh`
worth keeping in mind alongside [lessons.md](lessons.md):

1. **MRU Focus Return on Window Close (`ws_prev_xid`, `tile.asm:7725-7747`, `v0.1.88`)**:
   Remembering the previously focused window per workspace so closing a
   short-lived popup/launcher/tool returns focus to the window the user was
   actually on instead of an arbitrary neighbor. Worth evaluating as an option
   for ribbon closes when a transient/spawned window closes.
2. **Deferred Workspace Switch (`_TILE_OPEN_ON`, `tile.asm:2893-2909`, `3301-3315`, `3410-3417`, `v0.1.83`)**:
   Instead of switching to workspace `N` immediately when launching an app (which
   flashes empty desktop background until the app maps), record `(pid, targetWS)`
   and switch workspaces only when that client's `MapRequest` arrives. Could
   become an optional `papyrwm-ctl open-on <ws> <cmd>` helper later.
3. **Flicker-Break Ring for Geometry-Fighting Clients (`recent_unmap_*`, `tile.asm:2991-3031`, `7575-7686`)**:
   Detects clients that unmap and immediately re-request mapping within 1.5 s
   because they reject WM-imposed dimensions, routing the repeat map to
   floating — while purging entries on `DestroyNotify` (preventing XID-reuse
   false positives) and bypassing the check within 500 ms of a user spawn.
4. **D-Bus Isolation in Integration Tests (`test/run.sh:10-12, 26-27`)**:
   Unsetting `DBUS_SESSION_BUS_ADDRESS` alone is **not** enough to isolate tests
   from the host desktop bus — libraries fall back to `$XDG_RUNTIME_DIR/bus`.
   Setting both `XDG_RUNTIME_DIR=<tmp>` and
   `DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent` ensures tests never leak
   notifications or DBus traffic to the host session.
5. **Pre-Baked A8 Glyph Atlas vs. Runtime TrueType (`gen_strip_glyphs.py`, `strip.asm:2543-3040`)**:
   `tile`/`strip` rasterize Terminus at build time into an embedded A8 bitmap
   atlas uploaded via X RENDER (`AddGlyphs`), achieving zero runtime font
   dependencies. PapyrWM's pure-Go runtime rasterizer in
   [text.go](../internal/wm/text.go) (`golang.org/x/image` + `PutImage`
   text-band upload) is strictly more flexible (arbitrary user fonts/sizes via
   `config.json`, no X RENDER requirement), so PapyrWM should **keep** its
   current text architecture — though caching rendered title pixmaps or glyph
   masks remains a clean future optimization if profiling ever warrants it.

---

## What Not to Borrow (Out of Scope for PapyrWM)

| `tile` concept | Why PapyrWM should skip it |
|---|---|
| Pure assembly / raw X11 wire framing (`read_reply_or_queue`, manual reply tail draining) | `jezek/xgb` already multiplexes replies, events, and sequence numbers safely in pure Go (`CGO_ENABLED=0`). |
| Strict tiling modes (`TABBED`, `SPLIT_H`, `SPLIT_V`, `MASTER`) & frameless windows | PapyrWM's core identity is the 1D horizontal scrollable ribbon with retro reparenting frames ([frame-decorations.md](frame-decorations.md)). |
| Bundled status bar (`strip`), XEMBED system tray, `/proc` hardware monitors | Outside PapyrWM's minimalist WM scope; better served by EWMH/IPC interop with external bars + [workspace_indicator_plan.md](workspace_indicator_plan.md). |
| Multi-monitor Xinerama/RandR pinning & workspace mirroring | PapyrWM is single-monitor by design. Worth revisiting `tile`'s `pin workspace N to output` + fallback pattern only if multi-monitor support is ever prioritized. |
| Raw `signalfd4` inside a hand-rolled `poll()` loop | Go's `os/signal` goroutine forwarding a `ClientMessage` to `xevent.Main()` already preserves PapyrWM's single-event-loop invariant cleanly. |

---

## Suggested Prioritized Backlog

If picking items to implement next (ordered by value-to-effort ratio):

1. **Quick wins (1–2 small PRs):**
   - EWMH pager `ClientMessage`s (`_NET_CURRENT_DESKTOP`, `_NET_ACTIVE_WINDOW`) + map-before-unmap `SwitchWorkspace` + `_NET_WM_DESKTOP`-aware `adoptExistingWindows`.
   - Smart workspace cycling (`next-populated` / `prev-populated`) + interactive back-and-forth toggle.
2. **Real-world X11 desktop compatibility:**
   - Three-pass floating/transient classification (`WM_TRANSIENT_FOR`, `_NET_WM_WINDOW_TYPE`, fixed-size `WM_NORMAL_HINTS`), tiny-helper filter, workspace-following dialogs, and focus-safe popup menus.
3. **Signature PaperWM UX upgrades:**
   - Cold-until-opened **Window Switcher / Overview** + **Live Searchable Key Reference** built on `theme_picker.go`'s overlay machinery.
   - `exec-here` (spawn terminal in focused window's shell CWD) and declarative `WM_CLASS` window rules (`assign` / `float` / `width_ratio`).
   - Fold grouped workspace cadence + active-ribbon pips into [workspace_indicator_plan.md](workspace_indicator_plan.md).

## Related Pages

- [functional_core_plan.md](functional_core_plan.md) — Functional Core / Imperative Shell and multi-workspace architecture.
- [workspace_indicator_plan.md](workspace_indicator_plan.md) — Planned minimalist workspace indicator overlay that can borrow `tile`'s visual cadence.
- [keyboard-mappings.md](keyboard-mappings.md) — Current key/mouse bindings and candidate home for smart cycling, overview, and `exec-here`.
- [ipc_plan.md](ipc_plan.md) — Unix-socket IPC and `papyrwm-ctl` commands.
- [frame-decorations.md](frame-decorations.md) — Reparenting frames and core/TrueType text rendering.
- [lessons.md](lessons.md) — Historical X11 bugs and guardrails in PapyrWM.
- [wontdo.md](wontdo.md) — Why PapyrWM stays on X11.
