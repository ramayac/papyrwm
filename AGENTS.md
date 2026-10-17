# AGENTS.md — PapyrWM Development Guide

## Project Overview

PapyrWM is a minimalist X11 **paper-style** window manager written in Go.
Windows are arranged in an infinite horizontal ribbon (1D strip). The
"camera" pans to keep the focused window centered on screen — like scrolling
through sheets of paper.

- **Language:** Go 1.26+
- **Display protocol:** X11 (via `jezek/xgb` + `jezek/xgbutil`)
- **Dependencies:** 2 external modules, 0 CGo
- **License:** MIT

## Wiki/Documentation
There is a `wiki/` folder with design notes, evaluation of Wayland, and other documentation, basically all documentation lives there, feel free to add insights after big blunders or work. YOU keep the wiki up to date, not me. I will only update the wiki if I make a big change that breaks something.

## Architecture

```
main.go                       (~770 lines)
├── Version var                   (injected via -ldflags at build time)
├── PapyrWM struct                (core WM state + FullscreenWin + stipplePixmap)
├── main()                        (X connection, event loop, keybinding wiring)
├── Navigation                    (ScrollRight, ScrollLeft, focusAndAnimate)
├── IPC dispatch                  (handleIPCCommand — routes papyrwm-ctl commands)
├── Startup                       (setupRootBackground, initStipple, runAutostart, LoadSession)
├── removeWindow                  (slice management + quitting guard)
└── debugf                        (thread-safe debug logging)

config.go                     (~170 lines)
├── Config / ConfigColors / ConfigKeys / ConfigMouse types
├── DefaultConfig()
├── loadConfig() / configDir()
└── parseHexColour()             (prepends 0xFF alpha for 32-bit visuals)

config_reload.go              (~220 lines)
├── applyConfig()                 (hot-reload: validate → apply colours/gaps → re-grab keys)
└── reregisterKeybindings()       (detach + re-attach all grab-based bindings)

frame.go                      (~330 lines)
├── Frame struct                 (FrameID, ClientID, Minimized)
├── framePattern [8]byte         (checkerboard texture — edit to customise)
├── createFrame()                (create frame window, reparent client, wire events, set _NET_FRAME_EXTENTS)
├── destroyFrame()               (reparent client to root, destroy frame)
├── resizeFrame()                (move/resize frame + reposition client)
├── redrawFrame()                (draw checkerboard + 4 button icons)
├── drawCheckerboard()           (single X11 stipple fill — ~60x faster than per-pixel rectangles)
├── initStipple()                (create reusable depth-1 8×8 stipple pixmap)
├── drawMinimizeIcon()           (dash via PolyFillRectangle)
├── drawCloseIcon()              (X via PolySegment)
├── drawLeftIcon/RightIcon()     (arrows via PolySegment)
├── gcSolid()                    (helper: GC with foreground colour)
└── toggleMinimize() / frameForIndex()

layout.go                     (~280 lines)
├── computeWinWidth / CycleWidth  (cyclic width ratios: 25%→33%→50%→75%)
├── ToggleWider                   (deprecated alias for CycleWidth)
├── windowWidth / windowStripWidth / ribbonX (per-window dynamic ribbon geometry)
├── Layout helpers                 (stripWidth, cameraX, windowScreenX — pure math)
├── Fullscreen support             (Relayout handles fullscreenWin specially)
├── EWMH desktop hints             (setEWMHDesktopHints: viewport, workarea, geometry)
├── findWindowIndexAt()
├── focusWindow()                  (ICCCM WM_TAKE_FOCUS + WM_STATE compliance)
└── Relayout()                     (applies positions/borders via X protocol)

session.go                    (~110 lines)
├── SavedWindow / SessionState types
├── SaveSession()              (saves WM_CLASS + exec + width ratios)
├── LoadSession()              (restores via WM_CLASS matching with bounds-checked FocusIdx)
└── resolveExec()              (_NET_WM_PID → /proc/PID/cmdline fallback)

ipc.go                        (~190 lines)
├── IPCServer struct             (Unix socket listener + accept loop)
├── StartIPC() / Stop()          (lifecycle — remove stale socket, chmod 0600)
├── dispatch()                   (routes read-only vs mutating commands)
├── handleListWindows()          (JSON: windows with IDs, focus, width ratios)
├── handleGetFocused()           (JSON: focused window ID + ratio)
├── postIPCCommand()             (packs command into PAPYRWM_IPC_COMMAND ClientMessage)
└── marshalResp()                (JSON response encoding)

wm_animation.go               (~120 lines)
├── postAnimTick()               (ClientMessage back to main thread)
├── animateTo()                  (spawns background goroutine, EaseOutCubic tween)
└── swapWindows / slideWindowLeft / slideWindowRight

wm_fullscreen.go              (~80 lines)
├── handleNetWMState()           (_NET_WM_STATE_ADD/REMOVE/TOGGLE dispatch)
└── setFullscreen()              (hide/show other windows on toggle)

wm_lifecycle.go               (~170 lines)
├── CloseFocusedWindow()         (sends WM_DELETE_WINDOW)
├── sendDeleteWindow()           (WM_PROTOCOLS check → graceful or KillClient)
├── ensureWMDeleteWindow()       (adds WM_DELETE_WINDOW to WM_PROTOCOLS)
├── Quit()                       (async grace period — AfterFunc 2s timer)
└── ClearSession()               (close all, delete session.json, reset)

wm_spawn.go                   (~70 lines)
├── Executor interface           (Exec method — mockable for tests)
├── OSExecutor                   (real exec.Command with cleaned env)
├── buildSpawnEnv()              (strips WAYLAND/DISPLAY leaks, preserves DBUS)
└── spawn()                      (package-level fallback)

anim/
└── anim.go                   (zero-dependency float64 tween engine)
    ├── Tween struct           (~60fps ticks via channel)
    ├── Easing functions        (Linear, EaseOutCubic, EaseInCubic, etc.)
    └── anim_test.go           (9 tests, 100% coverage)
```

### Key design decisions

| Decision | Rationale |
|---|---|
| X11 not Wayland | Wayland requires wlroots (C), compositing, ~10x code. See `wiki/wontdo.md`. |
| Paper-strip layout | Each window = configurable screen width (cyclic: 25%→33%→50%→75%), horizontal ribbon |
| Camera model | `cameraX()` centers focused window; animation interpolates between positions |
| Animation engine | Internal `anim/` package — 0 deps, testable, reusable for zoom/flip/pan |
| Reparenting WM | Each client wrapped in a frame window with 8px border, checkerboard texture, corner buttons |
| Stipple fill | Checkerboard drawn via single X11 stipple fill — replaces ~60K per-pixel rectangles per redraw |
| Native X11 drawing | `PolyFillRectangle`/`PolySegment` for icons — avoids `CopyPlane` depth mismatch |
| Config as JSON | `~/.config/papyrwm/config.json` — gap, borders, colors, keybindings, terminals, runners, animation |
| Session persistence | `~/.config/papyrwm/session.json` — WM_CLASS + exec + width ratios, restored via WM_CLASS matching |
| Autostart | `~/.config/papyrwm/autostart` — one command per line, `#` comments |
| Environment sanitization | `buildSpawnEnv()` strips DISPLAY, WAYLAND_DISPLAY, D-Bus to prevent leaks |
| No external runner | Uses `dmenu_run` / `rofi` / `wofi` — configurable via `runners` list, follows Unix philosophy |
| Fullscreen support | `_NET_WM_STATE_FULLSCREEN` toggling with hide/show of other windows |

## File structure

```
PapyrWM/
├── main.go                       # Core WM (~550 lines)
├── config.go                     # Config types & loading (~170 lines)
├── layout.go                     # Layout math & Relayout (~280 lines)
├── frame.go                      # Frame decorations (~330 lines)
├── session.go                    # Session persistence (~110 lines)
├── main_test.go                  # Unit tests
├── main_integration_test.go      # Xvfb integration tests (3 tests)
├── anim/
│   ├── anim.go                   # Tween engine (~117 lines)
│   └── anim_test.go              # Tween tests (9 tests)
├── .github/
│   └── workflows/
│       └── ci.yml                # CI/CD pipeline
├── Makefile                      # Build, test, dev, coverage targets
├── go.mod / go.sum               # Go module
├── LICENSE                       # MIT License
├── CHANGELOG.md                  # Links to wiki for detailed history
├── wiki/
│   ├── colors.md                 # Colour config reference
│   ├── cursor.md                 # Mouse cursor documentation
│   ├── cyclic-width.md           # Cyclic width ratios feature doc
│   ├── dependencies.md           # Dependency reference
│   ├── fixplan.md                # Enhancement & fix plan
│   ├── frame-decorations.md      # Frame system: reparenting, buttons, checkerboard
│   ├── keyboard-mappings.md      # Keybinding & mouse reference
│   ├── lessons.md                # Bugs discovered, root causes, fixes
│   ├── margins.md                # Gap & border documentation
│   ├── minimap.md                # ❌ Removed feature (historical)
│   ├── original-idea.md          # Original design document
│   ├── paperwm-concepts.md       # PaperWM concept evaluation
│   └── wontdo.md                 # Why not Wayland
├── plan.md                       # Original design document
├── AGENTS.md                     # This file
└── README.md                     # User-facing documentation
```

## Build & development commands

```bash
make build              # Compile to ./bin/papyrwm
make mock               # Compile test mock client to ./bin/papyr-mock
make run                # Run on DISPLAY=:1
make run-debug          # Run on DISPLAY=:1 with debug log
make test-xephyr        # Start nested Xephyr at 1280x720 on :1
make dev                # Build + Xephyr + run (full dev cycle)
make dev-debug          # Build + Xephyr + run in debug mode
make clean              # Remove bin/

# Testing & quality
make test               # Unit tests (no X needed)
make race               # Run tests with Go data race detector
make lint               # Run golangci-lint v2 using Docker test image
make verify             # Verify go.mod integrity
make coverage           # Unit test coverage report
make cover-html         # Open coverage in browser
make test-integration   # Xvfb integration tests (needs xvfb)
make cover-integration  # Combined unit + integration coverage

# Docker desktop & test environment
make docker-build       # Build novnc, vnc, and test Docker images
make docker-run         # Run browser desktop (http://127.0.0.1:6080/vnc.html)
make docker-run-vnc     # Run plain VNC desktop (127.0.0.1:5900)
make docker-test        # Run test suite inside Docker test container

# Install (requires root/sudo for /usr/local/bin and /usr/share/xsessions)
sudo make install       # Install to /usr/local/bin (papyrwm + papyrwm-ctl) + XSession .desktop
sudo make install-dev   # Install with --debug mode desktop entry
sudo make uninstall     # Remove installation
```

## How to add a feature

### Adding a new keybinding

1. Add the key string to `ConfigKeys` in `config.go`
2. Add a default in `DefaultConfig()` in `config.go`
3. Wire the `keybind.KeyPressFun(...)` handler in `main()`
4. Update the keybinding table in `README.md`

### Adding a new width ratio

1. Add the ratio to the `widthRatios` slice in `layout.go`
2. Update `wiki/cyclic-width.md` with the new preset
3. Add a test in `TestCycleWidth` verifying the new position

### Adding a new IPC command

1. Add the command to the `switch` in `ipc.go`'s `dispatch()` method (read-only) or `main.go`'s `handleIPCCommand()` (mutating)
2. For read-only commands: add a handler method on `IPCServer`, read from `wm.ipcSnap.Load()`, marshal JSON response
3. For mutating commands: pack the command and request ID into `PAPYRWM_IPC_COMMAND` via `postIPCCommand()` — the main event loop executes it safely and returns results
4. Add the command to `papyrwm-ctl`'s help text and case statement
5. Add a test in `ipc_test.go` (or `main_test.go` for event-loop commands)

### Adding a new config option (with hot-reload support)

1. Add field to `Config` struct in `config.go`
2. Set default in `DefaultConfig()`
3. Add validation in `applyConfig()` in `config_reload.go`
4. Add re-application logic in `applyConfig()` (update `wm.Cfg.Xxx`, trigger side effects)
5. If the option affects keybindings, add to `ConfigKeys` and `reregisterKeybindings()`
6. Document in `README.md`

### Changing the config reload behaviour

1. Edit `applyConfig()` in `config_reload.go` — the phased approach (validate → apply → re-grab keys) is the standard
2. If a new setting requires re-grabbing keys, set `keysChanged = true`
3. If a new setting requires visual refresh, add to the Phase 3/4 sections
4. Config reload is triggered by `papyrwm-ctl reload` (IPC command → ClientMessage → event loop)

### Adding a new animation (zoom, flip, etc.)

1. Use `anim.New(start, end, duration, easing)` from `papyrwm/anim`
2. Range over `tw.C` and call `tw.Value()` each tick
3. Apply the interpolated value to your property
4. Add easing functions to `anim/anim.go` if needed

```go
tw := anim.New(0, 1, 200*time.Millisecond, anim.EaseOutCubic)
for range tw.C {
    scale := tw.Value()
    // apply scale to window rendering
}
```

### Adding a new layout mode

1. Modify `stripWidth()`, `cameraX()`, `windowScreenX()` in `layout.go`
2. These are pure math — add tests in `main_test.go` first
3. Update `Relayout()` if window geometry changes

### Changing the frame checkerboard pattern

1. Edit the `framePattern` array in `frame.go`
2. Each byte is one row of 8 pixels (MSB left, 1 = foreground colour)
3. The pattern tiles across all 4 frame border strips

### Adding a new config option

1. Add field to `Config` struct
2. Set default in `DefaultConfig()`
3. Read from `cfg` in the relevant function
4. Document in README.md

## Testing philosophy

- **Pure functions** (config, layout math, navigation logic) → 100% unit tested
- **X-dependent code** (Relayout, SaveSession, setupRootBackground) → Xvfb integration tests
- **Event loop** (main) → manual testing via `make dev` with Xephyr or Docker desktop
- **Animation** → unit tested in `anim/` package, visually verified in Xephyr / Docker
- **Visual & test clients** → [`papyr-mock`](wiki/docker.md#test-windows-papyr-mock) for distinguishable windows and `assertRibbonOrder` for geometric & color verification

### Running tests without X

```bash
make test          # All unit tests pass without an X server
```

### Running integration tests

```bash
sudo apt install xvfb
make cover-integration
```

## Configuration reference

See `README.md` for the full config.json schema with defaults.

## Known limitations

1. **No multi-monitor support** — single screen only
2. **No virtual desktops/workspaces** — one infinite ribbon
3. **No compositing** — no transparency, shadows, or vsync
4. **Complex apps in Xephyr** — Firefox/VSCode may need `--new-instance` flags
5. **Event loop is blocking** — `xevent.Main()` runs synchronously
6. **Frame decorations eat into client area** — 16px total (8px top + 8px bottom) subtracted from `windowHeight()`
