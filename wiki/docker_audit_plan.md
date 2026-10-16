# PapyrWM — Docker desktop images + audit fixes

## Context

The user asked for a Go audit of PapyrWM, then asked for a small Docker image that boots a
tiny desktop with PapyrWM, because development happens on macOS and the WM needs Linux/X11.
The user chose: **two images (noVNC = preferred, plain VNC = alternative)** and **fix all audit
findings**. Baseline: `go vet` is clean, `go test -race ./...` passes — but tests inject
`mockExecutor{}` everywhere, so several crash paths are invisible to CI.

Order matters: the Docker image comes first, because it gives a reproducible X server
(Xvfb) for the integration tests that verify each fix.

---

## Phase 0 — Docker images (first, used to verify everything else)

New files:
- `Dockerfile` — multi-stage.
  - `build` stage: `golang:1.26-alpine`, `CGO_ENABLED=0 go build -ldflags "-X main.Version=…"` (reuse ldflags from `Makefile` `build:` target).
  - `vnc` target: `alpine:3.20` + `xvfb x11vnc xterm dmenu font-misc-misc xdotool`, copy binary + `papyrwm-ctl`. Exposes 5900.
  - `novnc` target (last stage = default): `FROM vnc` + `novnc websockify`. Exposes 6080.
  - Non-root user `papyr`; `HOME=/home/papyr`; seed `~/.config/papyrwm/config.json` with `terminals: ["xterm"]`, `runners: ["dmenu_run"]`.
- `docker/entrypoint.sh` — start `Xvfb :0 -screen 0 ${GEOMETRY:-1280x720x24}`, wait for socket, start `papyrwm --debug &`, start `x11vnc -display :0 -forever -shared -nopw -localhost`(VNC bound inside container; port publish restricted to 127.0.0.1 on host), and in novnc mode `websockify --web /usr/share/novnc 6080 localhost:5900`. `exec wait -n` so container exits if the WM dies.
- `.dockerignore` — `bin/`, `.git/`, `wiki/`, coverage files.
- `Makefile` targets: `docker-build` (both targets), `docker-run` (novnc, `-p 127.0.0.1:6080:6080`), `docker-run-vnc` (`-p 127.0.0.1:5900:5900`), `docker-test` (runs `make test-integration` inside the `vnc` image — Xvfb + xdotool are already there).
- `wiki/docker.md` + one line in `README.md` and in the AGENTS.md file-structure section.

Security note for wiki: VNC has no password, so both ports bind to `127.0.0.1` only.

### Phase 0b — Mock client `papyr-mock` (test windows you can identify at a glance)

New file `cmd/papyr-mock/main.go` (~150 lines, uses only `jezek/xgb` + `xgbutil`, which are
already dependencies — no new modules). It opens one window that:
- fills with a solid colour, and draws its name in large text at the centre (core X font
  `fixed`, `ImageText8`; `font-misc-misc` is in the image), so order is obvious on screen;
- sets `WM_NAME`, `_NET_WM_NAME`, `WM_CLASS = ("papyr-mock", <Name>)`, `_NET_WM_PID`;
- redraws on Expose and resize, and shows its current size (`640×704`) under the name, so
  width-ratio bugs are visible too;
- exits cleanly on `WM_DELETE_WINDOW`.

Flags (each one drives a specific audit test):

| Flag | Default | Exercises |
|---|---|---|
| `-name red` `-color ff0000` | required | order (#9, #34, #42), session restore (#30–34) |
| `-depth 32` | 24 | ARGB frame `BadMatch` (#8) |
| `-no-delete` | off | KillClient fallback (#13) |
| `-transient-for <name>` | off | dialog floats, ConfigureRequest (#15) |
| `-request-size WxH` | off | ConfigureRequest + synthetic ConfigureNotify (#15) |
| `-fullscreen` | off | sends `_NET_WM_STATE_ADD FULLSCREEN` after map (#19–22) |
| `-no-take-focus` / `-input=false` | off | WM_TAKE_FOCUS / WM_HINTS handling (#23) |

Palette helper: `-name` alone picks a colour from a built-in map (red, green, blue, yellow,
magenta, cyan, orange, white), so `papyr-mock -name green` is enough.

Wiring:
- `Dockerfile` builds and copies `papyr-mock` next to `papyrwm`.
- Image `autostart` seeds three windows: `papyr-mock -name red`, `-name green`, `-name blue` →
  booting the container shows R G B left-to-right.
- `docker/demo.sh <names…>` launches any sequence, e.g. `demo.sh red green blue -- -depth 32 yellow`.
- Integration-test helper `spawnMock(t, name, flags...)` + `assertRibbonOrder(t, "red","green","blue")`.
  The assert does both: (a) reads each mock's root-relative X via `TranslateCoordinates` and
  sorts by X; (b) `GetImage` of one pixel at each frame centre and compares to the expected
  colour — this catches "logical order right but painted wrong".
- `make mock` builds it to `./bin/papyr-mock` for use under Xephyr too.

---

## Phase 1 — Crash bugs (ship with Phase 0; demo is broken without these)

| # | Finding | Location | Fix |
|---|---|---|---|
| 1 | `wm.Exec` never set → nil-interface panic on terminal, runner, autostart, session restore (boot crash if `session.json` exists) | `main.go:190` | Add `Exec: OSExecutor{}`. Test: `main()`-style constructor helper `newWM(...)` asserts `Exec != nil`. |
| 2 | CloseWindow keybind `debugf` indexes `wm.Windows[wm.FocusIdx]` with 0 windows → panic | `main.go:504` | Drop the index from the log line (bounds already checked in `CloseFocusedWindow`). |
| 3 | `Runners` entry `""` → `parts[0]` panic (reload copy guards it, startup copy does not) | `main.go:452` | Solved by Phase 2 #9 (single registration func). |
| 4 | Concurrent map read/write: IPC `RLock`s `stateMu`, but main thread never `Lock`s → `fatal error: concurrent map read and map write` (unrecoverable) | `ipc.go:128`, all writers of `Windows`/`FocusIdx`/`winWidthRatioIdx`/`Cfg` | Simplest correct fix: route read-only IPC commands through the event loop as well, and reply via a `chan string` keyed by a request ID. Then remove `stateMu`. Alternative (if simpler in code): publish an immutable snapshot (`atomic.Pointer[ipcSnapshot]`) at the end of `Relayout`. Pick the snapshot — fewer moving parts. |
| 5 | Anim goroutine reads `wm.Cfg.AnimationDurationMs` while reload writes it | `wm_animation.go:62` | Read duration before `go func`, pass as argument. |
| 6 | Zombie processes: `cmd.Start()` with no `Wait()` | `wm_spawn.go:28` | `go cmd.Wait()` after successful `Start`. Also `SysProcAttr{Setsid: true}` so children survive WM restart. |
| 7 | No save-set: if the WM exits/crashes, X destroys frames and **all reparented client windows** | `frame.go:66` | `xproto.ChangeSaveSet(conn, SetModeInsert, clientID)` before reparent. |
| 8 | 32-bit (ARGB) clients: `CreateWindow` with depth ≠ root depth and no `CwBorderPixel` → `BadMatch`; error is swallowed because the call is unchecked, so `createFrame` returns success with no frame | `frame.go:53` | Add `CwBorderPixel` (value 0) to the mask; use `CreateWindowChecked(...).Check()` and return the error so the existing fallback path runs. |

---

## Phase 2 — Logic gaps (each gets a failing test first)

**Window lifecycle / X11 correctness**
9. **Bindings duplicated** in `main()` and `reregisterKeybindings()` and already diverged: reload drops bare-`1` release, `DragReorder` release, bare-`4`/`5` → after a reload `IsDragging` sticks `true` and Motion keeps swapping windows. Fix: one `wm.registerBindings()` in `config_reload.go`, called from `main()` and from reload. Closures read `wm.Cfg`, not a captured `cfg`.
10. **Bare `4`/`5` grabbed on root** (async grab) → steals the mouse wheel from every application. Fix: delete these two grabs; handle wheel on the background with a plain `xevent.ButtonPressFun` on root (root already selects `ButtonPress`, which is only delivered for clicks on the root itself).
11. **Unmap/Destroy of framed clients**: client becomes a child of the frame, but the frame's event mask is `Exposure|ButtonPress` and no `StructureNotify` is selected on the client. Verify with an Xvfb test (close an `xterm`, assert it leaves `wm.Windows`). If it fails: add `EventMaskSubstructureNotify` to the frame mask.
12. **Minimize calls `UnmapWindow(client)`** → once #11 delivers UnmapNotify, the WM treats its own unmap as a withdraw and drops the window. Fix: `Frame.ignoreUnmap int` counter (dwm/i3 pattern), increment before WM-initiated unmaps, decrement in handler.
13. **`ensureWMDeleteWindow` writes WM_DELETE_WINDOW into the client's WM_PROTOCOLS** → `sendDeleteWindow` then never uses the `KillClient` fallback, and clients that do not support the protocol can never be closed. Fix: delete `ensureWMDeleteWindow` and its call (`main.go:377`).
14. **Frame closures capture `frameW/frameH` at creation** → after CycleWidth/RandR/minimize, close + slide-right buttons hit-test at the old size, and Expose redraws at the old size. Fix: store `W, H` on `Frame`, update in `resizeFrame`, read in closures.
15. **No `ConfigureRequest` handler** → with SubstructureRedirect on root, dialogs and pre-map windows cannot move/resize; managed clients get no synthetic `ConfigureNotify` (ICCCM §4.1.5). Fix: unmanaged → forward request as-is; managed → ignore geometry, send synthetic ConfigureNotify with the current geometry.
16. **Root `ConfigureNotify` never arrives** (needs `StructureNotify` on root, WM selects only `SubstructureNotify`) → screen-resize handler is dead. Fix: add `EventMaskStructureNotify` to `root.Listen`. Test in Docker with `xrandr` (Xvfb supports RandR).
17. **No adoption of existing windows at startup** (`QueryTree`) → restarting the WM leaves windows unmanaged. Fix: at startup, manage every mapped, non-override-redirect child of root. Extract MapRequest body into `wm.manage(win)` and reuse.
18. **Callback leaks**: `xevent` callbacks on client and frame IDs are never detached; X reuses IDs. Fix: `xevent.Detach(X, id)` for both in `destroyFrame`/DestroyNotify; remove `eventHooksAttached` if it becomes redundant.

**Fullscreen** (`wm_fullscreen.go`, `layout.go:222`)
19. Client stays inset by 8 px (`resizeFrame` always offsets by `buttonSize`). Fix: fullscreen path moves client to `0,0,ScreenW,ScreenH` inside the frame.
20. `_NET_WM_STATE` property never written → apps never see they are fullscreen. Fix: `ewmh.WmStateSet` on enter/leave.
21. Unframed windows are unmapped (→ UnmapNotify removes them) and never remapped. Fix: same `ignoreUnmap` + remap path for both cases.
22. Focus navigation while fullscreen moves focus to hidden windows. Fix: leave fullscreen on focus change (PaperWM behaviour).

**Focus / EWMH**
23. `WM_TAKE_FOCUS` sent even when the client does not list it, with `CurrentTime`, ~60×/s during animation. Fix: read `WM_PROTOCOLS` + `WM_HINTS.input` once in `manage()`; send focus only on focus change, with the event timestamp.
24. `Relayout` per animation tick also redraws all frames, sets focus, writes 4 root properties. Fix: split into `applyGeometry()` (per tick) and `applyState()` (focus, borders, EWMH — on change only). Measurable: count X requests per tick in a test with a request-counting fake, or check the debug log.
25. `_NET_DESKTOP_GEOMETRY` written as 4 cardinals `{0,0,w,h}` (spec: 2, `{w,h}`) → readers see `0×0`. Fix + test.
26. Missing `_NET_SUPPORTING_WM_CHECK`; `_NET_WM_NAME` is set on root instead of on the check window → many tools do not detect an EWMH WM. Fix: create a 1×1 unmapped child window, set both properties. Optional (only if small): handle `_NET_ACTIVE_WINDOW` and `_NET_CLOSE_WINDOW` client messages.

**Config**
27. Reload with a JSON syntax error silently resets to defaults (`loadConfig` returns `DefaultConfig()`), so "keeping old config" never happens; `applyConfig`'s ratio validation is dead because `loadConfig` already replaces bad ratios. Fix: split `parseConfig([]byte) (Config, error)` (strict) used by reload, and keep the lenient startup path on top of it. One place for defaults (`Terminals` default is missing at startup today).
28. `applyConfig` with empty `WidthRatios` clamps indices to `-1` → negative modulo → index panic. Fix: normalise empty → defaults before clamp.
29. `Terminals` entries are passed as one argv (`"alacritty -e tmux"` fails); `Runners` split on spaces. Make both use `strings.Fields`.

**Session** (`session.go`)
30. `FocusedIdx` restore is a no-op (first MapRequest overwrites it); AGENTS.md claims "bounds-checked FocusIdx". Fix: apply restored focus when the last pending window maps; clamp.
31. Negative / out-of-range `width_ratio_idx` in a hand-edited `session.json` → negative modulo panic. Fix: validate on load.
32. Non-atomic write, errors ignored, "Session saved" logged on failure. Fix: write temp + `os.Rename`, return/log the error.
33. `/proc/PID/comm` is truncated to 15 chars and is not a command (`gnome-terminal-`, `Web Content`). Fix: read `/proc/PID/cmdline` (NUL-split, argv[0] basename + args).
34. Ribbon order is not restored. Fix: give each `SavedWindow` its index; insert restored windows at the saved slot.

**Lifecycle**
35. `ClearSession` empties `wm.Windows` but keeps `Frames`, `FullscreenWin`; windows that refuse to close stay orphaned inside frames off the ribbon. Fix: keep windows in the list; let DestroyNotify remove them; reset fullscreen.
36. `Quit`: `KillClient(root)` is meaningless; a second Quit press schedules a second timer; `os.Exit` skips deferred debug-log close. Fix: guard with `quitting`, drop `KillClient(root)`, close debug file before exit; exit early when `len(Windows)==0`.

**IPC**
37. Socket at `~/.config/papyrwm/ipc.sock` is shared by every display: `make dev` on `:1` deletes the real session's socket. Fix: `$XDG_RUNTIME_DIR/papyrwm-$DISPLAY.sock` (fallback config dir); update `papyrwm-ctl` the same way.
38. Mutating commands reply `ok:true` before they run (`reload` failure is invisible). Fix: with the request/reply channel from #4, reply after execution; `papyrwm-ctl` exits non-zero on `"ok":false`.
39. `acceptLoop` spins on non-quit errors (e.g. EMFILE). Fix: short backoff. `Args` is never used — remove it.
40. `papyrwm-ctl` uses `nc -U`; OpenBSD nc exits on stdin EOF before the reply. Fix: `nc -U -N` with fallback to `socat`, documented.

**Layout**
41. `windowStripWidth` adds `2×BorderWidth` (unused when framed) and omits the frame's `2×buttonSize` → 2×50% overflows the screen by ~12 px and the focused window is off-centre by ~5 px. Fix: strip width = frame outer width + 2×gap when framed; add test "two 50% windows fill exactly ScreenWidth".
42. Drag threshold uses global `stripWidth()` (default width) instead of neighbour width. Fix: use `windowStripWidth(neighbour)/2`; remove `WinWidth`/`computeWinWidth`/`stripWidth` if they become unused.

---

## Phase 3 — Docs

- `wiki/lessons.md`: one row per bug class found (match existing table shape; details only for #1, #4, #7, #13).
- `AGENTS.md`: fix drift (line counts, file-structure list missing `ipc.go`, `config_reload.go`, `wm_*.go`, `papyrwm-ctl`, Docker files; wrong FocusIdx claim; add Docker commands to build section).
- `wiki/docker.md` (Phase 0). `CHANGELOG.md`: one entry linking to the wiki.

---

## Step 0 — Save this plan in the repo (first action after approval, orchestrator inline)

1. `git switch -c feat/docker-desktop-audit-fixes` (from clean `main` at `8b5b0f4`).
2. Copy this file to `wiki/docker_audit_plan.md` (matches the existing `wiki/ipc_plan.md`, `wiki/workspaces_plan.md` naming).
3. Commit only that file: `docs: add Docker desktop + audit fix plan` + `Co-Authored-By: Claude <noreply@anthropic.com>`. No push.
4. All waves below commit on this branch. WP-I marks finished items in the plan file and does not copy its content into other wiki pages.

## Execution — orchestrator + agents

**Orchestrator = main session (Opus).** It does not write feature code. It: spawns work
packages (WPs), merges worktrees, runs the gate, does git inline (no git agent — per CLAUDE.md
§0.5), and reviews each diff before merge. Host has Docker 29 (Rancher Desktop, arm64), so
agents can run `make docker-test`.

**Model rule** (CLAUDE.md §0.5): Sonnet by default; Opus only where X11/concurrency semantics
are subtle; Haiku for mechanical work. The orchestrator may move a WP up a model if a Sonnet
agent fails the gate twice, or down one if the WP turns out mechanical.

**Parallelism rule:** WPs in the same wave own *disjoint files* and run with
`isolation: "worktree"`. Anything that touches `main.go` MapRequest/manage code is serial.

| Wave | WP | Items | Owns files | Agent / model | Why this model |
|---|---|---|---|---|---|
| 1 | A — Docker | Phase 0, `make mock` target | `Dockerfile`, `docker/*`, `.dockerignore`, `Makefile` | general-purpose / **Sonnet** | Known recipe |
| 1 | B — Mock + test helpers | Phase 0b | `cmd/papyr-mock/`, `main_integration_test.go` (helpers only) | general-purpose / **Sonnet** | Plain xgb client code |
| 1 | C — Crash fixes | #1, #2, #5, #6, #7, #8 | `main.go` (2 lines), `wm_spawn.go`, `wm_animation.go`, `frame.go` (createFrame only) | general-purpose / **Sonnet** | Small, local edits |
| 1 | D — IPC concurrency | #4 (snapshot), #38 reply channel, #37, #39, #40 | `ipc.go`, `papyrwm-ctl`, `ipc_test.go`, `handleIPCCommand` in `main.go`, one snapshot-publish call at the end of `Relayout` in `layout.go` | general-purpose / **Opus** | Race-free design across goroutines + X event loop |
| — | Gate 1 | merge A→B→C→D; `docker-build`, `docker-run` smoke (R·G·B visible, terminal launches) | | Orchestrator | Everything after depends on this |
| 2 | E — Bindings + config | #3, #9, #10, #27, #28, #29 | `config.go`, `config_reload.go`, `main.go` (bindings block only) | general-purpose / **Sonnet** | Refactor with clear spec |
| 2 | F — Session file + quit/clear | #31, #32, #33, #35, #36 | `session.go`, `wm_lifecycle.go` | general-purpose / **Sonnet** | Local logic |
| — | Gate 2 | merge E, F | | Orchestrator | |
| 3 | G — Window lifecycle core | #11–#18, #19–#22, #30, #34 | `main.go` (extract `manage()`), `frame.go`, `wm_fullscreen.go` | general-purpose / **Opus** | Hardest WP: ICCCM unmap counters, save-set, ConfigureRequest, adoption, fullscreen; first step is the #11 Xvfb probe test that decides the fix |
| — | Gate 3 + review | | | Orchestrator + 1 review agent (**Opus**, read-only, `code-review` skill) on WP-G diff only | Highest-risk diff gets independent review |
| 4 | H — Focus / EWMH / layout | #23–#26, #41, #42 | `layout.go`, `main.go` (EWMH setup), `wm_animation.go` | general-purpose / **Sonnet** | Builds on `manage()` from G; spec is precise |
| — | Gate 4 | | | Orchestrator | |
| 5 | I — Docs | Phase 3 | `wiki/*`, `AGENTS.md`, `README.md`, `CHANGELOG.md` | general-purpose / **Sonnet** | Needs judgment for CLAUDE.md §0.8 (link, don't restate); Haiku drifts on that |
| — | Final | full verification section below, manual noVNC check by the user | | Orchestrator | |

**Prompt contract for every WP agent** (orchestrator pastes this + the WP's rows from this plan):
1. Read the files you own; do not edit any other file. If you must, stop and report.
2. Per item: write the failing test first (unit, or Xvfb integration with `papyr-mock` via `make docker-test`), then fix, then show it passes.
3. Before you report: `make test`, `go test -race ./...`, `golangci-lint run` (config in `.golangci.yml`), and `make docker-test` when the WP touches X code.
4. Match the existing style; no new dependencies; no features beyond the item.
5. Report: items done, items skipped + reason, test names added, anything surprising (the orchestrator adds that to `wiki/lessons.md` in WP-I).

**Gate (orchestrator, after each wave):** merge worktrees in table order → `make test` →
`go test -race ./...` → `make docker-test` → read the diff → one commit per WP (message ends with
`Co-Authored-By: Claude <noreply@anthropic.com>`). A failed gate goes back to the same agent via
`SendMessage` with the failure output; no new agent unless context is lost.

**No push, no PR** unless the user asks.

## Verification

1. `make docker-build && make docker-run` → open http://localhost:6080/vnc.html, see red · green · blue mocks left-to-right. `Mod4-Return` opens xterm (proves #1), `Mod4-Shift-c` until empty, then once more — no crash (#2), wheel scrolls inside xterm (#10), slide buttons on green → order becomes green · red · blue (#14 hit-test after `Mod4-w`).
2. `make docker-run-vnc` → `open vnc://localhost:5900` (macOS Screen Sharing).
3. `make docker-test` → full Xvfb integration suite inside the container. New integration tests (all use `papyr-mock`): `assertRibbonOrder` after spawn, slide, drag, session restore; close removes it (#11), minimize keeps it (#12), `kill -9` of papyrwm leaves mocks alive (#7), `-depth 32` mock gets a frame (#8), `-no-delete` mock is killed by close (#13), `-request-size` mock gets synthetic ConfigureNotify (#15), `-fullscreen` mock covers the full screen with no inset (#19), `xrandr --fb 1920x1080` relayouts (#16), `xprop -root _NET_DESKTOP_GEOMETRY` = `1920, 1080` (#25), `xprop -root _NET_SUPPORTING_WM_CHECK` exists (#26).
4. `go test -race ./...` plus a new test that hammers `list-windows` over the socket while mapping windows (#4).
5. `papyrwm-ctl reload` with a broken `config.json` → non-zero exit, old config kept (#27, #38).
