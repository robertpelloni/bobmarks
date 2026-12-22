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

- [x] **Semantic search (stored-vector "more like this")** (v1.7.6, UI on shipped surface v1.7.9) — `GET /api/bookmarks/:id/similar` cosine over the existing embeddings; every manager row has **More like this** (banner + Clear + cosine score). Query-text semantic (`query → embed → cosine`) remains blocked on a working embedder (GEMINI_API_KEY 401, no local model, producer unconfirmed). Nebula-cluster browse is also parked: live `clusters.tags` JSON is malformed (double-quoted / nested fragments), so tag-based membership would ship wrong results.
- [x] **Search ranking** (v1.7.3) — FTS hits ordered by `bm25()` relevance when `q` is set.
- [x] **Dependency security pass** (v1.7.7) — Vite 5→6.4.6 clears the critical dev-server RCE + 8 other advisories; `klauspost/compress` 1.20.2. `npm audit` = 0. The three `npm_and_yarn` Dependabot branches (all Vite 8) are superseded by this in-range fix; close them once merged upstream. Remaining open: `dependabot/go_modules` (compress — already applied here).
- [x] **Smart lists (saved searches)** (v1.7.8) — `GET/POST/DELETE /api/smart-lists`; Standard manager UI (`src/main.tsx`, the shipped entry) saves/applies/deletes named `(query, category)` filters that re-run live. HUD source got the same UI but is not in the built page (see CHANGELOG v1.3.0 known condition). Rule-engine tail (auto-organize on write) is the remaining Karakeep parity piece.
- [ ] **Rule engine (smart-list tail)** — auto-organize bookmarks into collections/lists on create/update by tag/collection rules; charter item 3 remainder.
- [ ] **Implement or retire research worker controls** — `research/start|stop` are wired in the dual-HUDs but have no backing worker in this build (currently honest 501). Either port the enrichment worker (`backend/internal/worker`) into a real lifecycle or drop the controls from the manager face and leave the Borg HUDs as the only caller.
- [ ] **Implement `categories/refresh`** — rebuild category counts from tags/collections, or retire the control the same way. Note: category counts are already computed live by `/api/analytics/categories`; a real refresh target would be `clusters.bookmark_count` (currently stale vs tag matches).
- [ ] **prompt-cycle.txt hash** — reconstructed file does not match the owner-stated v3 digest (`33c2adec…`); awaiting byte-exact source (see `report.md`).
