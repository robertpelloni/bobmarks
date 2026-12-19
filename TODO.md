# Immediate Short-Term Tasks & Bug Fixes (v1.7.0)

Scope is **bobmarks** (bookmarks manager) per `CHARTER.md`. Atlas-only assets (`atlas.db`, `catalog.db`, `tormentnexus.db`, `borg.db`, links_backlog, `atlas.html`, harness curation) stay in the bobbybookmarks lane and are **not** on this list.

## Done (manager line)

- [x] Netscape import/export + JSON round-trip (v1.3.0)
- [x] Rich capture endpoint, metadata fetch, highlights, collections/tags management (v1.4.0)
- [x] Merge-on-recapture, dead-link checker, browser-bookmark sync, workspaces + bearer-key auth (v1.5.0)
- [x] Raindrop CSV enrichment (v1.6.0); atlas summary layers join fix (v1.6.2)
- [x] Cover-image storage across preservation paths (v1.7.0)
- [x] **URL dedupe** (`POST /api/bookmarks/deduplicate`) — normalized-URL marking, earliest row wins, re-runnable. Replaces the prior silent no-op stub (v1.7.1).
- [x] **Honest stubs** — `research/start`, `research/stop`, `categories/refresh` now return `501 not_implemented` with a message instead of fake `{"status":"ok"}` (Zero-Ambiguity rule).
- [x] **FTS5 full-text search** (v1.7.2) — `GET /api/bookmarks?q=` matches url/title/body/tags via FTS5 MATCH (injection-safe, LIKE fallback). Incremental + `POST /api/search/reindex`.

## Next Up (manager scope)

- [ ] **Semantic search** — surface the existing embeddings/nebula clusters as a search mode behind the same box (charter item 4); embeddings already live in `bookmarks.db`.
- [ ] **Search ranking** — order FTS hits by `bm25()` relevance when `q` is set (currently filter-only, still ordered by innovation_score/id).
- [ ] **Smart lists / rule engine** (Karakeep parity) — auto-organize by tag/collection rules; charter item 3 tail.
- [ ] **Implement or retire research worker controls** — `research/start|stop` are wired in the dual-HUDs but have no backing worker in this build (currently honest 501). Either port the enrichment worker (`backend/internal/worker`) into a real lifecycle or drop the controls from the manager face and leave the Borg HUDs as the only caller.
- [ ] **Implement `categories/refresh`** — rebuild category counts from tags/collections, or retire the control the same way.
- [ ] **Dependabot**: 12 open advisories on `main` (1 critical, 2 high) — merge the two `npm_and_yarn` bump branches behind a green build.
- [ ] **prompt-cycle.txt hash** — reconstructed file does not match the owner-stated v3 digest (`33c2adec…`); awaiting byte-exact source (see `report.md`).
