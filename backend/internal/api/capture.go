package api

import (
	"bobbybookmarks/internal/database"
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

// ---------------------------------------------------------------------------
// Rich capture + highlights (bobmarks build slice 2, Dec 16 2026).
// Implements docs/CAPTURE-HANDOFF.md: the nexus-extension (G1 page capture,
// G2 selection capture) writes here; bobmarks stores and organizes.
//
// D-9 (Robert's standing ruling): clipboard-sourced content is never signed.
// The capture channel is recorded in capture_meta as a plain provenance
// label; no signature fields exist anywhere in this path, by construction.
// ---------------------------------------------------------------------------

func ensureCaptureTables() {
	_, _ = database.DB.Exec(`CREATE TABLE IF NOT EXISTS capture_meta (
		bookmark_id INTEGER PRIMARY KEY,
		channel TEXT,
		captured_at DATETIME,
		workspace TEXT
	)`)
	_, _ = database.DB.Exec(`CREATE TABLE IF NOT EXISTS highlights (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		bookmark_id INTEGER NOT NULL,
		text TEXT NOT NULL,
		note TEXT,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	)`)
}

type capturePayload struct {
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Selection   string   `json:"selection"`
	Description string   `json:"description"`
	Collection  string   `json:"collection"`
	Tags        []string `json:"tags"`
	Channel     string   `json:"channel"`
	CapturedAt  string   `json:"captured_at"`
	Workspace   string   `json:"workspace"`
	Cover       string   `json:"cover"`
}

// POST /api/capture
func createCapture(c *fiber.Ctx) error {
	var body capturePayload
	if err := c.BodyParser(&body); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "invalid JSON body"})
	}
	rawURL := strings.TrimSpace(body.URL)
	if rawURL == "" {
		return c.Status(400).JSON(fiber.Map{"error": "url is required"})
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "url is not a valid absolute URL"})
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if u.Host == "" {
			return c.Status(400).JSON(fiber.Map{"error": "url is not a valid absolute URL"})
		}
	case "about", "file":
		// Distinct refusal so the extension can message the user (per spec).
		return c.Status(422).JSON(fiber.Map{"error": "scheme_not_capturable", "scheme": u.Scheme})
	default:
		return c.Status(400).JSON(fiber.Map{"error": "unsupported scheme: " + u.Scheme})
	}

	channel := strings.ToLower(strings.TrimSpace(body.Channel))
	switch channel {
	case "page", "selection", "clipboard":
	case "":
		channel = "page"
	default:
		return c.Status(400).JSON(fiber.Map{"error": "channel must be page, selection, or clipboard"})
	}

	ensureCaptureTables()
	ensureTenancyTables()

	// Workspace (slice 3d): see effectiveCaptureWorkspace.
	ws := effectiveCaptureWorkspace(c, body.Workspace)

	capturedAt := time.Now()
	if body.CapturedAt != "" {
		if t, err := time.Parse(time.RFC3339, body.CapturedAt); err == nil {
			capturedAt = t
		}
	}

	// Dedupe + merge-on-recapture (slice 3): re-capturing a known URL merges
	// what the new capture brings — empty fields are filled, tags are unioned,
	// a selection becomes a highlight — and NEVER overwrites curated text.
	// If the recapture brings nothing new, it is a plain "exists".
	var existingID int
	if err := database.DB.Get(&existingID, "SELECT id FROM bookmarks WHERE url = ?", rawURL); err == nil && existingID > 0 {
		// Another workspace's bookmark: link it into this workspace
		// (shared corpus, one row per URL), then merge as usual.
		if !bookmarkVisible(ws, existingID) {
			linkBookmarkToWorkspace(existingID, ws)
		}
		return mergeRecapture(c, existingID, body, channel, capturedAt)
	}

	title := strings.TrimSpace(body.Title)
	description := strings.TrimSpace(body.Description)

	// Metadata fetch on save: fill what the capture didn't bring. Non-fatal —
	// a failed fetch never blocks the save.
	metaFetched := false
	if title == "" || description == "" {
		if meta, err := fetchPageMetadata(c.Context(), rawURL); err == nil {
			if title == "" && meta.Title != "" {
				title = meta.Title
			}
			if description == "" && meta.Description != "" {
				description = meta.Description
			}
			metaFetched = meta.Title != "" || meta.Description != ""
		}
	}

	collection := strings.TrimSpace(body.Collection)
	if collection == "" {
		collection = "Captured"
	}
	longDesc := strings.TrimSpace(body.Selection)
	if longDesc == "" {
		longDesc = description
	}

	var bookmarkID int64
	if database.IsBorgSchema {
		res, err := database.DB.Exec(
			"INSERT INTO bookmarks (url, category, short_description, long_description, tags, created_at, research_level, workspace, cover) VALUES (?, ?, ?, ?, ?, ?, 'heuristic', ?, ?)",
			rawURL, collection, title, longDesc, strings.Join(cleanTagList(body.Tags), ","), capturedAt.Format("2006-01-02 15:04:05"), ws, strings.TrimSpace(body.Cover),
		)
		if err != nil {
			return c.Status(500).JSON(fiber.Map{"error": err.Error()})
		}
		bookmarkID, _ = res.LastInsertId()
	} else {
		res, err := database.DB.Exec(
			"INSERT INTO bookmarks (url, title, page_title, page_description, research_status, workspace, cover) VALUES (?, ?, ?, ?, 'pending', ?, ?)",
			rawURL, title, title, description, ws, strings.TrimSpace(body.Cover),
		)
		if err != nil {
			return c.Status(500).JSON(fiber.Map{"error": err.Error()})
		}
		bookmarkID, _ = res.LastInsertId()
	}

	// Keep full-text search in step with the just-created row.
	if bookmarkID > 0 {
		_ = database.IndexBookmark(database.DB, bookmarkID, database.IsBorgSchema)
	}

	_, _ = database.DB.Exec(
		"INSERT OR REPLACE INTO capture_meta (bookmark_id, channel, captured_at, workspace) VALUES (?, ?, ?, ?)",
		bookmarkID, channel, capturedAt.Format("2006-01-02 15:04:05"), ws,
	)

	// A selection capture is also a highlight — first-class as of slice 2.
	var highlightID int64
	if channel == "selection" && strings.TrimSpace(body.Selection) != "" {
		if res, err := database.DB.Exec(
			"INSERT INTO highlights (bookmark_id, text) VALUES (?, ?)", bookmarkID, strings.TrimSpace(body.Selection),
		); err == nil {
			highlightID, _ = res.LastInsertId()
		}
	}

	return c.Status(201).JSON(fiber.Map{
		"status":         "created",
		"id":             bookmarkID,
		"channel":        channel,
		"metadata_fetch": metaFetched,
		"highlight_id":   highlightID,
	})
}

// mergeRecapture applies slice-3 merge semantics to an existing bookmark:
// fill empty fields only, union tags, adopt a real collection over the
// default "Captured", turn a selection into a highlight. Curated (non-empty)
// fields are never overwritten.
func mergeRecapture(c *fiber.Ctx, id int, body capturePayload, channel string, capturedAt time.Time) error {
	merged := []string{}

	if database.IsBorgSchema {
		var cur struct {
			Category        string `db:"category"`
			ShortDescription string `db:"short_description"`
			LongDescription string `db:"long_description"`
			Tags            string `db:"tags"`
			Cover           string `db:"cover"`
		}
		if err := database.DB.Get(&cur, "SELECT COALESCE(category,'') AS category, COALESCE(short_description,'') AS short_description, COALESCE(long_description,'') AS long_description, COALESCE(tags,'') AS tags, COALESCE(cover,'') AS cover FROM bookmarks WHERE id = ?", id); err != nil {
			return c.Status(500).JSON(fiber.Map{"error": err.Error()})
		}
		if cur.Cover == "" && strings.TrimSpace(body.Cover) != "" {
			if _, err := database.DB.Exec("UPDATE bookmarks SET cover = ? WHERE id = ?", strings.TrimSpace(body.Cover), id); err == nil {
				merged = append(merged, "cover")
			}
		}

		if cur.ShortDescription == "" && strings.TrimSpace(body.Title) != "" {
			if _, err := database.DB.Exec("UPDATE bookmarks SET short_description = ? WHERE id = ?", strings.TrimSpace(body.Title), id); err == nil {
				merged = append(merged, "title")
			}
		}
		newLong := strings.TrimSpace(body.Selection)
		if newLong == "" {
			newLong = strings.TrimSpace(body.Description)
		}
		if cur.LongDescription == "" && newLong != "" {
			if _, err := database.DB.Exec("UPDATE bookmarks SET long_description = ? WHERE id = ?", newLong, id); err == nil {
				merged = append(merged, "description")
			}
		}
		if len(body.Tags) > 0 {
			existing := splitCSV(cur.Tags)
			union := cleanTagList(append(existing, body.Tags...))
			if len(union) > len(existing) {
				if _, err := database.DB.Exec("UPDATE bookmarks SET tags = ? WHERE id = ?", strings.Join(union, ","), id); err == nil {
					merged = append(merged, "tags")
				}
			}
		}
		if col := strings.TrimSpace(body.Collection); col != "" && col != "Captured" &&
			(cur.Category == "" || cur.Category == "Captured") {
			if _, err := database.DB.Exec("UPDATE bookmarks SET category = ? WHERE id = ?", col, id); err == nil {
				merged = append(merged, "collection")
			}
		}
	} else {
		var cur struct {
			Title       string `db:"title"`
			Description string `db:"page_description"`
		}
		if err := database.DB.Get(&cur, "SELECT COALESCE(title,'') AS title, COALESCE(page_description,'') AS page_description FROM bookmarks WHERE id = ?", id); err == nil {
			if strings.TrimSpace(body.Cover) != "" {
				if res, err := database.DB.Exec("UPDATE bookmarks SET cover = ? WHERE id = ? AND COALESCE(cover, '') = ''", strings.TrimSpace(body.Cover), id); err == nil {
					if n, _ := res.RowsAffected(); n > 0 {
						merged = append(merged, "cover")
					}
				}
			}
			if cur.Title == "" && strings.TrimSpace(body.Title) != "" {
				if _, err := database.DB.Exec("UPDATE bookmarks SET title = ?, page_title = ? WHERE id = ?", strings.TrimSpace(body.Title), strings.TrimSpace(body.Title), id); err == nil {
					merged = append(merged, "title")
				}
			}
			if cur.Description == "" && strings.TrimSpace(body.Description) != "" {
				if _, err := database.DB.Exec("UPDATE bookmarks SET page_description = ? WHERE id = ?", strings.TrimSpace(body.Description), id); err == nil {
					merged = append(merged, "description")
				}
			}
		}
	}

	// A selection is new content even when every field was already filled.
	var highlightID int64
	if channel == "selection" && strings.TrimSpace(body.Selection) != "" {
		if res, err := database.DB.Exec("INSERT INTO highlights (bookmark_id, text) VALUES (?, ?)", id, strings.TrimSpace(body.Selection)); err == nil {
			highlightID, _ = res.LastInsertId()
			merged = append(merged, "highlight")
		}
	}

	// Provenance follows the latest capture.
	_, _ = database.DB.Exec(
		"INSERT OR REPLACE INTO capture_meta (bookmark_id, channel, captured_at, workspace) VALUES (?, ?, ?, ?)",
		id, channel, capturedAt.Format("2006-01-02 15:04:05"), effectiveCaptureWorkspace(c, body.Workspace),
	)

	status := "exists"
	if len(merged) > 0 {
		status = "merged"
		_ = database.IndexBookmark(database.DB, int64(id), database.IsBorgSchema)
	}
	return c.JSON(fiber.Map{
		"status":        status,
		"id":            id,
		"merged_fields": merged,
		"highlight_id":  highlightID,
	})
}

func cleanTagList(tags []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t != "" && !seen[strings.ToLower(t)] {
			seen[strings.ToLower(t)] = true
			out = append(out, t)
		}
	}
	return out
}

// --- page metadata fetch ----------------------------------------------------

type pageMetadata struct {
	Title       string
	Description string
}

var (
	metaTitleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title\s*>`)
	metaTagRe   = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	metaAttrRe  = regexp.MustCompile(`(?is)([a-zA-Z_:-]+)\s*=\s*"([^"]*)"|([a-zA-Z_:-]+)\s*=\s*'([^']*)'`)
)

func fetchPageMetadata(ctx context.Context, pageURL string) (pageMetadata, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, pageURL, nil)
	if err != nil {
		return pageMetadata{}, err
	}
	req.Header.Set("User-Agent", "bobmarks/1.4 (+metadata fetch on save)")
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return pageMetadata{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return pageMetadata{}, fmt.Errorf("fetch status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return pageMetadata{}, err
	}
	return parsePageMetadata(string(raw)), nil
}

func parsePageMetadata(doc string) pageMetadata {
	var out pageMetadata
	if m := metaTitleRe.FindStringSubmatch(doc); m != nil {
		out.Title = strings.TrimSpace(html.UnescapeString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(m[1], "")))
	}
	for _, tag := range metaTagRe.FindAllString(doc, -1) {
		attrs := map[string]string{}
		for _, am := range metaAttrRe.FindAllStringSubmatch(tag, -1) {
			if am[1] != "" {
				attrs[strings.ToLower(am[1])] = html.UnescapeString(am[2])
			} else if am[3] != "" {
				attrs[strings.ToLower(am[3])] = html.UnescapeString(am[4])
			}
		}
		name := strings.ToLower(attrs["name"])
		prop := strings.ToLower(attrs["property"])
		if (name == "description" || prop == "og:description") && attrs["content"] != "" {
			out.Description = strings.TrimSpace(attrs["content"])
			if name == "description" {
				break // the canonical description wins; og is the fallback
			}
		}
	}
	return out
}

// POST /api/bookmarks/:id/metadata — (re)fetch metadata for one bookmark and
// fill empty title/description fields. Never overwrites curated text.
func refreshBookmarkMetadata(c *fiber.Ctx) error {
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "invalid id"})
	}
	ensureTenancyTables()
	if !bookmarkVisible(currentWorkspace(c), id) {
		return c.Status(404).JSON(fiber.Map{"error": "bookmark not found"})
	}
	var bm struct {
		URL             string `db:"url"`
		ShortDescription string `db:"short_description"`
		LongDescription string `db:"long_description"`
	}
	if database.IsBorgSchema {
		err = database.DB.Get(&bm, "SELECT url, COALESCE(short_description,'') AS short_description, COALESCE(long_description,'') AS long_description FROM bookmarks WHERE id = ?", id)
	} else {
		err = database.DB.Get(&bm, "SELECT url, COALESCE(title,'') AS short_description, COALESCE(page_description,'') AS long_description FROM bookmarks WHERE id = ?", id)
	}
	if err != nil {
		return c.Status(404).JSON(fiber.Map{"error": "bookmark not found"})
	}
	meta, err := fetchPageMetadata(c.Context(), bm.URL)
	if err != nil {
		return c.Status(502).JSON(fiber.Map{"error": "metadata fetch failed: " + err.Error()})
	}
	updated := []string{}
	if bm.ShortDescription == "" && meta.Title != "" {
		if database.IsBorgSchema {
			_, err = database.DB.Exec("UPDATE bookmarks SET short_description = ? WHERE id = ?", meta.Title, id)
		} else {
			_, err = database.DB.Exec("UPDATE bookmarks SET title = ?, page_title = ? WHERE id = ?", meta.Title, meta.Title, id)
		}
		if err == nil {
			updated = append(updated, "title")
		}
	}
	if bm.LongDescription == "" && meta.Description != "" {
		if database.IsBorgSchema {
			_, err = database.DB.Exec("UPDATE bookmarks SET long_description = ? WHERE id = ?", meta.Description, id)
		} else {
			_, err = database.DB.Exec("UPDATE bookmarks SET page_description = ? WHERE id = ?", meta.Description, id)
		}
		if err == nil {
			updated = append(updated, "description")
		}
	}
	if len(updated) > 0 {
		_ = database.IndexBookmark(database.DB, int64(id), database.IsBorgSchema)
	}
	return c.JSON(fiber.Map{"status": "ok", "id": id, "updated": updated, "title": meta.Title, "description": meta.Description})
}

// --- highlights --------------------------------------------------------------

type highlightRow struct {
	ID         int    `db:"id" json:"id"`
	BookmarkID int    `db:"bookmark_id" json:"bookmark_id"`
	Text       string `db:"text" json:"text"`
	Note       string `db:"note" json:"note"`
	CreatedAt  string `db:"created_at" json:"created_at"`
}

// GET /api/bookmarks/:id/highlights
func listHighlights(c *fiber.Ctx) error {
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "invalid id"})
	}
	ensureCaptureTables()
	ensureTenancyTables()
	if !bookmarkVisible(currentWorkspace(c), id) {
		return c.Status(404).JSON(fiber.Map{"error": "bookmark not found"})
	}
	var rows []highlightRow
	err = database.DB.Select(&rows, "SELECT id, bookmark_id, text, COALESCE(note,'') AS note, COALESCE(CAST(created_at AS TEXT),'') AS created_at FROM highlights WHERE bookmark_id = ? ORDER BY id ASC", id)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	if rows == nil {
		rows = []highlightRow{}
	}
	return c.JSON(fiber.Map{"bookmark_id": id, "highlights": rows})
}

// POST /api/bookmarks/:id/highlights  { text, note }
func createHighlight(c *fiber.Ctx) error {
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "invalid id"})
	}
	var body struct {
		Text string `json:"text"`
		Note string `json:"note"`
	}
	if err := c.BodyParser(&body); err != nil || strings.TrimSpace(body.Text) == "" {
		return c.Status(400).JSON(fiber.Map{"error": "text is required"})
	}
	ensureTenancyTables()
	if !bookmarkVisible(currentWorkspace(c), id) {
		return c.Status(404).JSON(fiber.Map{"error": "bookmark not found"})
	}
	ensureCaptureTables()
	res, err := database.DB.Exec("INSERT INTO highlights (bookmark_id, text, note) VALUES (?, ?, ?)", id, strings.TrimSpace(body.Text), strings.TrimSpace(body.Note))
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	hid, _ := res.LastInsertId()
	return c.Status(201).JSON(fiber.Map{"status": "created", "id": hid, "bookmark_id": id})
}

// DELETE /api/highlights/:id
func deleteHighlight(c *fiber.Ctx) error {
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "invalid id"})
	}
	ensureCaptureTables()
	res, err := database.DB.Exec("DELETE FROM highlights WHERE id = ?", id)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return c.Status(404).JSON(fiber.Map{"error": "highlight not found"})
	}
	return c.JSON(fiber.Map{"status": "deleted", "id": id})
}
