package api

import (
	"bobbybookmarks/internal/database"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

// ---------------------------------------------------------------------------
// Browser-bookmark sync (bobmarks build slice 3c, Dec 16 2026).
//
// POST /api/sync/netscape reconciles a fresh browser export against the
// library — the two-way version of slice 1's one-way import:
//   - URLs in the file but not the library are ADDED (same mapping as import)
//   - URLs in both are PRESENT
//   - URLs in the file whose library row was archived are REVIVED
//   - URLs in the library but not the file are MISSING — reported, and only
//     archived (never deleted) when the caller explicitly passes
//     on_missing=archive. Archived bookmarks disappear from the manager,
//     exports, and facet counts but stay in the database and can be revived
//     by any later sync or viewed with ?archived=1.
// dry_run=1 computes the whole reconcile without writing anything, so the
// UI can preview before applying. Every applied sync is accounted in
// import_sessions with source_type='sync'.
// ---------------------------------------------------------------------------

func ensureArchivedColumn() {
	// Existing databases predate the column; fresh ones get it from
	// EnsureSchema. The error (column already exists) is expected noise.
	_, _ = database.DB.Exec("ALTER TABLE bookmarks ADD COLUMN archived INTEGER DEFAULT 0")
}

type syncRequest struct {
	dryRun    bool
	onMissing string
}

func syncBookmarks(c *fiber.Ctx) error {
	var raw []byte
	if fh, err := c.FormFile("file"); err == nil {
		f, err := fh.Open()
		if err != nil {
			return c.Status(400).JSON(fiber.Map{"error": "cannot read uploaded file"})
		}
		defer f.Close()
		buf := make([]byte, 0, fh.Size)
		tmp := make([]byte, 32*1024)
		for {
			n, rerr := f.Read(tmp)
			buf = append(buf, tmp[:n]...)
			if rerr != nil {
				break
			}
		}
		raw = buf
	} else {
		raw = c.Body()
	}
	if len(raw) == 0 {
		return c.Status(400).JSON(fiber.Map{"error": "no bookmark file content received"})
	}

	req := syncRequest{
		dryRun:    c.FormValue("dry_run") == "1" || c.Query("dry_run") == "1",
		onMissing: strings.ToLower(c.FormValue("on_missing")),
	}
	if req.onMissing != "archive" {
		req.onMissing = "keep"
	}

	entries, err := parseNetscapeBookmarks(strings.NewReader(string(raw)))
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "parse failed: " + err.Error()})
	}
	ensureArchivedColumn()
	ensureTenancyTables()

	// Slice 3d: a sync reconciles ONLY the caller's visible library —
	// it must never archive (or count as missing) another workspace's
	// bookmarks. URLs owned elsewhere are linked in when the file has
	// them, exactly like import.
	ws := currentWorkspace(c)

	type dbRow struct {
		ID       int
		Archived int
		Visible  bool
	}
	dbByURL := map[string]dbRow{}
	{
		var rows []struct {
			ID        int    `db:"id"`
			URL       string `db:"url"`
			Archived  int    `db:"archived"`
			Workspace string `db:"workspace"`
		}
		if err := database.DB.Select(&rows, "SELECT id, url, COALESCE(archived, 0) AS archived, COALESCE(workspace, 'default') AS workspace FROM bookmarks"); err != nil {
			return c.Status(500).JSON(fiber.Map{"error": err.Error()})
		}
		var linkedIDs []int
		_ = database.DB.Select(&linkedIDs, "SELECT bookmark_id FROM bookmark_workspaces WHERE workspace = ?", ws)
		linked := map[int]bool{}
		for _, bid := range linkedIDs {
			linked[bid] = true
		}
		for _, r := range rows {
			dbByURL[r.URL] = dbRow{ID: r.ID, Archived: r.Archived, Visible: r.Workspace == ws || linked[r.ID]}
		}
	}

	fileURLs := map[string]bool{}
	added, revived, present := 0, 0, 0
	seenInFile := map[string]bool{}
	now := time.Now().Format("2006-01-02 15:04:05")

	// Plan first, write second: every write runs inside ONE transaction.
	// (The first implementation executed per-row autocommits — archiving
	// ~10.8k missing bookmarks on the real corpus took minutes of fsyncs.)
	var toInsert []netscapeEntry
	var reviveIDs []int
	var linkIDs []int
	for _, e := range entries {
		if e.URL == "" || seenInFile[e.URL] {
			continue
		}
		seenInFile[e.URL] = true
		fileURLs[e.URL] = true
		row, known := dbByURL[e.URL]
		switch {
		case !known:
			added++
			toInsert = append(toInsert, e)
		case !row.Visible:
			// Owned by another workspace: link it in; it counts as
			// present for this workspace from now on.
			linkIDs = append(linkIDs, row.ID)
			if row.Archived == 1 {
				revived++
				reviveIDs = append(reviveIDs, row.ID)
			} else {
				present++
			}
		case row.Archived == 1:
			revived++
			reviveIDs = append(reviveIDs, row.ID)
		default:
			present++
		}
	}

	missing := []string{}
	missingIDs := []int{}
	for url, row := range dbByURL {
		if row.Visible && row.Archived == 0 && !fileURLs[url] {
			missing = append(missing, url)
			missingIDs = append(missingIDs, row.ID)
		}
	}
	archivedNow := 0
	if !req.dryRun {
		tx, err := database.DB.Beginx()
		if err != nil {
			return c.Status(500).JSON(fiber.Map{"error": err.Error()})
		}
		defer tx.Rollback()
		for _, e := range toInsert {
			collection, tags := orgForEntry(e)
			addDate := now
			if e.AddDate > 0 {
				addDate = time.Unix(e.AddDate, 0).Format("2006-01-02 15:04:05")
			}
			if database.IsBorgSchema {
				_, _ = tx.Exec(
					"INSERT INTO bookmarks (url, category, short_description, long_description, tags, created_at, research_level, workspace, cover) VALUES (?, ?, ?, '', ?, ?, 'heuristic', ?, ?)",
					e.URL, collection, e.Title, strings.Join(tags, ","), addDate, ws, e.Cover,
				)
			} else {
				_, _ = tx.Exec(
					"INSERT INTO bookmarks (url, title, page_title, created_at, research_status, workspace, cover) VALUES (?, ?, ?, ?, 'pending', ?, ?)",
					e.URL, e.Title, e.Title, addDate, ws, e.Cover,
				)
			}
		}
		for _, id := range linkIDs {
			_, _ = tx.Exec("INSERT OR IGNORE INTO bookmark_workspaces (bookmark_id, workspace) VALUES (?, ?)", id, ws)
		}
		for _, id := range reviveIDs {
			_, _ = tx.Exec("UPDATE bookmarks SET archived = 0 WHERE id = ?", id)
		}
		if req.onMissing == "archive" {
			for _, id := range missingIDs {
				if _, err := tx.Exec("UPDATE bookmarks SET archived = 1 WHERE id = ?", id); err == nil {
					archivedNow++
				}
			}
		}
		_, _ = tx.Exec(
			"INSERT INTO import_sessions (source_type, source_name, total_count, imported_count, duplicate_count) VALUES ('sync', ?, ?, ?, ?)",
			fmt.Sprintf("netscape sync (on_missing=%s)", req.onMissing), len(entries), added+revived, present,
		)
		if err := tx.Commit(); err != nil {
			return c.Status(500).JSON(fiber.Map{"error": "sync commit failed: " + err.Error()})
		}
		// Bulk write: rebuild FTS once so search sees the new/revived rows.
		_ = database.RebuildFTS(database.DB, database.IsBorgSchema)
	}

	sample := missing
	if len(sample) > 10 {
		sample = sample[:10]
	}
	return c.JSON(fiber.Map{
		"status":           "ok",
		"dry_run":          req.dryRun,
		"on_missing":       req.onMissing,
		"file_count":       len(entries),
		"added":            added,
		"revived":          revived,
		"present":          present,
		"missing":          len(missing),
		"missing_archived": archivedNow,
		"missing_sample":   sample,
	})
}
