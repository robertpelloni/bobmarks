package api

import (
	"bobbybookmarks/internal/database"
	"bytes"
	"encoding/csv"
	"io"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// ---------------------------------------------------------------------------
// Raindrop.io CSV enrichment (Dec 16 2026).
//
// Raindrop's Netscape HTML export drops the excerpt entirely (verified
// against a real export: no <DD>, no description attribute — the excerpt
// exists only in the CSV). So the import flow for a Raindrop migration
// is: (1) import the HTML on the standard Netscape path, (2) run this
// endpoint with the CSV to give the imported bookmarks their excerpts.
//
// POST /api/import/raindrop — multipart form:
//   file  — the Raindrop CSV export (required)
//   urls  — optional plain-text allowlist, one URL per line; when given,
//           only those URLs are enriched (e.g. exactly the set a preceding
//           import just created, so pre-existing rows are never touched)
//
// Semantics are merge-only, matching the rest of the manager: a bookmark's
// long description is filled from the CSV excerpt (plus the note, when
// present) ONLY when it is currently empty, and its cover image URL is
// filled from the CSV cover column under the same rule (cover storage
// added v1.7.0). Nothing is ever overwritten, and only bookmarks visible
// to the caller's workspace are touched.
// ---------------------------------------------------------------------------

func enrichFromRaindrop(c *fiber.Ctx) error {
	fh, err := c.FormFile("file")
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "a CSV file field is required"})
	}
	f, err := fh.Open()
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "cannot read uploaded file"})
	}
	defer f.Close()
	raw, err := io.ReadAll(f)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "cannot read uploaded file"})
	}

	// Optional URL allowlist.
	allow := map[string]bool{}
	hasAllow := false
	if uf, err := c.FormFile("urls"); err == nil {
		ufh, err := uf.Open()
		if err == nil {
			defer ufh.Close()
			if data, err := io.ReadAll(ufh); err == nil {
				hasAllow = true
				for _, line := range strings.Split(string(data), "\n") {
					if line = strings.TrimSpace(line); line != "" {
						allow[line] = true
					}
				}
			}
		}
	}

	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	records, err := r.ReadAll()
	if err != nil || len(records) < 2 {
		return c.Status(400).JSON(fiber.Map{"error": "CSV parse failed or empty"})
	}
	col := map[string]int{}
	for i, h := range records[0] {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	urlIdx, okURL := col["url"]
	excerptIdx, okExcerpt := col["excerpt"]
	if !okURL || !okExcerpt {
		return c.Status(400).JSON(fiber.Map{"error": "CSV must carry url and excerpt columns"})
	}
	noteIdx, hasNote := col["note"]
	coverIdx, hasCover := col["cover"]
	get := func(rec []string, idx int) string {
		if idx >= 0 && idx < len(rec) {
			return strings.TrimSpace(rec[idx])
		}
		return ""
	}

	ensureTenancyTables()
	ws := currentWorkspace(c)
	clause, cargs := visibleClause(ws)

	// Load the caller's visible library once: url -> (id, long, cover).
	type libRow struct {
		ID    int
		Long  string
		Cover string
	}
	library := map[string]libRow{}
	{
		var rows []struct {
			ID       int    `db:"id"`
			URL      string `db:"url"`
			LongDesc string `db:"long_description"`
			Cover    string `db:"cover"`
		}
		q := "SELECT id, url, COALESCE(long_description, '') AS long_description, COALESCE(cover, '') AS cover FROM bookmarks WHERE 1=1" + clause
		if !database.IsBorgSchema {
			q = "SELECT id, url, COALESCE(page_description, '') AS long_description, COALESCE(cover, '') AS cover FROM bookmarks WHERE 1=1" + clause
		}
		if err := database.DB.Select(&rows, q, cargs...); err != nil {
			return c.Status(500).JSON(fiber.Map{"error": err.Error()})
		}
		for _, row := range rows {
			library[row.URL] = libRow{ID: row.ID, Long: row.LongDesc, Cover: row.Cover}
		}
	}

	filled, coversFilled, skippedMissing, skippedFilled, skippedScope, skippedEmpty := 0, 0, 0, 0, 0, 0
	longCol := "long_description"
	if !database.IsBorgSchema {
		longCol = "page_description"
	}
	for _, rec := range records[1:] {
		u := get(rec, urlIdx)
		if u == "" {
			continue
		}
		if hasAllow && !allow[u] {
			skippedScope++
			continue
		}
		row, found := library[u]
		if !found {
			skippedMissing++
			continue
		}
		// Cover fills independently of the excerpt logic (v1.7.0).
		if hasCover && row.Cover == "" {
			if cv := get(rec, coverIdx); cv != "" {
				if _, err := database.DB.Exec("UPDATE bookmarks SET cover = ? WHERE id = ?", cv, row.ID); err == nil {
					coversFilled++
					row.Cover = cv
					library[u] = row
				}
			}
		}
		excerpt := get(rec, excerptIdx)
		note := ""
		if hasNote {
			note = get(rec, noteIdx)
		}
		if excerpt == "" && note == "" {
			skippedEmpty++
			continue
		}
		if row.Long != "" {
			skippedFilled++
			continue
		}
		value := excerpt
		if note != "" {
			if value != "" {
				value += "\n\n"
			}
			value += note
		}
		if _, err := database.DB.Exec("UPDATE bookmarks SET "+longCol+" = ? WHERE id = ?", value, row.ID); err == nil {
			filled++
			row.Long = value
			library[u] = row
		}
	}

	ensureImportSessionsTable()
	_, _ = database.DB.Exec(
		"INSERT INTO import_sessions (source_type, source_name, total_count, imported_count, duplicate_count) VALUES ('raindrop-enrich', ?, ?, ?, ?)",
		fh.Filename, len(records)-1, filled, skippedFilled,
	)

	return c.JSON(fiber.Map{
		"status":          "ok",
		"rows":            len(records) - 1,
		"filled":          filled,
		"covers_filled":   coversFilled,
		"skipped_missing": skippedMissing,
		"skipped_filled":  skippedFilled,
		"skipped_scope":   skippedScope,
		"skipped_empty":   skippedEmpty,
		"allowlist":       hasAllow,
	})
}
