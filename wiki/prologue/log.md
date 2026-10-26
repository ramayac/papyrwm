---
id: log
title: Wiki Log
type: concept
lifecycle: current
description: "Append-only timeline of wiki maintenance activity."
created: "2026-10-17"
updated: "2026-10-26"
tags: [wiki, log]
---
# Wiki Log

Append-only timeline of wiki maintenance activity.

## [2026-10-26] lint | verify picker, TrueType and dark-plus docs against code

- Merged `main` (PR #3, #4) into `chore/audit002-dx` and checked every changed claim in
  README, AGENTS, CHANGELOG, THIRD_PARTY_NOTICES and the wiki against the code.
- Fixed [colors](../colors.md) (dark-plus column, font inheritance by `style`, picker
  text colours), [docker](../docker.md) (`font-misc-misc`), [frame decorations](../frame-decorations.md),
  [retro UI](../retro-ui-plan.md), [truetype-font-plan](../truetype-font-plan.md) (merged status,
  original-plan scope), [dependencies](../dependencies.md) and the index.
- Refreshed the Audit 2 line references and added the new duplication in
  [audit001](../audit001.md).
- Moved every page to the `wiki-engine` 1.2 front matter (`lifecycle` replaces
  `status`; `sources:` on current pages), rewrote [schema](schema.md) to point at
  `wiki-engine schema`, and replaced commands that no longer exist in the
  [workflow pages](../operations/ingest.md). `wiki-engine lint` went from 161
  errors to exit 0.
- Fixed older drift in AGENTS, README, CHANGELOG and the IPC, margins, cyclic-width,
  lessons, repo-map, config/session and docker pages (see
  [audit001](../audit001.md#b6--docs-drift)).

## [2026-10-23] feature | implement opt-in TrueType text

- [truetype-font-plan](../truetype-font-plan.md) is now `current` with delivered
  scope, deviations (13px default, startup core-font fallback, text-band upload)
  and measurements (+0.69 MB binary, 0.3–0.6 ms per caption raster).
- Updated [frame decorations](../frame-decorations.md), [retro UI](../retro-ui-plan.md),
  [colours](../colors.md), [margins](../margins.md), [dependencies](../dependencies.md),
  [docker](../docker.md) and the [repo map](repo-map.md); picker artifacts are now
  `theme-picker-<name>-truetype-{off,on}`.
- Lesson: stored titles keep Unicode now; tests asserting `?` substitution must
  check the core backend's drawn text (`titleFont.fit`), not `Frame.Title`.

## [2026-10-22] plan | Audit 2 added to audit001.md

- [audit001.md](../audit001.md) | Added the Audit 2 plan: split `internal/wm/main.go`, debug and test experience, docs drift, wiki lint fields. Not started.

## [2026-10-18] plan | TrueType rendering for a future branch

- Added a planned design for pure-Go antialiased picker/caption fonts, bundled
  font licensing, configuration precedence and transactional reload.
- Included API sketches, X11 upload constraints, enabled/disabled tests,
  screenshot validation, references and implementation documentation checklist.
- No runtime code, font dependency or current rendering behavior changed.

## [2026-10-18] themes | add Dark+-inspired palette and verify discovery

- Added [dark-plus.json](../../theme/dark-plus.json), using win31 geometry
  with a charcoal/blue palette; documented selection in [colors](../colors.md).
- Picker screenshot cases now discover all built-in themes automatically.
  Removed test assumptions that theme names must equal renderer names or that
  the built-in list always has three entries.

## [2026-10-18] merge | reconcile live theme picker with main

- Added three keyboard-driven picker screenshot cases and
  `make theme-picker-snapshots`; documented PNG/JSON outputs in
  [retro-ui-plan](../retro-ui-plan.md).

- Preserved both live-picker behavior and screenshot fixture guidance in
  [retro-ui-plan](../retro-ui-plan.md).
- Included picker tests in the shared matrix selector and migrated their
  captures to the shared pixel helpers and same-name JSON layout sidecars.
- Restored the shell CLI client referenced by [IPC documentation](../ipc_plan.md).

## [2026-10-17] lint | bootstrap wiki-engine structure and fix lint findings

- Added required files (README, index, prologue/, operations/) from the wiki-engine scaffold and filled in the PapyrWM repo map and index.
- Added front matter to every page; retro-ui-plan.md is `current` (implemented).
- Linked leaf pages to related pages; fixed heading levels, a bare URL, a false link match and stray `#` lines.
