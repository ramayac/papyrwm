---
id: config_and_session_plan
title: Configuration Hot-Reload & Session Reliability Plan
type: concept
lifecycle: wip
description: "Config hot-reload and session reliability plan; Wave 2 delivered, Wave 3 pending."
created: "2026-08-08"
updated: "2026-10-26"
tags: [config, session, plan]
---

> ⚠️ **STATUS: WIP** — In progress; partially delivered. Verify against the code before relying on it.

# Configuration Hot-Reload & Session Reliability Plan

**Status:** 🟡 In progress (Wave 2 delivered key reliability fixes; Wave 3 items pending) | **Date:** 2026-10-16

---

## Part 1: Configuration Hot-Reload (C3)

### Motivation

Changing colors, gaps, border width, or keybindings currently requires
a full WM restart (close all windows, log out, log in). This is unacceptable
for daily use — users tweak their config constantly.

Standard in modern WMs: i3 `reload` (Mod+Shift+R), sway `reload`, bspwm
`bspc wm -r`, herbstluftwm `herbstclient reload`.

### Design

#### Trigger: IPC `reload` command

Reload is handled through IPC:

```
papyrwm-ctl reload
```
There is currently no `SIGHUP` reload path.

#### What gets reloaded

| Setting | Re-applied? | Mechanism |
|---|---|---|
| Colors (`background`, `border_active`, `border_inactive`) | ✅ | Update `BgColor`/`BorderActive`/`BorderInactive`, call `Relayout()` and `setupRootBackground()` |
| Gaps (`gap`, `border_width`) | ✅ | Update `Cfg.Gap`/`Cfg.BorderWidth`, call `Relayout()` |
| `animation_duration_ms` | ✅ | Next `animateTo()` reads the new value |
| `width_ratios` | ✅ | Update `Cfg.WidthRatios`; clamp per-window ratio indices if new list is shorter |
| `keys.*` (keybindings) | ✅ | Re-initialize keybind and re-wire all bindings |
| `mouse.*` | ✅ | Re-initialize mousebind and re-wire all bindings |
| `terminals`, `runners` | ✅ | String lists — read on next keypress |
| `workspaces` count | ⚠️ | Requires workspace array resize — defer to v1.1 |

Update (2026-10-26): there is no `workspaces` setting. Workspaces are not
implemented; see [workspaces_plan.md](workspaces_plan.md).

#### Implementation

```go
// applyConfig atomically swaps the config and triggers side effects.
// Returns an error if the new config is invalid — the old config is preserved.
func (wm *PapyrWM) applyConfig(newCfg Config) error {
    // Phase 1: Validate everything before applying anything.
    if _, err := parseHexColour(newCfg.Colors.Background); err != nil {
        return fmt.Errorf("invalid background colour: %w", err)
    }
    if _, err := parseHexColour(newCfg.Colors.BorderActive); err != nil {
        return fmt.Errorf("invalid border_active colour: %w", err)
    }
    if _, err := parseHexColour(newCfg.Colors.BorderInactive); err != nil {
        return fmt.Errorf("invalid border_inactive colour: %w", err)
    }
    for i, r := range newCfg.WidthRatios {
        if r <= 0.0 || r > 1.0 {
            return fmt.Errorf("invalid width_ratios[%d]=%.2f", i, r)
        }
    }
    if newCfg.AnimationDurationMs < 0 || newCfg.AnimationDurationMs > 5000 {
        return fmt.Errorf("animation_duration_ms out of range [0,5000]")
    }

    // Phase 2: Apply non-keybinding changes.
    oldCfg := wm.Cfg
    wm.Cfg = newCfg

    bg, _ := parseHexColour(newCfg.Colors.Background)
    ba, _ := parseHexColour(newCfg.Colors.BorderActive)
    bi, _ := parseHexColour(newCfg.Colors.BorderInactive)
    wm.BgColor = bg
    wm.BorderActive = ba
    wm.BorderInactive = bi

    // Clamp per-window ratio indices if the new ratio list is shorter.
    maxIdx := len(newCfg.WidthRatios) - 1
    for win, idx := range wm.winWidthRatioIdx {
        if idx > maxIdx {
            wm.winWidthRatioIdx[win] = maxIdx
        }
    }

    // Phase 3: Re-grab keys (only if keybindings changed).
    if oldCfg.Keys != newCfg.Keys || oldCfg.Mouse != newCfg.Mouse {
        wm.reregisterKeybindings()
    }

    wm.WinWidth = wm.computeWinWidth()
    wm.setupRootBackground()
    wm.Relayout()

    wm.debugf("Config reloaded successfully")
    return nil
}
```

> **Update (2026-10-26):** the sketch above is the original design. Today
> `applyConfig` in `config_reload.go` calls `prepareConfig` (validate, resolve
> theme, open fonts) and then `commitConfig` (swap config, `setTheme`, clamp
> ratio indices, `registerBindings()` if keys changed, relayout).
> `reregisterKeybindings`, `WinWidth` and `computeWinWidth` no longer exist:
> `registerBindings()` replaces the first, and `windowWidth(idx)` computes
> widths on demand. Colours come from the resolved theme. A reload that fails
> at JSON parse, validation or font preparation keeps the old config.

#### Keybinding re-registration

Implemented: key/mouse grab wiring is centralized in `registerBindings()`,
which is called at startup and on reload when bindings change.

```go
func (wm *PapyrWM) registerBindings() {
    // Detach old keybindings by re-initializing.
    keybind.Detach(wm.X, wm.X.RootWin())
    mousebind.Detach(wm.X, wm.X.RootWin())

    // Re-attach all bindings from wm.Cfg.Keys / wm.Cfg.Mouse.
    keybind.KeyPressFun(func(...) { wm.launchTerminal() }).Connect(...)
    // ... etc for all bindings ...
}
```

#### Transactional safety

If any validation fails, **no changes are applied** — the WM continues
running with the old config. This prevents a typo in `config.json` from
breaking a running session.

### Files touched (implemented)

| File | Change |
|---|---|
| `config.go` | `applyConfig()` method, validation extraction |
| `main.go` | Extract `registerKeybindings()`, IPC `reload` handler |
| `ipc.go` | `reload` command dispatch |
| `main_test.go` | Config reload tests (valid, invalid, keybinding change) |

Update (2026-10-26): the code is in `internal/wm/`. `applyConfig`,
`prepareConfig`, `commitConfig` and `registerBindings` are in
`config_reload.go`. The IPC `reload` handler is `handleIPCCommand` in
`main.go`. Reload tests are `TestThemeRejectedReloadPreservesState`
(`theme_test.go`) and the config matrix tests, not `main_test.go`.

---

## Part 2: Session Restore Reliability (C4)

### Current problems

1. **Map order ≠ spawn order.** Apps are spawned in saved order but slower
   apps map later. The current `pendingRestoredWindows` slice uses sequential
   matching — if Konsole maps first but Firefox was saved first, Konsole
   gets Firefox's width ratio.
2. **FocusIdx references saved order.** The saved `FocusIdx` from
   `session.json` references the saved window ordering (as it existed at
   save time), not the order windows will map in. Until all apps have
   mapped, `wm.Windows` may be shorter or in a different order.
3. **Duplicate class ambiguity.** Two windows with the same WM_CLASS
   (e.g., two `konsole` instances) can't be distinguished at map time.

Update (2026-10-26): problems 1 and 2 are fixed, but not with the design
below. `pendingRestoredWindows` is still a slice. `manageWindow` matches
entries by case-insensitive WM_CLASS and keeps each entry's saved `Index`;
`insertIndexForRestoredOrder` puts windows back in saved order. The saved
focus (`restoreFocusIdx`) is applied once no pending entries remain
(`restoreFocusApplied`), clamped to the window count. Problem 3 is as planned
for v1: the first window of a class claims the entry.

### Implemented reliability fixes (2026-10-16)

- Session writes are now atomic (`session.json.tmp` + `rename`) to prevent partial/truncated files on crash or power loss.
- `resolveExec()` now prefers `/proc/<pid>/cmdline` (full argv, quoted when needed) and falls back to `/proc/<pid>/comm`.
- Invalid persisted `width_ratio_idx` values are sanitized during `LoadSession()` to avoid out-of-range panics during restore.

### Design

Update (2026-10-26): items 1 to 4 below were **not** implemented as written.
There is no `pendingRestore` map, `applyRestoredFocus()`, `restoreDeadline` or
5 s timeout. If a saved app never maps, its entry stays pending and the
restored focus is not applied. Session code is in `session.go` and
`manageWindow` in `main.go` (`internal/wm/`); tests are in `session_test.go`
and `main_test.go`.

#### 1. Class-keyed pending map (fix #1 and #2)

Replace the sequential `[]SavedWindow` slice with a `map[string]*pendingRestore`
keyed by lowercased WM_CLASS:

```go
type pendingRestore struct {
    class         string
    exec          string
    widthRatioIdx *int
    mapped        bool   // set to true when the window maps
    spawnOrder    int    // tracks launch order for multi-instance disambiguation
}

func (wm *PapyrWM) LoadSession() {
    // ... read session.json ...

    wm.pendingRestore = make(map[string]*pendingRestore)
    for i, win := range session.Windows {
        key := strings.ToLower(win.Class)
        wm.pendingRestore[key] = &pendingRestore{
            class:         win.Class,
            exec:          win.Exec,
            widthRatioIdx: win.WidthRatioIdx,
            spawnOrder:    i,
        }
    }

    // Spawn all apps.
    for _, pr := range wm.pendingRestore {
        wm.Exec.Exec(pr.exec)
    }

    wm.restoreFocusIdx = session.FocusedIdx
    wm.restoreDeadline = time.Now().Add(5 * time.Second)
}
```

#### 2. MapRequest-side matching (also fix #1 and #2)

In the `MapRequest` handler:

```go
// After append to wm.Windows, before createFrame:
wmClass, err := icccm.WmClassGet(X, e.Window)
if err == nil && wmClass != nil {
    key := strings.ToLower(wmClass.Class)
    if pr, ok := wm.pendingRestore[key]; ok {
        if pr.widthRatioIdx != nil {
            wm.winWidthRatioIdx[e.Window] = *pr.widthRatioIdx
        }
        // Don't delete from map yet — mark as mapped.
        // Multi-instance handling: first instance claims the named slot.
        // Subsequent instances of the same class get defaults.
    }
}

// After all pending windows are mapped or timeout:
if wm.allPendingMapped() || time.Now().After(wm.restoreDeadline) {
    wm.applyRestoredFocus()
}
```

#### 3. FocusIdx application (fix #2)

```go
func (wm *PapyrWM) applyRestoredFocus() {
    if wm.restoreApplied {
        return // already applied
    }
    wm.restoreApplied = true

    if wm.restoreFocusIdx >= 0 && wm.restoreFocusIdx < len(wm.Windows) {
        wm.FocusIdx = wm.restoreFocusIdx
    } else if len(wm.Windows) > 0 {
        wm.FocusIdx = 0 // clamp
    }
    wm.animateTo(wm.FocusIdx)
}
```

#### 4. Timeout-based fallback

If not all apps map within 5 seconds (app crashed, user dismissed it, etc.),
apply FocusIdx anyway with whatever windows have mapped:

```go
// In main(), after LoadSession():
time.AfterFunc(5*time.Second, func() {
    if !wm.restoreApplied && len(wm.Windows) > 0 {
        wm.restoreApplied = true
        // Post to main thread via ClientMessage.
        wm.postRestoreFocus()
    }
})
```

### Multi-instance class disambiguation (fix #3, deferred)

For v1, the first instance of a class that maps claims the restore slot.
Subsequent instances get defaults. This is acceptable for a v1 release.

For v2, track `_NET_WM_PID` + `spawnOrder` to match windows more precisely.

### Files touched

| File | Change |
|---|---|
| `session.go` | `pendingRestore` map, `applyRestoredFocus()`, timeout |
| `main.go` | MapRequest handler uses map, struct fields for restore state |
| `main_test.go` | Session restore race tests (out-of-order map, timeout, multi-instance) |
| `wiki/lessons.md` | Entry for session restore fix |

### Risks

- **Slow-mapping apps** (Electron, Java) may not map within 5 seconds.
  Mitigation: make the timeout configurable (`session_restore_timeout_ms`).
- **Apps that fork and exit** (some terminals) — the PID changes, so
  `_NET_WM_PID` is stale. Mitigation: fall back to WM_CLASS matching.
- **`pendingRestore` map never cleaned up** if some apps never map.
  Mitigation: clear the map after the 5-second timeout.

## Related

- [ipc_plan.md](ipc_plan.md) — `papyrwm-ctl reload` triggers config reload
- [docker_audit_plan.md](docker_audit_plan.md) — execution tracking for reload/session fixes
- [keyboard-mappings.md](keyboard-mappings.md) — keybindings re-grabbed on reload
