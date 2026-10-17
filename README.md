# PapyrWM

A minimalist **paper-style** window manager for X11, written in Go.

Windows are arranged in an infinite horizontal ribbon — like sheets of paper
laid side by side. The view pans smoothly to keep the focused window centered.

```
 ┌──────────────────────────────────────────┐
 │  [terminal]  [browser]  [ editor ]  ...  │  ← infinite ribbon
 └──────────────────────────────────────────┘
        ▲
    camera pans to center focused window
```

## Features

- **Paper-strip layout** — windows at configurable width, infinite horizontal scroll
- **Cyclic width ratios** — cycle through 25% → 33% → 50% → 75% screen width (PaperWM-style)
- **Smooth camera animation** — 180ms cubic ease-out when changing focus
- **Configurable** — JSON config for colors, gaps, borders, keybindings, terminals
- **Session persistence** — save/restore window state to disk
- **Autostart** — launch apps on WM startup via `~/.config/papyrwm/autostart`
- **Application runner** — Super+D opens `dmenu`/`rofi`/`wofi`
- **Drag-to-reorder** — Super+Click+Drag to swap window positions
- **Retro frame themes** — Windows 3.11-inspired captions and beveled controls by default; optional legacy checkerboard frames
- **Reparenting WM** — each window wrapped in a decorative frame, no X11 border needed
- **0 C dependencies** — pure Go, only `jezek/xgb` + `jezek/xgbutil`

## Quick start

```bash
# Build & run in nested Xephyr for testing
make dev

# In another terminal, launch apps into the WM
DISPLAY=:1 konsole &
DISPLAY=:1 firefox --new-instance &
```

## Installation

Installing system-wide to `/usr/local/bin` and `/usr/share/xsessions` requires `sudo`:

```bash
# Production session ("PapyrWM")
sudo make install

# Or development session with debug logging enabled ("PapyrWM (debug)")
sudo make install-dev

# Uninstall
sudo make uninstall

# Or just build locally without installing
make build
./bin/papyrwm

# Runtime flags
./bin/papyrwm --debug
./bin/papyrwm --version
```

## Keybindings

| Shortcut | Action |
|---|---|
| `Super + Return` | Launch terminal (tries `terminals` list in config) |
| `Super + D` | Open application runner (`dmenu_run` → `rofi` → `wofi`) |
| `Super + H` | Focus previous window (left) |
| `Super + L` | Focus next window (right) |
| `Super + W` | Cycle window width (25% → 33% → 50% → 75% → 25% …) |
| `Super + F` | Same as Super+W (deprecated alias) |
| `Super + Mouse Scroll` | Pan left/right |
| `Mouse Scroll` (no modifier) | Pan left/right |
| `Super + Click Drag` | Drag window to reorder in ribbon |
| `Click` (no modifier) | Click-to-focus — click a window to focus it |
| `Super + Shift + S` | Save session to disk |
| `Super + Shift + C` | Close focused window |
| `Super + Shift + Q` | Quit PapyrWM (saves session first) |
| `Super + Shift + Delete` | Clear session (close all windows + delete session file) |

### Frame buttons (clickable)

| Button | Position | Action |
|---|---|---|
| ▼ | Top-left corner | Minimize (collapse to narrow strip) |
| ✕ | Top-right corner | Close window |
| ◄ | Bottom-left corner | Slide window one position left |
| ► | Bottom-right corner | Slide window one position right |

See [`wiki/frame-decorations.md`](wiki/frame-decorations.md) for details.

## Configuration

Create `~/.config/papyrwm/config.json` (all fields optional, defaults shown):

```json
{
  "appearance": {
    "theme": "win31"
  },
  "gap": 16,
  "border_width": 3,
  "width_ratios": [0.25, 0.333, 0.50, 0.75],
  "animation_duration_ms": 180,
  "colors": {
    "background": "000000",
    "border_active": "FFD700",
    "border_inactive": "996515"
  },
  "keys": {
    "terminal": "Mod4-Return",
    "runner": "Mod4-d",
    "focus_left": "Mod4-h",
    "focus_right": "Mod4-l",
    "cycle_width": "Mod4-w",
    "save_session": "Mod4-Shift-s",
    "quit": "Mod4-Shift-q",
    "clear_session": "Mod4-Shift-Delete",
    "close_window": "Mod4-Shift-c"
  },
  "mouse": {
    "scroll_right": "Mod4-5",
    "scroll_left": "Mod4-4",
    "drag_reorder": "Mod4-1",
    "click_to_focus": "1"
  },
  "terminals": ["konsole", "st", "alacritty", "xterm"],
  "runners": ["dmenu_run", "rofi -show run", "wofi --show drun"]
}
```


### Frame themes

Windows 3.1/3.11-inspired `win31` is the default, **also for existing configs
that omit the theme**. It adds navy active captions, grey bevels, bitmap titles,
and square controls. Primary-button controls activate on release inside the
same button; release outside cancels. The close X and bottom slide controls
are PapyrWM adaptations, not exact Windows 3.11 emulation.

Restore the original 8px checkerboard look explicitly:

```json
{"appearance": {"theme": "papyr"}}
```

Edit the config and run `papyrwm-ctl reload`; no restart or client reparenting
is required. `win31` optionally accepts `titlebar_height` (18–40px, default 22,
subject to font fit) and `appearance.colors` palette overrides. `papyr` accepts
only zero or omitted title-bar height. Unknown themes are errors; Window Maker
is deferred, not an accepted theme value.

Titles use the X server's `fixed` bitmap font. Characters outside printable
ASCII display as `?`, and long titles are clipped/shortened. A failed live font
load leaves the current theme unchanged; startup font failure is logged and
explicitly falls back to `papyr`. Frames support opaque 24/32-bit drawing.

Theme choice does not change the ribbon, root background, animation, key/mouse
bindings, application widgets, or client-side title bars. Optional teal root
color (`colors.background: "008080"`) and instant pan
(`animation_duration_ms: 0`) are independent choices.
See [frame decorations](wiki/frame-decorations.md),
[palette roles](wiki/colors.md), and the [implementation report](wiki/retro-ui-plan.md).

### Color format

Exactly 6-digit hex, with optional leading `#`. `border_active` is the focused window border,
`border_inactive` is unfocused windows, `background` is the root window fill.

### Key format

xgbutil modifier syntax: `Mod4` = Super/Windows key, `Shift`, `Control`, `Mod1` = Alt.
Key names are lowercase X11 keysym names (`h`, `l`, `Return`, `d`, `s`, etc.).

### Runner fallback

The `runners` list is tried in order when `Super+D` is pressed.
The first launch command found in `$PATH` wins. Configure to your preference:

```json
{
  "runners": ["dmenu_run", "rofi -show run"]
}
```

### Animation duration

`animation_duration_ms` controls the camera pan duration in milliseconds.
Set to `0` for instant (no animation). Range: 0–5000.

### Terminal fallback

The `terminals` list is tried in order when `Super+Return` is pressed.
Each entry is a full command line (arguments supported), and the first
launchable one wins. Common values:

| Terminal | Package |
|---|---|
| `konsole` | KDE default, pre-installed on Kubuntu |
| `st` | Simple terminal (suckless) |
| `alacritty` | GPU-accelerated |
| `xterm` | Classic X11 terminal |

## Autostart

Create `~/.config/papyrwm/autostart` — one command per line, `#` for comments.

> **Security note:** The autostart file executes arbitrary commands with your
> user privileges. Only add trusted applications. Do not source autostart
> content from untrusted locations.

```bash
# Launch a wallpaper setter
feh --bg-scale /home/you/wallpaper.jpg
# Launch a status bar (if you use one)
sh -c 'polybar top &'
# Launch a terminal
konsole
```

## Session persistence

Press `Super+Shift+S` to save the current workspace to
`~/.config/papyrwm/session.json`. Each window's application class,
launch command, and **current width ratio** are persisted. On next
startup, PapyrWM will re-launch the saved applications in order
and restore their individual width ratios.

## IPC Control (`papyrwm-ctl`)

PapyrWM exposes a Unix domain socket for external scripting and control:
```bash
papyrwm-ctl focus-left       # Focus previous window (scroll left)
papyrwm-ctl focus-right      # Focus next window (scroll right)
papyrwm-ctl cycle-width      # Cycle focused window width ratio
papyrwm-ctl close-window     # Close the focused window
papyrwm-ctl reload           # Reload configuration from config.json
papyrwm-ctl list-windows     # Return JSON list of windows, ratios, and focus
papyrwm-ctl get-focused      # Return JSON info for the focused window
papyrwm-ctl save-session     # Save session state to session.json
papyrwm-ctl clear-session    # Close all windows and clear session
papyrwm-ctl quit             # Quit PapyrWM cleanly
```

## Docker desktop environment

PapyrWM can be run in a browser or VNC viewer via Docker without needing a native Linux X11 desktop:
see [`wiki/docker.md`](wiki/docker.md). Run `make docker-build && make docker-run` and open `http://127.0.0.1:6080/vnc.html`.

## Development

```bash
# Requirements
sudo apt install xserver-xephyr xvfb dmenu gcc

# Build & test in Xephyr
make dev

# Run unit tests (no X needed)
make test

# Run race detector (requires cgo toolchain, e.g. gcc)
make race

# Run linter (golangci-lint v2 in Docker test image)
make lint

# Run integration tests (needs Xvfb)
make test-integration

# Run config matrix integration tests
make test-matrix

# Run reduced matrix for quick CI-style checks
make test-matrix-ci

# Run config matrix tests and dump screenshots to test-artifacts/screenshots
make test-matrix-artifacts

# Coverage reports
make coverage
make cover-integration
make cover-html
```

### Integration test artifacts and config matrix

- `make test-matrix` runs layout scenarios and a real managed-frame `TestIntegration_ThemeMatrix`, plus `TestIntegration_ConfigMatrix` across checked-in config files in
  [`testdata/config-matrix/`](/mnt/plex_media/git/papyrwm/testdata/config-matrix).
- `make test-matrix-ci` runs a reduced subset for faster CI feedback.
- `make test-matrix-artifacts` captures root-window screenshots plus full-ribbon panorama screenshots under
  `test-artifacts/screenshots`.
- `PAPYRWM_TEST_DUMP_SCREENSHOTS=1` forces screenshot capture even on passing tests.
- `PAPYRWM_TEST_DUMP_PANORAMA=1` forces full-ribbon panorama capture even on passing tests.
- `PAPYRWM_TEST_ARTIFACT_DIR=/path` overrides artifact output directory.
- `PAPYRWM_CONFIG_PATH=/path/to/config.json` overrides the runtime config path
  (used by matrix tests and useful for local CLI-driven config experiments).

### Project structure

```
PapyrWM/
├── cmd/
│   ├── papyrwm/                  # Main WM entrypoint
│   └── papyr-mock/               # Visual mock X11 client used in tests
├── internal/
│   └── wm/                       # Core WM implementation + tests
├── anim/                         # Zero-dependency tween engine
│   ├── anim.go
│   └── anim_test.go
├── .github/workflows/ci.yml      # CI pipeline
├── Makefile                      # All build targets
├── wiki/                         # Design notes & documentation
├── AGENTS.md                     # Developer guide
└── README.md                     # This file
```

## Requirements

- **Go** 1.27+
- **X11** server (Xorg or Xephyr for testing)
- **Optional:** `dmenu`, `rofi`, or `wofi` for application runner
- **Optional:** `feh` (or `nitrogen`/`hsetroot`) for wallpaper
- **Optional:** `Xvfb` for integration tests
- **Optional:** `gcc`/cgo toolchain for `go test -race`

## Why X11 and not Wayland?

See [`wiki/wontdo.md`](wiki/wontdo.md) for the full evaluation. TL;DR:
Wayland requires a compositing engine (~5,000+ lines), C libraries (wlroots,
libinput, libdrm, mesa), and the Go/Wayland ecosystem is immature. 
PapyrWM keeps it simple pure Go (kind of small project) and X11 works everywhere via XWayland.

## License

MIT
