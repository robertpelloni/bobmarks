# CHARTER — Bookmarks Manager Spinoff — **bobmarks**

Founded Dec 16, 2026, at Robert's word in main chat: *"i want to create a bookmarks manager from bobbybookmarks but it might be a spinoff/fork at this point since it's already developed as its own thing."*

Main confirmed the shape with Robert, and this lane's verified record backs it: **bobbybookmarks is the Borg Intelligence Atlas** — a research/knowledge system with its own roadmap. It is *not* a bookmark manager: the Dec 12, 2026 verified finding stands — the Atlas has no browser-bookmark sync and no extension component. The bookmarks manager is a **separate product** that spins off from it, taking the parts of the Atlas that were always secretly a bookmark product's foundation.

- **Parent:** `robertpelloni/bobbybookmarks`, forked at its live main `2f9678e3` (Dec 5, 2026 leader-sync merge, descending from the v1.2.0 line at `9fc00275`) — the Atlas stays untouched by this work; it keeps its own lane, curation, and roadmap. The fork carries the parent's full history: branches `main`, `jules-5781053154188114867-382e86c1`, the dependabot branch, and tag `v1.2.0`.
- **Spinoff:** `robertpelloni/bobmarks` — a fork of the parent in Robert's personal account, lineage preserved. Name ruled Dec 16, 2026: Robert delegated the naming to Bobbi ("you name it") — **bobmarks**, bob + bookmarks, sitting in the family next to bobfilez and bobcoin. (Mechanism note: GitHub's fork API refused the Muse App integration with a 403, so the fork was stood up as a new repo carrying the parent's full git mirror — all branches + tags — which preserves the lineage in history.)
- **Owner lane:** Bobbybookmarks main (this lane), until Robert rules otherwise.

## What carries over from bobbybookmarks

| Asset | Why it's the foundation |
|---|---|
| **bookmarks.db corpus + schema** — 10,820 bookmarks (verified Nov 17, 2026) | A real, populated bookmark collection on day one — no cold start. The schema (source, category, timestamps) is a manager's schema that grew up inside a research tool. |
| **Go API** — Fiber backend, pure-Go SQLite (`CGO_ENABLED=0`), incl. **POST /api/bookmarks** | The manager's backend already exists and already accepts bookmark creation. Same stack discipline as the family: Go native. |
| **Enrichment pipeline** — 3,942 embeddings, LanceDB vector store, 17 nebula clusters, category/tag logic | This is the manager's AI organization layer (auto-tagging, semantic grouping) — the thing Karakeep sells as its headline feature, already built here in embryo. |
| **Dual-HUD React frontend** (CyberKinetic + CleanUtility behind a runtime switcher) | The UI starting point. The switcher is a **theme/layout choice**, not a capability gate — per Robert's Dec 18 22:41 One UI by Default ruling, nothing is hidden behind a mode. |
| **Import/export plumbing + research workers' lineage** | The corpus itself arrived via Reddit/GitHub/HN/Google imports — ingestion is in this codebase's blood. |

## What stays Atlas-only (does NOT come over)

- **atlas.db + the 14-layer Capability Atlas + atlas.html** — the Atlas's core exhibit.
- **catalog.db** (3,984-entry MCP catalog), **tormentnexus.db / borg.db** session corpora, **metamcp.db** schema — TormentNexus research infrastructure.
- **The 17,341-URL links_backlog** — the Atlas's research queue (still all `pending`; it belongs to the Atlas lane's open items, not the manager).
- **The harness curation mission** and the layer docs (CODING_HARNESS_TOOLS.md etc.) — Atlas editorial work.
- The fork inherits the parent's full history (lineage is real), but these assets are frozen in the spinoff — no further Atlas development happens there, and the spinoff's roadmap never edits them.

## What's NEW — what makes it a manager, not an atlas

Parity frame (Robert's Dec 18 2026 **22:41 FINAL ruling — One UI by Default**, which supersedes both the Dec 9 Standard/Advanced doctrine and the Dec 18 morning always-show removal): the surface matches competitor layout/function element-for-element; **default is ONE interface** — every capability lives on the single surface, organized with tabs/sections/ordering (organizing is not hiding). A Simple/Advanced split is the exception, ruled per surface by Robert, never a blanket mode system or feature-flag tier. Never delete, disable, or narrow a feature to make a surface pass; fix the backing until reality matches the surface.

**The direct competitors:**
- **Raindrop.io** (SaaS benchmark) — nested collections, tags, highlights, full-text search over page content, apps on every platform, browser extensions, public collection pages, robust API. The consumer-gold-standard organization UX.
- **Karakeep** (open-source benchmark, AGPL-3.0, ex-Hoarder; v0.36.0 Dec 6, 2026) — self-hostable; save links/notes/images/PDFs; automatic metadata fetch; **AI auto-tagging + summaries** (OpenAI / OpenAI-compatible / local Ollama); full-text (Meilisearch) + semantic search with a query language; lists, **smart lists, and a rule engine** for automatic organizing; OCR; full-page archival against link rot; highlights; collaborative lists; mobile apps + extensions; **an official MCP server and CLI** — it is explicitly agent-friendly.

**The capture edge** comes from the HyperNexus lane's Edge teardown (~/workspace/edge-ext-teardown/TEARDOWN-AND-PARITY.md, Dec 16, 2026) — a correction for the record: the teardown catalogues the *memory-capture* class (supermemory, OpenMemory, Recall, mymind, …) and its 10-element category pattern, not Raindrop/Karakeep; the two frames combine here. The lane is building capture into **apps/nexus-extension** right now (its G1 page-capture / G2 selection-capture slices). **The manager does not build a second extension** — the manager is the store, API, and dashboard that capture lands in. Coordinate, don't duplicate.

**New build list (manager scope):**
1. **Browser-bookmark import/export** — Netscape HTML import (Chrome/Edge/Firefox/Safari exports) and export, JSON round-trip; live browser sync as a later slice. Table stakes for the category; the Atlas never had it.
2. **Capture endpoint contract** — the nexus-extension's G1/G2 capture writes to the manager's API (title, URL, extracted text; selection capture per the teardown's G2). D-9 honored: nothing clipboard-sourced is ever signed; captured content is stored unsigned by default.
3. **Organization UX** — collections/lists + tags as first-class, user-facing concepts (the Atlas's comma-joined multi-category strings — 18% "Other" — get migrated into real collections/tags); favorites, archive, notes, highlights; dedupe + dead-link checking (the corpus's known quality issues become the manager's cleanup tooling).
4. **Search** — full-text over titles/URLs/notes/extracted text + semantic search over the existing embeddings, one search box, competitor-parity behavior.
5. **Metadata fetch on save** — title/description/preview image auto-fetch (Karakeep/Raindrop parity), so a bare URL becomes a real bookmark.
6. **One UI by Default (Dec 18 22:41 ruling)** — a single manager surface carrying competitor parity **and** the Borg-derived extras (nebula/cluster visualization, enrichment internals) organized into sections, not hidden behind a mode. Simple/Advanced splits only case-by-case as ruled per surface by Robert. CDP click-through testing with clear labels/hints/tooltips applies to every surface, as everywhere in the fleet.

## First build slice (proposed)

1. **This charter + fork stand-up** (this document, landed in the fork).
2. **Import slice:** Netscape HTML import → bookmarks.db schema via the existing Go API patterns, with dedupe on URL, plus HTML/JSON export — a user can move their real browser bookmarks in and out. Verifiable end-to-end against the existing 10,820-row corpus.
3. **Manager-mode Standard UI:** the CleanUtility HUD reorganized as collections/tags/search over the corpus (parity layout vs Raindrop/Karakeep), Full extras behind the switch.
4. **Capture hand-off spec** with the HyperNexus lane: one page in the fork defining the API contract the nexus-extension's G1/G2 writes against — their build, our store.

## Boundaries

- Bobbybookmarks (the Atlas) is not modified by any of this work.
- Name (**bobmarks**) and home (robertpelloni personal account) ruled Dec 16, 2026 — settled, not pending.
- Graduated autonomy applies as everywhere: checks green → commit + push; deploys/sends per the standing gates; T3 to Robert via main.
