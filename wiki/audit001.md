---
status: planned
description: "A focused plan to remove meaningful duplication and improve shutdown."
---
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
- Do not change user-visible behaviour, configuration keys, or IPC commands.
- Keep X11 operations on the event-loop thread.
- Add only the smallest tests that protect each change.
- Run focused tests, `go test ./...`, and `go vet ./...` for each code phase.
- Run Xvfb integration tests when a phase changes X11 behaviour.
- Do not change unrelated wiki pages to clear pre-existing wiki lint warnings.

## Code and documentation references

These links point to the current implementation and test locations. Suggested
changes below are deliberately narrow; inspect the current code again before
editing because line numbers and surrounding behaviour can change.

- [Configuration](../config.go), [reload](../config_reload.go),
  [layout defaults](../layout.go), and [config tests](../main_test.go).
- [Window management and startup](../main.go),
  [focus handling](../layout.go), [close handling](../wm_lifecycle.go), and
  [integration tests](../main_integration_test.go).
- [Docker entrypoint](../docker/entrypoint.sh),
  [Docker stages](../Dockerfile), [build/run targets](../Makefile), and
  [Docker documentation](docker.md).
- [Twelve-Factor guide](https://12factor.net/).

## Phase A1 — Share config defaults and checks

**Priority:** High  
**Files:** [config.go](../config.go), [config_reload.go](../config_reload.go),
[layout.go](../layout.go), [main_test.go](../main_test.go)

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

- [ ] Add or confirm focused tests for shared defaults and validation.
- [ ] Use one definition for the default width ratios.
- [ ] Extract only the config rules that are genuinely the same.
- [ ] Keep load-time and reload-time animation handling distinct.
- [ ] Run config tests, `go test ./...`, and `go vet ./...`.

**Done when:** defaults and shared checks have one implementation, with
existing load and reload behaviour unchanged.

## Phase A2 — Share ICCCM protocol lookup

**Priority:** High  
**Files:** [main.go](../main.go) (`manageWindow`),
[layout.go](../layout.go) (`focusWindow`),
[wm_lifecycle.go](../wm_lifecycle.go) (`sendDeleteWindow`),
[main_integration_test.go](../main_integration_test.go)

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

- [ ] Add focused coverage for supported and missing protocols.
- [ ] Add one small helper that checks for a protocol atom.
- [ ] Use it at the three call sites; decode only complete 32-bit values.
- [ ] Run focused tests and Xvfb focus/close integration tests.

**Done when:** callers no longer repeat atom decoding, and focus and close
behaviour stay unchanged.

## Phase A3 — Graceful shutdown on termination

**Priority:** Medium  
**Files:** [main.go](../main.go), [wm_lifecycle.go](../wm_lifecycle.go),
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

- [ ] Define how an OS termination request reaches the event loop safely.
- [ ] Reuse the existing WM shutdown path and its bounded client grace period.
- [ ] Trap container termination and stop child processes.
- [ ] Preserve the WM/container exit status where practical.
- [ ] Add focused shutdown tests and a container smoke check.
- [ ] Run `go test ./...`, `go vet ./...`, and relevant Xvfb/container checks.

**Done when:** termination closes the WM predictably and the container does
not leave its managed child processes running.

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

- [ ] **A1 — Config defaults and checks**
- [ ] **A2 — ICCCM protocol lookup**
- [ ] **A3 — Graceful shutdown**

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
- New dependencies or a new shared framework.
- Changes to the ribbon layout, frame design, config keys, or IPC commands.
- Network control ports or multiple WM instances for one X display.
- Changes to Go or X11 versions.

## Related pages

- [Docker and Xvfb test environment](docker.md)
- [Docker audit and integration plan](docker_audit_plan.md)
- [IPC control socket plan](ipc_plan.md)
- [Frame decorations](frame-decorations.md)
- [Cyclic window widths](cyclic-width.md)
