---
status: current
description: "Catacumba-inspired in-process PluginHost, shared overlay surface, Mod4-p Plugins drawer, and built-in plugins."
superseded_by: ""
created: "2026-12-31"
updated: "2026-12-31"
tags: ["plugins", "architecture", "overlays", "ipc"]
references: ["source:internal/wm/plugin_host.go", "source:internal/wm/plugin_drawer.go", "source:internal/wm/overlay.go", "source:internal/wm/ui_widgets.go", "source:internal/wm/capture.go", "source:internal/wm/plugin_workspaces.go", "source:internal/wm/plugin_theme_picker.go", "source:internal/wm/plugin_window_overview.go", "source:internal/wm/plugin_window_rules.go", "source:internal/wm/plugin_minimap.go", "source:internal/wm/plugin_screenshots.go", "source:internal/wm/plugin_debug_session.go", "source:internal/wm/plugin_spawn_mock.go", "source:internal/wm/plugin_ui_bench.go", "source:internal/mockclient/mockclient.go", "source:papyrwm-ctl"]
---
# Plugin System

## Overview

PapyrWM structures optional window-management features, overlays, capture tools, and developer utilities as self-contained plugins managed by `PluginHost` ([plugin_host.go](../internal/wm/plugin_host.go)).

This design adapts the in-process `PluginHost` and unified drawer model from `Catacumba` while preserving every PapyrWM guardrail:

- **0 CGo (`CGO_ENABLED=0`)** and **<= 3 direct Go modules** (see [dependencies.md](dependencies.md) and [wontdo.md](wontdo.md)).
- **Single X11 event-loop thread (`xevent.Main()`)**: all X11 requests and live mutations execute on the main loop; background timers and IPC calls route through root `ClientMessage`s.
- **Theme-native rendering**: all overlays read `wm.decorationTheme().Palette` (see [colors.md](colors.md)) and render text via `drawText` (core `fixed` and opt-in TrueType; see [frame-decorations.md](frame-decorations.md)).

## Architecture

```mermaid
flowchart LR
    subgraph Engine["Core WM Engine"]
        Core["1D Ribbon Core & Frames"]
        Overlay["overlaySurface + FT2 Widgets\n(overlay.go + ui_widgets.go)"]
        Host["PluginHost & Mod4-p Drawer\n(plugin_host.go + plugin_drawer.go)"]
        IPC["Unix Socket IPC\n(ipc.go + papyrwm-ctl)"]
    end

    subgraph Builtins["Built-in Plugins"]
        Nav["Navigation & Layout:\nworkspaces, window_overview, window_rules"]
        UI["UI & Overlays:\ntheme_picker, minimap"]
        Tools["Tools & Capture:\nscreenshots"]
        Debug["Debug & Testing:\ndebug_session, spawn_test_windows,\nui_test_window"]
    end

    Host --> Nav
    Host --> UI
    Host --> Tools
    Host --> Debug
    UI --> Overlay
    Nav --> Overlay
    Host --> Overlay
    IPC --> Host
```

### Opt-In Hook Interfaces

Every plugin implements the minimal `Plugin` interface (`ID`, `Title`, `Group`, `DefaultEnabled`, `OnEnable`, `OnDisable`). Additional capabilities are discovered through narrow opt-in interfaces:

- `PluginConfigValidator` — validates `config.json` `plugins.<id>` options during startup and hot-reload.
- `PluginBindingProvider` — registers root keyboard shortcuts only while the plugin is enabled.
- `PluginIPCProvider` — exposes read-only (lock-free snapshot) and mutating (event-loop serialized) commands to `papyrwm-ctl`. Disabled plugins reject their IPC commands automatically.
- `PluginPlacementHook` — routes newly managed windows (`manageWindow`) by `WM_CLASS` / instance after session restore.
- `PluginLifecycleHook` — receives `OnRelayout`, `OnWorkspaceChange`, and `OnFullscreenChange` events.
- `PluginOverlayHook` — integrates X11 popup or HUD windows, modal mutual exclusion, Z-order stacking, transactional `prepareConfig`/`commitConfig` font replacement, and teardown cleanup.
- `PluginClientMessageHook` — handles custom root `ClientMessage` events (such as auto-hide timer ticks) on `xevent.Main()`.

### Shared `overlaySurface` & Focus Tiers

[overlay.go](../internal/wm/overlay.go) and [ui_widgets.go](../internal/wm/ui_widgets.go) provide one X11 window, GC, font, chiseled bevel-panel, and FastTracker II (`ft2-clone`)-style control toolkit (`13x12` 3D checkboxes, `11x11` 3D diamond radio buttons, sunken LCD wells, and press-and-release 3D pushbuttons) with two focus tiers:

1. **Modal popups** (`Mod4-p` Plugins drawer, `Mod4-t` Theme picker, `Mod4-o` Window overview, `Mod4-F10` UI Component Test Bench): use `RootDepth`/`RootVisual`, grab the keyboard, support mouse press-and-release controls, and restore client/dialog focus on close. Opening any modal popup automatically closes any other open modal popup first.
2. **Passive HUD overlays** (`minimap`): never grab keyboard or steal input focus, hide automatically when a window enters fullscreen, and stay stacked below active modal popups.

## Unified `Mod4-p` Plugins Drawer & Persistence

Pressing `Mod4-p` (or running `papyrwm-ctl plugins-popup`) opens the interactive **Plugins & Mods** drawer:

- `Up` / `Down` (or `j` / `k`, `Home` / `End`) selects a plugin across grouped sections.
- `Space` toggles the selected plugin live (`OnEnable` / `OnDisable`, re-grabbing root keybindings immediately) and patches `plugins.<id>.enabled` atomically in `config.json` while preserving unrelated JSON fields.
- `Enter` / `Escape` closes the drawer and restores focus to the active dialog or window.

## Built-in Plugins

| ID | Group | Default | Shortcut | IPC Command | Purpose |
|---|---|---|---|---|---|
| `workspaces` | Navigation & Layout | ON | `Mod4-1..0`, `Mod4-Shift-1..0` | `workspace <N>`, `move-to-workspace <N>` | Multi-workspace switching and window movement. Disabling consolidates open windows onto workspace 1 (`resizeWorkspaces(1)`) for single-ribbon mode. |
| `window_overview` | Navigation & Layout | ON | `Mod4-o` | `overview` | Searchable cross-workspace jump list covering both ribbon windows and floating dialogs (`[floating]`), with live type-to-filter (`Ctrl+U` clears, `Ctrl+C`/`Mod4-o`/`Esc` closes) and `Enter` jump. |
| `window_rules` | Navigation & Layout | ON | — | — | Matches `config.json` `rules` (`class`, `instance`) to assign initial `workspace`, `width_ratio`, or `float: true`. |
| `theme_picker` | UI & Overlays | ON | `Mod4-t` | `theme-picker` | Live keyboard & mouse theme selector with 3D diamond radio indicators and atomic `config.json` persistence. |
| `minimap` | UI & Overlays | ON | `Mod4-m` | `minimap` | Non-focus-stealing HUD combining clickable workspace pips (`1..N`) with a clickable 1D active-ribbon radar and camera viewport bracket (`mode`: `toggle`, `auto`, `always`). |
| `screenshots` | Tools & Capture | ON | `Print`, `Mod4-Print` | `screenshot [root\|window\|panorama]` | Pure-Go X11 PNG capture (`root` viewport, focused `window` crop, or stitched active-ribbon `panorama`); `plugins.screenshots.mode` sets the default mode for `Print` and bare `papyrwm-ctl screenshot`. |
| `debug_session` | Debug & Testing | OFF | `Mod4-F12` | `debug-snapshot` | Writes `~/.config/papyrwm/debug-snapshot.json` (`0600`) and returns live WM diagnostic state over IPC. |
| `spawn_test_windows` | Debug & Testing | OFF | `Mod4-F9` | `spawn-test-window [color]` | Spawns solid-coloured test windows cycling through `internal/mockcolors` via `papyr-mock` or `papyrwm --internal-test-window`. |
| `ui_test_window` | Debug & Testing | OFF | `Mod4-F10` | `ui-test` | Interactive FastTracker II widget test bench (`13x12` checkboxes, `11x11` diamond radio groups, sunken hex telemetry LCDs, and 3D pushbuttons). |

## Screenshots

| `Mod4-p` Plugins & Mods Drawer + Minimap (`fasttracker`) | `Mod4-o` Window Overview + Minimap (`fasttracker`) |
|---|---|
| ![Plugins & Mods drawer](screenshots/fasttracker-plugins-drawer.png) | ![Window Overview](screenshots/fasttracker-window-overview.png) |

![FT2 UI Component Test Bench (`Mod4-F10`) on FastTracker II theme](screenshots/fasttracker-ui-test-bench.png)

![Ribbon Minimap HUD on FastTracker II theme](screenshots/fasttracker-minimap.png)

## Configuration Example

```json
{
  "plugins": {
    "minimap": {
      "enabled": true,
      "mode": "toggle",
      "position": "top-right",
      "timeout_ms": 1200
    },
    "screenshots": {
      "enabled": true,
      "mode": "root",
      "dir": "/home/user/Pictures/papyrwm"
    },
    "debug_session": { "enabled": false },
    "spawn_test_windows": { "enabled": false },
    "ui_test_window": { "enabled": false }
  },
  "rules": [
    { "class": "Firefox", "workspace": 2, "width_ratio": 0.75 },
    { "class": "CopyQ", "float": true }
  ]
}
```

## Related

- [functional_core_plan.md](functional_core_plan.md) — Functional Core / Imperative Shell workspace architecture.
- [keyboard-mappings.md](keyboard-mappings.md) — Configurable keyboard and mouse bindings.
- [ipc_plan.md](ipc_plan.md) — Unix-socket IPC protocol and `papyrwm-ctl` commands.
- [workspace_indicator_plan.md](workspace_indicator_plan.md) — Original workspace indicator design extended by `minimap`.
