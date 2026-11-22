---
status: current
description: "Audit 006: codebase-wide review of logic gaps, security bugs, performance bottlenecks, and documentation drift at main (dee36f2)."
created: 2026-11-22
updated: 2026-11-22
tags: [audit, security, performance, logic, docs]
references: ["source:internal/wm/ipc.go", "source:internal/wm/session.go", "source:internal/wm/floating.go", "source:internal/wm/theme_picker.go", "source:internal/wm/wm_lifecycle.go", "source:internal/wm/workspace_ops.go", "source:internal/wm/layout.go", "source:internal/wm/config.go", "source:internal/wm/config_reload.go", "source:internal/wm/frame.go", "source:internal/wm/text.go", "source:internal/wm/wm_animation.go", "source:papyrwm-ctl", "source:README.md", "source:CHANGELOG.md", "source:Makefile", "source:Dockerfile"]
---
# Audit 006: Logic, Security, Performance & Documentation Drift

**Audited revision:** `main` @ `dee36f2c6dff17158873bc0b541e16f05f499e40` (post PR #15)  
**Scope:** All production Go packages (`cmd/papyrwm`, `cmd/papyr-mock`, `internal/wm`, `anim`, `theme`), shell scripts (`papyrwm-ctl`, `docker/*.sh`, `.githooks/pre-push`), `Dockerfile`, `Makefile`, `README.md`, `CHANGELOG.md`, and `wiki/`.  
**Status:** Findings recorded; no runtime code changed in this audit branch.

---

## Executive Summary

PapyrWM's core architecture (single X11 event-loop thread, pure `Workspace` core, zero CGo, `make ci-local` harness) is in strong shape, with zero `golangci-lint` issues and zero reachable `govulncheck` vulnerabilities. However, a line-by-line review uncovered **23 concrete findings** across four categories:

| Category | High | Medium | Low | Total |
|---|---:|---:|---:|---:|
| **Security** | 1 | 3 | 1 | 5 |
| **Logic & Correctness** | 3 | 5 | 1 | 9 |
| **Performance** | 0 | 3 | 2 | 5 |
| **Documentation Drift** | 1 | 3 | 0 | 4 |
| **Total** | **5** | **14** | **4** | **23** |

---

## 1. Security Findings

### S1 [HIGH] Unbounded IPC goroutines, missing deadlines & unclosed client connections
- **Where:** [ipc.go](../internal/wm/ipc.go) (`acceptLoop`, `handleConn`, `Stop`)
- **Issue:** `acceptLoop()` spawns an unbounded `go s.handleConn(conn)` per accepted client with no connection limit, no read/write deadlines, and no `sync.WaitGroup`. Each handler allocates a 64 KiB `bufio.Scanner` buffer (growable to 1 MiB) and blocks indefinitely on an idle peer. `Stop()` closes the listener but never closes active connections, so open clients leak goroutines until EOF or process exit.
- **Recommended fix:** Cap concurrent IPC connections (e.g. semaphore of 16), apply per-command read/write deadlines (e.g. 5 s), track active connections in a set closed by `Stop()`, and wait cleanly with a bounded timeout.

### S2 [MEDIUM] Unsanitized `DISPLAY` in IPC socket path construction
- **Where:** [ipc.go](../internal/wm/ipc.go) (`ipcSocketPath`, `StartIPC`), [papyrwm-ctl](../papyrwm-ctl)
- **Issue:** `strings.TrimPrefix(os.Getenv("DISPLAY"), ":")` + `strings.Cut(d, ".")` preserves `/` and `..` (e.g., `DISPLAY=:../target` or `DISPLAY=host:0`). `StartIPC` then calls `os.Remove(socketPath)` unconditionally when `net.Dial` fails — allowing path traversal outside `XDG_RUNTIME_DIR` to unlink an arbitrary user-writable file. `papyrwm-ctl` has the same unsanitized `DISP_NUM` derivation.
- **Recommended fix:** Extract the display number after the last `:` (before `.`), sanitize strictly to `[A-Za-z0-9_-]` (falling back to `"0"`), and verify `os.Lstat(socketPath)` is a `fs.ModeSocket` before unlinking stale sockets.

### S3 [MEDIUM] Brief socket-permission window (`net.Listen` → `os.Chmod`)
- **Where:** [ipc.go](../internal/wm/ipc.go) (`StartIPC`)
- **Issue:** `net.Listen("unix", socketPath)` creates the socket with the process umask before `os.Chmod(socketPath, 0600)` tightens it. If `XDG_RUNTIME_DIR` points to a shared directory (or custom test dir), there is a brief TOCTOU window where another local user could connect.
- **Recommended fix:** Create sockets inside a `0700`-owned subdirectory (or verify directory mode `0700` / bind in a private runtime dir) alongside `Chmod(0600)`.

### S4 [MEDIUM] Lossy `resolveExec()` quoting vs. `splitCommandLine()` parsing
- **Where:** [session.go](../internal/wm/session.go) (`resolveExec`), [wm_spawn.go](../internal/wm/wm_spawn.go) (`splitCommandLine`)
- **Issue:** `resolveExec()` quotes an argv element only when `strings.ContainsAny(p, " \t")` and uses `strconv.Quote(p)`. Two failure modes follow:
  1. An argument containing `'`, `"`, or `\` *without* whitespace (e.g. `--title=it's` or `foo"bar`) is left unquoted and fails `splitCommandLine` with `unterminated escape/quote` on session restore.
  2. `strconv.Quote` emits Go escape sequences (`\u00e9`, `\a`, `\x..`) that `splitCommandLine` does not interpret (turning `\u` into literal `u`), corrupting restored arguments.
- **Recommended fix:** Persist `Args []string` alongside `Exec` in v2 `session.json` (backwards-compatible with existing `Exec` strings) or replace `strconv.Quote` with an exact encoder paired with `splitCommandLine`.

### S5 [LOW] Non-atomic initial `config.json` creation
- **Where:** [config.go](../internal/wm/config.go) (`loadConfig`)
- **Issue:** Missing `config.json` is written via `os.WriteFile(cfgPath, defaultData, 0600)` instead of `writeFileAtomic`, risking partial writes on crash and following symlinks differently from `saveThemeSelection` and `SaveSession`.
- **Recommended fix:** Reuse `writeFileAtomic(cfgPath, defaultData, 0600)` (single source of truth).

---

## 2. Logic Gaps & Correctness Bugs

### L1 [HIGH] `Quit()` frees decoration resources *before* `setFullscreen(..., false)` triggers `Relayout()`
- **Where:** [wm_lifecycle.go](../internal/wm/wm_lifecycle.go) (`Quit`)
- **Issue:** `Quit()` calls `wm.releaseDecorationResources()` (freeing `wm.titleFont`, `wm.stipplePixmap`, and clearing `wm.dialogs`) **before** looping over workspaces to call `wm.setFullscreen(ws.FullscreenWin, false)`. Because `setFullscreen` invokes `wm.Relayout()` → `redrawFrame()`, visible frames repaint during the 2-second quit grace period with `wm.titleFont == nil` and `wm.stipplePixmap == 0` (blank captions / missing checkerboard). Also, `ClearSession()` closes `wm.allWindows()` but never closes or clears open floating dialogs in `wm.dialogs`.
- **Recommended fix:** In `Quit()`, clear fullscreen and save session *before* calling `releaseDecorationResources()` (or suppress redraws when `wm.quitting` is true), and close/clear open dialogs in `ClearSession()`.

### L2 [HIGH] Theme picker close steals focus from an active floating modal dialog
- **Where:** [theme_picker.go](../internal/wm/theme_picker.go) (`closeThemePicker`), [floating.go](../internal/wm/floating.go) (`manageDialog`)
- **Issue:** If the user opens the theme picker (`Mod4-t`) while a floating dialog is focused, closing the picker (`closeThemePicker(true)`) unconditionally hands keyboard focus to `wm.Windows[wm.FocusIdx]` (the managed ribbon window behind the modal) instead of `wm.focusedDialog` — leaving a GTK modal dialog on screen while its parent ignores input. The same occurs if a dialog maps while the theme picker is open.
- **Recommended fix:** In `closeThemePicker(true)`, check whether `wm.focusedDialog` is still tracked and mapped on `wm.ActiveWS` and restore focus to it first, falling back to `wm.Windows[wm.FocusIdx]`.

### L3 [HIGH] Unvalidated negative `gap` / `border_width` and startup-vs-reload `animation_duration_ms` mismatch
- **Where:** [config.go](../internal/wm/config.go) (`parseConfig`), [config_reload.go](../internal/wm/config_reload.go) (`prepareConfig`), [layout.go](../internal/wm/layout.go) (`applyPlacements`)
- **Issue:**
  1. Neither `parseConfig()` nor `prepareConfig()` validates `Gap` or `BorderWidth`. A negative `BorderWidth` (e.g. `-1`) casts via `uint32(bw)` to `4294967295` in `ConfigureWindow(ConfigWindowBorderWidth)` for unframed fallback windows, and negative `Gap` causes overlapping frames and invalid margin math.
  2. `parseConfig()` silently clamps out-of-range `AnimationDurationMs` to `[0, 5000]`, whereas `prepareConfig()` rejects it with an error — so a config accepted at startup can fail `reload`.
- **Recommended fix:** Validate `Gap` (e.g. `[0, 256]`) and `BorderWidth` (e.g. `[0, 64]`) in one shared `validateConfig(cfg)` helper used by both `parseConfig()` and `prepareConfig()`, and unify `AnimationDurationMs` validation.

### L4 [MEDIUM] `LoadSession()` violates `Workspace.FocusIdx` invariant before restored windows arrive
- **Where:** [session.go](../internal/wm/session.go) (`LoadSession`)
- **Issue:** `LoadSession()` sets `wm.FocusIdx = fIdx` on an empty workspace (`len(wm.Windows) == 0`) immediately after spawning apps. Until the first window maps, `FocusIdx` is out of bounds, breaking the `Workspace` invariant (`FocusIdx == 0` when empty) and causing `list-windows` / `ScrollLeft` / `Relayout` to observe a bogus `focused_idx`. Since `manageWindow()` already applies `wm.restoreFocusByWS[targetWSIdx]` once all pending windows for that workspace map, lines 259–261 are redundant and buggy.
- **Recommended fix:** Remove the premature `wm.FocusIdx = fIdx` write in `LoadSession()` (only set it if `len(wm.Windows) > 0`, clamped to `[0, len-1]`).

### L5 [MEDIUM] Switching to an empty workspace never moves X11 input focus off the unmapped previous window
- **Where:** [workspace_ops.go](../internal/wm/workspace_ops.go) (`SwitchWorkspace`), [layout.go](../internal/wm/layout.go) (`applyState`)
- **Issue:** When switching from a populated workspace to an empty workspace, `applyState()` sets `_NET_ACTIVE_WINDOW = 0` and clears `wm.lastFocusedWindow = 0`, but never calls `SetInputFocus` on `RootWin()` (when no dialog is mapped). Also, when a floating dialog *is* focused on an otherwise empty workspace, `applyState()` still writes `_NET_ACTIVE_WINDOW = 0`.
- **Recommended fix:** When `len(ws.Windows) == 0` and `wm.focusedDialog == 0` (and `wm.picker == nil`), call `SetInputFocus(InputFocusPointerRoot, RootWin())`; when `wm.focusedDialog != 0`, publish `wm.focusedDialog` in `_NET_ACTIVE_WINDOW`.

### L6 [MEDIUM] RandR screen resize does not re-center open floating dialogs
- **Where:** [main.go](../internal/wm/main.go) (`connectRootEvents` `ConfigureNotifyFun`), [floating.go](../internal/wm/floating.go)
- **Issue:** When screen resolution changes, `wm.Relayout()` updates ribbon frames, but tracked floating dialogs in `wm.dialogs` keep their old coordinates and can sit off-screen after shrinking the display.
- **Recommended fix:** Re-center tracked dialogs on the active workspace via `centerDialogRect(wm.ScreenWidth, wm.ScreenHeight, ...)` inside the root `ConfigureNotify` handler.

### L7 [MEDIUM] Adopted already-mapped dialog targeting an inactive workspace stays mapped
- **Where:** [floating.go](../internal/wm/floating.go) (`manageDialog`)
- **Issue:** In `manageDialog()`, when `canShow == false` (e.g., adopting an already-mapped dialog whose parent belongs to an inactive workspace or is blocked by fullscreen), `existing.Mapped` is set to `false` without unmapping the X11 window.
- **Recommended fix:** If `!canShow && attrs != nil && attrs.MapState != xproto.MapStateUnmapped`, increment `wm.suppressUnmap[winID]` and call `xproto.UnmapWindow`.

### L8 [MEDIUM] `setClientMapped()` misses `xDead` / `X == nil` guard & `resizeFrameFullscreen()` skips diffing
- **Where:** [frame.go](../internal/wm/frame.go) (`setClientMapped`, `resizeFrameFullscreen`)
- **Issue:**
  1. `setClientMapped()` touches `wm.X.Conn()` without checking `wm.xDead.Load() || wm.X == nil` (unlike `setFrameMapped()` right above it).
  2. `resizeFrameFullscreen()` unconditionally sends `MoveResize` + `setFrameExtents` + `sendFrameConfigure` on every `applyPlacements()` call while fullscreen, even when geometry and zero extents are unchanged.
- **Recommended fix:** Add the `wm.xDead.Load() || wm.X == nil` guard to `setClientMapped()` and diff `(X, Y, W, H, extents)` in `resizeFrameFullscreen()`.

### L9 [LOW] `uint16` underflow in `papyr` `redrawFrame()` when `fh < 16` + unchecked GC allocation in `initStipple()`
- **Where:** [frame.go](../internal/wm/frame.go) (`redrawFrame`, `initStipple`)
- **Issue:** `stripH := uint16(fh - buttonSize*2)` underflows to `65535` if `fh < 16` (degenerate tiny viewport). `initStipple()` ignores the error from `xproto.NewGcontextId`.
- **Recommended fix:** Clamp `stripH := uint16(max(0, fh-buttonSize*2))` and handle `NewGcontextId` error cleanly.

---

## 3. Performance Findings

### P1 [MEDIUM] Synchronous `GetWindowAttributes` round-trip on every theme picker `Expose`
- **Where:** [theme_picker.go](../internal/wm/theme_picker.go) (`openThemePicker` `ExposeFun`)
- **Issue:** Every `Expose` event on the theme picker blocks `xevent.Main()` on a synchronous `GetWindowAttributes(...).Reply()` round-trip, even though `DestroyNotifyFun` is already connected on `p.window` and async X errors are safely absorbed by `ErrorHandlerSet`.
- **Recommended fix:** Remove the synchronous probe on normal `Expose` (relying on `DestroyNotifyFun` and `wm.picker == p`), keeping teardown checks strictly event-driven.

### P2 [MEDIUM] Uncached TrueType rasterization & `PutImage` upload on picker navigation and frame `Expose`
- **Where:** [text.go](../internal/wm/text.go) (`drawText`), [theme_picker.go](../internal/wm/theme_picker.go) (`drawThemePicker`)
- **Issue:** Every `Up`/`Down` keypress in the theme picker redraws all `rows + 3` lines, allocating a new `image.RGBA`, rasterizing every rune, and encoding + uploading ZPixmap bytes for every row (including unchanged rows). On TrueType `Expose` repaints, frame captions re-rasterize from scratch.
- **Recommended fix:** When TrueType is enabled, either redraw only the two changed rows on picker movement (previous + new selection) when scroll offset is unchanged, or keep a small per-frame/per-row rendered label cache invalidated on `(text, width, fg, bg, fontSpec)`.

### P3 [MEDIUM] Unframed fallback windows emit redundant `ConfigureWindow` / `ChangeWindowAttributes` on every pan frame
- **Where:** [layout.go](../internal/wm/layout.go) (`applyPlacements`)
- **Issue:** Unframed fallback windows lack cached geometry/border state and call `MoveResize`, `ConfigureWindow(BorderWidth)`, and `ChangeWindowAttributes(BorderPixel)` on every 16 ms animation tick.
- **Recommended fix:** Skip border/pixel updates when `redraw == false` (animation ticks), or keep a small cached placement map for unframed windows.

### P4 [LOW] `applyState()` unconditionally rewrites `_NET_CLIENT_LIST` and `_NET_ACTIVE_WINDOW` on every `Relayout()`
- **Where:** [layout.go](../internal/wm/layout.go) (`applyState`)
- **Issue:** Even when neither the window list nor the active window changed (e.g. width cycling or theme reload), `applyState()` allocates `wm.allWindows()` and emits two root `ChangeProperty` requests, waking up any EWMH bar/pager subscribed to root `PropertyChangeMask`.
- **Recommended fix:** Cache last published client-list slice and active window ID on `PapyrWM` and emit `ChangeProperty` only on diff.

### P5 [LOW] `animateTo()` supersedes prior animation via generation counter without immediately calling `tw.Stop()`
- **Where:** [wm_animation.go](../internal/wm/wm_animation.go) (`animateTo`, `invalidateAnimation`)
- **Issue:** Rapid `Mod4+l` / `Mod4+h` repeats spawn a new `anim.Tween` goroutine+ticker per press while leaving previous tweens alive until their next 16 ms tick sees `wm.animGen != gen`.
- **Recommended fix:** Store `activeTween *anim.Tween` under `wm.animMu` and call `activeTween.Stop()` inside `invalidateAnimation()` / at the start of `animateTo()`.

---

## 4. Documentation Drift

### D1 [HIGH] Broken link in `README.md` (`wiki/retro-ui-plan.md` → 404)
- **Where:** [README.md](../README.md) (line 254)
- **Issue:** Links to `wiki/retro-ui-plan.md` (labeled "implementation report"), which was pruned during the 2026-11-20 wiki cleanup.
- **Recommended fix:** Keep only the valid links to [frame-decorations.md](frame-decorations.md) and [colors.md](colors.md) (or point to [tile-ideas.md](tile-ideas.md) / remove the dead link).

### D2 [MEDIUM] `README.md` omits shipped workspace IPC commands, v2 multi-workspace sessions, floating dialogs & local CI harness
- **Where:** [README.md](../README.md) (Features, Session persistence, IPC Control, Development sections)
- **Issue:**
  - `IPC Control (papyrwm-ctl)` omits `workspace <N>` and `move-to-workspace <N>`.
  - `Session persistence` still says *"save the current workspace"* instead of all workspaces (v2 schema).
  - `Features` omits 3-pass floating/dialog/popup handling (PR #15).
  - `Development` omits `make check`, `make ci-local`, `make lint-local`, `make install-hooks`, and `make test-integration-race`.

### D3 [MEDIUM] `CHANGELOG.md` missing PR #15 additions
- **Where:** [CHANGELOG.md](../CHANGELOG.md) (`## Unreleased`)
- **Issue:** Missing entries for 3-pass floating/transient classification & workspace-following dialogs (`internal/wm/floating.go`), floating dialog screenshot matrix tests + JSON `dialogs` sidecars, and the local CI parity harness (`make ci-local`, `.githooks/pre-push`, PR `concurrency` cancellation).

### D4 [MEDIUM] Minor drift in `wiki/` pages, `Makefile`, and `Dockerfile`
- **[frame-decorations.md](frame-decorations.md):** Line 167 still says *"Temporary drawing GCs match each frame's depth"* instead of noting cached per-frame `Frame.gc` (with temporary fallback).
- **[margins.md](margins.md):** Sidecar schema section omits the new `dialogs` field added in PR #15.
- **[dependencies.md](dependencies.md) & [Makefile](../Makefile):** Both still mention `xdotool` as an integration-test dependency (`Makefile:139`, `dependencies.md:56, 187`), though zero tests invoke `xdotool`.
- **[ipc_plan.md](ipc_plan.md):** Embedded Go code sketch (`Args json.RawMessage`, `handleIPCCommand(req.Command, req.Args)`, `ipc.Stop(wm.ipcPath)`) predates the implemented `ipc.go` (`Arg int`, `StartIPC` dial check, `s.Stop()`).
- **[Dockerfile](../Dockerfile):** Stage `test` default `CMD` (line 34) omits `-race`, diverging from `make docker-test` (`Makefile:231`) and CI.

---

## Suggested Remediation Order

1. **Fix PR #1 (Correctness & Security — High impact, small diff):**
   - **S1–S4** (IPC deadlines/cap/connection cleanup, `DISPLAY` sanitization + `ModeSocket` check, lossless session `Args` / quoting).
   - **L1–L5** (`Quit` teardown order + `ClearSession` dialog cleanup, theme-picker focus restoration to `focusedDialog`, shared `Gap`/`BorderWidth`/`AnimationDurationMs` validation, `LoadSession` `FocusIdx` fix, empty-workspace `SetInputFocus`).
2. **Fix PR #2 (Dialog/Frame Polish & Performance):**
   - **L6–L9** (RandR dialog re-centering, adopted inactive-dialog unmap, `setClientMapped` `xDead` guard + `resizeFrameFullscreen` diffing, `papyr` `stripH` underflow guard).
   - **P1–P5** (remove synchronous picker `Expose` probe, picker partial-row redraw / unframed pan diff / EWMH root property diff / immediate `activeTween.Stop()`).
3. **Docs Sync (can bundle with PR #1 or standalone):**
   - **D1–D4** (fix broken `README.md` link, sync `README.md`, `CHANGELOG.md`, `wiki/frame-decorations.md`, `wiki/margins.md`, `wiki/dependencies.md`, `wiki/ipc_plan.md`, `Makefile`, `Dockerfile`).

## Related Pages

- [audit005.md](audit005.md) — Previous Go & X11 optimization audit (implemented).
- [tile-ideas.md](tile-ideas.md) — `isene/tile` inspection and implemented #1 floating/dialog design.
- [tile_inspired_roadmap.md](tile_inspired_roadmap.md) — Phased roadmap for remaining `tile`-inspired features.
- [lessons.md](lessons.md) — Historical bugs and root causes.
