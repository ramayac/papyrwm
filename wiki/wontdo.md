---
id: wontdo
title: "Won't Do: Wayland Port"
type: decision
lifecycle: current
description: "Decision record: why PapyrWM stays on X11 and does not port to Wayland."
created: "2026-08-02"
updated: "2026-10-16"
tags: [wayland, decision]
status: accepted
---
# Won't Do: Wayland Port

**Status:** Evaluated and deferred (2026-08-02)

## Summary

PapyrWM will remain an X11 window manager. A port to Wayland is not planned.

> **Related:** [`paperwm-concepts.md`](paperwm-concepts.md) — concept evaluation · [`dependencies.md`](dependencies.md) — current dependency stack

## Evaluation

| Factor | X11 (current) | Wayland |
|---|---|---|
| **Go ecosystem** | Mature (`xgbutil`, `xgb`) — production-ready | Immature — mostly CGo wrappers around `wlroots` (C library) |
| **Code complexity** | Small pure-Go WM codebase | ~5,000+ lines minimum — you're also the **compositor** (rendering, vsync, damage tracking) |
| **Nested testing** | `Xephyr` — works out of the box | `wlroots` has a headless backend, but no simple "window-in-window" tester like Xephyr |
| **App compatibility** | Broad compatibility for X11 clients and XWayland sessions | Native Wayland apps are growing, but many still need XWayland (which you'd have to implement) |
| **Dependency stack** | Pure Go (just `jezek/xgb`) | Requires `wlroots` (C), `libinput` (C), `libdrm` (C), `mesa/GL` — build system nightmare |
| **Future-proof** | Legacy, but will be supported for decades via XWayland | The future, but moving target |

## Rationale

1. **Scope** — PapyrWM is a learning/experimental WM. X11 keeps the scope manageable: finish features, understand window management concepts, have something usable.

2. **Go + Wayland is immature** — The few Go Wayland WMs that exist (mahonia, waymonad) are abandoned or experimental. The Go/Wayland story is mostly "call wlroots from CGo," which defeats the purpose of using Go.

3. **Concepts transfer** — Layout algorithms, keybinding systems, config parsing, session management — all of this is identical between X11 and Wayland. The display protocol is just the bottom layer.

4. **Migration path exists** — PapyrWM can run under a Wayland compositor's XWayland, or the layout engine could be ported to a wlroots-based compositor later.

## What a Wayland port would require

- wlroots CGo bindings
- DRM/KMS display setup
- libinput device handling
- xdg-shell protocol implementation
- OpenGL/Vulkan rendering pipeline
- XWayland support for legacy apps
- layer-shell for bars/panels

This is essentially a different project.
