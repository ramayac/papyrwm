---
status: current
description: "Runtime, build and test dependencies of PapyrWM."
created: 2026-08-02
updated: 2026-10-23
tags: [dependencies, build]
---
# Dependencies

**Documented:** 2026-08-02

## Runtime dependencies

Required to run PapyrWM:

| Dependency | Version | Purpose |
|---|---|---|
| **Go** | 1.27+ | Build from source |
| **X11 server** | any (Xorg, Xephyr, Xvfb) | Display protocol |
| `jezek/xgb` | v1.3.1 | X11 protocol bindings (pure Go) |
| `jezek/xgbutil` | v0.0.0-20260124183602 | X11 utility library (keybinds, mouse, EWMH) |
| `golang.org/x/image` | v0.47.0 | OpenType rasterizer and bundled Go Regular font for opt-in TrueType text |
| `golang.org/x/sys`, `golang.org/x/text` | v0.49.0, v0.43.0 | Indirect (required by x/image) |

TrueType text needs **no OS font package, fontconfig, Xft or FreeType**: Go
Regular is compiled into the binary (~0.7 MB growth). Go Regular and the
x/image/sys/text code are BSD-3-Clause; their notices are in
[THIRD_PARTY_NOTICES](../THIRD_PARTY_NOTICES), installed with `make install`
and in the Docker image under `share/doc/papyrwm`.

All Go dependencies are pure Go — **no CGo, no C libraries required**.
They are fetched automatically by `go build`/`go mod download`.

## Build dependencies

Required to compile from source:

| Dependency | Package (Debian/Ubuntu) | Purpose |
|---|---|---|
| **Go** 1.27+ | `golang` | Compiler |
| **make** | `make` | Build automation |

```bash
# Install on Debian/Ubuntu
sudo apt install golang make
```

## Development dependencies

Required only for testing and development:

| Dependency | Package | Purpose |
|---|---|---|
| **Xephyr** | `xserver-xephyr` | Nested X11 server for `make dev` |
| **Xvfb** | `xvfb` | Virtual framebuffer for integration tests |
| **xprop** | `x11-utils` / `xprop` | X11 property inspection in integration tests |
| **xrandr** | `x11-xserver-utils` / `xrandr` | Screen resize testing in integration tests |

```bash
sudo apt install xserver-xephyr xvfb x11-utils x11-xserver-utils
```

## Optional runtime dependencies

PapyrWM integrates with these tools but they are not required:

### IPC control CLI (`papyrwm-ctl`)

To send commands to a running PapyrWM instance via `papyrwm-ctl`:

| Tool | Package | Purpose |
|---|---|---|
| **socat** | `socat` | Preferred Unix domain socket client (prevents truncated replies) |
| **nc (netcat)** | `netcat-openbsd` / `nmap-ncat` | Fallback Unix socket utility |

```bash
sudo apt install socat
# or: sudo apt install netcat-openbsd
```

### Application launcher

At least one of:

| Tool | Package | Config key |
|---|---|---|
| **dmenu** | `suckless-tools` or `dmenu` | `runners` list |
| **rofi** | `rofi` | `runners` list |
| **wofi** | `wofi` | `runners` list |

PapyrWM tries the configured `runners` list in order when `Super+D` is pressed (default: `dmenu_run` → `rofi -show run` → `wofi --show drun`). The first one found in `$PATH` wins.

```bash
sudo apt install dmenu
# or: sudo apt install rofi
# or: sudo apt install wofi
```

### Terminal emulator

At least one of:

| Terminal | Package | Config key |
|---|---|---|
| `konsole` | `konsole` | `terminals` list |
| `st` | `stterm` or built from source | `terminals` list |
| `alacritty` | `alacritty` | `terminals` list |
| `xterm` | `xterm` | `terminals` list |

Configurable via `~/.config/papyrwm/config.json`:

```json
{
  "terminals": ["konsole", "st", "alacritty", "xterm"]
}
```

### Wallpaper setter (optional)

| Tool | Package | Purpose |
|---|---|---|
| **feh** | `feh` | Set root window wallpaper |
| **nitrogen** | `nitrogen` | GUI wallpaper setter |

Add to `~/.config/papyrwm/autostart`:
```bash
feh --bg-scale ~/wallpaper.jpg
```

### Status bar (optional)

PapyrWM does not include a built-in status bar. Compatible options:

| Tool | Purpose |
|---|---|
| **polybar** | Feature-rich status bar |
| **lemonbar** | Minimalist bar |
| **dzen2** | Notification + status bar |
| **i3status** | i3-compatible status output (pipe to lemonbar) |

### Docker desktop & testing

For running in isolated desktop containers and test execution:

| Tool | Package | Purpose |
|---|---|---|
| **Docker** | `docker.io` / Docker Engine | Containerised desktop environment and CI tests |
| **x11vnc** | `x11vnc` | VNC server attached to Xvfb |
| **noVNC** / **websockify** | `novnc`, `websockify` | HTML5 browser access to the VNC desktop |
| **xsetroot** | `xsetroot` | Sets standard X root cursor to avoid masking grab bugs |
| **gcc / musl-dev** | `gcc`, `musl-dev` | C compiler required for Go race detector (`-race`) |

## Go module graph

```
papyrwm
├── github.com/jezek/xgb v1.3.1
│   └── (no further dependencies)
├── github.com/jezek/xgbutil v0.0.0-20260124183602
│   └── github.com/jezek/xgb v1.3.1
├── golang.org/x/image v0.47.0        (font, opentype, gofont/goregular)
│   ├── golang.org/x/sys v0.49.0      (indirect: x/image/vector → x/sys/cpu)
│   └── golang.org/x/text v0.43.0     (indirect: sfnt → encoding/charmap)
└── papyrwm/anim
    └── (standard library only: math, time)
```

## See also

- [`wontdo.md`](wontdo.md) — why Wayland (and its C dependency stack) is deferred
- [`docker.md`](docker.md) — Docker desktop images and testing

## Verification

Check that all runtime deps are available:

```bash
# Required
which Xorg        # or: echo $DISPLAY
go version        # ≥ 1.27

# Optional but recommended
which dmenu       # or: rofi, wofi
which konsole     # or: st, alacritty, xterm

# Dev only
which Xephyr
which xprop
which xrandr
which xvfb-run
which Xvfb
```
