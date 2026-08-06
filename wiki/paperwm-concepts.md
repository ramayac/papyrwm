# PapyrWM ↔ PaperWM: Concept Evaluation & Implementation Plan

*Evaluated 2026-08-02*

## PaperWM's Five Design Principles vs. PapyrWM

PaperWM is a GNOME Shell extension built around the metaphor of a continuous,
scrollable notebook. Its five core design principles are evaluated below
against PapyrWM's current architecture.

---

## 1. Infinite Horizontal Flow

> Continuous strip of windows laid side-by-side. Activating a window
> automatically pans the viewport to bring it into focus.

**Current state:** ✅ Already implemented.

PapyrWM has this from day one: infinite horizontal ribbon, side-by-side
tiling, and smooth 180ms camera animation on focus change.

**Gap:** The "viewport peeking" effect — where adjacent windows are partially
visible at the edges — is cosmetic and not worth chasing yet.

**Verdict:** Done. Polish later if desired.

---

## 2. Full-Height Vertical Columns

> Windows tile at 100% screen height. Multiple windows can be stacked
> vertically within the same column, sharing the same width. Columns cannot
> be subdivided horizontally.

**Current state:** ❌ Not implemented.

PapyrWM uses a flat `[]xproto.Window` list with a single focus index.
Implementing columns would require changing the core data model to
`[]Column` where each `Column` has `[]xproto.Window` and a `WidthRatio`.

### Impact assessment

| File | Change |
|---|---|
| `layout.go` | Full rewrite — column-aware stripWidth, cameraX, windowScreenX/Y, windowHeight, Relayout |
| `main.go` | Struct changes (Columns, ColIdx, WinIdx), navigation (left/right between columns, up/down within), column merge/split keybindings |
| `session.go` | Per-column save/restore |
| `main_test.go` | ~30 tests need updating |
| `main_integration_test.go` | 2 of 3 integration tests |

### Tradeoffs

- **Pro:** Core PaperWM identity. Enables powerful window organization without virtual desktops.
- **Con:** ~200+ LOC added. Touches every file. Flat model simplicity lost.
- **Risk:** Users may not actually stack vertically. It's an advanced workflow.

**Verdict:** ❌ Deferred — user decision "not now." Revisit when PapyrWM has
more users and column workflows can be validated.

---

## 3. Freedom of Width Over Grid Constraints

> Windows are not constrained to grid boxes. Users cycle through preset
> ratios (25%, 33%, 50%, 75%) rather than dragging corners. The viewfinder
> perspective lets you center a window perfectly, view one full-screen,
> or glance at adjacent windows simultaneously.

**Current state:** ⚠️ Partially implemented.

PapyrWM has `ToggleWider` — a binary switch between 50% and 95% width.
This is a simplified version of PaperWM's cyclic width concept.

### Proposed change

Replace `ToggleWider` with `CycleWidth` cycling through PaperWM's preset
ratios: 25% → 33% → 50% → 75% → 25% …

### Impact

| File | Change |
|---|---|
| `layout.go` | Replace `wideMode bool` + `ToggleWider()` with `CycleWidth()` using `[]float64{0.25, 0.333, 0.50, 0.75}` |
| `config.go` | Add `cycle_width` keybinding (default: `Mod4-w`). Keep `toggle_wider` as deprecated alias. |
| `main.go` | Wire new keybinding handler |

**Cost:** ~20 lines. Isolated change. Zero risk.

**Verdict:** ✅ Implement now.

---

## 4. Input-Agnostic Fluid Navigation

> Heavy emphasis on keyboard-driven workflows, gesture integration (3-finger
> swipes), and a context-aware minimap that temporarily activates during
> navigation for spatial awareness.

**Current state:** ⚠️ Partially implemented.

### Sub-features

| Feature | Status | Verdict |
|---|---|---|
| Keyboard navigation (Super+H/L) | ✅ Done | — |
| Mouse wheel panning (Super+Scroll) | ✅ Done | — |
| Bare scroll panning (no modifier) | ✅ Done | — |
| Touchpad gestures (3-finger swipe) | ❌ Not implemented | ❌ Defer — requires XInput2 extension, ~200+ lines, entire input subsystem |
| Minimap position bar | ❌ Not implemented | ✅ Implement now |

### Minimap design

A thin bar (4px tall) at the bottom of the screen shows colored blocks for
each window in the ribbon. The focused window is highlighted with the active
border color. Appears for 1.5 seconds after any navigation event.

**Cost:** ~50 lines. X11 `PolyFillRectangle` on root window. GC creation
per frame (negligible — transient display).

**Risk:** May briefly overlap wallpaper from `feh`/`nitrogen`. Acceptable
since minimap is transient and wallpaper setters redraw on expose.

**Verdict:** ✅ Implement minimap. ❌ Defer gestures.

---

## 5. Separation of Layout and "Escape Hatches"

> The Scratch Layer is an isolated floating layer for persistent, globally
> useful windows (calculator, chat) that hover over the scrollable background
> without interrupting the tiling logic.

**Current state:** ❌ Not implemented.

### Impact

| File | Change |
|---|---|
| `main.go` | `Scratchpad []xproto.Window`, `ShowScratch bool`, `ToggleScratch()`, `MoveToScratch()` |
| `layout.go` | Relayout handles scratch visibility (map on-screen or hide off-screen) |
| `config.go` | Two new keybindings (`toggle_scratch`, `move_to_scratch`) |

### Concerns

- Scratch windows are raised above tiled windows — may cause focus/stacking fights
- Should scratch windows be freely positioned (floating) or auto-tiled? PaperWM floats them.
- Session persistence for scratch windows adds complexity
- Edge case: what happens when a scratch window is closed externally?

**Verdict:** ❌ Defer to follow-up PR. Most "nice-to-have" of the five.
Implement after cyclic widths and minimap stabilize.

## See also

- [`cyclic-width.md`](cyclic-width.md) — implemented width ratio feature (Phase A)
- [`minimap.md`](minimap.md) — minimap feature (implemented then removed)
- [`implementation_plan.md`](implementation_plan.md) — frame decoration implementation
- [`keyboard-mappings.md`](keyboard-mappings.md) — keybinding reference
- [`fixplan.md`](fixplan.md) — EWMH/ICCCM compliance fixes
- [`wontdo.md`](wontdo.md) — compositing and Wayland rationale

---

## Deferred Indefinitely

| Concept | Rationale |
|---|---|
| Touchpad gestures (3-finger swipe) | Requires XInput2 extension — entire input subsystem, ~200+ lines. Against PapyrWM's minimalist ethos (~600 lines). |
| Per-window width memory | Windows share column width by design. Per-window memory conflicts with the column model. |
| GNOME-style compositing (transparency, shadows) | Needs XRender or GLX compositing — 10x code increase. See [`wontdo.md`](wontdo.md). |

---

## Implementation Plan

### Phase A: Cyclic Width Ratios (~30 min)

**Files:** `layout.go`, `config.go`, `main.go`

1. Replace `wideMode bool` with `widthRatioIdx int` tracking position in the preset ratios array
2. Replace `ToggleWider()` with `CycleWidth()` cycling through `[0.25, 0.333, 0.50, 0.75]`
3. Add `cycle_width` to `ConfigKeys` (default: `Mod4-w`)
4. Keep `toggle_wider` as deprecated alias mapping to same handler
5. Wire `CycleWidth` keybinding in `main.go`

### Phase B: Minimap Position Bar (~30 min)

**Files:** `layout.go`, `config.go`, `main.go`

1. Add `minimap_duration_ms` to `Config` (default: 1500, 0 = disabled)
2. Add `showMinimap bool` and `minimapTimer *time.Timer` to `PapyrWM` struct
3. Implement `showMinimapBriefly()` — sets flag, schedules clear via `time.AfterFunc`
4. Implement `drawMinimap()` — draws rectangles on root window via X11 `PolyFillRectangle`
5. Call `showMinimapBriefly()` from `ScrollLeft`, `ScrollRight`, `animateTo`, mouse wheel handlers

### Phase C: Tests & Docs (~30 min)

**Files:** `main_test.go`, `README.md`

1. Update `TestDefaultConfig` for new keybinding defaults
2. Add `TestCycleWidth` — verify cycling through all 4 ratios
3. Add `TestMinimapConfig` — verify duration default and zero-disabled
4. Update README keybinding table and config reference

### Verification checklist

- [ ] `make test` — all unit tests pass
- [ ] `make test-integration` — Xvfb integration tests pass
- [ ] `make dev` — visual: `Super+W` cycles widths, minimap on `Super+H/L`
- [ ] Config round-trip: custom `config.json` with new keys loads correctly
- [ ] Backward compat: old configs without new keys fall back to defaults
- [ ] `Super+F` still works (deprecated alias for cycle width)

---

## Summary

| Principle | Complexity | Decision |
|---|---|---|
| 1. Infinite Horizontal Flow | — | ✅ Already done |
| 2. Vertical Columns | High | ❌ Deferred — user decision |
| 3. Cyclic Width Ratios | Low | ✅ **Implement now** |
| 4. Minimap | Low | ✅ **Implement now** |
| 4. Touchpad Gestures | High | ❌ Deferred indefinitely |
| 5. Scratch Layer | Medium | ❌ Deferred to follow-up PR |

**Total scope:** ~80 lines across 3 files. Two clean, isolated PaperWM features
that fit PapyrWM's minimalist philosophy.
