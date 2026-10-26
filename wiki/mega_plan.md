---
id: mega_plan
title: PapyrWM — Mega Plan (Audit-Driven Roadmap)
type: concept
lifecycle: legacy
description: "Audit-driven roadmap; execution tracking moved to docker_audit_plan.md."
created: "2026-08-08"
updated: "2026-10-16"
tags: [plan, roadmap, historical]
---

> ⚠️ **STATUS: LEGACY** — Historical context. Do not treat as current behavior.

# PapyrWM — Mega Plan (Audit-Driven Roadmap)

**Generated:** 2026-08-08 | **Based on:** Full codebase audit
**Status key:** 🔲 = Planned, 🟡 = In Progress, ✅ = Done
**Execution source of truth:** [`docker_audit_plan.md`](docker_audit_plan.md)

---

## Phase 1 — Critical Gaps (Must Fix Before Public Release)

| ID | Item | Status |
|----|------|--------|
| C1 | Virtual desktops/workspaces (Super+1–Super+0) | 🔲 → [plan](workspaces_plan.md) |
| C2 | Window rules (pin class→width, class→workspace) | 🔲 → depends on [config](config_and_session_plan.md) |
| C3 | Configuration hot-reload (IPC reload or SIGHUP) | ✅ → [plan](config_and_session_plan.md) (audit #27) |
| C4 | Session restore reliability (race-free FocusIdx) | 🔲 → [plan](config_and_session_plan.md) |
| C5 | IPC/control socket (papyrwm-ctl) | ✅ → [plan](ipc_plan.md) (audit #4, #38) |
| C6 | `_NET_WM_WINDOW_TYPE` handling (DOCK, DESKTOP, etc.) | 🔲 |
| C7 | Save-set ownership for client windows | ✅ (audit #7) |

## Phase 2 — Code Quality & Architecture

| ID | Item | Status |
|----|------|--------|
| A1 | Extract from `main.go`: `wm_animation.go`, `wm_fullscreen.go`, `wm_spawn.go`, `wm_lifecycle.go` | ✅ |
| A2 | Fix duplicate `// 4b.` section labels in `main.go` | ✅ |
| A3 | Fix `buildSpawnEnv` stripping `DBUS_SESSION_BUS_ADDRESS` | ✅ |
| A4 | Fix `Quit()` blocking `time.Sleep(2s)` — event-driven grace period | ✅ |
| A5 | Evaluate `context.Context` for goroutine lifecycle | ✅ Deferred — `xDead atomic.Bool` is sufficient |
| A6 | Replace `Spawn func(...)` with `Executor` interface | ✅ (audit #1) |
| A7 | Add `ensureWinWidthMap()` helper to reduce map-init duplication | ✅ |
| A8 | Mouse binding replay/sync correctness | ✅ (audit #17) |

## Phase 3 — Protocol Compliance (ICCCM/EWMH)

| ID | Item | Status |
|----|------|--------|
| B1 | `_NET_WM_STATE_DEMANDS_ATTENTION` | 🔲 |
| B2 | `_NET_WM_STATE_HIDDEN` for minimized windows | 🔲 |
| B3 | `_NET_CLOSE_WINDOW` support | 🔲 |
| B4 | `_NET_WM_WINDOW_TYPE` (DOCK, DESKTOP, TOOLBAR, MENU, etc.) | 🔲 |
| B5 | `_NET_WM_STRUT` / `_NET_WM_STRUT_PARTIAL` for panels | 🔲 |
| B6 | `_NET_WM_STATE_SKIP_TASKBAR` / `_NET_WM_STATE_SKIP_PAGER` | 🔲 |
| B7 | `_NET_WM_DESKTOP` per-window | 🔲 → depends on [workspaces](workspaces_plan.md) |
| B8 | Startup Notification Protocol (`_NET_STARTUP_INFO`) | 🔲 |
| B9 | `_NET_REQUEST_FRAME_EXTENTS` dynamic response | 🔲 |
| B10 | `_NET_SUPPORTING_WM_CHECK` root hint | ✅ (audit #26) |
| B11 | `WM_TRANSIENT_FOR` floating dialog behavior | ✅ (audit #15) |

## Phase 4 — Polish & Delight

| ID | Item | Status |
|----|------|--------|
| D1 | Floating window toggle (`Super+Shift+Space`) | 🔲 |
| D2 | Drag-to-reorder from frame border | 🔲 |
| D3 | Resize via mouse (`Mod4+RightClick+Drag`) | 🔲 |
| D4 | Horizontal scroll wheel (buttons 6/7) | 🔲 |
| D5 | Gap size keybindings (`Super+plus`/`Super+minus`) | 🔲 |
| D6 | Window swallowing (dwm-style) | 🔲 |
| D7 | Status bar integration (`_NET_WM_STRUT` passthrough) | 🔲 → depends on [workspaces](workspaces_plan.md) |
| G3 | Man page (`papyrwm.1`) | 🔲 |
| G4 | Systemd user unit (`papyrwm.service`) | 🔲 |
| G5 | `--replace` flag for WM replacement | 🔲 → may use [IPC](ipc_plan.md) |
| H3 | `CONTRIBUTING.md` | 🔲 |

## Phase 5 — Testing & CI

| ID | Item | Status |
|----|------|--------|
| F1 | Integration test geometry assertions | 🔲 |
| F2 | Fullscreen toggle integration test | 🔲 |
| F3 | Config fuzz test (random JSON → no panics) | 🔲 |
| F4 | Animation cancellation test | 🔲 |
| F5 | Session restore race test | 🔲 |
| F6 | `_NET_WM_STATE_DEMANDS_ATTENTION` test | 🔲 |
| G1 | `.golangci.yml` configuration | ✅ |
| G2 | Release binary stripping (`-s -w` ldflags) | 🔲 |

## Items Deliberately Out of Scope

- Wayland port (see [`wontdo.md`](wontdo.md))
- Compositing / transparency / vsync
- Title bars with text rendering
- Column stacking (PaperWM vertical columns) — revisit with user feedback
- Multi-monitor support
- Minimap (removed — needs safe reimplementation before return)
