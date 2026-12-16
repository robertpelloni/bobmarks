package api

import (
	"bobbybookmarks/internal/database"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

// ---------------------------------------------------------------------------
// Hosted / multi-user foundation (bobmarks build slice 3d, Dec 16 2026).
//
// Tenancy model — read docs/TENANCY.md for the full statement. In short:
// under HyperNexus the INSTANCE is the tenant boundary (full VM per user,
// the locked stack decision), so this layer is about workspaces INSIDE one
// instance: named scopes with bearer-key access, over a shared corpus.
//
//   - Every bookmark has an owning workspace (bookmarks.workspace,
//     default 'default'); a bookmark another workspace captured too is
//     LINKED via bookmark_workspaces instead of duplicated (the corpus
//     keeps its one-row-per-URL invariant).
//   - Read/write surfaces for the manager (list, capture, import, sync,
//     exports, facets, organization rewrites, highlights, link checks)
//     only see bookmarks the caller's workspace owns or is linked to.
//   - Auth is opt-in: BOBMARKS_REQUIRE_AUTH=1 turns on bearer keys
//     (api_keys, stored as SHA-256 hashes — the raw key is shown once at
//     mint). With auth off (the local-first default), the workspace comes
//     from the X-Workspace header or 'default', and nothing is blocked.
//   - Bootstrap: the FIRST key may be minted without a key (an empty
//     api_keys table is the not-yet-claimed state). After that, minting
//     and listing keys require a valid key.
// ---------------------------------------------------------------------------

func authRequired() bool {
	return os.Getenv("BOBMARKS_REQUIRE_AUTH") == "1"
}

func ensureTenancyTables() {
	_, _ = database.DB.Exec(`CREATE TABLE IF NOT EXISTS api_keys (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		workspace TEXT NOT NULL,
		key_hash TEXT NOT NULL UNIQUE,
		label TEXT,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		last_used_at DATETIME
	)`)
	_, _ = database.DB.Exec(`CREATE TABLE IF NOT EXISTS bookmark_workspaces (
		bookmark_id INTEGER NOT NULL,
		workspace TEXT NOT NULL,
		PRIMARY KEY (bookmark_id, workspace)
	)`)
	_, _ = database.DB.Exec("ALTER TABLE bookmarks ADD COLUMN workspace TEXT DEFAULT 'default'")
}

func hashKey(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// workspaceForKey resolves a raw bearer key to its workspace ("" if none).
func workspaceForKey(raw string) string {
	if raw == "" {
		return ""
	}
	var ws string
	if err := database.DB.Get(&ws, "SELECT workspace FROM api_keys WHERE key_hash = ?", hashKey(raw)); err != nil {
		return ""
	}
	_, _ = database.DB.Exec("UPDATE api_keys SET last_used_at = ? WHERE key_hash = ?",
		time.Now().Format("2006-01-02 15:04:05"), hashKey(raw))
	return ws
}

func bearerKey(c *fiber.Ctx) string {
	h := c.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(h[len("Bearer "):])
	}
	return ""
}

// currentWorkspace: the key's workspace when auth is on; otherwise the
// X-Workspace header, or 'default'.
func currentWorkspace(c *fiber.Ctx) string {
	if v := c.Locals("workspace"); v != nil {
		if s, ok := v.(string); ok && s != "" {
			return s
		}
	}
	if h := strings.TrimSpace(c.Get("X-Workspace")); h != "" {
		return h
	}
	return "default"
}

// effectiveCaptureWorkspace resolves the workspace a capture belongs to:
// the key's workspace when auth is on; otherwise the payload's workspace
// field, then the header/default via currentWorkspace.
func effectiveCaptureWorkspace(c *fiber.Ctx, payloadWorkspace string) string {
	if authRequired() {
		return currentWorkspace(c)
	}
	if s := strings.TrimSpace(payloadWorkspace); s != "" {
		return s
	}
	return currentWorkspace(c)
}

// visibleClause is the SQL fragment + args restricting a bookmarks query
// (alias-free, table bookmarks) to a workspace's own + linked rows.
func visibleClause(ws string) (string, []interface{}) {
	return " AND (COALESCE(workspace, 'default') = ? OR id IN (SELECT bookmark_id FROM bookmark_workspaces WHERE workspace = ?))", []interface{}{ws, ws}
}

func bookmarkVisible(ws string, id int) bool {
	var n int
	if err := database.DB.Get(&n, `SELECT COUNT(*) FROM bookmarks
		WHERE id = ? AND (COALESCE(workspace, 'default') = ? OR id IN (SELECT bookmark_id FROM bookmark_workspaces WHERE workspace = ?))`,
		id, ws, ws); err != nil {
		return false
	}
	return n > 0
}

func linkBookmarkToWorkspace(id int, ws string) {
	_, _ = database.DB.Exec("INSERT OR IGNORE INTO bookmark_workspaces (bookmark_id, workspace) VALUES (?, ?)", id, ws)
}

// authMiddleware guards /api when BOBMARKS_REQUIRE_AUTH=1. The key-admin
// path passes through and enforces its own bootstrap rule.
func authMiddleware(c *fiber.Ctx) error {
	if !authRequired() {
		return c.Next()
	}
	ensureTenancyTables()
	if c.Path() == "/api/admin/keys" {
		return c.Next()
	}
	ws := workspaceForKey(bearerKey(c))
	if ws == "" {
		return c.Status(401).JSON(fiber.Map{"error": "a valid API key is required"})
	}
	c.Locals("workspace", ws)
	return c.Next()
}

// POST /api/admin/keys { workspace, label } — mints a key, shown ONCE.
func mintAPIKey(c *fiber.Ctx) error {
	ensureTenancyTables()
	var body struct {
		Workspace string `json:"workspace"`
		Label     string `json:"label"`
	}
	if err := c.BodyParser(&body); err != nil || strings.TrimSpace(body.Workspace) == "" {
		return c.Status(400).JSON(fiber.Map{"error": "workspace is required"})
	}
	if authRequired() {
		var keyCount int
		_ = database.DB.Get(&keyCount, "SELECT COUNT(*) FROM api_keys")
		if keyCount > 0 && workspaceForKey(bearerKey(c)) == "" {
			return c.Status(401).JSON(fiber.Map{"error": "minting keys requires a valid API key"})
		}
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "key generation failed"})
	}
	raw := "bmk_" + hex.EncodeToString(buf)
	if _, err := database.DB.Exec(
		"INSERT INTO api_keys (workspace, key_hash, label) VALUES (?, ?, ?)",
		strings.TrimSpace(body.Workspace), hashKey(raw), body.Label,
	); err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	return c.Status(201).JSON(fiber.Map{
		"workspace": strings.TrimSpace(body.Workspace),
		"key":       raw,
		"note":      "This key is shown once. Store it now; only its hash is kept.",
	})
}

// GET /api/admin/keys — metadata only, never hashes or keys.
func listAPIKeys(c *fiber.Ctx) error {
	ensureTenancyTables()
	if authRequired() && workspaceForKey(bearerKey(c)) == "" {
		return c.Status(401).JSON(fiber.Map{"error": "a valid API key is required"})
	}
	type keyRow struct {
		ID         int    `db:"id" json:"id"`
		Workspace  string `db:"workspace" json:"workspace"`
		Label      string `db:"label" json:"label"`
		CreatedAt  string `db:"created_at" json:"created_at"`
		LastUsedAt string `db:"last_used_at" json:"last_used_at,omitempty"`
	}
	var rows []keyRow
	err := database.DB.Select(&rows, "SELECT id, workspace, COALESCE(label,'') AS label, COALESCE(CAST(created_at AS TEXT),'') AS created_at, COALESCE(CAST(last_used_at AS TEXT),'') AS last_used_at FROM api_keys ORDER BY id ASC")
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	if rows == nil {
		rows = []keyRow{}
	}
	return c.JSON(fiber.Map{"keys": rows})
}
