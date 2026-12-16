# CAPTURE HAND-OFF — nexus-extension → bobmarks

For: the HyperNexus lane (owner of `apps/nexus-extension` in TormentNexus).
From: the bobmarks lane (Bobbybookmarks side chat), Dec 16, 2026 — build slice 1, per the bobmarks CHARTER.
Status: **spec for coordination — no second extension will be built on this side.** The extension captures; bobmarks stores and organizes. This document is the contract between the two.
**Update (v1.4.0, Dec 16, 2026):** the rich capture endpoint proposed below is LIVE (`POST /api/capture`, exactly the payload/semantics specified), metadata fetch on save is implemented, and highlights are first-class (see "Highlights" below — the open question is settled: dedicated `highlights` table + API, and a selection capture creates its highlight automatically).

## Principles

1. **One capture surface.** All browser capture flows through the nexus-extension (your G1 page capture, G2 selection capture, per the Edge teardown's build order). bobmarks ships no extension of its own.
2. **D-9 honored (Robert's standing ruling):** nothing clipboard-sourced is ever signed. Captures that originate from the clipboard are stored **unsigned** and flagged as such; page and selection captures carry their channel honestly too. Provenance is a label, never an attestation, for clipboard content.
3. **Dedupe is the store's job.** Re-capturing a URL never creates a duplicate; the store answers with the existing record.
4. **Local-first.** bobmarks today is a single-user local app with no API auth. Anything multi-user or hosted inherits HyperNexus tenancy — the payload reserves a `workspace` field for that day; do not build auth into the extension against this API.

## Live today (bobmarks v1.3.0)

### Quick capture — `POST /api/bookmarks`
The existing URL-queue endpoint. Body (JSON):
```json
{ "content": "any text — URLs are extracted", "url": "https://example.com/page" }
```
Response: `{ "status": "ok", "matched": n, "inserted": n }`. Extracted URLs are deduped by the store's UNIQUE url constraint. Use this for G1's simplest form (capture current page URL) until the rich capture endpoint lands.

### Bulk import — `POST /api/import/netscape`
Multipart file field `file` (or raw HTML body) in Netscape bookmark format. Folders → category/tags per the charter mapping. Response: `{ status, source, total, imported, duplicates, session_id }`.

### Read-back for verification
- `GET /api/bookmarks?q=&category=&page=&per_page=` → `{ bookmarks, total, page, pages }`
- `GET /api/export/netscape`, `GET /api/export/json` — full-corpus exports.

## Rich capture (LIVE in v1.4.0)

`POST /api/capture` — one endpoint for G1/G2 with the metadata a manager needs:

```json
{
  "url": "https://example.com/article",       // required
  "title": "Page title",                       // G1: document.title; G2: page title
  "selection": "highlighted text, if any",     // G2 only
  "description": "meta description or excerpt",
  "collection": "Reading",                     // optional; becomes category
  "tags": ["from-extension"],                  // optional
  "channel": "page | selection | clipboard",   // required — provenance label
  "captured_at": "2026-12-16T16:00:00Z",       // ISO 8601
  "workspace": null,                           // reserved for HyperNexus tenancy
  "cover": "https://example.com/og.png"        // optional, v1.7.0: cover/og image URL; stored on create, fills-if-empty on merge
}
```

Semantics:
- New URL → stored with `research_level='heuristic'` (the enrichment queue picks it up like any import); response `201 { status: "created", id }`.
- Existing URL → **merge-on-recapture** (slice 3a, v1.5.0): empty fields are filled from the new capture, tags are unioned, a real collection replaces the default "Captured", and a selection becomes a highlight — curated (non-empty) fields are NEVER overwritten. Response `200 { status: "merged", id, merged_fields: [...] }`, or `200 { status: "exists", id }` when the recapture brought nothing new.
- `channel: "clipboard"` → stored with **no signature fields, ever** (D-9), and the record is marked so any future signing feature skips it by construction, not by policy check.
- Invalid/missing URL → `400 { error }`. Non-http(s) schemes are rejected except `about:`/`file:` which are refused with a distinct error so the extension can message the user.

## What we need from the extension side

- G1 (page capture): URL + title at minimum; meta description when present.
- G2 (selection capture): URL + title + selection text (lands in `long_description` until a dedicated highlights model exists — flag if you want highlights as first-class data sooner; Karakeep parity says highlights matter).
- A user-visible capture confirmation that distinguishes *created* vs *already saved* (the two responses above exist for exactly this).
- No clipboard reads without an explicit user gesture in the extension UI — the channel label is only honest if the gesture model is.

## Highlights (LIVE in v1.4.0)

`GET/POST /api/bookmarks/:id/highlights`, `DELETE /api/highlights/:id`. A `channel: "selection"` capture auto-creates its highlight from the selection text; the selection also lands in `long_description` for search. Settled over text-in-description only, for Karakeep parity.

## Open questions

- Should captures from the extension skip the research queue (user-saved = already valued) or enter enrichment like imports? Current behavior: they enter the queue (`research_level='heuristic'`); the manager UI shows them immediately either way. Flag if the extension side wants a `skip_research` field.
