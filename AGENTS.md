# AGENTS.md — PapyrWM Development Guide

## Project Overview

PapyrWM is a minimalist X11 **paper-style** window manager written in Go: windows live on an infinite horizontal 1D ribbon, and the camera pans to keep the focused window centered.

- **Stack:** Go 1.27+, X11 (`jezek/xgb`, `jezek/xgbutil`), `golang.org/x/image`; **0 CGo**, **≤ 3 direct modules**, MIT license.
- **Architecture & Repo Map:** See [wiki/prologue/repo-map.md](wiki/prologue/repo-map.md) for package/file layout and [wiki/index.md](wiki/index.md) for all docs.

## Wiki / Documentation Contract

All design notes, audits, and plans live in `wiki/`. **Keep the wiki up to date** after significant work or bug fixes. Follow `.wikirc` and [wiki/prologue/schema.md](wiki/prologue/schema.md):
- Every page needs YAML front matter (`status`: `planned`/`current`/`legacy`/`deprecated`, `description`).
- List new/removed pages in [wiki/index.md](wiki/index.md), link related pages, append a dated entry to [wiki/prologue/log.md](wiki/prologue/log.md), and keep `wiki-engine lint --skip=stale-content` clean.

## Key Design Invariants

- **X11 only, single event-loop thread:** All X11 protocol calls happen on `xevent.Main()`. Background goroutines (animation, IPC, signals) route mutations back via root `ClientMessage`s and check `wm.xDead.Load()` first. See [wiki/wontdo.md](wiki/wontdo.md).
- **Single camera formula:** `cameraTarget` / `cameraX` in `internal/wm/layout.go` is shared by static layout and animated pans.
- **Themes & colours:** `fasttracker` is the default when `appearance.theme` is omitted; `papyr` is explicit legacy. Built-in themes live in `theme/*.json` (`go:embed`); users override/add in `~/.config/papyrwm/theme/`. Never hard-code colours in Go — read `wm.decorationTheme().Palette` (and in tests, compare against the resolved palette). Theme choice never rewrites toolkit settings.
- **Text & TrueType (`internal/wm/text.go`):**
  - All text goes through `drawText` / `drawTextShadow`. Core `fixed` font is the default; TrueType is **opt-in** (never enabled by default in built-in themes).
  - Fonts never change geometry; caption fit is `ascent + descent + 4 ≤ height`.
  - Open/close fonts only via `openTextFont`/`closeTextFont`. Caption, drawer, and plugin overlay fonts are separate instances managed via `prepareConfig`/`commitConfig` (and `PluginOverlayHook`).
  - Startup with a broken enabled font falls back to core `fixed` (then `papyr`); live reload/picker failures keep the old state.
  - `Frame.Title` keeps original Unicode; substitution (`?` for core, `U+FFFD` for TrueType) happens when drawing. TrueType uploads only the text band (never over decoration bevels).
- **Plugins & Overlays (`internal/wm/plugin_host.go`, `overlay.go`):** Optional features implement `Plugin` and narrow opt-in hooks (`PluginBindingProvider`, `PluginIPCProvider`, `PluginPlacementHook`, `PluginLifecycleHook`, `PluginOverlayHook`, `PluginClientMessageHook`). Modal popups and passive HUDs share `overlaySurface`. See [wiki/plugin-system.md](wiki/plugin-system.md).
- **IPC (`internal/wm/ipc.go`):** Read-only commands read `wm.ipcSnap.Load()` lock-free; mutating commands store `ipcCall` in `wm.ipcPending` and send only `reqID` in `PAPYRWM_IPC_COMMAND`. Update `papyrwm-ctl` alongside new commands.
- **Process spawning (`internal/wm/wm_spawn.go`):** `buildSpawnEnv()` strips `DISPLAY`/`WAYLAND_*`/`XDG_SESSION_TYPE` while preserving `DBUS_SESSION_BUS_ADDRESS`.

## Guardrails & Harness

Keep all guardrails green **before every push** — run **`make ci-local`** (also enforced automatically when `.githooks/pre-push` is installed via `make install-hooks`):

- **`make ci-local`** *(exact pre-push CI parity)*: runs `make check`, `make lint-local` (`golangci-lint` v2.15.0 + `sh -n` + `govulncheck`), `make fuzz-smoke` (5s fuzz targets), `make test-integration-race`, `make test-matrix-artifacts`, and `make build mock`.
- **`make check`**: fast inner-loop suite (`go mod verify`, `gofmt`, `sh -n`, `go vet ./...`, `CGO_ENABLED=0 go build ./...`, `go test -count=1 -race ./...`, and `wiki-engine lint --skip=stale-content`).
- **`make lint-local`**: runs `golangci-lint` v2 (`v2.15.0`), shell checks, and `govulncheck` directly without Docker.
- **`make install-hooks`**: activates `.githooks/pre-push` (`git config core.hooksPath .githooks`) so `git push` runs `make ci-local` automatically.
- **Race-detected Xvfb integration tests**: `make test-integration-race` (`go test -race -tags=integration -timeout=300s ./...`) — also enforced in CI.
- **Zero CGo & dependency budget**: `CGO_ENABLED=0` in `Makefile`/CI; `TestGuardrail_ZeroCGo` and `TestGuardrail_DependencyBudget` (`internal/wm/guardrails_test.go`) enforce 0 CGo and ≤ 3 direct Go modules.
- **Leak checks**: `assertNoGoroutineLeak` (`anim/anim_test.go`, `internal/wm/testhelpers_test.go`) and `assertCleanWMState` verify goroutines, IPC sockets, decoration resources, and per-window maps are cleanly released.
- **CI checks**: `.github/workflows/ci.yml` runs on `ubuntu-slim` via `ramayac/workflows` (`go-ci.yml`: `verify`, `govulncheck`, `gosec` + `gitleaks`), `golangci-lint` v2, and race unit + Xvfb integration + screenshot matrix tests; `.github/workflows/release.yml` builds attested static release archives on `v*` tags.

## Common Commands

```bash
make ci-local              # Full local CI parity suite (check + lint-local + fuzz + Xvfb race + matrix + build)
make install-hooks         # Enable .githooks/pre-push to run make ci-local before every git push
make check                 # Fast inner-loop guardrail suite (verify, gofmt, vet, CGO=0 build, race tests, wiki lint)
make lint-local            # Run local golangci-lint v2 + sh -n + govulncheck
make build mock            # Compile ./bin/papyrwm and ./bin/papyr-mock (CGO_ENABLED=0)
make test / make race      # Unit tests (no X server needed)
make test-integration      # Xvfb integration tests (needs xvfb)
make test-integration-race # Xvfb integration tests with -race
make test-matrix-artifacts # Matrix tests + viewport/panorama PNG & JSON artifacts
make theme-snapshots       # Preview PNGs per theme/*.json → test-artifacts/themes/
make dev / make dev-debug  # Build + Xephyr (:1, 1280x720) + run
make docker-test           # Run tests + golangci-lint in Docker test image
```

## Testing & X11 Screenshot Rules

- **Pure math** (config, layout, navigation, themes, text encoding) → unit tests; **X11/event loop** → Xvfb integration tests (`-tags=integration`).
- **X11 screenshot fixtures:**
  - Initialize root with `setupRootBackground()` before capture.
  - Give every dummy client an explicit `CwBackPixel` (or repaint handler) before mapping; never paint over client interiors to hide broken fixtures.
  - Drain X events with the test pump before capture — **no `time.Sleep`**.
  - Assert desktop palette and client fill pixels (including after resize, fullscreen, and theme reload), not only decoration pixels.
  - Write captures via `writeArtifactPNG` only (resolves relative to repo root via `artifactDir()`). Same-name JSON sidecars (`foo.png` → `foo.json`) record geometry and `warnings` — read them before hand-measuring pixels.
  - Call `assertLayoutClean(t, X, wm)` after layout in visual tests; label captures by phase (`-initial`, `-pressed`, `-collapsed`, `-final-state`).
  - Mock-client tests setting `wm.Windows` directly are **unframed** — use `windowClientHeight(idx)`, not `windowHeight()`.
  - Text visual tests run with TrueType **off and on** (`...-truetype-off`/`-on`), prove the backend via `assertTextBackend`/`assertCaptionBackend`, and never depend on system fonts.

## Single Source of Truth (No Duplication)

Reuse existing helpers instead of duplicating:
- **Style names:** `stylePapyr`, `styleWin31`, `styleWindowMaker`, `styleFastTracker`, `defaultThemeName` in `theme.go` (never raw strings).
- **Config paths & writes:** `userConfigDir()` (no mkdir), `configDir()` (mkdir), `PAPYRWM_CONFIG_PATH` override, `writeFileAtomic()` (`theme_selection.go`).
- **Bindings & root messages:** Tables in `registerBindings()` (`config_reload.go`); single `ClientMessageFun` dispatcher in `connectRootEvents()` (`main.go`).
- **Window teardown:** `unmanage(win)` (`main.go`).
- **Test fixtures & colours:** `internal/mockcolors` for `papyr-mock` colours; `startMockDesktop`, `newIntegrationWM[With]`, `xvfbWidth`/`xvfbHeight`, `grabRoot`/`captureRoot`, `pixelAt`/`rgb`; `MATRIX_TESTS` in `Makefile`. Use table-driven subtests for variants; check drift with `go run github.com/mibk/dupl@latest -t 35 -plumbing .`.

## Known Limitations

Single monitor only; no compositing; no complex text shaping/bidi/CJK fallback in Go Regular; theme frame extents subtract from `windowHeight()` (32px for default `fasttracker`, 52px for `win31`, 16px for `papyr`). Workspaces (default 5, configurable 1–10) live on the pure `Workspace` core ([wiki/functional_core_plan.md](wiki/functional_core_plan.md)).
