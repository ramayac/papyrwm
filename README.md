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

- **Paper-strip layout** — windows at configurable width, infinite horizontal scroll, plus decoupled camera panning (`Super+Left/Right/Home/End`) that keeps keyboard focus where you are typing until you click another window
- **Multi-workspaces** — configurable 1–10 independent ribbons (default 5) with `Super+1..0` / `Super+Up/Down` switching, `Super+Shift+1..0` / `Super+Shift+Up/Down` window moving, and declarative `WM_CLASS` workspace rules (with `*`/`?` globs and pinned-app group affinity for apps like Steam)
- **In-place restart** — `Super+Shift+R` (`papyrwm-ctl restart`) hot-restarts PapyrWM without closing open applications or losing workspace placement
- **Cyclic width ratios** — cycle through 25% → 33% → 50% → 75% screen width (PaperWM-style)
- **Smooth camera animation** — 180ms cubic ease-out when changing focus
- **Configurable** — JSON config for gaps, borders, keybindings, terminals; colors live in JSON theme files
- **Per-workspace session persistence** — save/restore all workspaces, ribbon order, width ratios, and focus to disk (v2 schema with legacy v1 fallback)
- **Autostart** — launch apps on WM startup via `~/.config/papyrwm/autostart`
- **Application runner** — Super+D opens `dmenu`/`rofi`/`wofi`
- **Drag-to-reorder** — Super+Click+Drag to swap window positions
- **Retro frame themes** — FastTracker II-inspired (`fasttracker`, default), Windows 3.11-inspired (`win31`), Motif-inspired (`motif`), Dark+ (`dark-plus`), and Window Maker-inspired (`windowmaker`) frames, plus the legacy checkerboard (`papyr`); every theme is a JSON file
- **Reparenting WM** — each window wrapped in a decorative frame, no X11 border needed
- **Built-in plugin system (`Super+P`)** — live toggleable plugins (`workspaces`, `window_overview`, `window_rules`, `theme_picker`, `minimap`, `screenshots`, `debug_session`, `spawn_test_windows`) managed via `Super+P` or `papyrwm-ctl`; see [`wiki/plugin-system.md`](wiki/plugin-system.md)
- **Floating & dialog handling** — 3-pass classifier (`_NET_WM_WINDOW_TYPE`, `WM_TRANSIENT_FOR`, fixed-size `WM_NORMAL_HINTS`) centers and focuses workspace-following dialogs while leaving popups/menus/tooltips untracked
- **Optional antialiased fonts** — bundled Go Regular or your own `.ttf`/`.otf`, rendered in pure Go (off by default)
- **0 C dependencies** — pure Go; direct modules are only `jezek/xgb`, `jezek/xgbutil` and `golang.org/x/image`

## Quick start

```bash
# Build & run in nested Xephyr for testing
make dev

# In another terminal, launch apps into the WM
DISPLAY=:1 konsole &
DISPLAY=:1 firefox --new-instance &
```

## Installation

Installing system-wide to `/usr/local/bin`, `/usr/share/xsessions` and `/usr/local/share/doc/papyrwm` (license notices) requires `sudo`:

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
| `Super + P` | Open interactive Plugins & Mods drawer (Space toggles + saves; Enter/Escape closes) |
| `Super + T` | Open live theme picker (Up/Down applies and saves; Enter/Escape closes) |
| `Super + O` | Open searchable cross-workspace window overview |
| `Super + M` | Toggle or flash the workspace & 1D ribbon minimap HUD |
| `Print` / `Super + Print` | Capture PNG screenshot (`plugins.screenshots.mode` [default `root`] / focused `window`) |
| `Super + F9` | Spawn coloured test window (`spawn_test_windows` plugin, opt-in) |
| `Super + F10` | Open interactive FT2 UI Component Test Bench (`ui_test_window` plugin, opt-in) |
| `Super + F12` | Save live WM diagnostic JSON snapshot (`debug_session` plugin, opt-in) |
| `Super + H` | Focus previous window (left) |
| `Super + L` | Focus next window (right) |
| `Super + Left` / `Right` | Pan ribbon left / right without changing keyboard focus |
| `Super + Home` / `End` | Pan to beginning / end of current ribbon without changing focus |
| `Super + Shift + Left` / `Right` | Move focused window left / right in the current ribbon |
| `Super + W` | Cycle window width (25% → 33% → 50% → 75% → 25% …) |
| `Super + 1..9 / 0` | Switch to workspace 1..10 (default 5 workspaces) |
| `Super + Up` / `Down` | Switch to workspace above / below |
| `Super + Shift + 1..9 / 0` | Move focused window to workspace 1..10 |
| `Super + Shift + Up` / `Down` | Move focused window to workspace above / below |
| `Super + Control + R` | Live-reload `config.json` without restarting |
| `Super + Shift + R` | Restart PapyrWM in-place (preserves open windows & workspaces) |
| `Super + Mouse Scroll` | Pan left/right |
| `Mouse Scroll` (no modifier, on the empty desktop) | Pan left/right |
| `Super + Click Drag` | Drag window to reorder in ribbon |
| `Click` (no modifier) | Click-to-focus — click a window to focus it |
| `Super + Shift + S` | Save session to disk |
| `Super + Shift + C` | Close focused window |
| `Super + Shift + Q` | Quit PapyrWM (saves session first) |
| `Super + Shift + Delete` | Clear session (close all windows + delete session file) |

### Frame buttons (clickable)

| Button | `win31` / `papyr` position | `windowmaker` / `fasttracker` position | Action |
|---|---|---|---|
| ▼ (□ in Window Maker, ■ in FastTracker) | Top-left corner | Title bar, far left | Minimize (collapse to narrow strip) |
| ✕ | Top-right corner | Title bar, far right | Close window |
| ◄ | Bottom-left corner | Title bar, after collapse | Slide window one position left |
| ► | Bottom-right corner | Title bar, before ✕ | Slide window one position right |

These are the defaults; button placement is configurable per theme or in
`config.json` (see [Button placement](#button-placement)).
See [`wiki/frame-decorations.md`](wiki/frame-decorations.md) for details.

## Configuration

Create `~/.config/papyrwm/config.json` (all fields optional, defaults shown):

```json
{
  "appearance": {
    "theme": "fasttracker"
  },
  "workspaces": 5,
  "gap": 16,
  "border_width": 3,
  "width_ratios": [0.25, 0.333, 0.50, 0.75],
  "animation_duration_ms": 180,
  "keys": {
    "terminal": "Mod4-Return",
    "runner": "Mod4-d",
    "plugins": "Mod4-p",
    "theme_picker": "Mod4-t",
    "window_overview": "Mod4-o",
    "minimap": "Mod4-m",
    "screenshot": "Print",
    "screenshot_window": "Mod4-Print",
    "debug_snapshot": "Mod4-F12",
    "spawn_test_window": "Mod4-F9",
    "ui_test_window": "Mod4-F10",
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

Themes are JSON files. The built-in ones live in the repo's
[`theme/`](theme/) folder and are compiled into the binary:

| Theme | Look |
|---|---|
| `fasttracker` (default, also for configs that omit the theme) | Triton FastTracker II (`ft2-clone`)-inspired: `#0A1014` CRT desktop, `#497582` steel teal-blue chiseled panels (`#8ADBF3`/`#18282D` bevels), `#9E9E9E` silver-grey 3D controls, sunken `#000000` readout bar with `#FFFF82` yellow text |
| `win31` | Windows 3.1/3.11-inspired: teal desktop, navy active caption, grey bevels, square controls |
| `windowmaker` | Window Maker/NeXTSTEP-inspired: `#505075` desktop, black focused title bar with centered title, raised grey title-bar buttons, bottom resize bar with grips |
| `papyr` | The original 8px gold checkerboard frame |
| `dark-plus` | VS Code Dark+-inspired charcoal desktop and controls, blue focused caption, light text; uses win31 geometry |
| `motif` | Sun OpenWindows/Motif-era: `#3FA0C0` desktop, light-grey faces, black outlines, darker grey focused caption with black text; uses win31 geometry |

```json
{"appearance": {"theme": "windowmaker"}}
```

| `win31` | `windowmaker` | `fasttracker` |
|---|---|---|
| ![win31 theme](wiki/screenshots/win31.png) | ![windowmaker theme](wiki/screenshots/windowmaker.png) | ![fasttracker theme](wiki/screenshots/fasttracker.png) |

More shots (collapsed strip, Window Maker with Win 3.1-style bottom arrows, legacy
`papyr`) are in [`wiki/screenshots/`](wiki/screenshots/); regenerate with `make theme-snapshots`.

Edit the config and run `papyrwm-ctl reload`; no restart or client reparenting
is required. Primary-button controls in `win31`/`windowmaker`/`fasttracker` activate on
release inside the same button; release outside cancels. These are PapyrWM
adaptations, not exact emulations of those systems.

#### Live theme picker

Press **Super+T** to open the live theme selector above normal and
fullscreen windows. Built-in and user themes are listed alphabetically, with
user overrides appearing once. **Up/Down** (or clicking a row) changes the theme immediately and
saves `appearance.theme` to the current config file. **Enter**, **Escape**, or the **Exit** button
closes the picker; **Escape does not undo changes**. The active theme's 3D diamond radio indicator stays lit,
including when the highlighted entry fails to load.

The picker preserves explicit colour, button, title-height and font overrides. Those
can mask a theme's look or be incompatible with its style (for example a
nonzero title height with `papyr`). Invalid themes and failed saves show an
error in the picker and log details, leaving the last working theme intact.
Only the theme name is patched on disk; unrelated settings and unknown JSON
fields are preserved, though formatting may normalize. Unrelated external
config edits are not applied until a normal reload. Malformed or incompatible
on-disk config is not overwritten. `PAPYRWM_CONFIG_PATH` is respected. If the
config file does not exist, the picker creates it from the defaults. Saves
replace the file atomically, so it ends up with mode `0600` and a symlinked
`config.json` becomes a regular file.

Set `keys.theme_picker` to customize the shortcut. New user themes are
discovered when the picker is opened again. Selection affects WM decorations
and background, not application/toolkit settings. No external picker is needed.

#### Theme files

Each theme file sets a `style` (the renderer: `papyr`, `win31`,
`windowmaker`, or `fasttracker`), a `titlebar_height`, optional `buttons` placement and **every** colour role:

```json
{
  "style": "windowmaker",
  "titlebar_height": 20,
  "buttons": {"title_left": ["collapse", "left"], "title_right": ["right", "close"]},
  "colors": {
    "background": "505075", "border_active": "000000", "border_inactive": "555555",
    "face": "AEAAAE", "highlight": "FFFFFF", "shadow": "555555", "outline": "000000",
    "title_active": "000000", "title_inactive": "BEBEBE",
    "text_active": "FFFFFF", "text_inactive": "000000"
  }
}
```

To customise or add themes, drop files in `~/.config/papyrwm/theme/` (next to
the config file used by `PAPYRWM_CONFIG_PATH`). A user file named like a built-in theme
(e.g. `win31.json`) overrides it; any other name (e.g. `hotdog.json` with
`"style": "win31"`) creates a new theme selectable via `appearance.theme`.
Missing keys in a user file are inherited from the built-in file of its
style. Theme names use lowercase letters, digits, `-` and `_`. Unknown
fields, unknown styles and invalid colours are reload errors.

#### Button placement

Each of the four controls — `collapse`, `close`, `left`, `right` — goes in one
of four zones, listed left to right: `title_left`, `title_right`, `bottom_left`,
`bottom_right`. Every control must appear exactly once. Set it in a theme file
or override it in `config.json`. For example, to keep Window Maker's look but
put the arrows in the bottom corners, as `win31` does:

```json
{
  "appearance": {
    "theme": "windowmaker",
    "buttons": {
      "title_left": ["collapse"], "title_right": ["close"],
      "bottom_left": ["left"], "bottom_right": ["right"]
    }
  }
}
```

In `win31`, `windowmaker`, and `fasttracker` the bottom bar grows to caption height only when
it holds controls (`titlebar_height + 4` in `win31`, `titlebar_height + 2` in `windowmaker`, `titlebar_height + 6` in `fasttracker`). Otherwise it shrinks to a thin edge (`win31`, 4px), the
resize bar (`windowmaker`, 8px), or the chiseled bottom strip (`fasttracker`, 6px). Collapsed strips are as wide as the widest
button row.

Precedence for each value: `appearance.colors` / `appearance.titlebar_height` / `appearance.buttons`
in `config.json` → deprecated top-level `colors` block (still honoured for
`background`, `border_active`, `border_inactive`) → theme file. `titlebar_height`
must be 18–40px for `win31`/`windowmaker`/`fasttracker` (subject to font fit) and 0 for `papyr`.

Titles and the theme picker use the X server's `fixed` bitmap font unless
TrueType is enabled (see [Fonts](#fonts)). Long titles are clipped/shortened.
A failed live font load leaves the current theme unchanged; frames support
opaque 24/32-bit drawing.
See [frame decorations](wiki/frame-decorations.md) and [palette roles](wiki/colors.md).

### Fonts

TrueType rendering is **opt-in**. With no `font` settings, captions and the
theme picker keep the X core `fixed` font exactly as before. Enable the bundled
Go Regular font (no system font package needed) in `config.json`:

```json
{"appearance": {"font": {"enabled": true}}}
```

Or use your own font file and size:

```json
{
  "appearance": {
    "font": {
      "enabled": true,
      "file": "/home/user/.local/share/fonts/Inter-Regular.ttf",
      "size_px": 14
    }
  }
}
```

| Field | Default | Meaning |
|---|---|---|
| `enabled` | `false` | `true` = antialiased TrueType, `false` = core `fixed` font |
| `source` | `bundled` | `bundled` (Go Regular) or `file`; giving `file` alone implies `file` |
| `file` | — | Absolute path to a `.ttf`/`.otf` file, at most 16 MiB |
| `size_px` | `13` | Pixel size, 8–32 (72 DPI, no automatic scaling) |

A theme file can carry the same `font` object; `appearance.font` fields
override it field by field, so `{"appearance":{"font":{"enabled":false}}}`
turns TrueType off even for a theme that enables it. The settings are
validated even when disabled, but a disabled font file is never opened.

The font must fit the caption: `ascent + descent + 4 ≤ titlebar_height`.
The bundled 13px face needs 20px (Window Maker's caption height); 14px needs
21px, so raise `titlebar_height` for larger sizes. Errors name the theme,
backend and required height.

Font changes apply through `papyrwm-ctl reload` or the picker. A broken or
unfit font on reload keeps the current theme and font. At startup a broken
TrueType font is logged and the WM continues with the core font (then with
`papyr` if even that fails), so you never get a blank session.

With TrueType on, titles keep Unicode characters the font contains; missing
glyphs (for example CJK in Go Regular) show as `�`. There is no shaping, bidi
or font fallback. With the core font, characters outside printable ASCII show
as `?`.

### Color format

Exactly 6-digit hex, with optional leading `#`. Roles: `background` is the root
window fill, `border_active`/`border_inactive` colour the papyr checkerboard (and
unframed fallback borders), and the remaining roles paint retro frames.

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

Press `Super+Shift+S` to save all workspaces to
`~/.config/papyrwm/session.json` (v2 multi-workspace format, backwards-compatible
with legacy v1 files). Each window's application class, launch command/args,
and **current width ratio** are persisted per workspace along with the active
workspace and per-workspace focus. On next startup, PapyrWM will re-launch
the saved applications in order and restore their workspaces, focus, and width ratios.

## IPC Control (`papyrwm-ctl`)

PapyrWM exposes a Unix domain socket for external scripting and control:
```bash
papyrwm-ctl focus-left             # Focus previous window (scroll left)
papyrwm-ctl focus-right            # Focus next window (scroll right)
papyrwm-ctl pan-left               # Pan ribbon left (keep focus unchanged)
papyrwm-ctl pan-right              # Pan ribbon right (keep focus unchanged)
papyrwm-ctl pan-home               # Pan ribbon to start (keep focus unchanged)
papyrwm-ctl pan-end                # Pan ribbon to end (keep focus unchanged)
papyrwm-ctl move-left              # Slide focused window left in ribbon
papyrwm-ctl move-right             # Slide focused window right in ribbon
papyrwm-ctl cycle-width            # Cycle focused window width ratio
papyrwm-ctl close-window           # Close the focused window
papyrwm-ctl workspace <N>          # Switch to workspace N (1-based)
papyrwm-ctl move-to-workspace <N>  # Move focused window to workspace N (1-based)
papyrwm-ctl reload                 # Reload configuration from config.json
papyrwm-ctl restart                # Restart PapyrWM in-place (preserves open windows)
papyrwm-ctl list-windows           # Return JSON list of windows, ratios, camera & focus
papyrwm-ctl get-focused            # Return JSON info for the focused window
papyrwm-ctl list-plugins           # Return JSON list of plugins and enabled states
papyrwm-ctl enable-plugin <id>     # Enable plugin <id> live and persist to config.json
papyrwm-ctl disable-plugin <id>    # Disable plugin <id> live and persist to config.json
papyrwm-ctl toggle-plugin <id>     # Toggle a plugin live and persist to config.json
papyrwm-ctl plugins-popup          # Open the Super+P Plugins & Mods drawer
papyrwm-ctl theme-picker           # Open the Super+T live theme picker
papyrwm-ctl overview               # Open the Super+O searchable window overview
papyrwm-ctl minimap                # Toggle or flash the Super+M ribbon minimap
papyrwm-ctl screenshot [mode]      # Save PNG screenshot (root, window, panorama)
papyrwm-ctl debug-snapshot         # Dump live WM diagnostic JSON (when debug_session enabled)
papyrwm-ctl spawn-test-window [c]  # Spawn coloured test client (when spawn_test_windows enabled)
papyrwm-ctl ui-test                # Open FT2 UI Component Test Bench (when ui_test_window enabled)
papyrwm-ctl save-session           # Save session state to session.json
papyrwm-ctl clear-session          # Close all windows and clear session
papyrwm-ctl quit                   # Quit PapyrWM cleanly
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

# Run fast inner-loop guardrails (mod verify, gofmt, vet, CGO=0 build, race unit tests, wiki lint)
make check

# Run local linter + govulncheck (no Docker required)
make lint-local

# Run full local CI parity suite before pushing (or enable automatic pre-push hook)
make ci-local
make install-hooks

# Run integration tests (needs Xvfb)
make test-integration
make test-integration-race

# Run config matrix integration tests
make test-matrix

# Run reduced matrix for quick CI-style checks
make test-matrix-ci

# Run config matrix tests and dump screenshots to test-artifacts/screenshots
make test-matrix-artifacts

# Snapshot every theme/*.json (full screen, frame close-up, collapsed) into test-artifacts/themes
make theme-snapshots

# Coverage reports
make coverage
make cover-integration
make cover-html
```

### Integration test artifacts and config matrix

- `make test-matrix` runs layout scenarios, a real managed-frame `TestIntegration_ThemeMatrix`
  and `TestIntegration_ThemeScreenshots` (both driven by the built-in [`theme/*.json`](theme/) files;
  the screenshot test always writes `theme-<name>-screenshot.png` and checks its pixels against
  the theme palette), plus `TestIntegration_ConfigMatrix` across the gap/width/animation configs in
  [`testdata/config-matrix/`](testdata/config-matrix).
- `make theme-snapshots` goes through every file in [`theme/`](theme/) one by one and writes
  `theme-<name>-screenshot.png` (focused frame between two unfocused ones),
  `theme-<name>-frame.png` (close-up of the focused frame) and `theme-<name>-collapsed.png`
  to `test-artifacts/themes/`. A newly added theme file is picked up automatically, with no
  test changes.
- `make theme-picker-snapshots` opens the picker over every built-in theme with
  TrueType off and on, writing `theme-picker-<name>-truetype-off.png` /
  `-truetype-on.png` (plus `.json`) and checking that the core font draws only
  two colours while TrueType produces antialiased pixels.
- `make test-matrix-ci` runs a reduced subset for faster CI feedback.
- `make test-matrix-artifacts` captures root-window screenshots plus full-ribbon panorama screenshots under
  `test-artifacts/screenshots`.
- `PAPYRWM_TEST_DUMP_SCREENSHOTS=1` forces screenshot capture even on passing tests.
- `PAPYRWM_TEST_DUMP_PANORAMA=1` forces full-ribbon panorama capture even on passing tests.
- `PAPYRWM_TEST_ARTIFACT_DIR=/path` overrides artifact output directory.
- Each captured `foo.png` gets a `foo.json` sidecar with the window order, expected vs actual
  geometry, screen margins, gaps and layout warnings (see `wiki/margins.md`).
- `PAPYRWM_CONFIG_PATH=/path/to/config.json` overrides the runtime config path
  (used by matrix tests and useful for local CLI-driven config experiments).

### Project structure

```
PapyrWM/
├── cmd/
│   ├── papyrwm/                  # Main WM entrypoint
│   └── papyr-mock/               # Visual mock X11 client used in tests
├── internal/
│   ├── mockclient/               # Shared X11 mock client (papyr-mock & --internal-test-window)
│   ├── mockcolors/               # Named mock colour table & deterministic cycle sequence
│   └── wm/                       # Core WM implementation, PluginHost, overlays & tests
├── theme/                        # Built-in theme JSON files (embedded via go:embed)
│   ├── dark-plus.json
│   ├── embed.go
│   ├── fasttracker.json
│   ├── motif.json
│   ├── papyr.json
│   ├── win31.json
│   └── windowmaker.json
├── testdata/config-matrix/       # Gap/width/animation configs for matrix tests
├── anim/                         # Zero-dependency tween engine
│   ├── anim.go
│   └── anim_test.go
├── .github/workflows/ci.yml      # CI pipeline
├── Makefile                      # All build targets
├── THIRD_PARTY_NOTICES           # Go font / x/image license notices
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

MIT. Bundled third-party code and the Go Regular font are BSD-licensed;
see [THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES) (installed to
`/usr/local/share/doc/papyrwm/`).
