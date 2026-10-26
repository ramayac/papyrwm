---
id: ingest
title: Ingest Workflow
type: runbook
lifecycle: current
description: "Workflow for incrementally absorbing repository changes into the wiki."
created: "2026-10-17"
updated: "2026-10-17"
tags: [wiki, workflow]
sources:
  - file: .wikirc
  - file: wiki/prologue/log.md
---
# Ingest Workflow

## Goal

Absorb a repo change into the wiki without rediscovering the entire codebase.

## Procedure

1. Read [index.md](../index.md) and the latest entries in [log.md](../prologue/log.md).
2. List the changed files with `git diff --name-only main...HEAD` (`default_diff` in `.wikirc`). If the log has no prior entries, this is a cold start: survey the whole repo instead of ingesting incrementally.
3. Inspect the changed files first.
4. Check for external knowledge files that belong in the wiki: `docs/`, `AGENTS.md`, `CONTRIBUTING.md`, `ARCHITECTURE.md`. If found and not yet migrated, add a migration step to this ingest.
5. Ignore repo-specific excluded paths from `.wikirc`.
6. Decide whether the change updates an existing page or needs a new page.
7. Update the relevant wiki page with the durable facts only — and cross-link it to its related pages per [schema.md](../prologue/schema.md).
8. Update [index.md](../index.md) if page coverage changed.
9. Advance `wiki/prologue/phases.md` if phases were completed during this ingest.
10. Append an entry to [log.md](../prologue/log.md).

## Shell-First Inputs

```bash
git diff --name-only main...HEAD   # changed files
wiki-engine health                 # stale pages, pages linked only from the index
wiki-engine lint                   # structure, links, freshness
```

## Page Decision Rule

- Update an existing page when the change fits an existing concern.
- Create a new page when the change introduces a new subsystem, workflow, or recurring question.
- Cross-link the updated page: add outgoing links to its related pages and link back from them where useful.

## External Docs Migration Rule

If a project has existing documentation outside `wiki/` (e.g., `docs/bigPlan.md`, root `AGENTS.md`):
- Move durable content into a wiki page with a stable filename.
- Replace the original with a one-line stub redirecting to `wiki/<page>.md`, or delete it if fully superseded.
- Log the migration in `wiki/prologue/log.md`.

## Log Format

Use this heading pattern, with the kind that fits the entry (`ingest`, `lint`, `plan`, `feature`, `merge`, `themes`):

```md
## [YYYY-MM-DD] <kind> | short summary
```

Newest entries go first.

