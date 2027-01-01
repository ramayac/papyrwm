---
status: planned
description: "Phased implementation and test roadmap for the remaining transferable features inspected from isene/tile."
created: 2026-11-22
updated: 2026-11-22
tags: [roadmap, plan, workspaces, overlays, multimonitor, compositing]
references: ["external:https://github.com/isene/tile", "source:internal/wm/floating.go", "source:internal/wm/main.go", "source:internal/wm/workspace.go", "source:internal/wm/workspace_ops.go", "source:internal/wm/theme_picker.go", "source:internal/wm/wm_spawn.go", "source:internal/wm/wm_lifecycle.go", "source:internal/wm/config.go", "source:internal/wm/config_reload.go", "source:internal/wm/ipc.go", "source:papyrwm-ctl"]
---
# `isene/tile`-Inspired Feature Roadmap

## Summary

Following the source-backed inspection in [tile-ideas.md](tile-ideas.md),
**Phase T0** (three-pass floating/transient classification, tiny group-leader
filter, workspace-following dialogs, and focus-safe popup menus) is now
implemented in [floating.go](../internal/wm/floating.go).

This document plans the remaining high-value concepts across five cleanly
scoped, independently shippable phases (**T1–T5**), preserving every PapyrWM
invariant:

- **Single X11 event-loop thread** (`xevent.Main()`), **0 CGo**, **≤ 3 direct Go modules**.
- **Functional Core / Imperative Shell**: pure state/geometry/matching helpers
  with unit + fuzz tests; thin X11 hooks verified under Xvfb with `-race`.
- **Zero hardcoded colours**: all UI overlays read `wm.decorationTheme().Palette`
  and draw text through `drawText` (both core `fixed` and opt-in TrueType).

```mermaid
flowchart LR
    T0["T0: Floating/Transient & Dialogs\n(Implemented)"] --> T1["T1: EWMH Pager, Smart Cycling\n& Flicker-Free Switch"]
    T1 --> T2["T2: Cold Overlays\n(Window Overview & Live Keys)"]
    T2 --> T3["T3: Developer Ergonomics\n(exec-here, WM_CLASS Rules, Stash)"]
    T3 --> T4["T4: Resilience, Indicator Rhythm\n& Compositor Polish"]
    T4 -.-> T5["T5 (Optional): Multi-Monitor\nPer-Output Ribbons (RandR 1.5)"]
```

---

## Phase T1 — EWMH Pager Interop, Map-Before-Unmap Switch, Smart Cycling & Adoption

**Goal:** Smallest diff (~120 LOC), highest polish + third-party ecosystem compatibility.

### Scope
1. **EWMH Pager `ClientMessage`s ([main.go](../internal/wm/main.go)):**
   - Extend the single `ClientMessageFun` dispatcher in `connectRootEvents()` with:
     - `_NET_CURRENT_DESKTOP`: switch to `Data32[0]` (0-based, bounds-checked).
       **No-op** if already on that workspace (never triggers interactive back-and-forth).
     - `_NET_ACTIVE_WINDOW`: look up `e.Window` via `findWorkspaceOf(e.Window)`;
       switch to its workspace if inactive and call `focusAndAnimate(idx)` (exiting
       fullscreen if needed).
   - Unlocks `wmctrl -s`, `wmctrl -ia`, `rofi -show window`, external bars, and
     notification click-to-focus.
2. **Map-Before-Unmap Workspace Switch ([workspace_ops.go](../internal/wm/workspace_ops.go)):**
   - In `SwitchWorkspace(targetIdx)`, compute and map/layout the destination
     workspace's frames *before* calling `hideWorkspaceDialogs(oldWSIdx)` and
     `unmapWorkspace(oldWS)` so the destination covers the screen prior to
     removal, eliminating the 1-frame desktop-background flash.
3. **Smart Workspace Cycling & Interactive Back-and-Forth ([workspace_ops.go](../internal/wm/workspace_ops.go), [config.go](../internal/wm/config.go), [ipc.go](../internal/wm/ipc.go)):**
   - Track `PrevWS int` (`-1` initially) updated on every successful workspace switch.
   - Pure helpers on workspace slice:
     - `nextPopulatedWorkspace(workspaces, active int) int`
     - `prevPopulatedWorkspace(workspaces, active int) int`
   - Optional keybindings (`workspace_next_populated`, `workspace_prev_populated`,
     `workspace_back_and_forth`) + IPC commands in `ipc.go` and
     [papyrwm-ctl](../papyrwm-ctl).
   - Interactive `Mod4+1..0` pressing the already-active workspace optionally
     toggles to `PrevWS` (controlled by `workspace_back_and_forth: bool`, default
     `true` for keybinds only, never for EWMH/IPC).
4. **✅ EWMH-Aware `adoptExistingWindows` ([main.go](../internal/wm/main.go)) — Implemented:**
   - Reads root `_NET_CURRENT_DESKTOP` at startup (`restoreCurrentDesktopFromRoot()`, clamped to `len(wm.Workspaces)`)
     and per-window `_NET_WM_DESKTOP` (plus `WM_STATE=NormalState` for inactive workspaces) when adopting existing windows across restarts.

### Tests
- **Unit (`workspace_test.go`):** `nextPopulatedWorkspace` / `prevPopulatedWorkspace`
  wraparound, all-empty, single-populated, and `PrevWS` back-and-forth invariants
  (plus fuzz coverage in `FuzzWorkspaceStateMachine`).
- **Xvfb Integration (`workspace_integration_test.go`):**
  - `_NET_CURRENT_DESKTOP` ClientMessage switches workspaces and stays put when
    targeting the active workspace.
  - `_NET_ACTIVE_WINDOW` ClientMessage jumps across workspaces and focuses target.
  - `adoptExistingWindows` respects existing `_NET_WM_DESKTOP` & `_NET_CURRENT_DESKTOP`.

---

## Phase T2 — Cold-Until-Opened Keyboard Overlays: Window Overview & Live Key Reference

**Goal:** Solve PaperWM's off-screen window discovery problem and provide a
self-documenting live keybinding sheet by reusing [theme_picker.go](../internal/wm/theme_picker.go)'s
battle-tested overlay infrastructure.

### Scope
1. **Shared Overlay Window Primitive (refactor from `theme_picker.go`):**
   - Extract the common override-redirect creation (`RootDepth`/`RootVisual`),
     active `GrabKeyboard` / focus restoration, `Expose` / `KeyPress` handling,
     separate `*titleFont` lifecycle (`prepareConfig`/`commitConfig`), and
     `WM_CLASS="papyrwm"` tagging so `theme_picker`, `overview`, and `keyref`
     share one clean foundation (never overlapping; opening one closes any other).
2. **Cross-Workspace Window Overview ("HyperList"):**
   - Bound to `keys.window_overview` (default `"Mod4-o"`) and `papyrwm-ctl overview`.
   - **Cold until opened:** zero background state, zero X11 property round-trips
     (reads `wm.Workspaces` and cached `Frame.Title` directly!).
   - Pure model (`buildOverviewRows(workspaces, activeWS, titles)`): emits
     non-empty `WS N` headers and indented window rows (`[focused]` indicator +
     truncated title), starting selection on the currently focused window.
   - Keys: `Up`/`Down`/`j`/`k` (wrap), `Home`/`End`, `PageUp`/`PageDown`,
     type-to-filter substring search, `Enter` (switches to workspace / focuses
     exact window & animates camera), `Escape` closes.
3. **Live Searchable Key Reference (`keys`):**
   - Bound to `keys.key_reference` (default `"Mod4-Shift-slash"`, i.e., `Mod4+?`)
     and `papyrwm-ctl key-reference`.
   - Generated live on open from `wm.Cfg.Keys`, `wm.Cfg.Mouse`, workspace range
     `1..wm.Cfg.Workspaces`, and frame button actions — rebound keys are always
     accurate.
   - Multi-column pure layout keeping logical sections intact in a column when
     they fit; live case-insensitive type-to-filter dimming non-matching rows;
     `Tab` toggles human description vs. config key/IPC action name; `Escape`
     closes.

### Tests
- **Unit (`overlay_test.go`):** Pure row builder, scroll clamping, substring
  filtering, column packing, and key-table generation from custom `Config`.
- **Xvfb Visual Integration (`overlay_integration_test.go`):**
  - Core `fixed` and TrueType (`-truetype-off` / `-truetype-on`) renders via
    `assertTextBackend` and `writeArtifactPNG` + JSON sidecars.
  - Keyboard navigation (`Down`, `Return`) jumps across workspaces to the chosen
    window; `Escape` restores previous focus and leaves all `Mod4` bindings intact.
  - Live theme/font reload while closed/open preserves `assertCleanWMState`.

---

## Phase T3 — Developer Ergonomics: `exec-here`, Declarative `WM_CLASS` Rules & Optional Stash

**Goal:** Eliminate daily friction for terminal-heavy and multi-app workflows
with zero new dependencies.

### Scope
1. **Context-Aware Terminal Spawning (`exec-here`, [wm_spawn.go](../internal/wm/wm_spawn.go)):**
   - Pure Linux `/proc` resolver (`resolveWindowCWD(pid int) string`):
     - Reads `_NET_WM_PID` on the focused managed client.
     - Walks `/proc/<pid>/task/*/children` to find the child shell, parses
       `/proc/<shell>/stat` field 8 (`tpgid`, scanning right-to-left for the
       **last** `)` so `comm` containing parentheses never breaks parsing), and
       reads `os.Readlink("/proc/<tpgid>/cwd")`.
     - Falls back cleanly to normal spawn on any error or non-terminal window.
   - Extend `Executor` with `ExecInDir(dir, name string, args ...string) error`
     (sets `cmd.Dir = dir`).
   - Config key `keys.terminal_here` (default `"Mod4-Shift-Return"`) + IPC
     `terminal-here`.
2. **✅ Declarative `WM_CLASS` Window Rules ([plugin_window_rules.go](../internal/wm/plugin_window_rules.go), [config.go](../internal/wm/config.go), [main.go](../internal/wm/main.go)) — Implemented:**
   - Optional `"rules"` array in `config.json` (with case-insensitive `*`/`?` glob support plus `WM_CLIENT_LEADER`/`_NET_WM_PID` group affinity for pinned apps like Steam):
     ```json
     {
       "rules": [
         { "class": "Google-chrome", "workspace": 1 },
         { "class": "Code", "workspace": 2, "width_ratio": 0.75 },
         { "class": "steam*", "workspace": 3 },
         { "instance": "copyq", "float": true }
       ]
     }
     ```
   - Pure matcher `matchWindowRule` inside the `window_rules` plugin, evaluated in
     `manageWindow` (only when not already routed by session restore or adoption), reusing
     `icccm.WmClassGet`. Validated in `validateConfigWithHost` and hot-reloaded in
     `applyConfig`.
3. **Optional LIFO Window Stash (Scratchpad):**
   - Small LIFO slice `wm.stash []xproto.Window` (max 8) holding hidden windows
     unmapped from any workspace (tracked so `DestroyNotify` cleans up cleanly
     if a stashed app exits).
   - `stash` hides the focused window and pushes it onto `wm.stash`; `unstash`
     pops the most recent window and inserts + focuses it on the currently
     active workspace's ribbon.
   - Distinct from PapyrWM's in-ribbon minimize-to-strip (which keeps the window
     visible as a narrow strip on its home workspace).

### Tests
- **Unit:** `/proc/<pid>/stat` parser (including `comm` with spaces and nested
  parentheses `"(Web Content)"`), rule matching & validation, stash LIFO +
  destroy cleanup invariants.
- **Xvfb Integration:** `WM_CLASS` rule routing onto inactive workspace without
  stealing focus; `float: true` skipping frame creation; `stash`/`unstash`
  round-trip across workspaces.

---

## Phase T4 — Operational Resilience, Indicator Visual Rhythm & Compositor Polish

**Goal:** Production-grade recovery without losing your X session, plus visual
refinements to the planned workspace indicator and `picom` coexistence.

### Scope
1. **Soft Recovery (`SIGHUP` + `papyrwm-ctl recover`):**
   - Route `SIGHUP` via root `ClientMessage` onto `xevent.Main()` (preserving
     single-thread invariant):
     - Issue `UngrabKeyboard(CurrentTime)` + `UngrabPointer(CurrentTime)` to
       instantly un-wedge stuck modal grabs.
     - Sweep `Frames`/`Workspaces` with `GetGeometry` to drop any ghost clients
       whose destroy events were missed.
     - Run idempotent `adoptExistingWindows()` to recapture stray top-levels.
2. **✅ In-Place Restart (`papyrwm-ctl restart` / `Mod4-Shift-r`) — Implemented:**
   - Clean ICCCM handoff in `wm_lifecycle.go` (`Restart()` / `execRestart()`): exits fullscreen, un-reparents all framed
     clients back to root (preserving `_NET_WM_DESKTOP`, `_NET_CURRENT_DESKTOP`, and `WM_STATE=NormalState`), drops
     `SubstructureRedirectMask` and calls `X.Sync()`, resolves
     `strings.TrimSuffix(os.Readlink("/proc/self/exe"), " (deleted)")`, and
     execs with `--no-autostart`.
3. **Workspace Indicator Visual Rhythm (extends [workspace_indicator_plan.md](workspace_indicator_plan.md)):**
   - When `len(wm.Workspaces) > 5`, add a slightly wider group gap after cells 3,
     6, and 9 (`[1 2 3] · [4 5 6] · [7 8 9] · [0]`).
   - Add an optional compact **active-ribbon pips** segment separated by a 2px
     vertical bar showing the active workspace's windows (focused pip bright,
     siblings dimmed) — giving users a glanceable mini-ribbon inside the same
     tiny overlay.
4. **Compositor (`picom`) Coexistence & Test Isolation:**
   - Set `WM_CLASS` (`"papyrwm\x00PapyrWM\x00"`), `_NET_WM_NAME`, and
     `_NET_WM_WINDOW_TYPE` (`_POPUP_MENU` / `_DOCK`) on all WM overlay windows
     so `picom` rules can match/style PapyrWM overlays explicitly.
   - Update Xvfb integration test helpers to isolate D-Bus cleanly
     (`XDG_RUNTIME_DIR=t.TempDir()` + `DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent`)
     if any future test spawns external tools.

### Tests
- **Unit + Xvfb Integration:** `recover` ungrabs a held grab and prunes a
  destroyed ghost client; `assertCleanWMState` + `assertNoGoroutineLeak`;
  overlay EWMH/WM\_CLASS property assertions.

---

## Phase T5 (Optional / Deferred) — Multi-Monitor Per-Output Ribbons via RandR 1.5

**Status:** Deferred until single-monitor Phases T1–T4 are complete. Documented
here because `isene/tile` proved the design is compact and PapyrWM already ships
`github.com/jezek/xgb/randr` inside its existing `jezek/xgb` module (**0 new Go
modules, 0 CGo**).

### Architecture Sketch (Following `tile`'s Pinning Model)
1. **Pure Output Topology Core:**
   - `Output{ID int, Name string, X, Y, W, H int, Primary bool}`
   - `OutputLayout`: maps each workspace `0..N-1` to a pinned output index
     (`PinnedOutput []int`, clamping any out-of-range index to `0` on unplug)
     and tracks `ActiveWSByOutput []int` + `FocusedOutput int`.
   - `Workspace.ComputeLayout` receives an `OutputRect` instead of bare
     `(ScreenWidth, ScreenHeight)` so ribbon coordinates are offset by
     `(out.X, out.Y)`.
   - Frames on a ribbon whose projected bounds fall completely outside their
     owning output's `[out.X, out.X+out.W)` must be unmapped (or clipped) so a
     scrolled window on monitor 0 never bleeds onto monitor 1!
2. **X11 Discovery & Hotplug (`github.com/jezek/xgb/randr`):**
   - `randr.Init(X.Conn())`, `randr.SelectInput(conn, root, randr.NotifyMaskScreenChange)`.
   - Query `randr.GetMonitors(conn, root, true)` (sees DisplayPort MST docks
     that Xinerama misses); fall back to single `(0, 0, ScreenWidth, ScreenHeight)`.
   - On `randr.ScreenChangeNotifyEvent`, re-query monitors, clamp disconnected
     pins back to output `0`, preserve the focused workspace on its output, and
     relayout all visible outputs.
3. **Dialogs & Overlays:**
   - `centerDialogRect` centers inside the active workspace's pinned `Output`
     rectangle (never straddling the bezel between two screens).
   - Theme picker, workspace indicator, and overview appear on `FocusedOutput`.

### Testing Strategy
- Pure Go fuzzing of `OutputLayout` plug/unplug/pin/clamp sequences (verifying
  no workspace is ever stranded and no two outputs simultaneously show the same
  workspace).
- Multi-screen nested testing via `Xephyr +xinerama -screen 1280x720 -screen 1280x720 :1`
  (matching `tile`'s `make xephyr-multi` workflow).

---

## Related Pages

- [tile-ideas.md](tile-ideas.md) — Source-backed `isene/tile` inspection, compositing analysis, and multi-monitor findings.
- [functional_core_plan.md](functional_core_plan.md) — Functional Core / Imperative Shell architecture.
- [workspace_indicator_plan.md](workspace_indicator_plan.md) — Minimalist workspace indicator overlay plan.
- [per_workspace_session_plan.md](per_workspace_session_plan.md) — Implemented v2 session save/restore.
- [keyboard-mappings.md](keyboard-mappings.md) — Keyboard and mouse binding reference.
- [ipc_plan.md](ipc_plan.md) — IPC socket and `papyrwm-ctl` commands.
