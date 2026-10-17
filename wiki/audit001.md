---
status: planned
description: "Plan to reduce repeated code and improve safe refactoring in PapyrWM."
---
# PapyrWM Code Reuse and Refactoring Audit

## Summary

This audit reviews the Go source on branch `feat/docker-desktop-audit-fixes`.
The inspected commit is `4e07b7a` (2026-10-17).

The code already has clear files for layout, frames, IPC, sessions, animation,
and process launch. Keep those boundaries. The best next steps are small
extracts that remove repeated rules and keep X11 behaviour unchanged.

This page is a plan. Do not change code until a work item below starts.

## Twelve-Factor assessment

The Twelve-Factor App guide targets network services that can run as separate,
replaceable processes. PapyrWM is an interactive X11 window manager. It owns
one display, handles live window state, and must not run multiple copies on
the same display. Apply the principles where they fit. Do not force the
desktop app into a stateless, horizontally scaled service design.

| Factor | Current fit | Audit view |
|---|---|---|
| I. Codebase | Good | The repository tracks the app, CLI, mock client, Docker files, and tests. Keep one source tree and produce distinct build artifacts from it. |
| II. Dependencies | Mostly good | Go modules declare Go dependencies. Docker stages declare OS packages. Review whether base images and tools need stronger version pinning for repeatable releases. |
| III. Config | Partial | User settings live in JSON. `PAPYRWM_CONFIG_PATH` and container `GEOMETRY` are environment inputs. Keep JSON for desktop preferences; define a small, documented set of environment overrides for deploy/runtime settings instead of moving every keybinding to the environment. |
| IV. Backing services | Good with X11 limits | The X server is external and selected through `DISPLAY`; the IPC socket is a local attached resource. Keep connections replaceable through environment and filesystem paths. |
| V. Build, release, run | Mostly good | Docker uses separate build, test, and runtime stages; Makefile targets build and run binaries. Define and verify a repeatable release artifact and metadata flow. |
| VI. Processes | Adapt, not literal | The WM is one long-running process with live X11 state. It is not stateless, and session persistence is an explicit feature. Keep runtime state in memory or user-owned files, not in hidden process-global services. |
| VII. Port binding | Not a direct fit | The app exports control through a permission-restricted Unix socket, not a network port. Docker exposes VNC/noVNC ports for the desktop container. Do not add a network listener to the native WM only to match this factor. |
| VIII. Concurrency | Not a scale-out fit | Multiple WM instances cannot manage the same X display. Goroutines support animation and IPC, while X11 mutations return to the event loop. Preserve this single-owner model. |
| IX. Disposability | Needs follow-up | `Quit` gives clients a two-second close period, but the process has no explicit OS-signal shutdown path. The container entrypoint polls the WM and lacks a signal-aware cleanup path. Plan predictable startup and shutdown for both native and container use. |
| X. Dev/prod parity | Good foundation | Xephyr, Xvfb, and Docker provide repeatable X11 environments. Keep test and runtime dependencies explicit and test the actual container shutdown path. |
| XI. Logs | Partial | Standard `log` output goes to stderr, but `--debug` also writes a separate file and syncs each message. Prefer one event stream with optional debug verbosity; avoid making the debug file the only source for diagnostics. |
| XII. Admin processes | Mostly good | `papyrwm-ctl` performs management commands over IPC, and `--version` reports build metadata. Keep one-off admin actions separate from window-manager startup and keep errors visible to the caller. |

The most relevant follow-up is **A8**. It covers environment overrides, build
repeatability, shutdown, and log output. Factors VI, VII, and VIII are accepted
adaptations, not defects to “fix” by turning PapyrWM into a stateless network
service.

## Scope and rules

- Review production Go code, tests, and the `papyr-mock` client.
- Keep the existing X11 request order and event-loop rules.
- Keep changes small. Do not add a package only to hold one helper.
- Do not change public commands, configuration behaviour, or window behaviour.
- Treat environment overrides as an addition to, not a replacement for, the
  desktop JSON configuration.
- Do not add network IPC or multi-instance support for one X display.
- Keep X11 work on the main event-loop thread.
- Add tests before or with each extract.
- Run `gofmt`, focused tests, `go test ./...`, and `go vet ./...` for code work.
- Run integration tests under Xvfb for changes to frames, focus, fullscreen,
  window lifecycle, or event handling.

## Findings and planned work

### A1. Use one source for configuration defaults and shared validation

**Priority:** High  
**Files:** `config.go` (`DefaultConfig`, `parseConfig`),
`config_reload.go` (`applyConfig`), `layout.go` (`defaultWidthRatios`)

The width-ratio list appears in `DefaultConfig` and `defaultWidthRatios`.
Config parsing and hot reload also repeat checks for colours and width ratios.
Both paths fill empty ratios, mouse bindings, runners, and terminals.

The two paths do not have identical rules. `parseConfig` clamps animation
duration. `applyConfig` rejects an out-of-range duration. Keep that difference
unless a separate change approves new behaviour.

**Plan**

1. Make one definition for the default width ratios.
2. Extract shared config checks and empty-value defaults.
3. Keep file-load and hot-reload duration rules explicit.
4. Return clear errors from validation. Do not hide invalid values.
5. Add tests for each shared rule and for the different duration rules.

**Done when**

- One default list defines the width presets.
- A config change cannot update one default path but miss another.
- Existing parsing and reload behaviour remains the same.

**Phase A1 todo**

- [ ] Confirm all config defaults and validation rules in parsing and reload.
- [ ] Add tests for shared defaults and validation.
- [ ] Extract shared rules without changing load/reload differences.
- [ ] Run config tests, `go test ./...`, and `go vet ./...`.

### A2. Read ICCCM protocol properties in one place

**Priority:** High  
**Files:** `main.go` (`manageWindow`), `layout.go` (`focusWindow`),
`wm_lifecycle.go` (`sendDeleteWindow`)

The window manager reads `WM_PROTOCOLS` and scans 32-bit atom values in more
than one function. `manageWindow` and `focusWindow` both search for
`WM_TAKE_FOCUS`. `sendDeleteWindow` scans the same property for
`WM_DELETE_WINDOW`.

The repeated byte decoding can drift. A shared helper can read the atom list
once and report whether the requested protocol is present. It must check the
reply format and read only complete 32-bit values.

**Plan**

1. Add a small helper to test whether a window supports an ICCCM protocol.
2. Use it for `WM_TAKE_FOCUS` and `WM_DELETE_WINDOW`.
3. Keep each caller's current error and fallback behaviour.
4. Test valid, empty, and malformed property replies.
5. Keep an Xvfb test for focus and graceful close behaviour.

**Done when**

- No caller decodes the same `WM_PROTOCOLS` atom list itself.
- A missing or invalid property does not cause a crash or a false success.
- Existing focus and close behaviour stays the same.

**Phase A2 todo**

- [ ] Add tests for valid, empty, and malformed protocol properties.
- [ ] Extract one protocol-support helper.
- [ ] Update focus, manage, and close callers.
- [ ] Run focused tests and Xvfb focus/close integration tests.

### A3. Keep the IPC command list in sync

**Priority:** Medium  
**Files:** `ipc.go` (`dispatch`), `main.go` (`handleIPCCommand`),
`papyrwm-ctl`

The socket dispatcher has a list of mutating command names. The event-loop
handler has a second list of names and their actions. The CLI has another
command list. A new command can be accepted by one layer but rejected or
omitted by another.

**Plan**

1. Define shared command names or a shared command classification in Go.
2. Use it to check which commands the socket may send.
3. Keep command execution in `handleIPCCommand`, where X11 state is safe to
   change.
4. Keep the CLI help and supported commands aligned with the Go command set.
5. Add a test that checks every mutating command has a dispatch action.

**Done when**

- The socket and event-loop command names cannot silently diverge.
- Unknown commands still return a clear error.
- Mutating commands still run on the event-loop thread.

**Phase A3 todo**

- [ ] Inventory read-only and mutating commands in the socket, CLI, and event loop.
- [ ] Add a command consistency test.
- [ ] Extract shared names or classification without moving X11 work off-loop.
- [ ] Run IPC tests and `go test ./...`.

### A4. Share managed-window cleanup after event-specific checks

**Priority:** Medium  
**Files:** `main.go` (`handleUnmapNotify`, `handleDestroyNotify`)

Both event handlers clear fullscreen state, destroy a frame, remove frame-map
entries, and remove the client from the window list. The unmap handler also
has event-specific work. It checks suppressed unmaps and `ignoreUnmap`, and
removes `WM_STATE`.

**Plan**

1. Keep unmap suppression and `WM_STATE` removal in the unmap handler.
2. Move only the common managed-window cleanup to a helper.
3. Keep frame destruction and map removal in one place.
4. Test both event paths, including repeated events and fullscreen clients.

**Done when**

- Shared state is removed once through one helper.
- Unmap-only rules still run only for unmap events.
- Duplicate notifications do not leave stale frame or focus state.

**Phase A4 todo**

- [ ] Add tests for unmap suppression and duplicate destroy/unmap events.
- [ ] Extract only cleanup shared by both event handlers.
- [ ] Verify fullscreen and focus state after client removal.
- [ ] Run lifecycle and Xvfb integration tests.

### A5. Split startup wiring into named stages

**Priority:** Medium  
**Files:** `main.go` (`main`, `manageWindow`)

`main.go` contains startup, root-window properties, event registration,
window management, IPC command execution, autostart, and shared state.
`main` is about 260 lines, and `manageWindow` combines restore matching,
list updates, frame creation, protocol discovery, and event attachment.

These jobs are related, but they have clear stages. Smaller functions will
make event order and window setup easier to review.

**Plan**

1. Extract startup stages, such as root properties, event registration, and
   final startup actions.
2. Keep the order of those stages visible in `main`.
3. Extract small `manageWindow` steps only where each step has a clear input
   and result.
4. Do not add a generic event framework or move X11 calls to goroutines.
5. Keep existing startup and integration tests as behaviour checks.

**Done when**

- Each setup function has one clear job.
- `main` still shows the startup order.
- Event callbacks still use the same X connection and event-loop thread.

**Phase A5 todo**

- [ ] Mark startup dependencies and the current event-registration order.
- [ ] Extract one startup stage at a time.
- [ ] Keep event callbacks and X11 calls on the event-loop thread.
- [ ] Run startup, lifecycle, and full unit tests after each extraction.

### A6. Share frame-aware map and unmap operations

**Priority:** Low  
**Files:** `wm_fullscreen.go` (`setFullscreen`)

Fullscreen setup and removal each choose between a frame window and a client
window. The same choice appears for both hiding and showing other windows.

**Plan**

1. Check if one small helper can map or unmap the visible window for a client.
2. Keep `ignoreUnmap` and `suppressUnmap` updates beside the unmap operation.
3. Keep fullscreen state and EWMH updates in `setFullscreen`.
4. Add or keep integration tests for framed and unframed clients.

**Done when**

- Fullscreen uses one frame-aware operation for map state changes.
- Unmap accounting remains correct.
- The layout and EWMH fullscreen state remain unchanged.

**Phase A6 todo**

- [ ] Add tests for framed and unframed map/unmap behaviour.
- [ ] Extract one frame-aware map-state helper.
- [ ] Keep unmap counters and EWMH state changes at the call site.
- [ ] Run fullscreen Xvfb integration tests.

### A7. Share pixel decoding in integration test helpers

**Priority:** Low  
**Files:** `mock_helpers_integration_test.go` (`assertRibbonOrder`),
`integration_artifacts_test.go` (`zPixmapToImage`)

Both helpers interpret X11 ZPixmap data as blue, green, and red bytes.
Separate decoding rules can make colour checks disagree with screenshots.

**Plan**

1. Add a test helper for the pixel formats used by these integration tests.
2. Use it for colour checks and full image conversion.
3. Return an error for unsupported pixel data.
4. Keep tests for 24-bit and 32-bit data.

**Done when**

- Both test paths use the same channel-order rule.
- Unsupported data produces a test failure or a clear error, not a false colour
  match.
- Existing screenshot output remains correct.

**Phase A7 todo**

- [ ] Add unit tests for supported 24-bit and 32-bit pixel data.
- [ ] Extract shared pixel decoding for screenshots and colour assertions.
- [ ] Reject unsupported or incomplete image data.
- [ ] Run ribbon colour checks and screenshot artifact tests.

### A8. Improve Twelve-Factor fit for runtime and release

**Priority:** Medium  
**Files:** `config.go`, `main.go`, `wm_lifecycle.go`, `ipc.go`,
`Dockerfile`, `docker/entrypoint.sh`, `Makefile`, `README.md`

PapyrWM already uses a single codebase, Go modules, build-time version
metadata, a Unix socket for local control, and separate Docker build/runtime
stages. The important gaps are predictable environment configuration,
repeatable release inputs, signal-aware container shutdown, and a consistent
log stream.

Keep desktop preferences in JSON. Add environment overrides only for
deployment/runtime values that need to vary without changing the image, such
as the config path, display geometry, or debug mode. Document precedence and
validate values. Do not copy secrets into logs or default environment output.

The native process must continue to own its display and live state. Make it
respond predictably to termination signals and close clients using its
existing grace period. The container entrypoint must forward termination,
stop VNC/proxy/Xvfb children, and return the WM's exit status. Logging should
remain useful in a terminal and in container log collection.

**Plan**

1. Document each supported runtime environment variable and its precedence
   against JSON configuration and command-line flags.
2. Add only justified environment overrides and validate their values at
   startup.
3. Record the Go module, base-image, OS-package, and lint-tool version policy
   needed for repeatable builds.
4. Add graceful OS-signal handling to the WM without moving X11 calls to a
   signal goroutine.
5. Update the container entrypoint to trap termination, forward shutdown,
   clean up child processes, and preserve exit status.
6. Keep operational logs on stdout/stderr. Make debug verbosity configurable
   and keep optional file logging from replacing the event stream.
7. Add tests for config precedence, signal shutdown, container cleanup, and
   build metadata where testable.
8. Update the README and Docker wiki page with supported deployment settings
   and lifecycle behaviour.

**Done when**

- Runtime environment inputs are documented, validated, and have clear
  precedence.
- JSON remains the normal user configuration format.
- The WM and container stop cleanly on termination, with a bounded grace
  period and no orphaned helper processes.
- Logs remain visible to systemd/container log collectors without requiring a
  debug file.
- Docker builds record enough version information to identify the binary and
  its source revision.
- Single-instance-per-display and Unix-socket IPC behaviour remain unchanged.

**Phase A8 todo**

- [ ] Agree the small environment-variable surface and precedence rules.
- [ ] Review and document dependency and image pinning policy.
- [ ] Add signal-aware WM shutdown while retaining event-loop ownership.
- [ ] Add entrypoint signal forwarding, child cleanup, and exit-status handling.
- [ ] Align normal and debug logs with stdout/stderr event-stream use.
- [ ] Add tests for env precedence, shutdown, and cleanup.
- [ ] Update README and Docker docs; run native and container checks.

## Work order

Each phase is a separate work item. Complete its checkboxes and validation
before starting the next phase.

- [ ] **Phase A1 — Config rules:** share defaults and validation.
- [ ] **Phase A2 — ICCCM protocols:** centralize protocol property checks.
- [ ] **Phase A3 — IPC commands:** keep socket, CLI, and event-loop commands
  consistent.
- [ ] **Phase A4 — Window cleanup:** share event cleanup after event-specific
  checks.
- [ ] **Phase A5 — Startup structure:** extract explicit startup stages.
- [ ] **Phase A6 — Fullscreen map state:** share frame-aware map operations.
- [ ] **Phase A7 — Test pixel decoding:** share screenshot and colour decoding.
- [ ] **Phase A8 — Twelve-Factor fit:** improve deploy config, reproducible
  builds, shutdown, and logs.

Do not combine phases in one patch. Keep each item reviewable.

## Validation gates

For each code item:

1. Run the new focused tests.
2. Run `go test ./...`.
3. Run `go vet ./...`.
4. Run the relevant Xvfb integration tests when X11 behaviour can change.
5. Review the diff for changed event order, X11 masks, and error handling.
6. Update related docs only when commands, config, or user-visible behaviour
   changes.
7. For A8, test both direct execution and the Docker entrypoint. Verify
   termination, cleanup, exit status, environment precedence, and collected
   logs.

The full repository may need wiki cleanup before the whole wiki lint passes.
At the start of this audit, `wiki-engine lint` reports missing front matter and
other issues in existing pages. Track those issues separately. Do not change
unrelated wiki pages as part of these code refactors.

## Not in scope

- No code changes as part of this audit plan.
- No new dependencies.
- No change to the one-ribbon layout or frame design.
- No change to public IPC commands or config keys.
- No attempt to make the WM stateless or horizontally scalable.
- No network control port for the native WM.
- No broad rewrite of the event loop.
- No change to Go or X11 versions.

## Related pages

- [Docker and Xvfb test environment](docker.md)
- [Docker audit and integration plan](docker_audit_plan.md)
- [IPC control socket plan](ipc_plan.md)
- [Frame decorations](frame-decorations.md)
- [Cyclic window widths](cyclic-width.md)
