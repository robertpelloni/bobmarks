# bobmarks tenancy & hosting model

Status: **foundation shipped in v1.5.0 (Dec 16, 2026).** This document states what the multi-user layer is, what it is not, and how it relates to HyperNexus.

## The model

Under HyperNexus, the **instance is the tenant boundary**: the locked stack decision is a full VM per user, so a hosted bobmarks is one instance per customer and HyperNexus owns identity, provisioning, and isolation between customers. Nothing in bobmarks re-implements that.

Inside one instance, bobmarks has **workspaces**: named scopes (projects, clients, contexts) over a shared corpus.

- Every bookmark has an owning workspace (`bookmarks.workspace`, default `default`).
- The corpus keeps its one-row-per-URL invariant. When a second workspace captures/imports/syncs a URL another workspace owns, the bookmark is **linked** into that workspace (`bookmark_workspaces`) instead of duplicated.
- Manager surfaces — list/search, capture, import, sync, exports, category/tag facets, collection/tag rewrites, highlights, metadata refresh, link checks — only see bookmarks the caller's workspace owns or is linked to. A workspace's sync can never archive (or even count as missing) another workspace's bookmarks.

## Auth

Opt-in, because bobmarks is local-first:

- `BOBMARKS_REQUIRE_AUTH=1` turns on bearer keys for the whole `/api` surface.
- Keys are minted at `POST /api/admin/keys {workspace, label}` and shown **once**; only their SHA-256 hash is stored (`api_keys`). `GET /api/admin/keys` lists metadata (workspace, label, created/last-used), never key material.
- **Bootstrap rule:** the first key may be minted without a key (an empty `api_keys` table is the unclaimed state). After that, minting and listing require a valid key. Any valid key may mint for any workspace — this is an interim admin model for a single-operator instance, not a permission system.
- With auth off (default), the workspace comes from the `X-Workspace` header or falls back to `default`, and nothing is blocked. The capture payload's `workspace` field (see CAPTURE-HANDOFF.md) also resolves the workspace when auth is off; with auth on, the key decides and the payload field is ignored.

## Known limits (stated, not hidden)

- **Organization is row-level.** Category strings and tags live on the shared bookmark row, so renaming a collection on a *linked* (shared) bookmark is visible to every linked workspace. Unshared bookmarks are fully isolated. Per-workspace organization overlays are a future slice if real use demands them.
- **Atlas-legacy surfaces are not workspace-scoped**: the inherited Borg intelligence exhibits (atlas, skills, battle cards, nebula, debates, graph/timeline analytics) read the whole corpus, as they did before workspaces existed. The manager surfaces listed above are the scoped ones.
- **Existence is shared.** A workspace that captures a URL owned elsewhere learns that it exists (it gets linked, with merged enrichment). Inside one instance — one operator's workspaces — that is the intended behavior; it is not a cross-customer leak because customers never share an instance.
- Keys are per-instance bearer secrets. Rotation = mint a new key; there is no revocation endpoint yet (delete the row, or re-key the instance).

## The HyperNexus path

When bobmarks is hosted as a HyperNexus app: HyperNexus provisions the per-user instance, and its identity layer is expected to supersede local keys (the key system remains as the local/self-hosted path). Per-tenant databases are deliberately NOT built here — the instance-per-user model makes them unnecessary, and building them would fight the platform decision.
