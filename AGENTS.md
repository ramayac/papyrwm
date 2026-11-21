# AGENTS.md — PapyrWM Development Guide

## Project Overview

PapyrWM is a minimalist X11 **paper-style** window manager written in Go.
Windows are arranged in an infinite horizontal ribbon (1D strip). The
"camera" pans to keep the focused window centered on screen — like scrolling
through sheets of paper.

- **Language:** Go 1.27+
- **Display protocol:** X11 (via `jezek/xgb` + `jezek/xgbutil`)
- **Dependencies:** 3 direct modules (`jezek/xgb`, `jezek/xgbutil`, `golang.org/x/image`) + indirect `x/sys`, `x/text`; 0 CGo
- **License:** MIT

## Wiki/Documentation
There is a `wiki/` folder with design notes, evaluation of Wayland, and other documentation, basically all documentation lives there, feel free to add insights after big blunders or work. YOU keep the wiki up to date, not me. I will only update the wiki if I make a big change that breaks something.

The wiki follows the `wiki-engine` contract (`.wikirc`, [wiki/prologue/schema.md](wiki/prologue/schema.md)): every page needs YAML front matter (`status`: planned/current/legacy/deprecated, plus `description`), must be listed in `wiki/index.md` and link to related pages. Append a dated entry to `wiki/prologue/log.md` and keep `wiki-engine lint` clean.

## Architecture

```
cmd/papyrwm/main.go
├── Version var                   (injected via -ldflags at build time)
├── PapyrWM struct                (core WM state + FullscreenWin + stipplePixmap)
├── main()                        (X connection, event loop, keybinding wiring)
├── Navigation                    (ScrollRight, ScrollLeft, focusAndAnimate)
├── IPC dispatch                  (handleIPCCommand — routes papyrwm-ctl commands)
├── Startup                       (setupRootBackground, initStipple, runAutostart, LoadSession)
├── removeWindow                  (slice management + quitting guard)
└── debugf                        (thread-safe debug logging)

internal/wm/config.go
├── Config / ConfigColors / ConfigKeys / ConfigMouse types
├── DefaultConfig()
├── loadConfig() / configDir()
└── parseHexColour()             (prepends 0xFF alpha for 32-bit visuals)

internal/wm/config_reload.go
├── applyConfig()                 (hot-reload: validate → apply colours/gaps → re-grab keys)
└── reregisterKeybindings()       (detach + re-attach all grab-based bindings)

internal/wm/theme.go
├── Theme / ConfigAppearance     (win31 default; windowmaker; explicit papyr legacy)
├── loadThemeFile()              (user ~/.config/papyrwm/theme/<name>.json → embedded theme/<name>.json)
├── resolveTheme()               (style metrics + colour precedence: appearance.colors > legacy colors > theme file)
├── setTheme()                   (commits palette to BgColor/BorderActive/BorderInactive)
├── ConfigButtons / buttonZones  (configurable control placement: title/bottom × left/right zones)
└── layout()                     (shared extents/client/title/control geometry per style)

internal/wm/theme_draw.go         (native bevels, controls and core-font titles; win31 + windowmaker renderers)

theme/                            (package theme: go:embed of papyr.json, win31.json, windowmaker.json — ALL colours live here)
internal/wm/title.go              (caption font prepare/reuse, title fallback/cache/updates, Unicode normalization)

internal/wm/text.go               (ALL text rendering: one place for both backends)
├── ConfigFont / fontSpec / resolveFont()  (appearance > theme > defaults; off = core `fixed`)
├── loadFontData() / newFace()   (bundled Go Regular or absolute .ttf/.otf ≤16 MiB)
├── titleFont: height/fit/measure (core: ASCII + `?`; TrueType: runes, U+FFFD, `...`)
├── renderLabel / encodeZPixmap / imageTiles (Go raster → visual-encoded PutImage tiles)
├── openTextFont() / closeTextFont() (sole owners of font open/close; safe when X is dead)
└── drawText()                    (core ImageText8 or TrueType text-band upload, clipped)

internal/wm/theme_picker.go       (Super+T popup; owns its OWN titleFont, never the caption font)

internal/wm/frame.go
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

internal/wm/layout.go
├── CycleWidth                    (cyclic width ratios: 25%→33%→50%→75%)
├── cameraTarget / cameraX        (single camera formula for static + animated pan)
├── windowWidth / windowStripWidth / ribbonX (per-window dynamic ribbon geometry)
├── Layout helpers                 (windowScreenX/windowScreenY/windowHeight/windowClientHeight — pure math)
├── Fullscreen support             (Relayout handles fullscreenWin specially)
├── EWMH desktop hints             (setEWMHDesktopHints: viewport, workarea, geometry)
├── findWindowIndexAt()
├── focusWindow()                  (ICCCM WM_TAKE_FOCUS + WM_STATE compliance)
└── Relayout()                     (applies positions/borders via X protocol)

internal/wm/session.go
├── SavedWindow / SessionState types
├── SaveSession()              (saves WM_CLASS + exec + width ratios)
├── LoadSession()              (restores via WM_CLASS matching with bounds-checked FocusIdx)
└── resolveExec()              (_NET_WM_PID → /proc/PID/comm fallback)

internal/wm/ipc.go
├── IPCServer struct             (Unix socket listener + accept loop)
├── StartIPC() / Stop()          (lifecycle — remove stale socket, chmod 0600)
├── dispatch()                   (routes read-only vs mutating commands)
├── handleListWindows()          (JSON: windows with IDs, focus, width ratios)
├── handleGetFocused()           (JSON: focused window ID + ratio)
├── postIPCCommand()             (packs command into PAPYRWM_IPC_COMMAND ClientMessage)
└── marshalResp()                (JSON response encoding)

internal/wm/wm_animation.go
├── postAnimTick()               (ClientMessage back to main thread)
├── animateTo()                  (spawns background goroutine, EaseOutCubic tween)
└── swapWindows / slideWindowLeft / slideWindowRight

internal/wm/wm_fullscreen.go
├── handleNetWMState()           (_NET_WM_STATE_ADD/REMOVE/TOGGLE dispatch)
└── setFullscreen()              (hide/show other windows on toggle)

internal/wm/wm_lifecycle.go
├── CloseFocusedWindow()         (sends WM_DELETE_WINDOW)
├── sendDeleteWindow()           (WM_PROTOCOLS check → graceful or KillClient)
├── ensureWMDeleteWindow()       (adds WM_DELETE_WINDOW to WM_PROTOCOLS)
├── Quit()                       (async grace period — AfterFunc 2s timer)
└── ClearSession()               (close all, delete session.json, reset)

internal/wm/wm_spawn.go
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
| Reparenting WM | Windows 3.11-inspired win31 frames by default; Window Maker-inspired windowmaker; explicit papyr retains the 8px checkerboard |
| Themes as JSON | `theme/*.json` embedded in the binary; users override/add themes in `~/.config/papyrwm/theme/` |
| Theme implementation | Native X11 bevels, shared geometry; text via `drawText` (core `fixed` font by default) |
| TrueType text | Opt-in pure-Go (`x/image`) raster + `PutImage`; no Xft/fontconfig/CGo. Off must stay a first-class mode |
| Stipple fill | Checkerboard drawn via single X11 stipple fill — replaces ~60K per-pixel rectangles per redraw |
| Native X11 drawing | `PolyFillRectangle`/`PolySegment` for icons — avoids `CopyPlane` depth mismatch |
| Config as JSON | `~/.config/papyrwm/config.json` — theme name, gap, borders, keybindings, terminals, runners, animation (colours live in theme files) |
| Session persistence | `~/.config/papyrwm/session.json` — WM_CLASS + exec + width ratios, restored via WM_CLASS matching |
| Autostart | `~/.config/papyrwm/autostart` — one command per line, `#` comments |
| Environment sanitization | `buildSpawnEnv()` strips DISPLAY/WAYLAND vars while preserving DBus variables |
| No external runner | Uses `dmenu_run` / `rofi` / `wofi` — configurable via `runners` list, follows Unix philosophy |
| Fullscreen support | `_NET_WM_STATE_FULLSCREEN` toggling with hide/show of other windows |

## File structure

```
PapyrWM/
├── cmd/
│   ├── papyrwm/
│   └── papyr-mock/
├── internal/
│   └── wm/                       # Themes, frames, layout, configuration and tests
├── theme/                        # Built-in theme JSON files (go:embed)
│   ├── embed.go
│   ├── papyr.json
│   ├── win31.json
│   └── windowmaker.json
├── testdata/config-matrix/       # Gap/width/animation configs for TestIntegration_ConfigMatrix
├── anim/
│   ├── anim.go
│   └── anim_test.go
├── .github/workflows/ci.yml
├── Makefile
├── THIRD_PARTY_NOTICES           # x/image + Go font BSD notices (installed to share/doc)
├── go.mod / go.sum
├── CHANGELOG.md
├── README.md
└── wiki/                         # wiki-engine managed: run `wiki-engine lint` after edits
    ├── README.md / index.md      # wiki rules and page catalog (keep index.md updated)
    ├── prologue/                 # schema, repo-map, phases, log (append-only)
    ├── operations/               # ingest / query / lint workflows
    ├── screenshots/              # theme preview PNGs
    ├── audit003.md
    ├── audit004.md
    ├── audit005.md
    ├── colors.md
    ├── config_and_session_plan.md
    ├── cursor.md
    ├── cyclic-width.md
    ├── dependencies.md
    ├── docker.md
    ├── docker_audit_plan.md
    ├── frame-decorations.md
    ├── functional_core_plan.md
    ├── ipc_plan.md
    ├── keyboard-mappings.md
    ├── lessons.md
    ├── margins.md
    ├── minimap.md
    ├── niri-comparison.md
    ├── paperwm-concepts.md
    ├── retro-ui-plan.md
    ├── test001.md
    ├── truetype-font-plan.md
    ├── wontdo.md
    └── workspaces_plan.md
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
make check              # Full local guardrail suite (verify, vet, CGO_ENABLED=0 build, race tests, wiki lint)
make test               # Unit tests (no X needed)
make race               # Run tests with Go data race detector
make lint               # Run golangci-lint v2 using Docker test image
make verify             # Verify go.mod integrity
make coverage           # Unit test coverage report
make cover-html         # Open coverage in browser
make test-integration   # Xvfb integration tests (needs xvfb)
make test-integration-race # Xvfb integration tests with Go race detector
make test-matrix        # Config matrix integration tests
make test-matrix-ci     # Reduced matrix checks for fast CI feedback
make test-matrix-artifacts # Matrix tests + viewport/panorama screenshot artifacts
make theme-snapshots    # Screenshot/frame close-up/collapsed PNGs per theme/*.json → test-artifacts/themes/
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

1. Add the key string to `ConfigKeys` in `internal/wm/config.go`
2. Add a default in `DefaultConfig()` in `internal/wm/config.go`
3. Register the binding in `registerBindings()` (`internal/wm/config_reload.go`)
4. Update the keybinding table in `README.md`

### Adding a new width ratio

1. Add the ratio to the `widthRatios` slice in `internal/wm/layout.go`
2. Update `wiki/cyclic-width.md` with the new preset
3. Add a test in `TestCycleWidth` verifying the new position

### Adding a new IPC command

1. Add the command to the `switch` in `internal/wm/ipc.go`'s `dispatch()` method (read-only) or `handleIPCCommand()` (mutating)
2. For read-only commands: add a handler method on `IPCServer`, read from `wm.ipcSnap.Load()`, marshal JSON response
3. For mutating commands: `postIPCCommand()` stores `ipcCall{cmd, reply}` in `wm.ipcPending` and sends only `reqID` in `PAPYRWM_IPC_COMMAND` — the main event loop executes it safely and returns results
4. Add the command to `papyrwm-ctl`'s help text and case statement
5. Add a test in `internal/wm/ipc_test.go`

### Adding a new config option (with hot-reload support)

1. Add field to `Config` struct in `internal/wm/config.go`
2. Set default in `DefaultConfig()`
3. Add validation in `applyConfig()` in `internal/wm/config_reload.go`
4. Add re-application logic in `applyConfig()` (update `wm.Cfg.Xxx`, trigger side effects)
5. If the option affects keybindings, add to `ConfigKeys` and `reregisterKeybindings()`
6. Document in `README.md`

### Changing the config reload behaviour

1. Edit `applyConfig()` in `internal/wm/config_reload.go` — the phased approach (validate → apply → re-grab keys) is the standard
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

1. Modify `windowStripWidth()`, `ribbonX()`, and related geometry helpers in `internal/wm/layout.go`
2. These are pure math — add tests in `internal/wm/main_test.go` first
3. Update `Relayout()` if window geometry changes

### Adding a theme

**New colours only** (no code): add `theme/<name>.json` with an existing
`style` (`papyr`, `win31`, `windowmaker`), `titlebar_height`, optional `buttons` placement and all 11 colour
roles. `TestBuiltinThemeFilesComplete` and `TestIntegration_ThemeScreenshots`
pick it up automatically; run `make theme-snapshots` to eyeball it. Users can do the same in `~/.config/papyrwm/theme/`.

**New style** (new geometry/renderer):

1. Add the style's metrics/validation in `resolveThemeWith()` and its layout in
   `minWidth()`/`layout()` in `internal/wm/theme.go`; add `theme/<style>.json`.
2. Use the shared layout for drawing and hit-testing; do not hard-code offsets
   in event closures or synthetic ConfigureNotify.
3. Reuse native primitives in `internal/wm/theme_draw.go`; prepare resources
   before committing a live reload.
4. Add pure geometry/config tests and real managed-frame tests in
   `internal/wm/theme_integration_test.go`; include them in matrix selectors.
5. Update README, frame/color/margin docs and `wiki/retro-ui-plan.md`.

`win31` is the default for omitted themes, even in existing configurations.
Only explicit `papyr` selects the legacy appearance. Never hard-code colours in
Go — expected colours in tests come from the resolved palette.
Text goes through `drawText` in `text.go` only. With the default core font,
characters outside printable ASCII display as `?`; with TrueType, glyphs the
face lacks render as U+FFFD. `Frame.Title` keeps the original Unicode; the
substitution happens when drawing. Theme choice never rewrites toolkit settings.

### Font rules

- TrueType is **opt-in**: never enable it in a built-in theme as a side effect.
- Fonts never change geometry. Caption fit is `ascent + descent + 4 ≤ height`;
  reject too-tall fonts with the required height.
- Open/close fonts only via `openTextFont`/`closeTextFont`. Caption and picker
  fonts are separate instances. Prepare replacements in `prepareConfig`, commit
  in `commitConfig`, and release via `preparedConfig.release` on any failure.
- Startup with a broken enabled font falls back to the core font (then `papyr`);
  live reload/picker failures keep the old state.
- Do not upload over decoration pixels: TrueType writes only the text band.

### Changing the frame checkerboard pattern

1. Edit the `framePattern` array in `internal/wm/frame.go`
2. Each byte is one row of 8 pixels (MSB left, 1 = foreground colour)
3. The pattern tiles across all 4 frame border strips

### Adding a new config option

1. Add field to `Config` struct
2. Set default in `DefaultConfig()`
3. Read from `cfg` in the relevant function
4. Document in README.md

## Guardrails & Harness

Keep these active guardrails green before every push:

- **`make check`**: runs `go mod verify`, `go vet ./...`, `CGO_ENABLED=0 go build ./...`, `go test -count=1 -race ./...`, and `wiki-engine lint`.
- **Race-detected integration tests**: CI and `make test-integration-race` run Xvfb integration tests with `-race` (`go test -race -tags=integration -timeout=120s ./...`).
- **Static zero-CGo builds**: `Makefile` (`build`, `mock`, `check`) and CI enforce `CGO_ENABLED=0`; `TestGuardrail_ZeroCGo` rejects any `import "C"`.
- **Dependency budget**: `TestGuardrail_DependencyBudget` (`internal/wm/guardrails_test.go`) enforces ≤ 3 direct Go modules in `go.mod`.
- **Goroutine & resource leak checks**: `assertNoGoroutineLeak` (in `anim/anim_test.go` and `internal/wm/testhelpers_test.go`) and `assertCleanWMState` (`internal/wm/testhelpers_test.go`) verify background goroutines, IPC sockets, decoration resources, and per-window maps are cleanly released.
- **CI static & security checks**: `.github/workflows/ci.yml` runs `golangci-lint` v2 and `govulncheck` on every PR.

## Testing philosophy

- **Pure functions** (config, layout math, navigation logic) → 100% unit tested
- **X-dependent code** (Relayout, SaveSession, setupRootBackground) → Xvfb integration tests
- **Event loop** (main) → integration-tested in Xvfb, plus manual checks via `make dev`
- **Animation** → unit tested in `anim/` package, visually verified in Xephyr / Docker
- **Visual & test clients** → [`papyr-mock`](wiki/docker.md#test-windows-papyr-mock) for distinguishable windows and `assertRibbonOrder` for geometric & color verification

### X11 screenshot fixtures

- Initialize the root with `setupRootBackground()` before capturing a themed desktop.
- Give every dummy client an explicit `CwBackPixel` before mapping, or run a
  client repaint handler. Bare `xwindow.Create()` clients have undefined contents;
  resize/reparent/theme changes can expose stale black, grey or gold pixels.
  Theme drawing must not paint over client interiors to hide a broken fixture.
- Drain X events with the existing test pump before capture; do not use sleeps.
- Assert desktop palette pixels and client fill pixels, including after resize,
  fullscreen and theme reload, rather than only checking decoration pixels.
- Label captures by phase (`-initial`, `-pressed`, `-collapsed`, `-final-state`).
  Deferred captures show the final mutated scenario, not necessarily the theme
  named by the subtest. Use `make theme-snapshots` for representative previews.
- Regenerate and visually inspect affected screenshots; a passing test alone
  does not establish that its visual artifacts are useful or correctly labeled.
- Write captures with `writeArtifactPNG` only. Relative `PAPYRWM_TEST_ARTIFACT_DIR`
  values (and the default `test-artifacts/screenshots`) resolve from the
  project root via `artifactDir()`, never the package dir `go test` runs in.
- Every capture written through `screenshotOnExit`/`panoramaOnExit`/
  `logLayoutMetadata` gets a JSON file with the same base name
  (`foo.png` → `foo.json`). It records screen, theme extents, gap,
  border, camera, focus, panorama crop strips, and per window: ribbon order,
  title, framed/minimized/fullscreen, expected vs actual outer rect (from X),
  client rect, screen margins and gap to the next window, plus `warnings`.
  Read it before measuring pixels by hand.
- Call `assertLayoutClean(t, X, wm)` after layout in new visual tests; it fails
  on asymmetric top/bottom margins, unexpected inter-window gaps, or X geometry
  differing from the layout math.
- Mock-client tests that set `wm.Windows` directly have **unframed** windows;
  use `windowClientHeight(idx)` (not `windowHeight()`) for expected heights.
- `papyr-mock` names map to colours; unknown names render grey `#888888`.
  The single source is `internal/mockcolors` (used by `papyr-mock` and the
  tests). Never duplicate it. `assertRibbonOrder` fails on missing or wrong colours.
- Text visual tests run each case with TrueType **off and on** and label
  captures `...-truetype-off` / `...-truetype-on`. Prove the backend with
  `assertTextBackend`/`assertCaptionBackend` (core = only fg/bg pixels,
  TrueType = blended pixels), not palette checks alone. Never depend on
  system fonts; use the bundled face or a test-written font file.

### No duplicated code (production or tests)

Reuse the existing single source instead of copying:

- Style names: `stylePapyr`/`styleWin31`/`styleWindowMaker` and
  `defaultThemeName` in `theme.go`. Never use raw `"win31"` etc. in Go code.
- Config paths: `userConfigDir()` (no mkdir), `configDir()` (mkdir).
- Keys and mouse bindings: add entries to the tables in `registerBindings()`.
- Root ClientMessages: add a `case` to the single dispatcher in `main.go`.
- Window teardown: `unmanage(win)`.
- Integration setup: `startMockDesktop(t, cfg)` (Xvfb + WM + background),
  `newIntegrationWM[With]`, screen size `xvfbWidth`/`xvfbHeight`.
- Pixels: `grabRoot`/`captureRoot` for screenshots, `pixelAt` + `rgb` for
  single pixels. Do not write another `GetImage` decoder.
- Integration test selection for matrix targets: `MATRIX_TESTS` in the Makefile.
- Variants of the same test belong in one table-driven test with subtests.
- Check with `go run github.com/mibk/dupl@latest -t 35 -plumbing .`. The papyr
  versus retro icon glyphs (`frame.go` / `theme_draw.go`) are intentionally
  separate because they render differently.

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
Use `PAPYRWM_CONFIG_PATH` to override the config file path for controlled test runs.

## Known limitations

1. **No multi-monitor support** — single screen only
2. **No virtual desktops/workspaces** — one infinite ribbon
3. **No compositing** — no transparency, shadows, or vsync
4. **Complex apps in Xephyr** — Firefox/VSCode may need `--new-instance` flags
5. **Event loop is blocking** — `xevent.Main()` runs synchronously
6. **No text shaping** — TrueType draws runes without shaping/bidi/fallback; Go Regular lacks CJK
7. **Frame decorations eat into client area** — theme top/bottom extents are subtracted from `windowHeight()` (52px for default win31, 16px for explicit papyr).
