---
status: current
description: "Overview of the repository architecture, high-signal areas, and build instructions."
superseded_by: ""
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
| `cmd/papyrwm/main.go` | Entry point: X connection, flags, event loop startup |
| `cmd/papyr-mock/`, `internal/mockclient/` | Shared coloured X11 test client used by integration tests, Docker demos, and `papyrwm --internal-test-window` |
| `internal/wm/main.go` | Core `PapyrWM` state, event-loop dispatch, window management |
| `internal/wm/plugin_host.go`, `plugin_drawer.go`, `overlay.go`, `ui_widgets.go` | `PluginHost` lifecycle/hook registry, `Mod4-p` Plugins & Mods drawer, shared modal/HUD X11 overlay surface, and FT2 widget primitives |
| `internal/wm/plugin_*.go`, `capture.go` | Built-in plugins (`workspaces`, `window_overview`, `window_rules`, `theme_picker`, `minimap`, `screenshots`, `debug_session`, `spawn_test_windows`, `ui_test_window`) and shared pure-Go PNG capture |
| `internal/wm/workspace.go`, `workspace_ops.go` | Pure X11-free `Workspace` ribbon core, placement math, multi-workspace ops |
| `internal/wm/layout.go` | Camera math, `ApplyPlacements` diffing, `Relayout()`, EWMH hints |
| `internal/wm/floating.go` | Pure 3-pass floating/transient classifier, dialog centering, workspace-following dialogs |
| `internal/wm/frame.go` | Reparenting frames, control events, `_NET_FRAME_EXTENTS` |
| `internal/wm/theme.go`, `theme_draw.go`, `title.go` | Theme resolution, per-style layout, native rendering, titles |
| `internal/wm/text.go` | Font config/resolution, core vs TrueType backends, rasterization, ZPixmap encoding, `PutImage` upload, font lifecycle |
| `internal/wm/theme_picker.go`, `theme_selection.go` | Live theme picker popup (owns its own font) and transactional selection |
| `theme/*.json` | Built-in themes (embedded); all colours live here |
| `internal/wm/config.go`, `config_reload.go` | Config schema, defaults, key/mouse binding tables, hot reload |
| `internal/wm/wm_animation.go`, `wm_fullscreen.go`, `wm_lifecycle.go`, `wm_spawn.go` | Camera tweening, fullscreen state, quit/clear-session teardown, process spawning |
| `internal/wm/ipc.go`, `papyrwm-ctl` | Unix-socket IPC and its CLI |
| `internal/wm/session.go` | Per-workspace v2 session save/restore (with legacy v1 fallback) |
| `anim/` | Zero-dependency tween engine |
| `docker/`, `Dockerfile*` | noVNC/VNC desktop and test images |
| `testdata/config-matrix/` | Gap/width/animation configs for the matrix tests |

## Generated Artifacts

- `bin/` — compiled `papyrwm` and `papyr-mock` binaries.
- `test-artifacts/` — integration screenshots, panoramas and theme snapshots (gitignored).
- `coverage*.out`, `coverage.html` — coverage reports.

## Build and Run Path

```bash
make ci-local              # full local CI parity (check + lint-local + fuzz + Xvfb race + matrix + build)
make install-hooks         # install .githooks/pre-push -> make ci-local
make check                 # fast inner-loop: verify, gofmt, vet, CGO=0 build, race unit tests, wiki lint
make lint-local            # local golangci-lint v2 + sh -n + govulncheck
make build                 # bin/papyrwm
make test                  # unit tests (no X server)
make test-integration      # Xvfb integration tests
make test-integration-race # Xvfb integration tests with -race
make theme-snapshots       # screenshots for every theme/*.json
make lint                  # golangci-lint in Docker
make dev                   # build + Xephyr + run on :1
```

## Ignored Paths (from .wikirc)

`wiki/`, `bin/`, `test-artifacts/`, `*.log`, `*.tmp`, `coverage*`.

## Related

- [schema.md](schema.md) — the contract this page must satisfy.
- [operations/ingest.md](../operations/ingest.md) — how this page gets updated.
- [README.md](../README.md) — wiki rules and navigation.
- [dependencies.md](../dependencies.md) — runtime and build dependencies.
- [frame-decorations.md](../frame-decorations.md) — theme and frame architecture.
