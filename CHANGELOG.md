# Changelog

## Unreleased

- Windows 3.1/3.11-inspired `win31` decorations are now the default, including
  configurations without `appearance.theme`; select `papyr` for the old look.
- Added native beveled controls, bitmap-font titles, palette/height overrides,
  and in-place theme reload with preserved clients and fullscreen state.
- Unified frame geometry and client extents; corrected stipple GC ordering and
  minimized-client mapping transitions. Added managed-frame and 32-bit rendering
  tests. Window Maker remains deferred. See [the delivery report](wiki/retro-ui-plan.md).

- In-flight audit execution and wave tracking: [`wiki/docker_audit_plan.md`](wiki/docker_audit_plan.md).
- Removed deprecated `toggle_wider` key alias; use `cycle_width` (`Mod4-w`) for width cycling.
- Bumped toolchain references to Go 1.27 (`go.mod`, CI, Docker build image, docs).

All notable changes to PapyrWM are documented in the project wiki.
See [`wiki/lessons.md`](wiki/lessons.md) for a detailed history of bug fixes,
root cause analyses, and architectural decisions.

For planned work and feature roadmaps, see [`wiki/fixplan.md`](wiki/fixplan.md).
