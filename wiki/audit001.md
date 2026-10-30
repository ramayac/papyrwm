---
id: audit001
title: PapyrWM Code Reuse and Simplicity Audit
type: concept
lifecycle: wip
description: "A focused plan to remove duplication and dead layout state, improve shutdown, and bump Go."
created: "2026-10-17"
updated: "2026-10-30"
tags: [audit, plan]
---

> ⚠️ **STATUS: WIP** — In progress; partially delivered. Verify against the code before relying on it.

# PapyrWM Code Reuse and Simplicity Audit

## Summary

This review covers branch `feat/docker-desktop-audit-fixes` at commit
`4e07b7a` (2026-10-17).

The project already separates layout, frames, IPC, sessions, animation, and
process launch. Keep those boundaries. Refactor only where one rule is
duplicated and a small shared implementation will reduce the chance of
inconsistent behaviour.

This plan does not call for a general cleanup or a new abstraction layer.
Complete each phase only if its implementation remains smaller and clearer
than the current code.

## Twelve-Factor fit

The Twelve-Factor App guide describes deployable services. PapyrWM is a
stateful X11 window manager. Use the practices that help, and do not force
service patterns that make the desktop app harder to understand.

| Factor | Assessment |
|---|---|
| I. Codebase | Good fit. The app, CLI, mock client, tests, and container files share one revision-controlled codebase. |
| II. Dependencies | Good fit. Go modules declare Go dependencies; the Dockerfile declares OS packages. Pinning base images or tools more tightly is a release-policy choice, not a refactor required by this audit. |
| III. Config | Good fit for this app. Desktop preferences belong in JSON. `PAPYRWM_CONFIG_PATH` and container `GEOMETRY` already provide useful environment inputs. Do not duplicate every JSON setting as an environment variable. |
| IV. Backing services | Good fit. The X server is external and selected through `DISPLAY`; local IPC uses a Unix socket. |
| V. Build, release, run | Good fit. Docker separates build, test, and runtime stages; the Makefile also separates build and run commands. |
| VI. Processes | Intentional adaptation. The WM owns live X11 state and is not stateless. Its session file is an explicit persistence feature. |
| VII. Port binding | Not a native-app requirement. The WM uses a local Unix socket. VNC/noVNC ports belong to the optional desktop container. |
| VIII. Concurrency | Intentional adaptation. One WM owns a display. Keep X11 mutations on its event loop; do not add multi-instance or scale-out machinery. |
| IX. Disposability | Needs focused work. `Quit` gives clients a grace period, but there is no OS-signal shutdown path. The container entrypoint does not trap termination and clean up all child processes. |
| X. Dev/prod parity | Good foundation. Xephyr, Xvfb, and Docker provide repeatable X11 environments. |
| XI. Logs | Good enough for current use. Standard logs go to stderr; debug mode also writes a file. Do not replace this with a logging framework or change output without a concrete user need. |
| XII. Admin processes | Good fit. `papyrwm-ctl` performs one-off control through IPC, and `--version` reports build metadata. |

The only Twelve-Factor follow-up in this plan is graceful shutdown. The other
factors either already fit or are deliberate desktop-app differences.

## Rules for this audit

- Prefer deleting duplication over introducing a generalized framework.
- Do not change user-visible behaviour, configuration keys, or IPC commands,
  unless the phase states the change and the maintainer approves it.
- Keep X11 operations on the event-loop thread.
- Add only the smallest tests that protect each change.
- Run focused tests, `go test ./...`, and `go vet ./...` for each code phase.
- Run Xvfb integration tests when a phase changes X11 behaviour.
- Do not change unrelated wiki pages to clear pre-existing wiki lint warnings.

## Code and documentation references

These links point to the current implementation and test locations. Suggested
changes below are deliberately narrow; inspect the current code again before
editing because line numbers and surrounding behaviour can change.

- [Configuration](../internal/wm/config.go), [reload](../internal/wm/config_reload.go),
  [layout defaults](../internal/wm/layout.go), and [config tests](../internal/wm/main_test.go).
- [Window management and startup](../internal/wm/main.go),
  [focus handling](../internal/wm/layout.go), [close handling](../internal/wm/wm_lifecycle.go), and
  [integration tests](../internal/wm/main_integration_test.go).
- [Docker entrypoint](../docker/entrypoint.sh),
  [Docker stages](../Dockerfile), [build/run targets](../Makefile), and
  [Docker documentation](docker.md).
- [Twelve-Factor guide](https://12factor.net/).

## Phase A1 — Share config defaults and checks

**Priority:** High  
**Files:** [config.go](../internal/wm/config.go), [config_reload.go](../internal/wm/config_reload.go),
[layout.go](../internal/wm/layout.go), [main_test.go](../internal/wm/main_test.go)

The default width ratios are declared in both `DefaultConfig` and
`defaultWidthRatios`. Config parsing and hot reload also repeat colour and
ratio checks and fill empty values for ratios, mouse bindings, runners, and
terminals.

The two paths intentionally differ for animation duration: parsing clamps the
value, while hot reload rejects an out-of-range value. Preserve that
difference.

**Suggested code change:** Make `DefaultConfig` use the existing
`defaultWidthRatios` slice (or move the literal to one clearly named
definition). Extract only repeated validation or default filling that is
identical in `parseConfig` and `applyConfig`. Keep the distinct animation
duration rules at their current call sites.

**Todo**

- [x] Add or confirm focused tests for shared defaults and validation.
- [x] Use one definition for the default width ratios.
- [x] Extract only the config rules that are genuinely the same.
- [x] Keep load-time and reload-time animation handling distinct.
- [x] Run config tests, `go test ./...`, and `go vet ./...`.

Leftover (2026-10-26): mouse defaults are still in two places; see
[B0](#b0--sync-trackers).

**Done when:** defaults and shared checks have one implementation, with
existing load and reload behaviour unchanged.

## Phase A2 — Share ICCCM protocol lookup

**Priority:** High  
**Files:** [main.go](../internal/wm/main.go) (`manageWindow`),
[layout.go](../internal/wm/layout.go) (`focusWindow`),
[wm_lifecycle.go](../internal/wm/wm_lifecycle.go) (`sendDeleteWindow`),
[main_integration_test.go](../internal/wm/main_integration_test.go)

These functions read the `WM_PROTOCOLS` property and scan its 32-bit atoms.
`manageWindow` and `focusWindow` both look for `WM_TAKE_FOCUS`;
`sendDeleteWindow` looks for `WM_DELETE_WINDOW`.

A small helper can remove repeated decoding. Do not add a general property
framework. Preserve each caller's existing missing-property and close
fallback behaviour.

**Suggested code change:** Add one unexported method that answers whether a
client advertises a requested protocol atom. Keep it next to the existing
protocol helpers in `wm_lifecycle.go` or another file already responsible for
ICCCM handling. Return false on an absent or malformed property, as the
current focus check does. Keep `sendDeleteWindow`'s `KillClient` fallback.

**Todo**

- [x] Add focused coverage for supported and missing protocols.
- [x] Add one small helper that checks for a protocol atom.
- [x] Use it at the three call sites; decode only complete 32-bit values.
- [x] Run focused tests and Xvfb focus/close integration tests.

**Done when:** callers no longer repeat atom decoding, and focus and close
behaviour stay unchanged.

## Phase A3 — Graceful shutdown on termination

**Priority:** Medium  
**Files:** [main.go](../internal/wm/main.go), [wm_lifecycle.go](../internal/wm/wm_lifecycle.go),
[docker/entrypoint.sh](../docker/entrypoint.sh),
[Dockerfile](../Dockerfile), [Makefile](../Makefile),
[Docker documentation](docker.md)

The WM has a graceful `Quit` path for its own quit command, but not for an OS
termination signal. The container entrypoint also needs to clean up Xvfb,
VNC, and the optional noVNC proxy when it stops.

Keep this narrow. Reuse the existing quit behaviour where possible. Do not
add a process supervisor or a general lifecycle framework.

**Suggested code change:** In Go, receive termination signals outside the
event loop, then notify the existing event loop so it can call `Quit`; do not
call X11 methods from the signal goroutine. In the shell entrypoint, add one
cleanup/trap path for the child PIDs that are started there, and wait for the
WM so its exit status is available. Reuse the current two-second close grace
period unless tests show it is not sufficient.

**Todo**

- [x] Define how an OS termination request reaches the event loop safely.
- [x] Reuse the existing WM shutdown path and its bounded client grace period.
- [x] Trap container termination and stop child processes.
- [x] Preserve the WM/container exit status where practical.
- [ ] Add focused shutdown tests and a container smoke check.
- [ ] Run `go test ./...`, `go vet ./...`, and relevant Xvfb/container checks.

Leftover (2026-10-26): no container smoke check exists, and `entrypoint.sh`
stops X before the WM grace period ends; see [B0](#b0--sync-trackers).

**Done when:** termination closes the WM predictably and the container does
not leave its managed child processes running.

## Phase A4 — One camera formula and no dead width state (High)

**Problem 1: two camera formulas.** The camera position is calculated in two
places with two different formulas:

- [`cameraXLocked`](../internal/wm/layout.go) uses
  `Gap + ribbonX(i) - (ScreenWidth/2 - windowOuterWidth(i)/2)`.
- [`animateTo`](../internal/wm/wm_animation.go) uses
  `ribbonX(i) - (ScreenWidth/2 - windowStripWidth(i)/2)`.

`windowStripWidth` is `windowOuterWidth + Gap`. Thus the animation target is
approximately `Gap/2` (8 px with the default config) smaller than the static
camera. When the animation stops, `Relayout` uses `cameraXLocked`, and the
ribbon can move by this difference. Write a test that shows this before you
change the code.

**Problem 2: dead width state.** Production code writes `wm.WinWidth` in
[`main.go`](../internal/wm/main.go) (`newWM`, RandR handler),
[`config_reload.go`](../internal/wm/config_reload.go) (`applyConfig`), and
[`layout.go`](../internal/wm/layout.go) (`CycleWidth`). Only `stripWidth` reads it, and
only tests call `stripWidth`. All real geometry uses the per-window helpers
`windowWidth`, `windowOuterWidth`, and `windowStripWidth`.

Keep `widthRatioIdx`. It is the ratio for new windows and it records the last
selected preset.

**Files:**

- [layout.go](../internal/wm/layout.go): `cameraXLocked`, `computeWinWidth`,
  `stripWidth`, `buttonBarHeight`.
- [wm_animation.go](../internal/wm/wm_animation.go): `animateTo`.
- [main.go](../internal/wm/main.go): `PapyrWM.WinWidth`, `newWM`, RandR handler.
- [config_reload.go](../internal/wm/config_reload.go): `applyConfig`.
- [main_test.go](../internal/wm/main_test.go) and
  [mock_helpers_integration_test.go](../internal/wm/mock_helpers_integration_test.go):
  tests that set `wm.WinWidth` or call `stripWidth`/`computeWinWidth`.

**Suggested code change:**

```go
// layout.go — one pure formula, used by static layout and animation.
func (wm *PapyrWM) cameraTarget(idx int) int {
	return wm.Cfg.Gap + wm.ribbonX(idx) - (wm.ScreenWidth/2 - wm.windowOuterWidth(idx)/2)
}

func (wm *PapyrWM) cameraXLocked() int {
	if wm.animating {
		return int(wm.animCameraX)
	}
	if len(wm.Windows) == 0 {
		return 0
	}
	return wm.cameraTarget(wm.FocusIdx)
}

// wm_animation.go
targetCam := float64(wm.cameraTarget(targetIdx))
```

Then delete `WinWidth`, `computeWinWidth`, `stripWidth`, and each
`wm.WinWidth = wm.computeWinWidth()` line. Replace test checks of
`stripWidth`/`computeWinWidth` with checks of `windowStripWidth(idx)` and
`windowWidth(idx)`. Optionally inline `buttonBarHeight()` as `buttonSize`;
it is a one-line wrapper with one production caller.

**Tasks:**

- [x] Add a test: after an animation ends, the camera equals `cameraX()` for
      the same focus index.
- [x] Add `cameraTarget` and use it in `cameraXLocked` and `animateTo`.
- [x] Delete `WinWidth`, `computeWinWidth`, and `stripWidth`.
- [x] Update tests that set `wm.WinWidth`; remove setup lines that have no
      effect.
- [x] Update the architecture list in [AGENTS.md](../AGENTS.md) and
      [cyclic-width.md](cyclic-width.md) if they name removed helpers.
- [x] Run `go test ./...`, `go vet ./...`, and `make test-integration`.
- [ ] Do a visual check in Xephyr: no jump at the end of a pan.

**Done when:** one function calculates the camera position, and no field
stores a global window width.

## Phase A5 — Remove the deprecated `toggle_wider` alias (Low, optional)

**Problem:** `toggle_wider` (`Mod4-f`) and `cycle_width` (`Mod4-w`) call the
same `CycleWidth` function. The alias adds one config field, one default,
one key grab, one method, and one test.

This is a user-visible change. Do this phase only if the maintainer accepts
it. Users who use `Mod4-f` must change to `Mod4-w` or set `cycle_width`.
Go's JSON decoder ignores the old unknown key, so old config files still load.

**Files:**

- [config.go](../internal/wm/config.go): `ConfigKeys.ToggleWider` and its default.
- [config_reload.go](../internal/wm/config_reload.go): the `ToggleWider` key binding in
  `registerBindings`.
- [layout.go](../internal/wm/layout.go): `ToggleWider` method.
- [main_test.go](../internal/wm/main_test.go): `TestToggleWiderBackwardCompat` and the
  default-key check.
- [README.md](../README.md), [keyboard-mappings.md](keyboard-mappings.md),
  [cyclic-width.md](cyclic-width.md), [CHANGELOG.md](../CHANGELOG.md).

**Suggested code change:** delete the field, the default, the binding, the
method, and the alias test. Keep `TestCycleWidth*`. Add one CHANGELOG line
that tells users to use `cycle_width`.

**Tasks:**

- [x] Get maintainer approval for the key removal.
- [x] Delete the alias code and its test.
- [x] Update the README config example and the keyboard and width wiki pages.
- [x] Add a CHANGELOG entry.
- [x] Run `go test ./...` and `go vet ./...`.

**Done when:** one config key and one binding control width cycling.

## Phase A6 — Bump Go to 1.27 (Low)

**Problem:** [go.mod](../go.mod) declares `go 1.26.0`. The current Go release
is 1.27.2. The version is written in several places; they must stay
together.

**Files:**

- [go.mod](../go.mod): the `go` directive.
- [.github/workflows/ci.yml](../.github/workflows/ci.yml): three
  `go-version: "1.26"` entries.
- [Dockerfile](../Dockerfile): `golang:1.26-alpine` base image.
- [README.md](../README.md), [AGENTS.md](../AGENTS.md), and
  [dependencies.md](dependencies.md): "Go 1.26+" text.

**Suggested code change:** run `go mod edit -go=1.27.0` and `go mod tidy`.
Change each CI `go-version` to `"1.27"` and the Dockerfile image to
`golang:1.27-alpine`. Do not add a `toolchain` line unless a build needs it.
Do not change code only to use new language features.

**Tasks:**

- [x] Update `go.mod`, CI, Dockerfile, and docs in one commit.
- [x] Make sure that the golangci-lint version used by `make lint` supports
      Go 1.27.
- [x] Run `go test ./...`, `go vet ./...`, `make lint`, and
      `make docker-test`.

**Done when:** all version references say 1.27, and CI and the Docker build
pass.

## Deliberately not planned

These ideas were considered but do not justify extra code or abstraction now:

- A shared IPC command registry. The socket dispatcher and event loop have
  different jobs, and the CLI is a separate shell script. Keep their small
  explicit command lists unless command drift becomes a demonstrated problem.
- Extracting common cleanup from unmap and destroy handlers. Their event
  semantics differ; avoid a helper unless real inconsistent cleanup appears.
- Splitting `main` and `manageWindow` into more functions solely to reduce
  function length. Keep the current order visible unless a concrete change
  makes one function hard to follow.
- A frame-aware map/unmap abstraction for fullscreen. The current logic is
  short and also updates event suppression state; an abstraction may obscure
  that relationship.
- Sharing pixel decoding across integration helpers. Keep test-only code
  separate unless a test demonstrates inconsistent pixel interpretation.
- Environment overrides for every setting, a logging framework, network IPC,
  multi-instance support, or stateless process design.

## Work order and validation

Complete phases one at a time. Do not bundle them into one cleanup patch.

- [x] **A1 — Config defaults and checks**
- [x] **A2 — ICCCM protocol lookup**
- [ ] **A3 — Graceful shutdown**
- [x] **A4 — One camera formula and no dead width state**
- [x] **A5 — Remove the `toggle_wider` alias (optional)**
- [x] **A6 — Go 1.27 bump**

For each phase:

1. Run the focused tests.
2. Run `go test ./...` and `go vet ./...`.
3. Run the relevant Xvfb or container check.
4. Review whether the result is simpler than the original code. If not, do not
   keep the abstraction.
5. Update user documentation only if behaviour or configuration changes.

The full wiki lint currently reports existing issues in other pages. Validate
this page separately and track unrelated wiki cleanup outside this plan.

Before starting a phase, compare its references with the current branch and
confirm that the proposed change still removes duplication or improves
shutdown without adding a layer.

## Out of scope

- General code cleanup or refactoring without a clear reduction in complexity.
- New dependencies or shared frameworks that do not add clear value and
  reduce code. A phase can add a dependency only if it states the value and
  the code that it removes. No current phase needs a new dependency.
- Layout or frame changes that do not make the code simpler. Phase A4 is in
  scope because it removes code.
- Config key or IPC command changes without a stated reason and maintainer
  approval (see Phase A5).
- Network control ports or multiple WM instances for one X display.
- A move from X11 to Wayland (see [wontdo.md](wontdo.md)). A Go version bump
  is in scope (see Phase A6).

## Audit 2 (2026-10-22) — split main.go, debug and test experience, docs drift

**Status:** B0 (trackers) and the docs drift against today's code are done (2026-10-26). B1–B5 are planned; code work starts only when the maintainer says so.
Branch: `chore/audit002-dx`, started from `main` at `1de47e3`; `main` at
`06531d7` (PR #3 theme picker, PR #4 TrueType text) merged in on 2026-10-26.
Line numbers below are for that merge.

### Why

PR #1 and PR #2 are merged and `make docker-test` passes (0 lint issues,
`internal/wm` coverage 69.3 % with Xvfb). But:

- [main.go](../internal/wm/main.go) has 979 lines. `Run` alone has about 274
  lines with 9 inline event closures, so no test can drive the real handlers.
- Debugging is weak. The panic trace never reaches `debug.log`, most error
  paths log only to stderr, tests cannot see the WM trace, and there is no
  state dump.
- Tests repeat setup code (7 hand-written Xvfb setups, 23 HOME blocks, 5
  window-by-name loops). `main_test.go` has 2584 lines. Some tests cannot
  fail. IPC, manage and unmanage have 0 % coverage.
- Docs drift from the code. A1–A6 above are done but not ticked.
  `wiki-engine lint` reported 161 errors until 2026-10-26 and now exits 0.

**Goal:** lean, legible and simple code with no duplication, and a better
debug and test loop. **No new WM features.** Fullscreen work (including
tests of `handleNetWMState`), workspaces and the minimap are out of scope.

**Maintainer decisions (2026-10-22):** fix wiki lint by adding the missing
front-matter fields to every page and updating
[schema.md](prologue/schema.md) (done; `lifecycle` replaced `status`). Split `main.go` with pure moves **and**
extract the root event handlers.

### Conflicts with "Deliberately not planned" above

- **Shared IPC command table (B1).** Audit 1 rejected this. Reason to reverse:
  the 8 command names are listed in both `ipc.go:146-147` and `main.go:513`, and
  the "unknown command" error is built in both places. Needs maintainer
  approval; drop the item if not approved.
- **Splitting `main`.** Audit 1 rejected splits "solely to reduce function
  length". B1 splits files by responsibility and extracts the root handlers
  for testability (B4), not for length.
- **Fullscreen helpers.** Not touched. The 4 copies of "leave fullscreen if
  active" (`main.go:455,468,484`, `wm_lifecycle.go:94`) wait for the
  fullscreen work.

### Rules for every phase

- Behaviour stays the same, except the bug fixes named in B2 and B5. Pure
  moves go in their own commit.
- One source per rule (AGENTS.md "No duplicated code"). No new dependencies.
  No new abstractions beyond the helpers named here.
- Gate after each phase: `make test`, `make race`, `make docker-test`, lint
  0 issues, `wiki-engine lint` clean. Docs for the phase change in the same
  commit, and the tracker box is ticked in that commit.
- One commit per phase, ending with
  `Co-Authored-By: Claude <noreply@anthropic.com>`.

### B0 — Sync trackers

- Tick A1–A6 above with evidence. This page is `lifecycle: wip` (Audit 1 done,
  Audit 2 planned). Leftovers found: mouse defaults are still in two places (`config.go:86-91`
  and `:186-195`, fixed in B1); A3 has no container smoke check and its
  `entrypoint.sh` stops X before the WM grace period (fixed in B5).
- [index.md](index.md): the entry carries the `[wip]` badge.
- [docker_audit_plan.md](docker_audit_plan.md): tick coverage (69.3 %; the
  package is now `internal/wm`). Fix `golang:1.26` (`:82`), `kill -0`
  (`:87`), the garbled path (`:96`) and the palette (`:117`). The manual noVNC
  check stays open.

### B1 — Split `internal/wm/main.go`

Commit 1, pure moves. Target: `main.go` about 300 lines, no production file
over about 500 lines.

| To | Moves |
|---|---|
| `main.go` | `Run`, version vars |
| `wm.go` (new) | `PapyrWM` struct, `newWM`, `ensureWinWidthMap` |
| `wm_debug.go` (new) | `debugf` (home for B2) |
| `wm_atoms.go` (new) | `internAtom`, `internAtoms` |
| `wm_manage.go` (new) | `isTransient`, `isOverrideRedirect`, `manageWindow`, `insertIndexForRestoredOrder`, `handleUnmapNotify`, `handleDestroyNotify`, `unmanage`, `adoptExistingWindows`, `removeWindow` |
| `ipc.go` | `handleIPCCommand`, `winInfo`, `ipcSnapshot`, `ipcResult`, `publishIPCSnapshot` (encode and decode in one file) |
| `layout.go` | `ScrollLeft`, `ScrollRight`, `focusAndAnimate`, `setupRootBackground` |
| `frame.go` | `sendSyntheticConfigure`, `sendFrameConfigure` (only callers are `frame.go:162,179`) |
| `wm_spawn.go` | `runAutostart` |
| `wm_lifecycle.go` | `installSignalShutdown` |

Commit 2: extract `func (wm *PapyrWM) connectRootHandlers()` from `Run`
(`main.go:255-371`), so tests can connect the real handlers on Xvfb. Keep the
`raiseThemePicker` calls in the ConfigureRequest and MapNotify handlers
(`main.go:306,310`).

Commit 3: remove duplication inside the moved code, with no behaviour change.
- One IPC command table for `dispatch` (`ipc.go:146-147`) and `handleIPCCommand`
  (`main.go:513`), and one "unknown command" path. Needs approval (see
  above).
- One fallback map helper for `main.go:595,600,655`. The first two also call
  `raiseThemePicker` (`main.go:596,601`); the helper must keep that.
- Remove the redundant branch in `removeWindow` (`main.go:874`). `animateTo`
  already falls back to `Relayout` (`wm_animation.go:36`).
- Read WM_HINTS input and take-focus once in `manageWindow` and reuse the
  result in `layout.go:203`. This removes the copy at `main.go:647`.
- One helper for the "first terminal or runner that launches" loops
  (`config_reload.go:148-157` and `:159-167`).
- Mouse defaults in one place (`config.go:86-91` and `:186-195`).
- The theme-picker key is bound outside the key table in `registerBindings`
  (`config_reload.go:135-141`); move it into the table.
- One atomic file write for `SaveSession` (`session.go:68-71`) and
  `saveThemeSelection` (`theme_selection.go:96-117`).
- One GC-creation helper for `frame.go:189,280`, `theme_draw.go:26` and
  `theme_picker.go:71`.
- Build the "built-in:" theme list in the unknown-theme error
  (`theme.go:181`) from the embedded files instead of a hand-written list.

### B2 — Debug experience

Bug fixes:
- **Panic trace lost.** The debug-file close defer (`main.go:204`) runs before
  the recover defer (`main.go:155`), so `debugf` writes the panic to a closed
  file. Use one top-level defer: recover, log, then close.
- Open `debug.log` right after `flag.Parse`, before the X connection and
  `newWM`, so early X errors and theme fallback messages reach it.
- With `--debug`, send `log.Printf` to both stderr and `debug.log`
  (`log.SetOutput(io.MultiWriter(...))`). Do not add a logging framework.
- X error lines name the error type and sequence number.

Small additions:
- `debugFile` becomes an `io.Writer`, so tests can capture the WM trace (B3).
- `debugf` lines for the MapRequest result (managed, transient,
  override-redirect, ignored), unmap-suppression decisions
  (`main.go:712-721`) and the session-restore class match
  (`main.go:610-633`).
- The `papyrwm-ctl list-windows` snapshot gets `frame`, `minimized` and
  `fullscreen` fields. Extend `winInfo`; do not add a command.
- Docs: a [lessons.md](lessons.md) row for the defer-order bug and the README
  `--debug` section.

### B3 — Test harness: one source per helper

- Integration setup: the 6 hand-written setups in `main_integration_test.go`
  (`:108,148,195,264,314,369`), `pickerTestWM`
  (`theme_picker_integration_test.go:29-73`) and those in `config_matrix`,
  `crash_integration` and `theme_*` use `startMockDesktop` or
  `newIntegrationWM[With]`. Add one `newClientConn` for the repeated "second
  client connection" block (`theme_integration_test.go:84-102`, `:473`,
  `theme_picker_integration_test.go:59-71`,
  `theme_screenshot_integration_test.go:40`).
- `startXvfb` skips with "run `make docker-test RUN=...`" when Xvfb is missing
  (macOS), instead of `t.Fatalf`.
- Event pump: rename `themePump` to `pumpEvents` and stop adding a new handler
  on each call. `runEventLoop` (`main_integration_test.go:90`) has no callers:
  use it for the IPC round trip in B4, or delete it.
- `dumpOnFailure(t, X, wm, name)` replaces the `screenshotOnExit` and
  `panoramaOnExit` pair (`integration_artifacts_test.go:25,42`). It also
  writes the WM trace from B2. All integration tests use it, including the
  two immediate `screenshotOnExit(...)()` calls in
  `theme_picker_integration_test.go:325,498`.
- One `findWindowByName` (replaces 5 loops) and one `assertPixel` (replaces 7
  copies of `rgb(pixelAt(...))` plus `Fatalf`).
- One `withConfigPath` helper for the 7 `t.Setenv("PAPYRWM_CONFIG_PATH", ...)`
  calls (`theme_selection_test.go`, `theme_picker_integration_test.go`), and
  one XTEST key helper for `pickerKey` (`theme_picker_integration_test.go:75`)
  and the FakeInput block at `theme_integration_test.go:261`.
- Unit tests: `withTempHome` for the 23 HOME blocks, one session-file writer,
  and `newTestWM` as the only constructor.
- Make table-driven: `TestLoadSession*`, `TestLoadConfig*`,
  `TestFindWindowIndexAt*`, `TestRemoveWindow*`,
  `TestCycleWidth*`/`TestWidthRatios*`, and the nil-X "no panic" tests.
- Tests that cannot fail: fix or delete `TestIPC_RequestReply`,
  `TestPendingRestoredWindowsConsumed` (`main_test.go:2108`) and
  `TestIntegration_SessionRoundTrip` (no `LoadSession` assert). Delete
  `TestIntegration_MockRibbonOrder` (it repeats
  `ConfigMatrix/default-baseline`). Rename
  `TestCycleWidthRecalculatesWinWidth`.
- Split `main_test.go` by production file (`config_test.go`,
  `layout_test.go`, `wm_manage_test.go`, ...). Pure moves, own commit.
- Then turn on the golangci-lint `dupl` linter (threshold 35) in
  `.golangci.yml`. AGENTS.md then points to `make lint` instead of
  `go run dupl@latest`.

### B4 — Cover the untested paths

Without X (runs on macOS):
- `StartIPC`, `acceptLoop`, `handleConn` and `Stop` with a short socket path,
  including the stale-socket and second-instance cases.
- `handleIPCCommand` with hand-built ClientMessages.
- `insertIndexForRestoredOrder`.
- `reloadConfig` through `PAPYRWM_CONFIG_PATH`: missing file, valid, bad
  JSON, bad theme.
- `defaultButtons` through `withUserThemes`.

With Xvfb, through `connectRootHandlers` and `pumpEvents`:
- A destroyed client makes `handleDestroyNotify` and `unmanage` empty
  `Windows` and `Frames`.
- `adoptExistingWindows` after `spawnMock`.
- `postIPCCommand` round trip, including `reload`.
- `resolveExec` through `_NET_WM_PID`.
- A `list-windows` hammer under `-race` while windows map. This is the
  verification for #4 in [docker_audit_plan.md](docker_audit_plan.md) that was
  never written.

Not covered: `Run` (flag and exit glue) and `handleNetWMState` (fullscreen
work comes later).

### B5 — Dev loop: Makefile, Docker, CI, lint

- `make docker-test RUN=<regex>` runs one test. Named volumes keep the Go
  build cache and the lint cache.
- The integration step runs only integration tests (no second unit run). The
  60 s package timeout goes up, and `docker-test` gets a timeout.
- `Dockerfile`: install golangci-lint before `COPY . .`, and remove the
  `COMMIT` arg from the `test` stage. `.dockerignore` adds `test-artifacts/`.
- `make docker-logs` tails the WM `debug.log` in the running container.
- Makefile: remove `test-matric-ci` (`:6,92`). `test` runs without `-race`
  and `race` runs with it; today they are the same (`:48-54`). Fix the
  "xdotool" echo (`:81`).
- CI: remove the duplicate unit and lint runs and the
  `test-matrix-artifacts` re-run. Keep the artifact upload.
- `.golangci.yml`: `build-tags: [integration]`. About 2.7k lines of
  integration tests are not linted today.
- `docker/entrypoint.sh` (A3 leftover): on TERM, signal the WM first and wait
  for it, then stop VNC and Xvfb. Keep the exit status.

### B6 — Docs drift

**Done on 2026-10-26, against the code before B1:** `AGENTS.md` tree, recipes
and file list; `README.md` project structure and test commands; `CHANGELOG.md`
entries for A3 and A4; `ipc_plan`, `margins`, `cyclic-width`, `lessons`
(summary rows #30–36, `Update:` notes, `internal/wm/` paths), `repo-map`,
`config_and_session_plan` and `docker`; the `wiki-engine` front matter
(`lifecycle` replaces `status`) and the commands in the wiki workflow pages.
`wiki-engine lint` exits 0.

**Left for after B1–B5**, because file and helper names change there:
- `AGENTS.md` architecture tree and file list for the new `internal/wm` files,
  the new `make` targets (`docker-test RUN=`, `docker-logs`) and the test
  helper names (`dumpOnFailure`, `newClientConn`, `pumpEvents`).
- `repo-map.md` rows for the same files.
- `CHANGELOG.md` entry for Audit 2 (link this page).
- Gate grep over the live docs (`AGENTS.md`, `README.md`, `CHANGELOG.md`,
  `wiki/*.md` except the historical pages `docker_audit_plan`, `fixplan`,
  `mega_plan`, `original-idea`, `paperwm-concepts`, `lessons`):
  `reregisterKeybindings|ensureWMDeleteWindow|WinWidth|stripWidth\b|test-matric-ci`.

### Execution

The orchestrator (main session) spawns agents with `isolation: "worktree"`,
merges, runs the gates and does git inline.

| Wave | Work | Model | Owns |
|---|---|---|---|
| 0 | B0 | orchestrator | tracker pages |
| 1 | B1 split, B5 dev loop, in parallel (the wiki front matter is done) | Sonnet, Sonnet | `internal/wm/*.go` production; Makefile, Dockerfile, CI, lint config, entrypoint |
| 2 | B3 test harness | Sonnet | `internal/wm/*_test.go` |
| 3 | B2 debug, then B4 coverage | Sonnet | production debug code, new tests |
| 4 | B6 docs, then one read-only review of the branch diff | Sonnet | docs |

Estimate: about $20–50 at API list prices, about 40 % of the
[docker_audit_plan.md](docker_audit_plan.md) estimate.

### Verification

1. Every gate: `make test`, `make race`, `make docker-test`, lint (with the
   integration tag and `dupl`) 0 issues, `wiki-engine lint` exit 0.
2. `main.go` is about 300 lines; `main_test.go` is gone or under 500 lines.
3. `internal/wm` coverage (unit + Xvfb) is at least 75 %. Only `Run` and
   `handleNetWMState` stay at 0 %.
4. `make docker-test RUN=TestIntegration_ConfigMatrix` runs one test. A forced
   failure writes a screenshot, the layout JSON and the WM trace.
5. `make docker-run`, then `docker stop papyrwm-novnc`: `debug.log` shows a
   graceful quit and the exit status is kept. `make docker-logs` tails the log.
6. A test that panics inside the recover path leaves the stack in the log.
7. The maintainer checks the noVNC desktop by hand. This also closes the open
   item in [docker_audit_plan.md](docker_audit_plan.md).

### Progress tracker

- [x] Plan saved on `chore/audit002-dx`
- [ ] Maintainer approved the shared IPC command table (or dropped it)
- [x] B0 — trackers synced
- [ ] B1 — [ ] pure moves · [ ] `connectRootHandlers` · [ ] dedupe · [ ] docs
- [ ] B5 — [ ] `RUN=` and caches · [ ] Dockerfile · [ ] Makefile · [ ] CI · [ ] lint tags · [ ] entrypoint · [ ] docs
- [x] Wiki front-matter fields, `wiki-engine lint` clean (exit 0, 2026-10-26)
- [ ] B3 — [ ] setup helpers · [ ] Xvfb skip · [ ] pump · [ ] `dumpOnFailure` · [ ] find/assert helpers · [ ] unit helpers · [ ] table-driven · [ ] tests that cannot fail · [ ] `main_test.go` split · [ ] `dupl` on · [ ] docs
- [ ] B2 — [ ] defer order · [ ] early log · [ ] `log` to file · [ ] X error detail · [ ] `io.Writer` · [ ] trace lines · [ ] snapshot fields · [ ] docs
- [ ] B4 — [ ] IPC server · [ ] `handleIPCCommand` · [ ] restore order · [ ] `reloadConfig` · [ ] `defaultButtons` · [ ] destroy/unmanage · [ ] adopt · [ ] `postIPCCommand` · [ ] `resolveExec` · [ ] hammer test
- [ ] B6 — [x] docs against pre-B1 code · [ ] AGENTS.md tree after B1–B5 · [ ] repo-map · [ ] CHANGELOG Audit 2 entry · [ ] gate grep
- [ ] Review of the branch diff done, findings resolved
- [ ] Verification 1–7 passed

### PR #6 integration review (2026-10-30)

Merged `main` at `fc07e7d` into this docs/planning branch. Both sides of the
catalog and log conflicts were retained. The four pages added by PR #5 now
use this branch's front-matter schema; their recommendations are unchanged.

The diff still implements none of B1–B5. Its only Go change adds `dark-plus`
to the unknown-theme error. The shared IPC command table still needs a
maintainer decision. A3's container shutdown ordering and smoke test, A4's
manual pan check, post-refactor B6 docs and the manual noVNC check remain open.

**Review findings before marking the docs PR ready:**

- **Tooling blocker:** the installed `wiki-engine` is v1.0.2; the upstream
  `master` and latest published release also resolve to v1.0.2. It lacks
  `schema` and `health`, and `wiki-engine lint` exits 1 on `status: accepted`
  in [wontdo.md](wontdo.md). The earlier v1.2/exit-0 claims above could not
  be reproduced. Pin and document an obtainable compatible engine revision,
  or reconcile the migration with the supported engine before claiming the
  wiki gate passes.
- **Incomplete source metadata:** 11 `lifecycle: current` pages have no
  `sources`, including [colors](colors.md), [IPC](ipc_plan.md),
  [frame decorations](frame-decorations.md) and
  [TrueType](truetype-font-plan.md). Reconcile these with the declared
  [schema](prologue/schema.md) and verify any catalog/log exemptions using
  the compatible engine.

**Verified:** `go test -count=1 -race ./...`, `go vet ./...`,
`go test -count=1 -tags=integration -timeout=180s ./...`, and
`golangci-lint run` in the existing `papyrwm:test` image (0 issues).
`git diff --check` and relative file-link checks passed. All wiki pages
have the declared required front-matter fields, and declared source paths
exist; these static checks do not substitute for compatible wiki lint.
No manual desktop or container shutdown smoke check was performed.

## Related pages

- [Docker and Xvfb test environment](docker.md)
- [Docker audit and integration plan](docker_audit_plan.md)
- [IPC control socket plan](ipc_plan.md)
- [Frame decorations](frame-decorations.md)
- [Cyclic window widths](cyclic-width.md)
