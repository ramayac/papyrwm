---
id: cursor
title: Mouse Cursor
type: concept
lifecycle: current
description: "Mouse cursor behaviour: PapyrWM inherits X11 defaults; optional user setup."
created: "2026-08-02"
updated: "2026-10-17"
tags: [cursor, x11]
sources:
  - file: internal/wm/main.go
  - file: docker/entrypoint.sh
---
# Mouse Cursor

**Feature:** X11 cursor behaviour  
**Implemented:** inherits X11 defaults  
**Files:** `main.go` (root window setup)

## Overview

PapyrWM does **not** set a custom mouse cursor. It inherits the default X11
cursor (usually a left-pointing arrow, `XC_left_ptr`). The cursor is managed
entirely by the X server — PapyrWM's job is to manage windows, not input
devices.

## How it works

X11 cursors follow an inheritance model:

1. The **root window** has a cursor (set by the display manager or the first
   client to call `XDefineCursor`)
2. All **child windows** inherit the root window's cursor unless they
   explicitly set their own
3. Each application can set its own cursor per-window (e.g., text I-beam
   in terminals, hand pointer in web browsers)

PapyrWM sets the root window's background colour at startup but does **not**
change the cursor — so whatever cursor your display manager (SDDM, GDM,
LightDM) or `.xinitrc` configured is what you get.

## Default cursor

On most Linux systems, the default X11 cursor is a left-pointing arrow
(usually from the `Adwaita` or `DMZ-White` cursor theme). Xorg selects
the cursor theme based on:

```
~/.Xresources or /etc/X11/Xresources:
Xcursor.theme: Adwaita
Xcursor.size:  24
```

Or via environment variables:
```bash
export XCURSOR_THEME=Adwaita
export XCURSOR_SIZE=24
```

## Customizing the cursor

### Option 1: X resources (recommended)

Add to `~/.Xresources`:
```
Xcursor.theme: Breeze_Snow
Xcursor.size:  32
```

Then load it before starting PapyrWM:
```bash
xrdb -merge ~/.Xresources
```

### Option 2: Environment variables

In your `.xinitrc` or display manager startup:
```bash
export XCURSOR_THEME=capitaine-cursors
export XCURSOR_SIZE=28
exec papyrwm
```

### Option 3: xsetroot (runtime)

Change the root window cursor at any time:
```bash
# List available cursor names
xsetroot -cursor_name left_ptr
xsetroot -cursor_name crosshair
xsetroot -cursor_name watch
```

Common X11 cursor names:

| Name | Appearance |
|---|---|
| `left_ptr` | Arrow pointing left-up (default) |
| `crosshair` | Crosshair |
| `hand2` | Pointing hand |
| `watch` | Hourglass / spinner |
| `xterm` | Text I-beam |
| `fleur` | 4-way move arrows |
| `sb_h_double_arrow` | Horizontal resize |
| `sb_v_double_arrow` | Vertical resize |

### Option 4: lxappearance

GUI tool that sets both GTK themes and X cursor themes:
```bash
lxappearance
```

## Cursor during drag operations

When dragging a window to reorder (`Super + Click + Drag`), the cursor
remains whatever it was before the drag started. PapyrWM does not change
the cursor to indicate a drag state (e.g., a "grabbing" hand). This is
a known limitation — adding drag cursor feedback would require tracking
the drag state and calling `XDefineCursor` on the grabbed window.

## Cursor on the root window

When the mouse is over the root window (no window underneath), the root
window's cursor is displayed. On a bare Xvfb or minimal X server, this defaults
to the "X" cursor, which can mask stuck-grab symptoms. Use `xsetroot -cursor_name left_ptr`
(as configured in the Docker desktop environment) to set a standard pointer.

## Design decisions

- **No custom cursor** — Cursor management is a separate concern handled by the
  X server and user configuration.
- **No cursor theme** — cursor themes are managed by `libXcursor` (a C
  library). Go has no equivalent. Users should configure this at the
  system level.
- **No drag cursor** — changing the cursor during drag would require
  per-window cursor tracking. Low priority for a keyboard-driven WM.
- **No cursor warping** — PapyrWM does not move the mouse cursor to the
  focused window (unlike some tiling WMs). This is a deliberate choice:
  keyboard focus and mouse position are independent.

## See also

- [`keyboard-mappings.md`](keyboard-mappings.md) — keyboard and mouse bindings
- [`paperwm-concepts.md`](paperwm-concepts.md) — fluid navigation concept


## Matching the retro frame theme

The default `win31` decorations do not replace application cursors or install a
cursor theme. A locally installed, appropriately licensed retro Xcursor theme
can be selected using the existing X resources/environment setup above. Keep
that selection in session setup; `papyrwm-ctl reload` changes decorations, not
application cursor settings. No proprietary cursor assets are bundled.
