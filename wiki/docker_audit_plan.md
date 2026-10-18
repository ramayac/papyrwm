---
status: current
description: "Docker desktop images and audit fixes; execution source of truth for audit work."
created: 2026-10-16
updated: 2026-10-17
tags: [docker, audit, plan]
---
# PapyrWM — Docker desktop images + audit fixes

## Context

The user asked for a Go audit of PapyrWM, then asked for a small Docker image that boots a
tiny desktop with PapyrWM, because development happens on macOS and the WM needs Linux/X11.
The user chose: **two images (noVNC = preferred, plain VNC = alternative)** and **fix all audit
findings**. Baseline: `go vet` is clean, `go test -race ./...` passes — but tests inject
`mockExecutor{}` everywhere, so several crash paths are invisible to CI. A second audit of the
wiki, docs and tests (2026-10-16) added findings #43–#47, the test-suite rules (Phase 2b) and
the per-WP doc steps (Phase 3). **Documentation and tests must be current at every gate, not
only at the end.**

Order matters: the Docker image comes first, because it gives a reproducible X server
(Xvfb) for the integration tests that verify each fix.

---

## Progress tracker

Rules: the orchestrator ticks a box **in the same commit** as the work it tracks, so git
history is the progress log. A WP box is ticked only after its gate passes. Item numbers
refer to the sections below; "tests" = Phase 2b rules for that WP, "docs" = that WP's row in
Phase 3.

- [x] Step 0 — plan saved on `feat/docker-desktop-audit-fixes`, draft PR #1
- [x] Wiki/docs/tests audit folded into this plan (#43–#47, Phase 2b, Phase 3)

**Wave 1**
- [x] WP-A Docker — [x] images build · [x] `docker-run` / `docker-run-vnc` smoke · [x] `docker-test` stage · [x] #47 install + xsetroot · [x] tests · [x] docs
- [x] WP-B papyr-mock — [x] client + flags · [x] `spawnMock` / `assertRibbonOrder` · [x] `TestIntegration_MockRibbonOrder` · [x] docs
- [x] WP-C crash fixes — [x] #1 · [x] #2 · [x] #5 · [x] #6 · [x] #7 · [x] #8 · [x] `internAtoms()` · [x] tests · [x] docs
- [x] WP-D IPC — [x] #4 · [x] #37 · [x] #38 · [x] #39 · [x] #40 · [x] #44 · [x] tests · [x] docs
- [x] Gate 1 — [x] tests current · [x] docs current · [x] pushed

**Wave 2**
- [x] WP-T test harness — [x] shared helpers · [x] `-displayfd` Xvfb · [x] event-loop harness · [x] weak/vacuous tests fixed · [x] #45 lint · [x] #47 CI · [x] docs
- [x] WP-F session + quit — [x] #31 · [x] #32 · [x] #33 · [x] #35 · [x] #36 · [x] tests · [x] docs
- [x] Gate 2 — [x] tests current · [x] docs current · [x] pushed

**Wave 2.5**
- [x] update documentation wiki pages to reflect changes in Waves 1 and 2

**Wave 3**
- [x] WP-E bindings + config — [x] #3 · [x] #9 · [x] #10 · [x] #27 · [x] #28 · [x] #29 · [x] #46 · [x] pinned tests rewritten · [x] tests · [x] docs
- [x] WP-G window lifecycle — [x] #11 probe test · [x] #11 · [x] #12 · [x] #13 · [x] #14 · [x] #15 · [x] #16 · [x] #17 · [x] #18 · [x] #19 · [x] #20 · [x] #21 · [x] #22 · [x] #30 · [x] #34 · [x] pinned tests rewritten · [x] tests · [x] docs
- [x] Opus review of WP-G done, findings resolved
- [x] Gate 3 — [x] tests current · [x] docs current · [x] pushed

**Wave 4**
- [x] WP-H focus / EWMH / layout — [x] #23 · [x] #24 · [x] #25 · [x] #26 · [x] #41 · [x] #42 · [x] #43 · [x] pinned tests rewritten · [x] tests · [x] docs
- [ ] Gate 4 — [x] tests current · [x] docs current · [ ] coverage ≥ 60 % · [x] pushed

**Wave 5**
- [x] WP-I docs sweep — every Phase 3 row I item done
- [ ] Final verification (section below) passed
- [ ] User checked the noVNC desktop manually
- [x] update documentation wiki pages to reflect changes in Waves 5
- [ ] PR #1 marked ready for review

**Wave 5.1**
- [x] automated config-matrix integration tests (`make test-matrix`)
- [x] screenshot artifacts for integration runs (`make test-matrix-artifacts`)
- [x] CI screenshot artifact upload wiring
- [x] configurable config path for CLI-driven matrix scenarios (`PAPYRWM_CONFIG_PATH`)
- [x] extra ribbon scenarios: 4-window smallest width, 4-window largest width, 7-color rainbow reorder from shuffled start
- [x] full-ribbon panorama screenshot capability for “whole papyr length” capture

---

## Phase 0 — Docker images (first, used to verify everything else)

New files:
- `Dockerfile` — multi-stage.
  - `build` stage: `golang:1.26-alpine`, `CGO_ENABLED=0 go build -ldflags "-X main.Version=…"` (reuse ldflags from `Makefile` `build:` target).
  - `vnc` target: `alpine:3.20` + `xvfb x11vnc xterm dmenu font-misc-misc xsetroot xprop xwininfo xrandr`, copy `papyrwm`, `papyr-mock`, `papyrwm-ctl`. Exposes 5900.
  - `test` target: build stage + `xvfb xterm font-misc-misc xprop xrandr` + pinned golangci-lint v2 (#45); runs unit + integration tests + lint. `make docker-test` uses it.
  - `novnc` target (last stage = default): `FROM vnc` + `novnc websockify`. Exposes 6080.
  - Non-root user `papyr`; `HOME=/home/papyr`; seed `~/.config/papyrwm/config.json` with `terminals: ["xterm"]`, `runners: ["dmenu_run"]`.
- `docker/entrypoint.sh` — start `Xvfb :0 -screen 0 ${GEOMETRY:-1280x720x24}`, wait for socket, start `papyrwm --debug &`, `xsetroot -cursor_name left_ptr` (#47), start `x11vnc -display :0 -forever -shared -nopw -rfbport 5900` (no `-localhost`: Docker port publishing reaches the container's network interface, so `-localhost` would make 5900 unreachable; protection is the host-side `127.0.0.1:` bind), and in novnc mode `websockify --web /usr/share/novnc 6080 localhost:5900`. Exit when `papyrwm` exits (busybox `sh` has no `wait -n`: poll `kill -0 $WM_PID`).
- `.dockerignore` — `bin/`, `.git/`, `wiki/`, coverage files.
- `Makefile` targets: `docker-build` (both targets), `docker-run` (novnc, `-p 127.0.0.1:6080:6080`), `docker-run-vnc` (`-p 127.0.0.1:5900:5900`), `docker-test` (runs the `test` target with the repo mounted), `mock`; `install` also installs `papyrwm-ctl` (#47).
- `wiki/docker.md` + one line in `README.md` and in the AGENTS.md file-structure section.

Security note for wiki: VNC has no password, so both ports bind to `127.0.0.1` only.

### Phase 0b — Mock client `papyr-mock` (test windows you can identify at a glance)

New file `cmd/papyr-mo../internal/wm/main.go` (~150 lines, uses only `jezek/xgb` + `xgbutil`, which are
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

> **Links** are permalinks to commit `8b5b0f4` (the audited code), so they stay correct after
> lines move. Code sketches show the intended shape, not final code.

### #1 — `wm.Exec` is never set → nil-interface panic
[main.go:190-202](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L190-L202) builds `PapyrWM` without `Exec`. Every launch path calls `wm.Exec.Exec(...)`:
terminal key [main.go:439](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L439), runner [main.go:453](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L453), autostart [main.go:772](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L772), session restore [session.go:111](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/session.go#L111) → boot crash when `session.json` exists. Tests miss it because they inject `mockExecutor{}` ([main_test.go:1044](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L1044)).
```go
wm = &PapyrWM{
	X:    X,
	Cfg:  cfg,
	Exec: OSExecutor{}, // new
	...
}
```
Test: extract the literal into `newWM(...)` and assert `newWM(nil, DefaultConfig(), 0, 0, 0).Exec != nil`.

### #2 — CloseWindow key panics with 0 windows
[main.go:503-507](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L503-L507): the `debugf` argument `wm.Windows[wm.FocusIdx]` is evaluated before any bounds check (even with debug off).
```go
wm.debugf("Key: CloseWindow (%s)", cfg.Keys.CloseWindow) // drop the index
wm.CloseFocusedWindow()                                  // already bounds-checks
```

### #3 — empty `Runners` entry → `parts[0]` panic
[main.go:452-453](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L452-L453) has no `len(parts) > 0` guard; the reload copy has it ([config_reload.go:132](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/config_reload.go#L132)). Solved by #9.

### #4 — IPC data race → unrecoverable `concurrent map read and map write`
Readers take `stateMu.RLock()` ([ipc.go:128](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/ipc.go#L128), [ipc.go:157](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/ipc.go#L157)); nothing ever takes `Lock()` ([main.go:106](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L106) is the only other reference). Writers on the event loop: [main.go:330](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L330), [main.go:812](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L812), [layout.go:89](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/layout.go#L89) (map write), [wm_animation.go:98](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/wm_animation.go#L98). Fix: immutable snapshot published from the event loop.
```go
type ipcSnapshot struct {
	Windows  []winInfo
	FocusIdx int
}

// publishIPCSnapshot runs on the event loop only (end of Relayout).
func (wm *PapyrWM) publishIPCSnapshot() {
	s := &ipcSnapshot{FocusIdx: wm.FocusIdx, Windows: make([]winInfo, 0, len(wm.Windows))}
	for i, id := range wm.Windows { /* build winInfo from wm state */ }
	wm.ipcSnap.Store(s) // atomic.Pointer[ipcSnapshot]
}
```
Test: goroutine hammers `dispatch(list-windows)` while the test mutates state and publishes; must pass under `-race`.

### #5 — anim goroutine reads `wm.Cfg` during reload
[wm_animation.go:62-66](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/wm_animation.go#L62-L66) reads `wm.Cfg.AnimationDurationMs` inside `go func`. Read it before the goroutine and pass it in.

### #6 — zombie child processes
[wm_spawn.go:25-29](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/wm_spawn.go#L25-L29) calls `cmd.Start()` and never `Wait()`.
```go
cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
if err := cmd.Start(); err != nil {
	return err
}
go func() { _ = cmd.Wait() }() // reap
return nil
```

### #7 — no save-set: WM exit/crash destroys every app window
[frame.go:62-66](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/frame.go#L62-L66) reparents without `ChangeSaveSet`; [frame.go:124-131](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/frame.go#L124-L131) is the inverse.
```go
xproto.ChangeSaveSet(wm.X.Conn(), xproto.SetModeInsert, clientID) // before ReparentWindow
// destroyFrame, after reparent back to root:
xproto.ChangeSaveSet(wm.X.Conn(), xproto.SetModeDelete, f.ClientID)
```
Test (Xvfb): client on a second connection; close the WM connection; client still exists, parent == root.

### #8 — 32-bit (ARGB) clients: frame creation fails silently
[frame.go:53-60](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/frame.go#L53-L60): depth ≠ root depth without `CwBorderPixel` → `BadMatch`; unchecked call, so `createFrame` returns success. Value order follows mask bit order.
```go
err = xproto.CreateWindowChecked(conn, depth, frameID, root, x, y, w, h, 0,
	xproto.WindowClassInputOutput, visual,
	xproto.CwBackPixel|xproto.CwBorderPixel|xproto.CwEventMask|xproto.CwColormap,
	[]uint32{wm.BorderInactive, 0, eventMask, uint32(colormap)}).Check()
if err != nil {
	return nil, err // MapRequest fallback path runs
}
```
Test (Xvfb): `papyr-mock -depth 32` gets a frame; QueryTree parent == frame.

---

## Phase 2 — Logic gaps (each gets a failing test first)

### Window lifecycle / X11 correctness

#### #9 — key/mouse bindings are duplicated and have diverged
Startup: [main.go:436-605](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L436-L605). Reload: [config_reload.go:106-213](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/config_reload.go#L106-L213). Reload re-attaches neither the release handlers ([main.go:562-577](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L562-L577)) nor bare 4/5 ([main.go:597-605](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L597-L605)) → after a reload, `IsDragging` never resets and Motion ([main.go:539-560](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L539-L560)) keeps swapping windows.
```go
// config_reload.go — the only place bindings are registered.
func (wm *PapyrWM) registerBindings() {
	root := wm.X.RootWin()
	keybind.Detach(wm.X, root)
	mousebind.Detach(wm.X, root)
	bindKey := func(key string, fn func()) {
		keybind.KeyPressFun(func(*xgbutil.XUtil, xevent.KeyPressEvent) { fn() }).Connect(wm.X, root, key, true)
	}
	bindKey(wm.Cfg.Keys.Terminal, wm.launchTerminal)
	bindKey(wm.Cfg.Keys.FocusLeft, wm.ScrollLeft)
	// ... every key + mouse binding, read from wm.Cfg at call time
}
```
`main()` and `applyConfig()` both call it. Test: count registered callbacks before/after a reload (xgbutil keeps them in `X.Keybinds` / `X.Mousebinds`), or Xvfb: reload, drag with `xdotool`, release, assert `IsDragging == false`.

#### #10 — bare wheel grabs on root take the wheel from every app
[main.go:597-605](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L597-L605): an async passive grab of button 4/5 on root wins over every child window. Root already selects `ButtonPress` ([main.go:271](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L271)), which reports only clicks on the background:
```go
xevent.ButtonPressFun(func(_ *xgbutil.XUtil, e xevent.ButtonPressEvent) {
	switch e.Detail {
	case 4: wm.ScrollLeft()
	case 5: wm.ScrollRight()
	}
}).Connect(wm.X, wm.X.RootWin())
```
Test (Xvfb): scroll over a mock with `xdotool click 5`; the mock receives the ButtonPress, and `FocusIdx` does not change.

#### #11 — WM may not receive Unmap/Destroy for framed clients
Frame event mask is `Exposure|ButtonPress` ([frame.go:59](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/frame.go#L59)); hooks are connected to the client ([main.go:388-419](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L388-L419)) but nothing selects `StructureNotify` on it. Root `SubstructureNotify` stops covering the client once it is a child of the frame. **Probe test first** (Xvfb: map a mock, kill it, assert it leaves `wm.Windows`). If it fails:
```go
xproto.CwEventMask: xproto.EventMaskExposure | xproto.EventMaskButtonPress |
	xproto.EventMaskSubstructureNotify | xproto.EventMaskSubstructureRedirect
```
and route `UnmapNotify`/`DestroyNotify` via the frame (`e.Event == frameID`, `e.Window == clientID`).

#### #12 — minimize unmaps the client → treated as a close
[layout.go:260-264](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/layout.go#L260-L264) unmaps the client; [frame.go:319-322](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/frame.go#L319-L322) toggles state. Once #11 delivers UnmapNotify, the handler removes the window.
```go
type Frame struct {
	...
	ignoreUnmap int // WM-initiated unmaps still to swallow
}
// before a WM unmap:
f.ignoreUnmap++
xproto.UnmapWindow(conn, f.ClientID)
// UnmapNotify handler:
if f.ignoreUnmap > 0 { f.ignoreUnmap--; return }
```
Also stop sending `MapWindow` every animation tick (#24).

#### #13 — WM writes WM_DELETE_WINDOW into the client's own protocols
[wm_lifecycle.go:64-95](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/wm_lifecycle.go#L64-L95), called at [main.go:377](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L377). `WM_PROTOCOLS` belongs to the client. With the fake entry, `sendDeleteWindow` ([wm_lifecycle.go:33-59](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/wm_lifecycle.go#L33-L59)) never reaches `KillClient`, so a client that does not support the protocol can never be closed. Fix: delete the function and the call. Test: `papyr-mock -no-delete` closes after `close-window`.

#### #14 — frame closures use the size from creation time
Hit-test [frame.go:79-98](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/frame.go#L79-L98) and Expose [frame.go:114-118](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/frame.go#L114-L118) capture `frameW, frameH`. After CycleWidth, the close and slide-right buttons use the old size.
```go
type Frame struct { ...; W, H int } // set in resizeFrame
// closure:
fw, fh := int16(f.W), int16(f.H)
```
Test: create frame 400 wide, `resizeFrame` to 800, synthesise a ButtonPress at x=795,y=2 → close is sent.

#### #15 — no `ConfigureRequest` handler
Only `MapRequestFun` is registered on root ([main.go:318](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L318)); SubstructureRedirect drops every configure from unmanaged windows and dialogs.
```go
xevent.ConfigureRequestFun(func(X *xgbutil.XUtil, e xevent.ConfigureRequestEvent) {
	if f, managed := wm.Frames[e.Window]; managed {
		wm.sendSyntheticConfigure(f) // ICCCM §4.1.5: report current geometry
		return
	}
	xwindow.New(X, e.Window).Configure(int(e.ValueMask), int(e.X), int(e.Y),
		int(e.Width), int(e.Height), e.Sibling, e.StackMode) // grant as-is
}).Connect(X, root.Id)
```
Test: `papyr-mock -transient-for red -request-size 300x200` gets 300×200; a managed mock gets a synthetic ConfigureNotify.

#### #16 — the screen-resize handler never runs
[main.go:301-312](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L301-L312) waits for root `ConfigureNotify`, but [main.go:267-273](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L267-L273) does not select `StructureNotify` on root. Add `xproto.EventMaskStructureNotify`. Test (Docker): `xrandr --fb 1920x1080` → `wm.ScreenWidth == 1920`.

#### #17 — existing windows are not adopted at startup
Startup [main.go:611-616](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L611-L616) has no `QueryTree`. Extract the body of [main.go:318-423](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L318-L423) into `wm.manage(win)`; at startup call it for each child of root that is mapped and not override-redirect. Test: map two mocks, then start the WM → both are framed.

#### #18 — xevent callbacks leak; X reuses IDs
Connections at [frame.go:98](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/frame.go#L98), [frame.go:118](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/frame.go#L118), [main.go:404](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L404), [main.go:419](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L419); never detached. Add `xevent.Detach(wm.X, f.FrameID)` and `xevent.Detach(wm.X, f.ClientID)` in `destroyFrame`. Then `eventHooksAttached` ([main.go:382-386](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L382-L386)) is probably unnecessary.

### Fullscreen

#### #19 — fullscreen client is still inset by 8 px
[layout.go:222-226](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/layout.go#L222-L226) calls `resizeFrame`, which always offsets the client by `buttonSize` ([frame.go:143-152](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/frame.go#L143-L152)). Fullscreen path: frame `0,0,W,H`, client `0,0,W,H` inside it. Test: `papyr-mock -fullscreen` → client geometry relative to root == screen.

#### #20 — `_NET_WM_STATE` property is never written
[wm_fullscreen.go:38-66](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/wm_fullscreen.go#L38-L66). Add `ewmh.WmStateSet(wm.X, win, []string{"_NET_WM_STATE_FULLSCREEN"})` on enter and `ewmh.WmStateSet(wm.X, win, nil)` on leave. Test: `xprop _NET_WM_STATE`.

#### #21 — unframed windows are lost on fullscreen
[wm_fullscreen.go:47-48](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/wm_fullscreen.go#L47-L48) unmaps them (→ UnmapNotify removes them); [wm_fullscreen.go:57-63](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/wm_fullscreen.go#L57-L63) remaps only framed ones. Use the `ignoreUnmap` path from #12 for both.

#### #22 — navigation while fullscreen focuses hidden windows
[main.go:642-660](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L642-L660). In `focusAndAnimate`/`ScrollLeft/Right`: `if wm.FullscreenWin != 0 { wm.setFullscreen(wm.FullscreenWin, false) }`.

### Focus / EWMH

#### #23 — WM_TAKE_FOCUS sent unconditionally, 60×/s
[layout.go:196-209](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/layout.go#L196-L209), called from every Relayout ([layout.go:253](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/layout.go#L253)). ICCCM §4.1.7: use `SetInputFocus` only if `WM_HINTS.input` is true, and send `WM_TAKE_FOCUS` only if the client lists it. Cache both on `Frame` in `manage()`; focus only when `FocusIdx` changes.

#### #24 — Relayout does all work on every animation tick
Tick → [main.go:279-283](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L279-L283) → full [layout.go:213-292](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/layout.go#L213-L292): redraw all frames (6 GC create/free each), focus, 4 root properties.
```go
func (wm *PapyrWM) Relayout()      { wm.applyGeometry(); wm.applyState() }
func (wm *PapyrWM) onAnimTick()    { wm.applyGeometry() } // MoveResize only
```
Test: wrap the X conn with a request counter (or count debug-log lines); one tick ≤ 2 requests per window.

#### #25 — `_NET_DESKTOP_GEOMETRY` has the wrong format
[layout.go:321-333](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/layout.go#L321-L333) writes 4 cardinals `{0,0,w,h}`; the spec is 2 `{w,h}`.
```go
_ = ewmh.DesktopGeometrySet(wm.X, &ewmh.DesktopGeometry{Width: wm.ScreenWidth, Height: wm.ScreenHeight})
```
Also replace the hand-packed bytes for `_NET_WORKAREA` / viewport with the `ewmh` helpers. Test: `xprop -root _NET_DESKTOP_GEOMETRY` → `1280, 720`.

#### #26 — `_NET_SUPPORTING_WM_CHECK` is missing
[main.go:241-255](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L241-L255) sets `_NET_WM_NAME` on root.
```go
check := xwindow.Must(xwindow.Generate(X))
check.Create(X.RootWin(), -1, -1, 1, 1, 0)
_ = ewmh.SupportingWmCheckSet(X, X.RootWin(), check.Id)
_ = ewmh.SupportingWmCheckSet(X, check.Id, check.Id)
_ = ewmh.WmNameSet(X, check.Id, "PapyrWM")
```
Add `_NET_SUPPORTING_WM_CHECK` to the supported list. Optional: `_NET_ACTIVE_WINDOW`, `_NET_CLOSE_WINDOW` client messages.

### Config

#### #27 — reload with a JSON syntax error silently loads defaults
[config.go:118-121](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/config.go#L118-L121) returns `DefaultConfig()` on parse error; [main.go:700-704](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L700-L704) then applies it. `applyConfig` ratio validation ([config_reload.go:34-38](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/config_reload.go#L34-L38)) never fails, because [config.go:126-132](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/config.go#L126-L132) already replaced bad ratios.
```go
func parseConfig(data []byte) (Config, error) // strict: unmarshal + validate + defaults
func loadConfig() Config                      // startup: lenient wrapper, logs and falls back
func reloadConfig() (Config, error)           // IPC reload: strict, error → keep old config
```
One home for defaults (the startup path does not set default `Terminals`; reload does at [config_reload.go:59-61](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/config_reload.go#L59-L61)).

#### #28 — empty `WidthRatios` on reload → index panic
[config_reload.go:78-86](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/config_reload.go#L78-L86) clamps to `-1`; [layout.go:50](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/layout.go#L50) `-1 % 4 == -1` → out of range. Normalise in `parseConfig`.

#### #29 — terminals cannot take arguments
[main.go:438-439](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L438-L439) runs `Exec(term)`; runners use `strings.Fields` ([main.go:452](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L452)). Use one `wm.launch(cmdline string) error` for terminals, runners and autostart.

### Session

#### #30 — saved focus is never restored
[session.go:116-119](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/session.go#L116-L119) sets `FocusIdx` with 0 windows; each MapRequest overwrites it ([main.go:422](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L422)). Keep `wm.restoreFocusIdx`; when `pendingRestoredWindows` becomes empty, `focusAndAnimate(clamp(restoreFocusIdx))`.

#### #31 — bad `width_ratio_idx` in session.json → panic
[main.go:346-347](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L346-L347) trusts the file. Validate `0 <= idx < len(ratios)` in `LoadSession`.

#### #32 — session write is not atomic; errors ignored
[session.go:64-68](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/session.go#L64-L68).
```go
tmp := sessionPath + ".tmp"
if err := os.WriteFile(tmp, data, 0600); err != nil { return err }
return os.Rename(tmp, sessionPath)
```

#### #33 — `/proc/PID/comm` is not a command
[session.go:71-80](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/session.go#L71-L80): truncated to 15 bytes (`gnome-terminal-`). Read `/proc/PID/cmdline`, split on `\x00`, join with spaces (quote args that contain spaces).

#### #34 — ribbon order is not restored
[session.go:45-58](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/session.go#L45-L58) saves order implicitly; [main.go:330](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L330) appends in map order. Save `Index`; on a WM_CLASS match, insert at the first slot whose saved index is greater. Test: `assertRibbonOrder` after restore with mocks that start in reverse order.

### Lifecycle

#### #35 — ClearSession orphans windows
[wm_lifecycle.go:148-166](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/wm_lifecycle.go#L148-L166) sets `wm.Windows = nil` before the clients close; a client that shows "unsaved changes?" stays mapped in a frame outside the ribbon. Keep the list; DestroyNotify removes entries; reset `FullscreenWin`.

#### #36 — Quit can run twice and does pointless work
[wm_lifecycle.go:109-144](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/wm_lifecycle.go#L109-L144): no re-entry guard; `KillClient(root)` at [wm_lifecycle.go:139](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/wm_lifecycle.go#L139); `os.Exit` skips the deferred debug-log close ([main.go:213-216](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L213-L216)).
```go
if wm.quitting { return }
wm.quitting = true
...
if len(wm.Windows) == 0 { wm.exit() } else { time.AfterFunc(2*time.Second, wm.exit) }
```

### IPC

#### #37 — one socket for all displays
[main.go:619](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L619), [wm_lifecycle.go:119](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/wm_lifecycle.go#L119), unconditional remove at [ipc.go:42](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/ipc.go#L42), ctl at [papyrwm-ctl:5](https://github.com/ramayac/papyrwm/blob/8b5b0f4/papyrwm-ctl#L5).
```go
func ipcSocketPath() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" { dir = configDir() }
	d := strings.TrimPrefix(os.Getenv("DISPLAY"), ":")
	d, _, _ = strings.Cut(d, ".")
	return filepath.Join(dir, "papyrwm-"+d+".sock") // :1 → papyrwm-1.sock
}
```
`StartIPC` removes the file only if a dial fails (stale).

#### #38 — `ok:true` before the command runs
[ipc.go:113-116](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/ipc.go#L113-L116). Pack a request id in `data32[0]` (name in `[1..4]`, max 16 bytes); `handleIPCCommand` ([main.go:673-712](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L673-L712)) resolves `pending[id] <- result`; the IPC goroutine waits ≤ 2 s. Example:
```sh
$ papyrwm-ctl reload          # config.json has a syntax error
{"ok":false,"error":"config.json:12: invalid character '}'"}
$ echo $?
1
```

#### #39 — accept loop spins; unused `Args`
[ipc.go:73-84](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/ipc.go#L73-L84) `continue`s with no delay on error. Backoff 50 ms → 1 s. Remove `Args` ([ipc.go:29](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/ipc.go#L29), [ipc.go:188](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/ipc.go#L188)).

#### #40 — `papyrwm-ctl` can lose the reply
[papyrwm-ctl:43](https://github.com/ramayac/papyrwm/blob/8b5b0f4/papyrwm-ctl#L43) `nc -U`: OpenBSD nc exits at stdin EOF before the reply.
```sh
if command -v socat >/dev/null; then socat - "UNIX-CONNECT:$SOCK"
else nc -N -U "$SOCK" 2>/dev/null || nc -U "$SOCK"; fi
```

### Layout

#### #41 — strip width math does not match the drawn frame
[layout.go:56-58](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/layout.go#L56-L58) adds `2×BorderWidth` (not drawn when framed) and omits the frame's `2×buttonSize` ([layout.go:245-247](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/layout.go#L245-L247)). Example at 1280 px, 50 %, gap 16, border 3: `winW = 608`, frame = 624, strip = 646 → two 50 % windows need 1292 px > 1280.
Test: `windowStripWidth(0) + windowStripWidth(1) == ScreenWidth` for two 50 % windows.

#### #42 — drag threshold uses the default width
[main.go:543](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main.go#L543) uses `stripWidth()` ([layout.go:118-120](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/layout.go#L118-L120)) = global `WinWidth`. Use `windowStripWidth(neighbour)/2`. If `WinWidth`, `computeWinWidth`, `stripWidth` become unused, remove them.

### Found by the wiki/test audit (2026-10-16)

#### #43 — minimized frame hit area is half the drawn width
[layout.go:181-183](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/layout.go#L181-L183) adds `2×buttonSize` only when not minimized → 16 px hit area, while the frame is 32 px ([layout.go:239-245](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/layout.go#L239-L245)). [main_test.go:2238](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L2238) pins the bug. Fix with #41 (one function returns the frame outer width; hit-test uses it). WP-H.

#### #44 — `papyrwm-ctl --help` / unknown command pipe usage into `nc`
[papyrwm-ctl:29-44](https://github.com/ramayac/papyrwm/blob/8b5b0f4/papyrwm-ctl#L29-L44): `usage` runs inside the `case … esac | nc` pipeline, so its text goes to the socket and the user sees "Cannot connect". Fix: validate and print usage **before** the pipeline. Test: `sh papyrwm-ctl --help` exits 1 with usage on stdout, no socket needed. WP-D.

#### #45 — lint gate cannot run on Go 1.26
Local golangci-lint v1.64.8 (built with go1.25) refuses the `go 1.26.0` module; CI uses `version: latest` ([ci.yml:43-45](https://github.com/ramayac/papyrwm/blob/8b5b0f4/.github/workflows/ci.yml#L43-L45)). Fix: pin golangci-lint v2.x built with Go ≥ 1.26 in CI and in the Docker `test` stage; migrate [.golangci.yml](https://github.com/ramayac/papyrwm/blob/8b5b0f4/.golangci.yml) to the v2 format if required (`golangci-lint migrate`). The gate runs lint **inside Docker**, so host versions do not matter. WP-T.

#### #46 — `parseHexColour` accepts 1–8 hex digits, docs say exactly 6
[config.go:177-183](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/config.go#L177-L183): `"abc"` → `0x000ABC`; 8 digits → alpha silently overwritten. [wiki/colors.md:34](https://github.com/ramayac/papyrwm/blob/8b5b0f4/wiki/colors.md?plain=1#L34) says 6 only. Decision: **enforce exactly 6 digits, accept an optional leading `#`** (matches the docs; an invalid value already falls back to the default with a log line). Rewrite [main_test.go:96](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L96), [main_test.go:1314-1315](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L1314-L1315). WP-E.

#### #47 — build, install and CI loose ends
- `make install` does not install `papyrwm-ctl` ([Makefile:126-133](https://github.com/ramayac/papyrwm/blob/8b5b0f4/Makefile#L126-L133)) → WP-A.
- CI installs `xdotool` ([ci.yml:20](https://github.com/ramayac/papyrwm/blob/8b5b0f4/.github/workflows/ci.yml#L20)) but only a dead loop uses it ([main_integration_test.go:121-126](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_integration_test.go#L121-L126)); no Docker job; release job omits `papyrwm-ctl` → WP-T: drop xdotool from CI unless the new tests use it, add a `docker-build` + `docker-test` job, ship `papyrwm-ctl` in the release.
- A bare Xvfb root shows the "X" cursor, which hides the stuck-grab symptom from lessons #23 → WP-A: `xsetroot -cursor_name left_ptr` in the entrypoint (add `xsetroot` to the image).

---

## Phase 2b — Test suite (tests must be current, not only green)

Baseline (`go test -cover`, 2026-10-16): root package **23.2 %**, `anim` 100 %. 135 unit tests,
9 anim tests, 6 integration tests. 0 % today: `applyConfig`, `reregisterKeybindings`, all of
`ipc.go`, `handleIPCCommand`, `Quit`, `sendDeleteWindow`, `setFullscreen`, `handleNetWMState`,
`redrawFrame`, `focusWindow`, `setEWMHDesktopHints`. **Target after Wave 4: root package ≥ 60 %
(unit + integration in Docker), and no touched function at 0 %.**

### Rules for every WP
1. **Failing test first** for each item; the test name goes into the WP's tracker line.
2. **Tests that pin the old behaviour change in the same commit as the fix** (table below). A WP is not done while one of its pinned tests still asserts the bug.
3. New tests go into a file named for the area (`config_test.go`, `session_test.go`, `ipc_test.go`, `crash_test.go`, `lifecycle_integration_test.go`, …), not into `main_test.go`. This keeps parallel WPs from conflicting.
4. Use the shared helpers from WP-T (after Wave 2): `newTestWM`, `withTempHome` (`t.Setenv`), `startXvfb` (`-displayfd`), `spawnMock`, `assertRibbonOrder`.
5. No vacuous tests (a test that cannot fail when the code is wrong).

### Tests that assert today's buggy behaviour

| Test | Location | Pins | Owner |
|---|---|---|---|
| `TestLoadSessionFocusIdxOutOfBounds` (expects 5, unclamped) | [main_test.go:2790](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L2790) | #30 | WP-G |
| `TestLoadSessionNegativeFocusIdx` (expects −1) | [main_test.go:2818](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L2818) | #30 | WP-G |
| `TestLoadSessionWithFile`, `TestLoadSessionPendingOrderPreserved` (raw FocusIdx right after load) | [main_test.go:1181](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L1181), [:2625](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L2625) | #30, #34 | WP-G |
| `TestPendingRestoredWindowsConsumed` (copies the matching logic inline, cannot fail) | [main_test.go:2335](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L2335) | #34 | WP-G — rewrite to call `manage()` |
| `TestRemoveWindowClearsFrameState` ("removeWindow leaves Frames alone") | [main_test.go:2016](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L2016) | #18 | WP-G |
| `TestFindWindowIndexAtWithFrame` (hardcodes strip 646, frame 624, gap 22) | [main_test.go:2196](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L2196) | #41 | WP-H |
| `TestCameraXCentersFocusedWindow`, `TestCameraXForManyWindows` (centre ignores frame) | [main_test.go:667](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L667), [:804](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L804) | #41 | WP-H |
| `TestWindowStripWidthMinimized`; minimized hit-area test | [main_test.go:1740](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L1740), [:2238](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L2238) | #41, #43 | WP-H |
| `TestCameraX`, `TestWindowScreenX`, `TestFindWindowIndexAt`, `TestFindWindowIndexAtBoundaries` (hardcoded 646/329/333) | [main_test.go:636](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L636), [:706](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L706), [:549](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L549), [:782](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L782) | #41 (only if unframed math changes) | WP-H |
| `TestStripWidth`, `TestComputeWinWidthConsistency`, `TestCycleWidthRecalculatesWinWidth`; 40 uses of `WinWidth` | [main_test.go:619](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L619), [:1813](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L1813), [:1395](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L1395) | #42 | WP-H |
| `TestLoadConfigInvalidJSON` (lenient reset) | `main_test.go` | #27 | WP-E — keep for startup, add strict reload test |
| hex colour tests accepting 3/8 digits | [main_test.go:96](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L96), [:1314-1315](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L1314-L1315) | #46 | WP-E |

### WP-T — test harness (Wave 2)
- **Shared helpers** in `testhelpers_test.go`: `withTempHome(t)` via `t.Setenv` (replaces 32 copies of `origHome := os.Getenv("HOME")`), one `newTestWM(t, opts…)` (replaces ~19 inline literals and the 6× `wm.WinWidth = …` lines), and merge `mockExecutor` / `recordingExecutor` ([main_test.go:195-209](https://github.com/ramayac/papyrwm/blob/8b5b0../internal/wm/main_test.go#L195-L209)). Fold the 8 `TestRunAutostart*` tests into one table test.
- **Integration harness**: `startXvfb` uses `Xvfb -displayfd` instead of fixed displays `:94`–`:99` + `sleep 500ms`; `newIntegrationWM(t)` builds through `newWM` (#1) and calls `wm.internAtoms()` (extracted by WP-C), so `if wm.xAtom != 0` branches run in tests (#23, #25, #26 can fail). Add `runEventLoop(t, wm)` (goroutine `xevent.Main` + cleanup) so integration tests exercise MapRequest/Unmap/Destroy for real.
- **Fix weak tests**: `TestIntegration_SessionRoundTrip` saves 0 windows (no WM_CLASS) → use `spawnMock`, assert the JSON content. Delete or rewrite: `TestFullscreenStateTracking`, `TestStringsUsage`, `TestAllExportedTypesExist`, `TestVersionVarsExist`, `TestBitmapDataValid`, `TestCloseFocusedWindowWithNilX` (empty body), `TestSaveAndLoadSession` (tests only `encoding/json`), and the 2 `t.Skip` tests.
- **CI and lint**: #45, #47 (CI part); coverage step prints the root-package % and fails below the previous run's value.

---

## Phase 3 — Docs (wiki and docs must be current at every gate)

### Ownership rules
- **Page-specific docs** (one WP's area): the WP agent edits them in its worktree, in the same commit as the code.
- **Shared docs** — `wiki/lessons.md`, `AGENTS.md`, `README.md`, `CHANGELOG.md` — would conflict between parallel worktrees. The WP agent puts the **exact text** for these in its report; the orchestrator applies it at the gate, in the WP's merge commit.
- **`wiki/lessons.md` numbering:** never renumber. New rows take the next free number (#30, #31, …). Renumbering already broke links in `colors.md:91`, `frame-decorations.md:128-130`, `fixplan.md:76,81`.
- **CLAUDE.md §0.8:** each fact has one home. Plan items live here; other pages link to `docker_audit_plan.md#…`, they do not copy items. Remove line counts instead of updating them (they drift).
- **Gate check:** for every function the WP changed, `grep -rn <name> wiki/ README.md AGENTS.md` and read each hit; no stale statement may remain.

### Doc steps per WP

| WP | Edits (agent) | Shared-doc text (orchestrator applies) |
|---|---|---|
| A | new `wiki/docker.md`; `wiki/cursor.md` (xsetroot note, drop "~600 lines" at :117); `wiki/dependencies.md` (Docker, x11vnc, noVNC, xsetroot; `-race` needs cgo/gcc; Go ≥ 1.26 at :134) | README: "Docker desktop" section (3 lines + link); AGENTS.md build commands: `docker-*`, `mock`, `race`, `verify`, `run-debug`, `dev-debug` |
| B | `wiki/docker.md` § Test windows (`papyr-mock` flags table — single home) | AGENTS.md testing philosophy: papyr-mock + `assertRibbonOrder` (link) |
| C | `wiki/frame-decorations.md` createFrame steps (save-set, `CwBorderPixel`, `_NET_FRAME_EXTENTS`, :66-72) | lessons rows: nil Exec (root cause: tests always inject a mock; fix lesson #18 "Spawn hook" → `Executor`), save-set, ARGB `BadMatch` |
| D | `wiki/ipc_plan.md`: status "implemented v1", real `{ok,error,data}` schema, unbuilt commands → "future", decision records for #37 (socket path) and #4 (`stateMu` removed); `wiki/dependencies.md` socat/nc | AGENTS.md "Adding a new IPC command" (snapshot + reply-after-execution, `ipc_test.go` exists, drop the `stateMu.RLock` step at :209); README: `papyrwm-ctl` section; lessons row: IPC race |
| T | — | AGENTS.md "Testing philosophy" (:264-275: event loop now integration-tested, 100 % config claim removed, no test counts); README test commands (:201-209: `-race` needs cgo; `cover-integration` → `go tool cover -html=coverage-integration.out`) |
| E | `wiki/keyboard-mappings.md` (:71 heading, :86-93 add `click_to_focus`, :104-105 bare scroll on background only, :147-149 mouse is configurable); `wiki/colors.md` (#46 rule, :54 reload, :91 lesson link); `wiki/cyclic-width.md` (`width_ratios` configurable, :12, :32-48); `wiki/config_and_session_plan.md` Part 1 → done, correct "transactional" + "read on next keypress" claims | AGENTS.md "Adding a new keybinding" → `registerBindings()`; README autostart examples (:177-179 no shell: drop `~` and `&`, show `sh -c '…'`) + terminals with args; lessons notes on #23, #29 |
| F | `wiki/config_and_session_plan.md` session-write notes (atomic write, `cmdline`) | README session section; lessons row if a bug class is new |
| G | `wiki/frame-decorations.md` (Frame struct `W`,`H`,`ignoreUnmap` :41-45; minimized width :124; lesson links :128-130); `wiki/config_and_session_plan.md` Part 2 → done, drop the class-keyed map design; `wiki/workspaces_plan.md` blocked-by line → "unblocked by #11/#12/#21/#34", reconcile `current_ws` with #34; `wiki/fixplan.md` 2.3/2.4/2.5 status | README :85-86 buttons "Slide window left/right"; lessons #9/#13 marked "regressed, fixed by plan #11"; new rows for unmap counter, ConfigureRequest |
| H | `wiki/margins.md` rewrite for framed geometry (:17-30 diagram with 8 px frame, :44-118); `wiki/cyclic-width.md` table with frame widths; `wiki/keyboard-mappings.md:117-118` threshold; `wiki/fixplan.md` 2.2 | lessons #20/#21 (GC per draw → note what #24 changed); AGENTS.md "Adding a new layout mode" (`windowStripWidth`/`ribbonX`, not `stripWidth`) |
| I (final sweep) | `wiki/mega_plan.md`: annotate A6/C3/C5 with #1/#9/#27/#4/#38, dedupe A3 and B1, one link row to this plan, add homes for #7/#15/#17/#26; `wiki/fixplan.md`: historical header, fix 1.1/3.2/4.3 statuses + `lessons.md#8`/`#7b` anchors; `wiki/paperwm-concepts.md` §3/§4/summary/line 170 + `wontdo` links; `wiki/original-idea.md` H1 + "Historical — v0 prompt"; `wiki/minimap.md` "Removed v1 design" heading; `wiki/wontdo.md` :16, :19; lessons #8 snippet, #19 sync flag, "Files:" lines | AGENTS.md: delete line counts, merge the two file lists (:20-109, :129-167), real wiki index (add `mega_plan`, `ipc_plan`, `config_and_session_plan`, `workspaces_plan`, `docker_audit_plan`, `docker`; remove `plan.md` :164), fix :70, :125, :202, :247, :257-262; README Go 1.26 (:234), project structure (:214-230), `--debug`/`--version`; CHANGELOG: one `## Unreleased` line linking this plan |

---

## Step 0 — Save this plan in the repo (done)

1. `git switch -c feat/docker-desktop-audit-fixes` (from clean `main` at `8b5b0f4`).
2. Plan at `wiki/docker_audit_plan.md` (matches `wiki/ipc_plan.md`, `wiki/workspaces_plan.md` naming).
3. Commit `ecb2090`, draft PR #1.
4. All waves commit on this branch. The tracker above is the progress log; other pages link here and do not copy items.

## Execution — orchestrator + agents

**Orchestrator = main session (Opus).** It does not write feature code. It spawns work
packages (WPs), merges worktrees, runs the gate, applies shared-doc text, ticks the tracker,
does git inline (no git agent — CLAUDE.md §0.5), and reviews each diff before merge. Host has
Docker 29 (Rancher Desktop, arm64), so agents run `make docker-test`.

**Start rule:** the orchestrator starts a wave only after the user says so explicitly.

**Model rule** (CLAUDE.md §0.5): Sonnet by default; Opus only where X11/concurrency semantics
are subtle; Haiku for mechanical work. The orchestrator may move a WP up a model if a Sonnet
agent fails the gate twice, or down one if the WP turns out mechanical.

**Parallelism rule:** WPs in the same wave own *disjoint files/regions* and run with
`isolation: "worktree"` from the current branch head. New tests go into per-area test files.

| Wave | WP | Items | Owns | Agent / model | Why |
|---|---|---|---|---|---|
| 1 | A — Docker | Phase 0, #47 (install, xsetroot), `make mock` | `Dockerfile`, `docker/*`, `.dockerignore`, `Makefile`, docs per Phase 3 | general-purpose / **Sonnet** | Known recipe |
| 1 | B — Mock | Phase 0b | `cmd/papyr-mock/`, `mock_helpers_integration_test.go` | general-purpose / **Sonnet** | Plain xgb client |
| 1 | C — Crash fixes | #1, #2, #5, #6, #7, #8, extract `wm.internAtoms()` | `main.go` (struct literal → `newWM`, atom block, CloseWindow log line), `wm_spawn.go`, `wm_animation.go`, `frame.go` (create/destroy), `crash_test.go`, `crash_integration_test.go` | general-purpose / **Sonnet** | Small local edits |
| 1 | D — IPC | #4, #37, #38, #39, #40, #44 | `ipc.go`, `ipc_test.go`, `papyrwm-ctl`, `handleIPCCommand` + IPC fields/start in `main.go`, snapshot call in `Relayout`, socket line in `Quit` | general-purpose / **Opus** | Concurrency design |
| — | Gate 1 | merge A→B→C→D; docker smoke (R·G·B visible, terminal launches) | | Orchestrator | Base for all later waves |
| 2 | T — Test harness | Phase 2b WP-T, #45, #47 (CI) | `testhelpers_test.go`, `main_test.go`, `main_integration_test.go`, `.github/workflows/ci.yml`, `.golangci.yml` | general-purpose / **Sonnet** | Mechanical refactor with clear rules |
| 2 | F — Session + quit | #31, #32, #33, #35, #36 | `session.go`, `wm_lifecycle.go`, `session_test.go` | general-purpose / **Sonnet** | Local logic |
| — | Gate 2 | merge T→F | | Orchestrator | |
| 3 | E — Bindings + config | #3, #9, #10, #27, #28, #29, #46 | `config.go`, `config_reload.go`, bindings block of `main.go`, `config_test.go`, named tests in `main_test.go` | general-purpose / **Sonnet** | Refactor with clear spec |
| 3 | G — Window lifecycle | #11–#22, #30, #34 | `main.go` (MapRequest → `manage()`, hooks, startup adoption), `frame.go`, `wm_fullscreen.go`, `lifecycle_integration_test.go`, named tests in `main_test.go` | general-purpose / **Opus** | Hardest WP; starts with the #11 probe test |
| — | Gate 3 + review | merge E→G; Opus read-only review (`code-review` skill) of the G diff | | Orchestrator + review agent (**Opus**) | Highest-risk diff |
| 4 | H — Focus / EWMH / layout | #23–#26, #41, #42, #43 | `layout.go`, EWMH block of `main.go`, `wm_animation.go`, `layout_test.go`, named tests in `main_test.go` | general-purpose / **Sonnet** | Precise spec, builds on `manage()` |
| — | Gate 4 | | | Orchestrator | |
| 5 | I — Docs sweep | Phase 3 row I | `wiki/*`, `AGENTS.md`, `README.md`, `CHANGELOG.md` | general-purpose / **Sonnet** | Judgment for §0.8; Haiku drifts |
| — | Final | Verification below; user checks noVNC; PR ready | | Orchestrator | |

**Prompt contract for every WP agent** (orchestrator pastes this + the WP's sections of this plan):
1. Edit only what you own. If you must touch anything else, stop and report.
2. Per item: failing test first, then the fix, then show it passes. Change every test listed for you in Phase 2b in the same commit.
3. Update the page-specific docs listed for your WP in Phase 3. Return the shared-doc text exactly, ready to paste.
4. Before you report: `make test`; `go test -race ./...`; `make docker-test` (includes lint after WP-T) when you touch X code.
5. Match the existing style; no new dependencies; no features beyond the items.
6. Report: commit hash, items done/skipped + reason, test names per item, docs changed, shared-doc text, coverage of touched files before/after, anything surprising (becomes a lessons row).

**Gate (orchestrator, after each wave):**
1. Merge worktrees in table order; resolve conflicts.
2. `make test` → `go test -race ./...` → `make docker-test` (unit + integration + lint in Docker).
3. **Tests current:** each item has a named test; no Phase 2b pinned test still asserts old behaviour; coverage not lower than the previous gate.
4. **Docs current:** apply shared-doc text; run the §Ownership grep check; links resolve (`grep -oE '\]\(\.\./[^)]*' wiki/*.md` → files exist).
5. Read the full diff; tick the tracker; one commit per WP (message ends with `Co-Authored-By: Claude <noreply@anthropic.com>`); push to PR #1.
6. A failed gate goes back to the same agent via `SendMessage` with the output; no new agent unless context is lost.

## Cost estimate

API list prices (2026-10): Opus 5.5 $4 in / $20 out / $0.20 cache read per MTok; Sonnet 5.5
$2 / $10 / $0.20; cache write 1.25× input. Agent sessions are mostly cache reads, so output
tokens dominate. On a Claude subscription there is no per-token bill; the run uses usage limits.

| WP | Model | Estimate |
|---|---|---|
| A Docker | Sonnet | $2–5 |
| B papyr-mock | Sonnet | $3–6 |
| C Crash fixes | Sonnet | $2–5 |
| D IPC | Opus | $6–15 |
| T Test harness | Sonnet | $3–6 |
| F Session + quit | Sonnet | $2–5 |
| E Bindings + config | Sonnet | $2–6 |
| G Window lifecycle | Opus | $15–35 |
| Review of G | Opus | $2–5 |
| H Focus / EWMH / layout | Sonnet | $3–8 |
| I Docs sweep | Sonnet | $2–4 |
| Per-WP doc edits (spread over A–H) | — | $3–6 |
| Orchestrator (5 gates, merges, shared docs) | Opus | $6–16 |
| **Total** | | **≈ $50–120** (plus ~30 % rework contingency → plan for ~$155) |

Wall-clock: ~4–6 h of agent time across 5 waves, plus user review between gates. Size: ~1,000
changed production lines, ~1,500 test lines (incl. harness refactor), ~400 new-file lines, ~25
doc pages touched. The wiki/test audit that produced #43–#47 cost ≈ $2–4.

## Verification

1. `make docker-build && make docker-run` → open [localhost:6080/vnc.html](http://localhost:6080/vnc.html), see red · green · blue mocks left-to-right. `Mod4-Return` opens xterm (proves #1), `Mod4-Shift-c` until empty, then once more — no crash (#2), wheel scrolls inside xterm (#10), slide buttons on green → order becomes green · red · blue (#14 hit-test after `Mod4-w`).
2. `make docker-run-vnc` → `open vnc://localhost:5900` (macOS Screen Sharing).
3. `make docker-test` → full Xvfb integration suite + lint inside the container. New integration tests (all use `papyr-mock`): `assertRibbonOrder` after spawn, slide, drag, session restore; close removes it (#11), minimize keeps it (#12), `kill -9` of papyrwm leaves mocks alive (#7), `-depth 32` mock gets a frame (#8), `-no-delete` mock is killed by close (#13), `-request-size` mock gets synthetic ConfigureNotify (#15), `-fullscreen` mock covers the full screen with no inset (#19), `xrandr --fb 1920x1080` relayouts (#16), `xprop -root _NET_DESKTOP_GEOMETRY` = `1920, 1080` (#25), `xprop -root _NET_SUPPORTING_WM_CHECK` exists (#26).
4. `go test -race ./...` plus the test that hammers `list-windows` while mapping windows (#4).
5. `papyrwm-ctl reload` with a broken `config.json` → non-zero exit, old config kept (#27, #38). `papyrwm-ctl --help` prints usage without a running WM (#44).
6. Coverage: root package ≥ 60 % (Phase 2b target); no touched function at 0 %.
7. Docs: every row of the Phase 3 table done; `AGENTS.md` wiki index lists every file in `wiki/`; no page claims a behaviour the code does not have (spot-check the audit's stale lines).

## Related

- [docker.md](docker.md) — using the Docker desktop and test images
- [lessons.md](lessons.md) — bugs found and their fixes
- [mega_plan.md](mega_plan.md) — earlier roadmap this plan supersedes for execution
