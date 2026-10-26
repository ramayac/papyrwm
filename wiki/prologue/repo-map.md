---
id: repo-map
title: Repo Map
type: concept
lifecycle: current
description: "Overview of the repository architecture, high-signal areas, and build instructions."
created: "2026-10-17"
updated: "2026-10-26"
tags: [wiki, repo-map]
sources:
  - file: Makefile
  - file: go.mod
  - file: internal/wm/main.go
---
# Repo Map

## Purpose

PapyrWM is a minimalist X11 paper-style window manager written in Go. Windows
sit in an infinite horizontal ribbon and the camera pans to keep the focused
window centered. It is for Linux X11 users who want a scrolling, keyboard-driven
WM with retro (Windows 3.11 / Window Maker) frames.

## High-Signal Areas

| Path | Role |
|---|---|
| `cmd/papyrwm/main.go` | Launcher: sets version variables and calls `wm.Run` |
| `cmd/papyr-mock/`, `internal/mockcolors/` | Coloured test client for integration tests and Docker demos, and its single colour-name table |
| `internal/wm/main.go` | `Run()` (X connection, startup, event loop), core `PapyrWM` state, `handleIPCCommand` |
| `internal/wm/wm_animation.go`, `wm_fullscreen.go`, `wm_lifecycle.go`, `wm_spawn.go` | Camera tween and slide, fullscreen, close/quit/clear session, process spawning (`Executor`) |
| `internal/wm/layout.go` | Ribbon geometry, camera, `Relayout()`, EWMH hints |
| `internal/wm/frame.go` | Reparenting frames, control events, `_NET_FRAME_EXTENTS` |
| `internal/wm/theme.go`, `theme_draw.go`, `title.go` | Theme resolution, per-style layout, native rendering, titles |
| `internal/wm/text.go` | Font config/resolution, core vs TrueType backends, rasterization, ZPixmap encoding, `PutImage` upload, font lifecycle |
| `internal/wm/theme_picker.go`, `theme_selection.go` | Live theme picker popup (owns its own font) and transactional selection |
| `theme/*.json` | Built-in themes (embedded); all colours live here |
| `internal/wm/config.go`, `config_reload.go` | Config schema, defaults, hot reload, key and mouse bindings (`registerBindings`) |
| `internal/wm/ipc.go`, `papyrwm-ctl` | Unix-socket IPC and its CLI |
| `internal/wm/session.go` | Session save/restore |
| `anim/` | Zero-dependency tween engine |
| `docker/`, `Dockerfile` | noVNC/VNC desktop and test images |
| `testdata/config-matrix/` | Gap/width/animation configs for the matrix tests |

## Generated Artifacts

- `bin/` — compiled `papyrwm` and `papyr-mock` binaries.
- `test-artifacts/` — integration screenshots, panoramas and theme snapshots (gitignored).
- `coverage*.out`, `coverage.html` — coverage reports.

## Build and Run Path

```bash
make build              # bin/papyrwm
make test               # unit tests (no X server)
make test-integration   # Xvfb integration tests
make theme-snapshots    # screenshots for every theme/*.json
make lint               # golangci-lint in Docker
make dev                # build + Xephyr + run on :1
```

## Ignored Paths (from .wikirc)

`wiki/`, `bin/`, `test-artifacts/`, `*.log`, `*.tmp`, `coverage*`.

## Related

- [schema.md](schema.md) — the contract this page must satisfy.
- [operations/ingest.md](../operations/ingest.md) — how this page gets updated.
- [README.md](../README.md) — wiki rules and navigation.
- [dependencies.md](../dependencies.md) — runtime and build dependencies.
- [frame-decorations.md](../frame-decorations.md) — theme and frame architecture.
