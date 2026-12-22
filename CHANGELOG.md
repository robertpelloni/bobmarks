# Changelog

All notable changes to this project will be documented in this file.

## [v1.7.9] - 2026-12-22 — "more like this" on the shipped manager surface
### Fixed
- **`GET /api/bookmarks/:id/similar` (v1.7.6) had no UI on the product surface.** It was only wired into the dual-HUDs, which are source-only (see v1.3.0 known condition and v1.7.8 note) — so the endpoint was live but unreachable for a user. Every bookmark row in the Standard manager now has a **More like this** action: it shows cosine neighbors over the stored embeddings in the same list, with a banner + Clear and a per-row cosine score. A seed without an embedding reports `no embedding yet` instead of pretending.

### Verified (this pass)
- Built bundle `index-Ds5YW9Ah.js` contains `More like this`, `/similar`, and the `no embedding` message (string read-back after build).
- SPA read-back 1.7.9 (meta + title + assets `index-Ds5YW9Ah.js` / `index-CyLTtxe9.css`).

## [v1.7.8] - 2026-12-22 — smart lists (saved searches)
### Added
- **`GET/POST/DELETE /api/smart-lists`** — named saved `(query, category)` filters. A smart list stays live: clicking it re-runs the stored filter against current bookmarks rather than freezing a snapshot of ids (Karakeep smart-list parity at the saved-search level; the auto-organize rule engine is a later rung). Duplicate names are a `409`, missing name a `400`, delete-unknown a `404` — no silent success. Empty query is valid (category-only list).
- **Standard manager UI (`src/main.tsx`, the shipped entry)** — Smart lists chip row under the search box: click a chip to apply the stored query + collection, × deletes, "Save search" captures the current search text and collection into a named list. `loadBookmarks` takes explicit overrides so applying a list filters correctly despite React's async setState.

### Known condition (pre-existing, now explicit)
- **`src/App.tsx` dual-HUDs (`CleanUtilityHud` / `CyberKineticHud`) are source-only since v1.3.0** — `index.html` loads `src/main.tsx`, which does not import `App.tsx`, and the HUD deps (axios, react-query, lucide) are not in `package.json`. Smart-list UI was also written into both HUDs this cycle, but that code is **not in the built SPA** until the entry-point reconciliation is funded. The live surface is `main.tsx`.

### Verified (this pass)
- `TestSmartListCRUD` (create/list/duplicate-409/missing-name-400/delete/delete-again-404) and `TestSmartListEmptyQueryAllowed`. Full suite green.
- Live API roundtrip against the running binary: `201` create → `200` list → `409` duplicate name → `400` missing name → `404` delete-missing → `200` delete → `404` re-delete. QA row removed.
- SPA read-back `1.7.8` (meta + title + assets `index-wdHClzJ0.js` / `index-DmoLwmPl.css`). Fiber handlers 72 → 76 (the three `/smart-lists` routes registered).

## [v1.7.7] - 2026-12-21 — dependency security pass (Vite RCE + Go compress)
### Security
- **Vite bumped 5.4.x → 6.4.6 to clear a critical RCE** (`GHSA-p4f5-76q4-ffq7`, network-exposed dev-server remote code execution, affecting `>=4.0.0 <6.4.6`) plus eight other Vite advisories (path traversal, NTLMv2 disclosure, command injection, `server.fs` bypasses). `@vitejs/plugin-react` bumped 4.3.0 → 4.7.0 to stay in the matching peer range. The three open `npm_and_yarn` Dependabot branches all proposed Vite **8** (incompatible with plugin-react 4.x peers, which stop at Vite 7); this leg takes the **6.4.6** fix line instead, which clears the same advisory set without a breaking toolchain jump. `npm audit` is now **0 vulnerabilities** (was 4: 1 critical, 2 moderate, 1 low).
- **`klauspost/compress` bumped 1.18.7 → 1.20.2** (Go indirect), matching the open `dependabot/go_modules` branch.

### Verified (this pass)
- `npm audit` → 0 vulnerabilities (read back after `npm audit fix`).
- Full Go suite green (`go test -buildvcs=false ./internal/...`, 87s).
- `node build-render.js` green on Vite 6.4.6 (1m55s). New assets `index-Cb12Ywmz.js` / `index-mTxFBbUP.css`.
- The critical Vite RCE and every `<=6.4.5` Vite advisory are outside the installed range.

## [v1.7.6] - 2026-12-20 — "more like this" semantic neighbors
### Added
- **`GET /api/bookmarks/:id/similar` returns cosine neighbors over the stored embeddings.** The 10,811 stored 384-dim vectors are compared to the seed bookmark's vector (both sides L2-normalized at query time — the stored vectors are not unit-norm) and ranked by cosine similarity. This is the first half of charter item 4: it surfaces the existing embeddings as a search mode without needing a query embedder. **It never embeds query text**, so it cannot silently mix embedding spaces.
- **Both HUDs wire their dead ArrowRight buttons** to the endpoint ("More like this" on every bookmark card). Previously the buttons were visible but did nothing.

### Honest limit (not a gap in this slice)
- Query-text semantic search (`query → embed → cosine`) is still blocked: the embedding producer is unconfirmed, `GEMINI_API_KEY` is rejected (401), and no local embedder is installed. A mismatched-model query embed would make the mode meaningless, so it is not shipped.

### Verified (this pass)
- `TestSimilarRanksByCosine`, `TestSimilarWithoutEmbeddingIsHonest`, `TestSimilarRespectsLimit`, `TestSimilarDecodeRoundtrip`. Full suite green.

## [v1.7.5] - 2026-12-19 — collections sidebar groups by collection
### Fixed
- **The Collections sidebar listed raw comma-joined category strings as collection names.** `/api/analytics/categories` grouped by the whole `category` column, so "Dev, Go" and "Dev, Python" appeared as two separate entries alongside "Dev" — three rows for one collection. The category filter and the collection rename/merge endpoints already treat the **first comma segment** as the collection (the Netscape import mapping); the facet query did not. It now groups by that first segment, so the sidebar shows one "Dev" row with the rolled-up count and every name is a legal rename target (no commas).
- **`GET /api/bookmarks?category=` matches on the same collection label** the facet shows, instead of a raw `category = ? OR category LIKE '?,%'` string match. The two now always agree on which rows belong to a collection. In particular **`?category=Uncategorized` actually works**: that name is the facet's label for empty categories, not a stored value, so the old literal match returned zero rows while the sidebar claimed a count.
- **The analytics summary "Clusters" count** uses the same first-segment rule, so it reports distinct collections rather than distinct category strings.
- `index.html` title said v1.7.3 while the meta tag said v1.7.4 — both mirrors now carry the same version.

### Verified (this pass)
- `TestCollectionFacetRollsUpFirstSegment`: seeds "Dev, Go" / "Dev, Python" / "Dev" / "Other" / empty and asserts one "Dev" facet with count 3, no comma in any facet name, `?category=Dev` lists 3, `?category=Uncategorized` lists 1. Full suite green.

## [v1.7.4] - 2026-12-19 — FTS index integrity (partial-index repair)
### Fixed
- **Partial FTS indexes are no longer treated as healthy.** E2E against the live 11,447-row corpus found `bookmarks_fts` holding only 3,428 rows: an aborted row-at-a-time rebuild left a shorter index, and `EnsureFTS` skipped any non-empty index. `FTSReady` (`n > 0`) then routed all `?q=` searches through FTS-only `MATCH`, silently hiding 8,019 bookmarks from search. `EnsureFTS` now rebuilds whenever `COUNT(bookmarks_fts) != COUNT(bookmarks)`.
- **`RebuildFTS` is a single transactional `INSERT…SELECT`** instead of per-row `IndexBookmark` calls. The old path issued 4+ statements per row and aborted on the first error (which is what produced the partial index). The set-based pass finishes the full 11,447-row corpus in ~9s and is all-or-nothing. Legacy schemas fall back to the alternate title-column layout if `page_title` is absent.
- **SQLite DSN gains `busy_timeout=5000` and WAL** so concurrent request threads wait instead of failing with "database is locked" during a rebuild or import. Bare-path connect remains the fallback.

### Verified (live, this pass)
- Startup `EnsureFTS` repaired 3,428 → 11,447 index rows (read back from `bookmarks_fts`).
- `POST /api/search/reindex` returned `{"status":"ok","indexed":11447}` in 9.1s (previously stalled / blocked the server).
- Row id 4 (in the pre-repair missing set) is now first hit for `?q=PulseMCP`.
- `GET /api/bookmarks?limit=2` 200 in 0.10s; `?q=self-hosted` 200 in 0.05s.
- `TestEnsureFTSRepairsPartialIndex` locks the gap-repair behavior. Full suite green.

## [v1.7.3] - 2026-12-19 — bm25 relevance ranking
### Changed
- **FTS hits are now ordered by `bm25()` relevance** when `q` is set (lower = better). Previously FTS filtered correctly but fell back to `innovation_score DESC, id DESC`, so a body-text hit could outrank an exact title match. Query path: `bookmarks_fts JOIN bookmarks`, count and page the same way. Empty `q` keeps the prior ordering. LIKE fallback keeps its own order. `TestFTSRanksByBM25` locks the title-hit-first expectation.

## [v1.7.2] - 2026-12-19 — FTS5 full-text search
### Added
- **SQLite FTS5 search over the bookmark corpus** (`bookmarks_fts`, unicode61 + remove_diacritics). `GET /api/bookmarks?q=` now matches url, title, long description, and tags via `MATCH` instead of LIKE, so body text is findable (Karakeep/Raindrop full-text parity). Query input is tokenized and every term quoted — FTS5 operators (`OR`, `NEAR`, `title:`) cannot inject. LIKE remains the fallback when the index is empty or the query sanitizes away. Indexed at first boot (`EnsureFTS`), incrementally on capture create/merge/metadata, and bulk-rebuilt after Netscape import and sync. `POST /api/search/reindex` rebuilds on demand. Tests: body/tag/miss search, injection safety, reindex round-trip.

## [v1.7.1] - 2026-12-19 — real dedupe + honest stubs
### Added
- **`POST /api/bookmarks/deduplicate` is real.** Normalized-URL dedupe (Go port of `deduplicator.normalize_url`: lowercase scheme/host, drop default ports and tracking params, sort remaining query pairs, strip fragment and trailing slash) marks later rows whose normalized URL already appeared; the earliest id always wins so curated metadata is never discarded. Re-runnable (unmarks rows that are no longer duplicates). New `is_duplicate` column via the standard `EnsureSchema` `ALTER TABLE` pattern. The manager button previously called a stub that returned `{"status":"ok"}` without touching the database.

### Fixed
- **Silent no-ops removed (Zero-Ambiguity rule).** `POST /api/research/start`, `POST /api/research/stop`, and `POST /api/categories/refresh` were wired to UI buttons but returned fake `{"status":"ok"}`. They now return `501` with `{"status":"not_implemented","error":"…"}` so the control tells the truth. The manager `post()` helper and both HUD click handlers surface the message instead of pretending success. Buttons stay visible (never delete/narrow a feature to make a surface pass); backing work is listed in `TODO.md`.

### Docs
- `TODO.md` rewritten to manager scope — Atlas-only work (links_backlog drain, `atlas.html` regen, `borg_skills.py` telemetry) moved off this repo's list per `CHARTER.md`.
- `CHARTER.md` parity section updated to Robert's Dec 18 22:41 **One UI by Default** FINAL ruling (supersedes the Dec 9 Standard/Full doctrine and the Dec 18 morning always-show removal).

## [v1.7.0] - 2026-12-16 — cover image storage
### Added
- **Cover-image URLs are now stored and preserved end to end.** New `cover` column on bookmarks (startup migration, same pattern as `archived`/`workspace`), surfaced in the API model and the Borg projection. Preservation paths: the Netscape parser reads Raindrop's `DATA-COVER` attribute; import and sync inserts store it; Netscape export re-emits `DATA-COVER` so covers survive round trips; `POST /api/capture` accepts an optional `cover` (stored on create, fills-if-empty on merge-on-recapture, reported in `merged_fields`); the Raindrop CSV enrichment fills covers under the same fill-only rule and reports `covers_filled`. Ordered after the Dec 16 Raindrop import dropped 3,143 cover URLs for lack of a field. Backfill for those rows runs through the enrichment endpoint (allowlist-scoped); see the migration notes.

## [v1.6.2] - 2026-12-16 — atlas summary layers fix
### Fixed
- **GET /api/atlas/summary returned an empty layers list against the real atlas.db** (counts were correct). The query joined `layers`/`layer_membership` on `id`/`slug`/`layer_id` columns that do not exist in the shipped schema — layers is keyed by NAME and memberships reference the name — and the query error was swallowed, leaving the list silently `[]`. The query now joins on `layer_membership.layer = layers.name`; the response's `slug` field (no such column exists) is synthesized from the name. Verified against the real database: 14 layers, per-layer counts summing to 24,248 memberships, top layer "Agent Orchestration & Workflow" (5,344). Regression test (`TestAtlasSummaryRealSchema`) runs the endpoint against a fixture in the real schema so the silent-empty class can't return. This response change was ordered deliberately — the atlas extraction's byte-identical acceptance covered the pre-fix behavior and is superseded for this endpoint.

## [v1.6.0] - 2026-12-16 — Raindrop migration support
### Added
- **Raindrop CSV enrichment** (`POST /api/import/raindrop`): Raindrop's Netscape HTML export drops the excerpt entirely (verified against a real 4,286-entry export — no `<DD>`, no description attribute), so a Raindrop migration is two steps: import the HTML on the standard Netscape path, then run this endpoint with the CSV to fill each imported bookmark's long description from its excerpt (plus note, when present). Fill-only-if-empty merge semantics; workspace-scoped; an optional `urls` allowlist file restricts enrichment to exactly the URLs a preceding import created. Recorded in import_sessions as `raindrop-enrich`. (In the reference export, note and highlights were empty for all rows and favorite was never true; cover images have no bobmarks field and are not preserved — see the migration report.)

## [v1.5.0] - 2026-12-16 — build slice 3: recapture merge, link health, sync, workspaces
### Added
- **Merge-on-recapture (3a)**: re-capturing a known URL fills empty fields, unions tags, adopts a real collection over the default, and files selections as highlights — curated text is never overwritten. Responses distinguish `merged` (with `merged_fields`) from a plain `exists`.
- **Dead-link checker (3b)**: `link_checks` store + in-process runner (HEAD with GET fallback, redirects followed, one run at a time). Only 404/410 classify as **dead**; other codes/timeouts/DNS failures are `error` — unreachable is not proof of death. Endpoints: `POST /api/linkcheck/start`, `GET /api/linkcheck/status`, `GET /api/linkcheck/dead`, `POST /api/bookmarks/:id/linkcheck`. Manager UI: check button with live progress + dead-links view. First corpus run (20 URLs) found real rot, incl. a 404 on a deleted GitHub repo.
- **Browser-bookmark sync (3c)**: `POST /api/sync/netscape` reconciles a fresh export — adds new, revives archived, reports missing; missing rows are archived (new `archived` column) only on the explicit `on_missing=archive` choice, never deleted. `dry_run=1` previews with zero writes. Archived rows leave the list/exports/facets; `?archived=1` still reaches them. UI: preview → optional archive → apply, with counts.
- **Workspaces + bearer-key auth (3d)**: `docs/TENANCY.md` is the model — under HyperNexus the instance is the tenant boundary (full VM per user); inside an instance, workspaces own bookmarks and share the corpus by linking (`bookmark_workspaces`), never duplicating a URL. All manager surfaces are workspace-scoped; a sync can only reconcile its own workspace's rows. `BOBMARKS_REQUIRE_AUTH=1` enables API keys (SHA-256 hashes, shown once at mint, bootstrap rule for the first key) via `POST/GET /api/admin/keys`.
### Fixed
- Sync writes run in ONE transaction — the first implementation archived ~10.8k rows as individual autocommits (minutes); the same operation now takes ~1.4s on the real corpus.
- Fiber body limit raised to 64 MB: the ~5 MB full-corpus export was rejected by the 4 MB default when synced back.
- Capture/linkcheck/import timestamps are stored formatted (`2006-01-02 15:04:05`) instead of the sqlite driver's verbose time strings.

## [v1.4.0] - 2026-12-16 — build slice 2: capture, highlights, organization management
### Added
- **Rich capture** (`POST /api/capture`, per `docs/CAPTURE-HANDOFF.md`): channels `page`/`selection`/`clipboard` recorded in the new `capture_meta` table as provenance labels — no signature columns exist anywhere in the capture path (D-9 by construction). Dedupe answers `200 {status:"exists"}`; new captures `201 {status:"created"}`. `about:`/`file:` URLs are refused with the distinct `422 scheme_not_capturable`; other non-http(s) schemes get a 400.
- **Metadata fetch on save**: captures missing a title or description fetch the page server-side (8s timeout, 512 KB cap, non-fatal — explicit fields always win, failures never block the save). `POST /api/bookmarks/:id/metadata` refreshes one bookmark's empty fields and never overwrites curated text. The manager UI gained a quick-capture box ("Save a page") that uses it.
- **Highlights, first-class**: `highlights` table + `GET/POST /api/bookmarks/:id/highlights` + `DELETE /api/highlights/:id`. A selection capture creates its highlight automatically. Manager UI: every bookmark row expands to its highlights with add/delete.
- **Collections & tags management**: `POST /api/collections/{rename,merge}` rewrites only the first category segment per distinct category string; `POST /api/tags/{rename,merge}` rewrites whole tokens (case-insensitive) in the tags field and non-first category segments, deduping after rewrite — renaming `go` never touches `golang`. Manager UI: a "manage" mode in the sidebar with rename/merge controls for the selected collection or tag.
- Tests for all of the above (`slice2_test.go`), including metadata served from a local httptest page (no live network) and a PRAGMA assertion that `capture_meta` carries no signature-shaped columns.

### Known conditions
- The pre-existing `TestLiveRealDatabasesIntegration` runs `InitDB` + `EnsureSchema` against the repo's real `bookmarks.db`, so **running the test suite dirties the database file** whenever `EnsureSchema` grows (slice 2's run created the then-new empty `capture_meta`/`highlights` tables in it). The committed DB has been restored pristine — the tables are created by the server's own startup path at runtime, as designed — but expect `git status` to show `bookmarks.db` modified after any local test run. Restoring it (`git checkout -- bookmarks.db`) is safe; the test itself is the parent's and refactoring it is out of this slice's scope.

## [v1.3.0] - 2026-12-16 — bobmarks founding release (build slice 1)
This repository is **bobmarks**, the bookmarks-manager spinoff of bobbybookmarks (the Borg Intelligence Atlas), founded Dec 16, 2026 — see `CHARTER.md`. The Atlas product continues in the parent repo; this fork's history is shared up to the fork point.

### Added
- **Netscape bookmark import/export** (`backend/internal/api/netscape.go`): `POST /api/import/netscape` (multipart file or raw body; folder paths → category/tags with browser pseudo-roots stripped; dedupe on URL against DB and within file; every import accounted in `import_sessions`, whose table joins `EnsureSchema`), `GET /api/export/netscape` (full corpus back to the same format), `GET /api/export/json` (stable manager-shaped JSON). Round-trip is lossless on the URL set — proven by `netscape_test.go` (parse, import/dedupe/mapping accounting, export → re-import into a fresh DB, JSON shape), alongside the existing suite.
- **Manager-mode Standard UI** (`src/main.tsx`): collections sidebar (categories with counts), tag cloud, full-text search, paged bookmark list, in-page Netscape import with result readout, and one-click HTML/JSON export. The inherited Borg intelligence panels remain available behind the **Standard | Full** switch in the header. `GET /api/bookmarks` gained a `category` filter (first-segment/collection match).
- **Capture hand-off spec** (`docs/CAPTURE-HANDOFF.md`): the API contract for the HyperNexus lane's `apps/nexus-extension` G1/G2 capture — one extension, bobmarks as the store, D-9 honored (clipboard-sourced captures stored unsigned).

### Fixed
- **Frontend build was broken out of the box** (pre-existing in the parent): `postcss.config.cjs` requires `@tailwindcss/postcss` and `src/index.css` uses Tailwind v4 syntax, but `tailwindcss`, `@tailwindcss/postcss`, and `autoprefixer` were missing from `package.json` — added as devDependencies; `node build-render.js` now completes. Also, `src/main.tsx` never imported `index.css`, so the built page shipped without any Tailwind styles — the import is now in place and the CSS bundle is emitted and served (verified live: page, CSS asset, and API all 200 against the real corpus).
- **Build breakage inherited from the parent's Dec 5 leader-sync merge** (`2f9678e3`): the merge spliced the Nov 7 WIP generation of `backend/internal/database/db.go` and `backend/cmd/api/main.go` (ResolvedDBPath/hud) into the v1.2.0 generation (ResolveRootPath/dist), leaving `main` not compiling (undefined `DetectSchema`/`IsBorgSchema`, an out-of-scope `MustExec`, duplicate static routes). Both files are restored to their `9fc00275` (v1.2.0) state, which matches `routes.go` and the test suite. The parent repo carries the same breakage as of this writing — flagged to the Atlas lane, not fixed there (not this repo's call).

### Known conditions
- `src/App.tsx` (the dual-HUD app) is **not wired into the built page**: `index.html` loads `src/main.tsx`, and `package.json` does not declare the HUDs' dependencies (axios, react-query, lucide). Pre-existing in the parent at fork time; the manager UI therefore lives in `main.tsx`, and the HUDs remain source-only until someone funds their build reconciliation.
- The Go module is still named `bobbybookmarks` and the built binary still answers to the parent's names in places; a rename pass is deliberately deferred (cosmetic, and every rename is a chance to break a path).

## [v1.2.0] - 2026-11-12
### Added
- **Dual-HUD React 19 / TypeScript Frontend Restored (`src/`)**: Restored and reconciled both overlapping frontend implementations dropped during an earlier branch merge — `src/CyberKineticHud.tsx` (Cyber Intelligence Kinetic HUD) and `src/CleanUtilityHud.tsx` (Clean Utility Interface) — behind a live HUD mode switcher in `src/App.tsx`, plus a complete `Terminal` view displaying real-time kernel logs, Capability Atlas v8 layer metrics, and Phase 2 Skill Engine stats.
- **PR #1 Public Registry Exporter & Multi-Model Agent Directives**: Ported `scripts/generate_public_registry.py` (exports `bookmarks.db` Borg-enriched entries to `exports/public_registry.html`) and reconciled `AGENTS.md` from `origin/pr/1` (`fcdc2862`).
- **New Go Unified API Endpoints & Tests**: Added `GET /api/skills` (Phase 2 `skill_executions`), `GET /api/atlas/summary` (`atlas.db` layer telemetry), `GET /api/analytics/nebula` (3,942 semantic 2D vectors from `nebula_map`), `POST /api/bookmarks` (URL queue ingestion), `/atlas` + `/atlas.html` static routes, and automated tests in `backend/internal/api/routes_test.go`.
- **Root Build & Launch Scripts**: Added `build.bat` for full-stack Vite + pure-Go builds/tests and overhauled `start.bat` and `Dockerfile` (`golang:1.25-alpine`, `CGO_ENABLED=0`).

### Fixed
- **Go API Dual-Schema Compatibility**: Updated `backend/internal/database/db.go`, `models.go`, and `routes.go` to auto-detect and query the live Borg SQLite schema (`research_level`, `short_description`, `category`, `innovation_score`, `created_at`) while retaining backwards compatibility with legacy bookmark schemas and resolving database/static paths from either repo root or `backend/`.
- **Restored `catalog.db` & Stashed `.jules/` Memory/Sessions**: Restored the 1.08 MB `catalog.db` (`3,984` MCP entries) from commit `4f65f1d3` (previously overwritten by a 0-byte file in `1ed90f9f`) and recovered `.jules/memory/architecture.md` and `.jules/sessions/5781053154188114867.md` from `stash@{0}`.
- **Repository Tracking Hygiene (`.gitignore`)**: Un-ignored all SQLite databases, URL queues (`reddit_hn_urls.txt`, `incoming_resources_backup.txt`), and agent memory/session stores (`.pi/`, `.pi-lens/`, `.jules/`, `.tormentnexus-session.json`) while keeping `.env` secrets, raw `*.log` streams, `/node_modules/`, and compiled `.exe` binaries ignored on disk without purging binaries.

## [v1.1.0] - 2026-11-08
### Added
- Added heavyweight app priority management (`scripts/lower-priority.ps1` and `scripts/lower-priority-run.js`) and bumped `VERSION.md` to `v1.1.0`.
- Rewrote `README.md` (`7bcff343`) and merged Go module dependency updates (`fe7b47fd`, `dd7908a6`).

## [1.0.3] - Phase 2 Skill Engine Rebuild
- Created `SKILL.md` base template for extraction and task resolution strategies.
- Initialized execution win-rate tracking schemas in `borg.db`.
- Added Go database handler for skill engine initialization.

## [v1.0.1] - 2026-06-18
### Added
- Created `HANDOFF.md` to document initial recovery investigation and verified Go API build/tests.
- Created `.github/workflows/deploy-landing.yml` for Cloudflare Pages deployment (`tormentnexus.site` and `hypernexus.site`).
- Created `scripts/rebuild_prompts.py` to populate `data/prompt_library.db`.
- Re-initialized governance documents `VISION.md`, `ROADMAP.md`, `TODO.md`, `CHANGELOG.md`, and `VERSION.md`.
