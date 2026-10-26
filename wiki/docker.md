---
id: docker
title: Docker Desktop & Test Environment
type: concept
lifecycle: current
description: "Docker desktop (noVNC/VNC) and test images for developing PapyrWM on non-Linux hosts."
created: "2026-10-16"
updated: "2026-10-17"
tags: [docker, testing]
sources:
  - file: Dockerfile
  - file: docker/entrypoint.sh
  - file: Makefile
---
# Docker Desktop & Test Environment

## Overview

Because PapyrWM is an X11 window manager, developing on non-Linux platforms (e.g., macOS)
requires an X11 runtime. PapyrWM provides Docker images that boot a minimal desktop
with Xvfb, PapyrWM, and VNC/noVNC support.

Two desktop targets are provided:
1. **noVNC (default / preferred)**: Serves HTML5 browser-based VNC on `http://127.0.0.1:6080/vnc.html`.
2. **plain VNC (alternative)**: Exposes standard RFB on `127.0.0.1:5900` for native VNC viewers (such as macOS Screen Sharing).

A dedicated `test` target packages the build environment, Xvfb, and testing tools for running unit and integration suites inside a container.

## Security Note

The VNC server runs without authentication (`-nopw`). Therefore, all published container ports
bind strictly to `127.0.0.1` on the host (`-p 127.0.0.1:6080:6080` and `-p 127.0.0.1:5900:5900`).
Never bind these ports to `0.0.0.0` on untrusted networks.

## Quick Start

```bash
# Build all images (novnc, vnc, test)
make docker-build

# Run browser desktop (open http://127.0.0.1:6080/vnc.html)
make docker-run

# Run plain VNC desktop (open vnc://127.0.0.1:5900)
make docker-run-vnc

# Run test suite inside Docker
make docker-test

# Run lint inside Docker test image (golangci-lint v2)
make lint
```

## Desktop Environment Details

- **User**: `papyr` (non-root, UID 1000, `HOME=/home/papyr`)
- **Config**: Seeded at `~/.config/papyrwm/config.json` with `terminals: ["xterm"]` and `runners: ["dmenu_run"]`
- **Autostart**: Seeded with three mock windows (`red`, `green`, `blue`)
- **Display**: Virtual X server running at `1280x720x24`
- **Cursor**: Standard `left_ptr` cursor initialized via `xsetroot`
- **Fonts**: The core `fixed` font comes from the X server; the image installs it with `font-misc-misc`. Opt-in TrueType uses the Go Regular face compiled into the binary, so it needs no extra font package and its captures do not depend on system fonts
- **Shutdown**: Entrypoint traps `INT`/`TERM`/`HUP`, requests PapyrWM shutdown, and cleans up Xvfb/VNC/noVNC child processes

## Test Windows (`papyr-mock`)

`papyr-mock` is a purpose-built test client (using only `jezek/xgb` + `xgbutil`) that opens a
solid-colored window displaying its name and current geometry. It allows visual and programmatic
verification of window placement, ribbon order, and X11 protocol handling.

### Command-Line Flags

| Flag | Default | Exercises / Audit Finding |
|---|---|---|
| `-name <name>` | `mock` | Window identifier, `WM_NAME`, `WM_CLASS` (#9, #34, #42) |
| `-color <hex>` | (palette lookup) | Background color (6-digit hex RRGGBB) |
| `-depth <24\|32>` | `24` | 32-bit ARGB visual and frame handling (#8) |
| `-no-delete` | `false` | Omits `WM_DELETE_WINDOW` to test `KillClient` fallback (#13) |
| `-transient-for <name>` | `""` | Sets transient-for hint for dialog handling (#15) |
| `-request-size <WxH>` | `""` | Issues `ConfigureRequest` after map (#15) |
| `-fullscreen` | `false` | Requests `_NET_WM_STATE_FULLSCREEN` via EWMH (#19–#22) |
| `-no-take-focus` | `false` | Omits `WM_TAKE_FOCUS` protocol (#23) |
| `-input=<bool>` | `true` | Controls `WM_HINTS` input focus hint (#23) |

### Built-in Color Palette

When `-color` is omitted, `-name` selects from standard colours:
`red` (`ff0000`), `green` (`00ff00`), `blue` (`0000ff`), `yellow` (`ffff00`),
`magenta` (`ff00ff`), `cyan` (`00ffff`), `orange` (`ffa500`), `white` (`ffffff`),
`indigo` (`4b0082`), `violet` (`ee82ee`). Any other name renders grey
(`888888`). The table lives in one place, `internal/mockcolors`, shared by
`papyr-mock` and the integration tests: `spawnMock` passes `-color` from it
and `assertRibbonOrder` fails on unknown names or wrong centre pixels.

### Launching Test Sequences

Inside the running desktop or during development, run:
```bash
docker/demo.sh red green blue
# or pass custom flags:
docker/demo.sh red green -- -depth 32 yellow
```

## Related

- [docker_audit_plan.md](docker_audit_plan.md) — how the images were built and audited
- [dependencies.md](dependencies.md) — runtime and test dependencies
- [frame-decorations.md](frame-decorations.md) — what the frames in the desktop look like
