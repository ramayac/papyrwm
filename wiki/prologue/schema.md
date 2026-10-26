---
id: schema
title: Wiki Schema
type: concept
lifecycle: current
description: "Contract and standards for wiki pages, lifecycle, and structure."
created: "2026-10-17"
updated: "2026-10-17"
tags: [wiki, schema]
sources:
  - file: .wikirc
  - file: AGENTS.md
---
# Wiki Schema

## Goal

The wiki is the persistent knowledge layer between the chat agent and the raw repository.

It should reduce repeated repo rediscovery by storing stable summaries, operating procedures, and durable answers in plain Markdown.

## Required Contract

Every repo that adopts this pattern should have at least these files:

- [README.md](../README.md)
- [index.md](../index.md)
- [log.md](log.md)
- `schema.md` (this file)
- [phases.md](phases.md)
- [repo-map.md](repo-map.md)
- [operations/ingest.md](../operations/ingest.md)
- [operations/query.md](../operations/query.md)
- [operations/lint.md](../operations/lint.md)

## Directory Structure

The wiki is organized into subdirectories. Only [index.md](../index.md) and
[README.md](../README.md) live at the root:

| Path | Role |
|---|---|
| `index.md` | Root catalog — the graph BFS start point. |
| `README.md` | Wiki rules and navigation. |
| `prologue/` | Wiki-about-the-wiki files: `schema.md`, `repo-map.md`, `phases.md`, `log.md`. |
| `operations/` | Repeatable workflow pages (`ingest.md`, `query.md`, `lint.md`). |
| `decisions/`, `architectures/`, … | Topic pages grouped by domain. Create new category directories as needed. |

The engine resolves the canonical files (`log.md`, `phases.md`, `schema.md`,
`repo-map.md`) at `prologue/<name>` first and falls back to the legacy
root-level paths, so older flat wikis keep working.

## Read Order

1. Read [index.md](../index.md).
2. Read the latest entries in [log.md](log.md).
3. Read the relevant [operations](../operations/ingest.md) page.
4. Read only the linked topic pages needed for the task.
5. Read source files only after the wiki has been consulted.

## Write Order

1. Update the topic page that changed.
2. Update [index.md](../index.md) if a page was added or its role changed.
3. Append a dated entry to [log.md](log.md).

## File Style

- Use plain Markdown.
- Prefer stable filenames over timestamped filenames, except for the log headings.
- Use grep-friendly headings and short lists.
- Prefer explicit relative links.
- Avoid generated JSON, vector indexes, or tool-specific metadata unless there is a clear need.

## Durable Knowledge Rules

- Put repeatable procedures in [operations/](../operations/ingest.md).
- Put repo facts in [repo-map.md](repo-map.md) or another topic page referenced by [index.md](../index.md).
- Put longer-lived decisions or answers into the wiki instead of leaving them only in chat history.
- Keep [log.md](log.md) append-only.

## Repo-Specific Exclusions

Each repo should document high-noise or user-authored areas that should not be routinely ingested in `.wikirc` under the `ignore` list.

## Cross-Linking Rules

The wiki is a navigable graph, not a pile of pages:

- Every active page links to the pages it depends on or extends (concepts, workflows, configuration).
- `index.md` is the root catalog; every page must be reachable from it.
- Reference other pages with standard relative Markdown links instead of bare filenames.
- `log.md` is the only intentional leaf — it is append-only: pages link to it, it never links back.
- After creating or updating pages, run `wiki-engine health` and confirm the page is not linked only from the index.
- `wiki-engine lint` reminds you via the `leaf-pages` check (info severity) when an active page has no outgoing links.

## Page Lifecycle & Front Matter

The front-matter contract is owned by the engine. Print it with
`wiki-engine schema` (add `--type <type>` for a page template) and do not copy
it here. These are the PapyrWM choices on top of it:

```yaml
---
id: page-slug            # filename without .md
title: Human Readable Title
type: concept            # concept for plans and design notes; runbook for operations/*; decision for wontdo
lifecycle: current       # current | wip | planned | legacy | superseded
description: "One-line summary of this page's purpose"
created: "2026-01-15"    # quoted YYYY-MM-DD
updated: "2026-08-14"    # quoted YYYY-MM-DD; bump when the content changes
tags: [foo, bar]
sources:                 # repo files the page describes (a `current` page with none gets a lint warning)
  - file: internal/wm/layout.go
---
```

- `decision` pages also carry `status: accepted | proposed | superseded` (an ADR field, not the page's currency).
- The old `status` and `superseded_by: ""` fields are gone; `lifecycle` replaces `status` (`deprecated` became `superseded`).
- Every non-`current` page needs a top-of-page banner and a `[<lifecycle>]` badge on its index entry. `wiki-engine lint --fix` writes both; for a `wip` page edit the banner text it generates.
- `wiki-engine lint` must exit 0 (`fail_severity = "warn"` in [.wikirc](../../.wikirc)).

### Lifecycle meaning

| `lifecycle` | Use for |
|---|---|
| `current` | Up to date; matches the code. |
| `wip` | Partly delivered, such as [audit001](../audit001.md) (Audit 1 done, Audit 2 planned). |
| `planned` | Not built yet; do not treat as fact. |
| `legacy` | Kept for history; may no longer hold. |
| `superseded` | Replaced; set `superseded_by` to the replacement page id. |
