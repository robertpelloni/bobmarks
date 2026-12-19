# report.md — bobmarks builder loop

## [2026-12-19] PROMPT ADOPTION v3 transition (this cycle)

**Directive:** Dec 18 2026 BUILDER PROMPT ADOPTION v3 (owner side-chat). `caught-up.done` reset; this cycle runs transition catch-up (1 get caught up, 2 sync merge, 3 builder loop). `prompt-cycle.txt` is to become the canonical builder prompt v3 (One UI by Default — Robert's Dec 18 FINAL ruling 22:41).

### 1. GET CAUGHT UP — done (verified)

- Project: **bobmarks** (bookmarks manager, fork of bobbybookmarks). Version **v1.7.0** (`VERSION.md`).
- Read: `VERSION.md`, `TODO.md`, `ROADMAP.md`, `MEMORY.md`, `HANDOFF.md`, `CHANGELOG.md`, `AGENTS.md`, `BUILDER-PROMPT.md`, `prompts.txt`.
- No prior `report.md` or `prompt-cycle.txt` existed in the repo or session memory — this is the first report entry. `caught-up.done` was not present (matches the owner note that it had been reset).
- Work state at catch-up: last shipped slice is **v1.7.0** cover-image storage (commit `3b9cc387`). Open TODO: drain queued links, `borg_skills.py` telemetry into `borg.db:skill_executions`, optional native Go worker port.
- Git at start: `main` clean, **behind origin/main by 1 commit** (prompt-provenance docs).

### 2. SYNC MERGE — done (verified)

- `git pull --ff-only` → fast-forward `333aacb5..0550e230` (3 commits: v3 section appended to `BUILDER-PROMPT.md`, then a dedup pass). **No conflicts. Nothing uncommitted left behind.**
- Branch check: `origin/jules-5781053154188114867-382e86c1` is already an ancestor of `main` (not stranded). Dependabot branches (`npm_and_yarn-*`) are third-party dep bumps — left untouched, not our feature work.
- 0 submodules (`.gitmodules` removed at fork-absorption; see `SUBMODULE_INVENTORY.md`). Nothing to `submodule update`.
- Working tree clean after pull.

### 3. BUILDER LOOP / PROMPT ADOPTION — recorded

- **Expected canonical v3:** SHA-256 `33c2adec2c05d3bdb87b05061deee4af519aa06ceed6b3f7d92422ca3f9f2340` (per owner directive).
- **Written `prompt-cycle.txt`** (new file): full MASTER DIRECTIVE builder prompt with the v3 ruling (**Parity-First, One UI by Default**, Dec 18 22:41 — supersedes both Standard/Advanced doctrine and the morning always-show removal). Sourced from the owner `/loop 29m` payload plus the v3 appendix already in `BUILDER-PROMPT.md`.
- **CONFLICT / MISMATCH — recorded plainly, not forced:** reconstructed `prompt-cycle.txt` is **13,361 bytes, SHA-256 `96F3FA946EFEA8A024EFC6CF3BB831B136DCDDAF1ABD7B9E77A0F55B0BE0CD44`**. This does **not** match the expected `33c2adec…`. No byte-exact v3 source was found on disk (`BUILDER-PROMPT.md` hash `BF122209…`, `prompts.txt` hash `72D66F0D…`, neither is the v3 digest). Likely cause: the owner-side chat holds the canonical bytes (em-dash/encoding or trailing-newline differences vs. the in-chat payload). **Needed from Robert or the owning side chat:** drop the byte-exact `prompt-cycle.txt` (or its source) into the repo root so the hash can be verified, or confirm the reconstruction is acceptable.
- Prior prompt provenance still on file: v2 = 13,170 bytes, SHA-256 `eadb1ac0258f0b376a914ef4eb6907750c9671f63719e8f0fcd9b472d3c14e04` (recorded in `BUILDER-PROMPT.md` header).

### UI check against the v3 ruling (verified)

- Grepped `src/` for Simple/Advanced splits, feature-flag/tier-gate hiding, mode switches: **none found**. `App.tsx`, `CyberKineticHud.tsx`, `CleanUtilityHud.tsx` do not hide capability behind an Advanced tier. The One UI by Default ruling is satisfied as-is on the current dual-HUD surface (mode switching between the two HUDs is a theme/layout choice, not a capability gate).

### Loop schedule (verified)

- Cron job `05daec0c` registered: `*/30 * * * *` (recurring). Requested interval was **29m**; rounded to **30m** because `*/29` skews at the hour wrap (fires 0/29/58). Prompt body = the MASTER DIRECTIVE builder prompt.

### Other findings this cycle

- GitHub Dependabot reports **12 open vulnerabilities** on `main` (1 critical, 2 high, 7 moderate, 2 low): https://github.com/robertpelloni/bobmarks/security/dependabot — reported, not verified this pass. Two `npm_and_yarn` bump branches exist on origin; dep upgrades need a build/test pass before merge.

### Next

- Next cycle runs the builder loop on `prompt-cycle.txt` from step 1 of the MASTER DIRECTIVE (Tier 1: queue drain / skills telemetry / Go worker port).
- Blocker for the adoption itself: hash mismatch above — Robert or owning side chat to confirm or supply byte-exact v3.
