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

The wiki follows the `wiki-engine` contract (`.wikirc`, [wiki/prologue/schema.md](wiki/prologue/schema.md)): every page needs the YAML front matter that `wiki-engine schema` prints (`id`, `title`, `type`, `lifecycle`: current/wip/planned/legacy/superseded, `description`, `created`, `updated`, `tags`, and `sources` for current pages), must be listed in `wiki/index.md` and link to related pages. Append a dated entry to `wiki/prologue/log.md` and keep `wiki-engine lint` clean.

## Architecture

```
cmd/papyrwm/main.go
├── Version / Commit / BuildTime  (injected via -ldflags at build time)
└── main()                        (calls wm.Run)

internal/wm/main.go
├── Version / Commit / BuildTime  (set by Run from the cmd/papyrwm values)
├── PapyrWM struct                (core WM state + FullscreenWin + stipplePixmap)
├── Run()                         (flags, X connection, root event handlers, startup, xevent.Main)
├── newWM() / internAtoms()       (state constructor; ICCCM/EWMH atom cache)
├── installSignalShutdown()       (SIGINT/SIGTERM → posts the "quit" IPC command to the event loop)
├── Navigation                    (ScrollRight, ScrollLeft, focusAndAnimate)
├── handleIPCCommand()            (runs mutating papyrwm-ctl commands on the event loop)
├── publishIPCSnapshot()          (atomic snapshot read by list-windows / get-focused)
├── manageWindow / unmanage       (frame a client; destroy its frame and remove it)
├── handleUnmapNotify / handleDestroyNotify / adoptExistingWindows
├── sendSyntheticConfigure / sendFrameConfigure (synthetic ConfigureNotify to clients)
├── removeWindow                  (slice management + quitting guard)
├── Startup                       (setupRootBackground, runAutostart)
└── debugf                        (thread-safe debug logging)

internal/wm/config.go
├── Config / ConfigColors / ConfigKeys / ConfigMouse types
├── DefaultConfig() / fillConfigDefaults()
├── loadConfig() / reloadConfig() / parseConfig() (both load paths parse via parseConfig)
├── validateWidthRatios()
├── userConfigDir() / configDir() / configPath()
└── parseHexColour()             (prepends 0xFF alpha for 32-bit visuals)

internal/wm/config_reload.go
├── applyConfig()                 (hot-reload: prepareConfig → commitConfig)
├── prepareConfig() / preparedConfig.release() (validate, open replacement fonts; release on failure)
├── commitConfig()                (apply palette/fonts/gaps/ratios; re-grab keys if Keys/Mouse changed)
└── registerBindings()            (table-driven key + mouse bindings; used at startup and reload)

internal/wm/theme.go
├── Theme / ConfigAppearance     (win31 default; windowmaker; explicit papyr legacy)
├── loadThemeFile()              (user ~/.config/papyrwm/theme/<name>.json → embedded theme/<name>.json)
├── resolveTheme()               (style metrics + colour precedence: appearance.colors > legacy colors > theme file)
├── setTheme()                   (commits palette to BgColor/BorderActive/BorderInactive)
├── ConfigButtons / buttonZones  (configurable control placement: title/bottom × left/right zones)
└── layout()                     (shared extents/client/title/control geometry per style)

internal/wm/theme_draw.go         (native bevels, controls and caption text via drawText; win31 + windowmaker renderers)

theme/                            (package theme: go:embed of *.json — papyr, win31, windowmaker, dark-plus, motif; ALL colours live here)
internal/wm/title.go              (caption font prepare/reuse, title fallback/cache/updates, Unicode normalization)

internal/wm/text.go               (ALL text rendering: one place for both backends)
├── ConfigFont / fontSpec / resolveFont()  (appearance > theme > defaults; off = core `fixed`)
├── loadFontData() / newFace()   (bundled Go Regular or absolute .ttf/.otf ≤16 MiB)
├── titleFont: height/fit/measure (core: ASCII + `?`; TrueType: runes, U+FFFD, `...`)
├── renderLabel / encodeZPixmap / imageTiles (Go raster → visual-encoded PutImage tiles)
├── openTextFont() / closeTextFont() (sole owners of font open/close; safe when X is dead)
└── drawText()                    (core ImageText8 or TrueType text-band upload, clipped)

internal/wm/theme_picker.go       (Super+T popup; owns its OWN titleFont, never the caption font)
internal/wm/theme_selection.go    (availableThemes, themeConfigData/saveThemeSelection atomic config patch, transactional selectTheme)

internal/wm/frame.go
├── Frame struct                 (frame/client IDs, geometry, title, Minimized, press state, focus hints — see frame.go)
├── framePattern [8]byte         (checkerboard texture — edit to customise)
├── createFrame()                (create frame window, reparent client, wire events, set _NET_FRAME_EXTENTS)
├── destroyFrame()               (reparent client to root, destroy frame)
├── resizeFrame()                (move/resize frame + reposition client)
├── redrawFrame()                (papyr: checkerboard + 4 button icons; other styles call redrawRetroFrame)
├── drawCheckerboard()           (single X11 stipple fill — ~60x faster than per-pixel rectangles)
├── initStipple()                (create reusable depth-1 8×8 stipple pixmap)
├── drawMinimizeIcon()           (dash via PolyFillRectangle)
├── drawCloseIcon()              (X via PolySegment)
├── drawLeftIcon/RightIcon()     (arrows via PolySegment)
├── gcSolid()                    (helper: GC with foreground colour)
├── wireFrameControls()          (frame ButtonPress/Release/Motion/Leave handlers)
├── frameHit() / pressFrame() / releaseFrame() / cancelFramePress() (hit-test; win31/windowmaker act on release inside, papyr on press)
├── performFrameAction()         (collapse, close, slide left/right)
└── toggleMinimize() / frameForIndex()

internal/wm/layout.go
├── defaultWidthRatios / widthRatios() (preset list; config width_ratios override it)
├── CycleWidth                    (cyclic width ratios: 25%→33%→50%→75%)
├── cameraTarget / cameraX        (single camera formula for static + animated pan)
├── windowWidth / windowOuterWidth / windowStripWidth / ribbonX (per-window dynamic ribbon geometry)
├── Layout helpers                 (windowScreenX/windowScreenY/windowHeight/windowClientHeight — pure math)
├── Fullscreen support             (applyGeometry handles FullscreenWin specially)
├── EWMH desktop hints             (setEWMHDesktopHints: viewport, workarea, geometry)
├── findWindowIndexAt()
├── focusWindow()                  (ICCCM WM_TAKE_FOCUS + WM_STATE compliance)
├── Relayout()                     (applyGeometry(true) then applyState())
├── applyGeometry(redraw)          (positions, sizes, borders; the animation tick calls it with redraw=false)
└── applyState()                   (EWMH lists, focus, IPC snapshot, theme picker refresh)

internal/wm/session.go
├── SavedWindow / SessionState types
├── SaveSession()              (saves WM_CLASS + exec + width ratios)
├── LoadSession()              (restores via WM_CLASS matching with bounds-checked FocusIdx)
└── resolveExec()              (_NET_WM_PID → /proc/PID/cmdline → /proc/PID/comm → lowercased WM_CLASS)

internal/wm/ipc.go
├── IPCServer struct             (Unix socket listener + accept loop)
├── ipcSocketPath()              (per-display socket: $XDG_RUNTIME_DIR or config dir, papyrwm-<N>.sock)
├── StartIPC() / Stop()          (lifecycle — remove stale socket, chmod 0600)
├── acceptLoop() / handleConn()  (accept with backoff; newline-delimited JSON per connection)
├── dispatch()                   (routes read-only vs mutating commands)
├── handleListWindows()          (JSON: windows with IDs, focus, width ratios)
├── handleGetFocused()           (JSON: focused window ID + ratio)
├── postIPCCommand()             (packs command into PAPYRWM_IPC_COMMAND ClientMessage; 2 s reply timeout)
└── marshalResp()                (JSON response encoding)

internal/wm/wm_animation.go
├── postAnimTick()               (ClientMessage back to main thread)
├── animateTo()                  (spawns background goroutine, EaseOutCubic tween to cameraTarget)
├── invalidateAnimation()        (bumps animGen, stops the running pan)
└── swapWindows / slideWindowLeft / slideWindowRight

internal/wm/wm_fullscreen.go
├── handleNetWMState()           (_NET_WM_STATE_ADD/REMOVE/TOGGLE dispatch)
└── setFullscreen()              (hide/show other windows on toggle)

internal/wm/wm_lifecycle.go
├── CloseFocusedWindow()         (sends WM_DELETE_WINDOW)
├── sendDeleteWindow()           (supportsWMProtocol check → graceful or KillClient)
├── supportsWMProtocol() / hasProtocolAtom() (read WM_PROTOCOLS; shared with WM_TAKE_FOCUS)
├── Quit()                       (save session, WM_DELETE_WINDOW to all, async 2 s AfterFunc grace period)
└── ClearSession()               (close all, delete session.json, reset)

internal/wm/wm_spawn.go
├── Executor interface           (Exec method — mockable for tests)
├── OSExecutor                   (real exec.Command with cleaned env)
├── buildSpawnEnv()              (strips WAYLAND/DISPLAY leaks, preserves DBUS)
├── splitCommandLine()           (quotes/escapes → argv)
└── launch()                     (splitCommandLine + wm.Exec.Exec; used for terminals, runners, autostart, session restore)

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
| Camera model | `cameraTarget()` centres the focused window; `cameraX()` returns it, or the animated value during a pan |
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
│   ├── papyrwm/main.go           # Entrypoint: build-time vars, calls wm.Run
│   └── papyr-mock/main.go        # Visual mock X11 client (tests, Docker demos)
├── internal/
│   ├── wm/                       # Themes, frames, layout, configuration and tests
│   └── mockcolors/mockcolors.go  # Colour-name table shared by papyr-mock and tests
├── theme/                        # Built-in theme JSON files (go:embed)
│   ├── dark-plus.json
│   ├── embed.go
│   ├── motif.json
│   ├── papyr.json
│   ├── win31.json
│   └── windowmaker.json
├── testdata/config-matrix/       # Gap/width/animation configs for TestIntegration_ConfigMatrix
├── anim/
│   ├── anim.go
│   └── anim_test.go
├── docker/
│   ├── entrypoint.sh             # Container start: Xvfb, papyrwm, x11vnc, optional noVNC; traps INT/TERM/HUP
│   └── demo.sh                   # Launches papyr-mock windows by colour name
├── papyrwm-ctl                   # Shell client for the IPC socket
├── Dockerfile                    # Stages: build, test, vnc, novnc
├── .dockerignore
├── .github/workflows/ci.yml
├── .golangci.yml                 # golangci-lint v2 config
├── .wikirc                       # wiki-engine config
├── Makefile
├── LICENSE
├── THIRD_PARTY_NOTICES           # BSD notices: Go font, x/image (+x/sys, x/text), jezek/xgb, jezek/xgbutil (installed to share/doc)
├── go.mod / go.sum
├── CHANGELOG.md
├── README.md
└── wiki/                         # wiki-engine managed: run `wiki-engine lint` after edits
    ├── README.md / index.md      # wiki rules and page catalog (keep index.md updated)
    ├── prologue/                 # schema, repo-map, phases, log (append-only)
    ├── operations/               # ingest / query / lint workflows
    ├── screenshots/              # theme preview PNGs
    └── *.md                      # design notes, plans and audits; the page list is wiki/index.md
```

## Build & development commands

```bash
make build              # Compile to ./bin/papyrwm (default target: make all)
make mock               # Compile test mock client to ./bin/papyr-mock
make run                # Run on DISPLAY=:1
make run-debug          # Run on DISPLAY=:1 with debug log
make test-xephyr        # Start nested Xephyr at 1280x720 on :1
make dev                # Build + Xephyr + run (full dev cycle)
make dev-debug          # Build + Xephyr + run in debug mode
make clean              # Remove bin/

# Testing & quality
make test               # Unit tests with -race (no X needed; -race needs gcc/cgo)
make race               # Same command as make test
make lint               # Run golangci-lint v2 using Docker test image
make verify             # Verify go.mod integrity
make coverage           # Unit test coverage report
make cover-html         # Open coverage in browser
make test-integration   # Xvfb integration tests (needs xvfb)
make test-matrix        # Config matrix integration tests
make test-matrix-ci     # Reduced matrix checks for fast CI feedback
make test-matrix-artifacts # Matrix tests + viewport/panorama screenshot artifacts
make theme-snapshots    # Screenshot/frame close-up/collapsed PNGs per theme/*.json → test-artifacts/themes/
make theme-picker-snapshots # Picker PNG + JSON per built-in theme, TrueType off/on → test-artifacts/screenshots/
make cover-integration  # Combined unit + integration coverage

# Docker desktop & test environment
make docker-build       # Build novnc, vnc, and test Docker images
make docker-run         # Run browser desktop (http://127.0.0.1:6080/vnc.html)
make docker-run-vnc     # Run plain VNC desktop (127.0.0.1:5900)
make docker-test        # Unit + integration tests and lint in the Docker test image

# Install (requires root/sudo for /usr/local/bin, /usr/share/xsessions and /usr/local/share/doc/papyrwm)
sudo make install       # Install to /usr/local/bin (papyrwm + papyrwm-ctl) + XSession .desktop + license notices
sudo make install-dev   # Install with --debug mode desktop entry
sudo make uninstall     # Remove installation
```

## How to add a feature

### Adding a new keybinding

1. Add the key string to `ConfigKeys` in `internal/wm/config.go`
2. Add a default in `DefaultConfig()` in `internal/wm/config.go`
3. Add an entry to the `keys` table in `registerBindings()` (`internal/wm/config_reload.go`). Mouse bindings use the `mouse` table there. `keys.theme_picker` is registered separately, above the table.
4. Update the keybinding table in `README.md` and `wiki/keyboard-mappings.md`

### Adding a new width ratio

1. Add the ratio to `defaultWidthRatios` in `internal/wm/layout.go`. Keep `defaultWidthRatioIdx` on the 50% entry. `DefaultConfig()` copies this list; `widthRatios()` returns `Cfg.WidthRatios`, or this list if the config has none.
2. Update `wiki/cyclic-width.md` with the new preset
3. Add a test in `TestCycleWidth` verifying the new position

### Adding a new IPC command

1. Add the command name to the `case` lists in `dispatch()` (`internal/wm/ipc.go`). A read-only command gets its own `case`; a mutating command joins the `postIPCCommand()` `case`.
2. Read-only: add a handler method on `IPCServer`, read `wm.ipcSnap.Load()`, return `marshalResp()`
3. Mutating: also add a `case` in `handleIPCCommand()` (`internal/wm/main.go`). `postIPCCommand()` sends the name to the event loop in a `PAPYRWM_IPC_COMMAND` ClientMessage and waits up to 2 s for the result. Names longer than 16 bytes are truncated.
4. Add the command to `papyrwm-ctl` (help text and `case` list) and to the IPC list in `README.md`
5. Add a test in `internal/wm/ipc_test.go`. `handleIPCCommand()` has no direct test yet.

### Adding a new config option

1. Add field to `Config` struct in `internal/wm/config.go`
2. Set default in `DefaultConfig()`
3. Add validation in `parseConfig()` (startup and reload) and in `prepareConfig()` (`internal/wm/config_reload.go`; also the place to open resources such as fonts)
4. Add side effects in `commitConfig()` (it already replaces `wm.Cfg`); otherwise read `wm.Cfg` where the option is used
5. If the option affects keybindings, add it to `ConfigKeys` and to the tables in `registerBindings()`
6. Document in `README.md`

### Changing the config reload behaviour

1. Edit `prepareConfig()` / `commitConfig()` in `internal/wm/config_reload.go` — prepare (validate, open resources) → commit (apply, re-grab keys) is the standard; anything opened in prepare is released via `preparedConfig.release` on failure
2. Keys are re-grabbed when `Keys` or `Mouse` differ (`keysChanged` in `commitConfig()`); a new key or mouse field triggers this automatically
3. If a new setting requires visual refresh, add it to `commitConfig()`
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

1. Modify `windowStripWidth()`, `ribbonX()`, `cameraTarget()` and related geometry helpers in `internal/wm/layout.go`
2. These are pure math — add tests in `internal/wm/main_test.go` first
3. Update `applyGeometry()` if window geometry changes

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
face lacks render as U+FFFD (or `?` if the face has no U+FFFD). `Frame.Title` keeps the original Unicode; the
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

## Testing philosophy

- **Pure functions** (config, layout math, navigation logic) → unit tested; run `make coverage` for current numbers
- **X-dependent code** (Relayout, SaveSession, setupRootBackground) → Xvfb integration tests
- **Event loop** (`Run`) → no test runs it. Tests call the functions it dispatches to (`manageWindow`, `Relayout`, `pressFrame`); the inline root handlers in `Run` (MapRequest, ConfigureRequest, ClientMessage, RandR) are checked manually via `make dev`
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
- Root ClientMessages: add a `case` to the single dispatcher in `Run()` (`internal/wm/main.go`).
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
make test          # Unit tests with -race: no X server, but -race needs gcc/cgo
go test ./...      # Same tests without the race detector or cgo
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
