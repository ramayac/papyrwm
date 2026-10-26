---
id: query
title: Query Workflow
type: runbook
lifecycle: current
description: "Workflow for searching and answering questions from the wiki first."
created: "2026-10-17"
updated: "2026-10-17"
tags: [wiki, workflow]
sources:
  - file: .wikirc
  - file: wiki/index.md
---
# Query Workflow

## Goal

Answer repo questions from the wiki first so the agent does not start from zero every time.

## Procedure

1. Read [index.md](../index.md). `wiki-engine graph` prints the page graph as JSON (nodes and edges); `wiki-engine graph --from <page-id> --depth 1` shows one page's neighbourhood.
2. Read the latest relevant entries in [log.md](../prologue/log.md).
3. Search the wiki for the topic and follow the links to related pages.
4. Read only the linked pages needed to answer the question.
5. Read source files only when the wiki lacks enough evidence.
6. If the answer is durable, write it back into the wiki.

## Shell-First Search

```bash
wiki-engine graph                       # all pages and links as JSON
wiki-engine graph --from <page-id>      # neighbourhood of one page
wiki-engine graph --sources             # also the repo files pages cite
wiki-engine search "<query>"            # relevance-ranked, with section context
wiki-engine search --keyword "<term>"   # literal match, ranked by hits
wiki-engine schema                      # front-matter contract
```

## Durable Answer Rule

File the answer back into the wiki when it is any of these:

- A stable architecture explanation.
- A repo workflow that will be reused.
- A non-obvious cross-file connection.
- A limitation, exclusion, or decision that future sessions should not rediscover.
- The page holding the answer cross-links to its related pages.

File the answer back using the [ingest workflow](ingest.md) and the durable knowledge rules in [schema.md](../prologue/schema.md).
