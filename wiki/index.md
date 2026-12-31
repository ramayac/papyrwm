---
status: current
description: "Catalog of all wiki pages with one-line descriptions."
superseded_by: ""
---
# Wiki Index

## Prologue

- [README.md](README.md) | Purpose, rules, and shell-first navigation.
- [prologue/schema.md](prologue/schema.md) | Required structure and maintenance contract.
- [prologue/phases.md](prologue/phases.md) | Phase rollout plan.
- [prologue/repo-map.md](prologue/repo-map.md) | Current repo architecture and exclusions.
- [prologue/log.md](prologue/log.md) | Append-only timeline of wiki maintenance.

## Operations

- [operations/ingest.md](operations/ingest.md) | How to absorb a repo change into the wiki.
- [operations/query.md](operations/query.md) | How to answer questions from the wiki first.
- [operations/lint.md](operations/lint.md) | How to health-check and repair wiki drift.

## Architecture & Behaviour

- [plugin-system.md](plugin-system.md) | Catacumba-inspired `PluginHost`, `Mod4-p` Plugins drawer, and 8 built-in plugins.
- [functional_core_plan.md](functional_core_plan.md) | Functional Core / Imperative Shell architecture, multi-workspaces, and automated testing.
- [workspace_indicator_plan.md](workspace_indicator_plan.md) | Historical workspace indicator plan superseded by the `minimap` plugin.
- [per_workspace_session_plan.md](per_workspace_session_plan.md) | Backwards-compatible v2 per-workspace session save and restore (implemented).
- [tile-ideas.md](tile-ideas.md) | Source-backed inspection of `isene/tile` (transferable ideas, compositing, multi-monitor) with #1 floating/dialog classifier implemented.
- [tile_inspired_roadmap.md](tile_inspired_roadmap.md) | Phased implementation and test roadmap (Phases T1–T5) for the remaining `isene/tile`-inspired features.
- [audit006.md](audit006.md) | Codebase-wide audit of logic gaps, security bugs, performance issues, and documentation drift (post PR #15).
- [audit005.md](audit005.md) | Go and X11 optimization and simplicity audit.
- [frame-decorations.md](frame-decorations.md) | Frame geometry, controls, button placement and renderers for win31, windowmaker, fasttracker, papyr.
- [colors.md](colors.md) | Colour roles, JSON theme files, precedence and theme previews.
- [margins.md](margins.md) | Gap, fallback border width and theme frame extents.
- [cyclic-width.md](cyclic-width.md) | Cyclic window width ratios.
- [keyboard-mappings.md](keyboard-mappings.md) | Keyboard and mouse bindings.
- [ipc_plan.md](ipc_plan.md) | IPC socket and `papyrwm-ctl` commands.
- [docker.md](docker.md) | Docker desktop and test images.
- [dependencies.md](dependencies.md) | Runtime, build and test dependencies.
- [lessons.md](lessons.md) | Bugs found, root causes and fixes.
- [wontdo.md](wontdo.md) | Why PapyrWM stays on X11 (no Wayland port).
