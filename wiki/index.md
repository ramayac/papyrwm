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

## Features and behaviour

- [frame-decorations.md](frame-decorations.md) | Frame geometry, controls, button placement and renderers for win31, windowmaker, papyr.
- [colors.md](colors.md) | Colour roles, JSON theme files, precedence and theme previews.
- [margins.md](margins.md) | Gap, fallback border width and theme frame extents.
- [cyclic-width.md](cyclic-width.md) | Cyclic window width ratios.
- [keyboard-mappings.md](keyboard-mappings.md) | Keyboard and mouse bindings.
- [cursor.md](cursor.md) | Mouse cursor behaviour.
- [docker.md](docker.md) | Docker desktop and test images.
- [dependencies.md](dependencies.md) | Runtime, build and test dependencies.
- [lessons.md](lessons.md) | Bugs found, root causes and fixes.

## Plans

- [truetype-font-plan.md](truetype-font-plan.md) | Opt-in pure-Go antialiased fonts (implemented): delivered scope, deviations, measurements, configuration, X11 upload and on/off tests.

- [retro-ui-plan.md](retro-ui-plan.md) | Retro UI themes: implemented (win31 default, windowmaker, papyr, JSON themes, button placement).
- [ipc_plan.md](ipc_plan.md) | IPC socket and papyrwm-ctl (implemented v1).
- [docker_audit_plan.md](docker_audit_plan.md) | Docker images and audit fixes; execution source of truth.
- [audit001.md](audit001.md) | Code reuse and simplicity audit (planned).
- [config_and_session_plan.md](config_and_session_plan.md) | Config hot-reload and session reliability (partly delivered).
- [workspaces_plan.md](workspaces_plan.md) | Virtual desktops/workspaces (planned).
- [audit003.md](audit003.md) | Niri concept comparison and recommendations for PapyrWM 1.0 workspaces, fullscreen and minimap.
- [audit004.md](audit004.md) | Existing interaction baseline, polish opportunities, prioritization, and privacy-respecting product evidence.
- [niri-comparison.md](niri-comparison.md) | Detailed source-backed comparison with pinned niri implementation references.
- [test001.md](test001.md) | Test plan for generated state transitions, invariants, layout fuzzing, Xvfb integration, IPC and sessions.

## Decisions

- [wontdo.md](wontdo.md) | Why PapyrWM stays on X11 (no Wayland port).

## Historical (legacy)

- [paperwm-concepts.md](paperwm-concepts.md) | PaperWM concept evaluation.
- [mega_plan.md](mega_plan.md) | Earlier audit-driven roadmap.
- [fixplan.md](fixplan.md) | Earlier fix and enhancement plan.
- [minimap.md](minimap.md) | Removed minimap design.
- [original-idea.md](original-idea.md) | Original v0 prompt.
