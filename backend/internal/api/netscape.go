package api

import (
	"bobbybookmarks/internal/database"
	"bobbybookmarks/internal/models"
	"fmt"
	"html"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

// ---------------------------------------------------------------------------
// Netscape bookmark-file import/export (bobmarks build slice 1, Dec 16 2026).
//
// Import: the de-facto standard bookmark HTML every browser exports.
// Folder paths become organization: the top-level folder is the bookmark's
// category (collection), deeper folders and the Firefox TAGS attribute become
// tags. Dedupe is on URL, against both the database and the file itself.
// Every import is accounted in import_sessions.
//
// Export: the full corpus back out as Netscape HTML (grouped by category) or
// as manager-shaped JSON, so leaving bobmarks is always one click — the same
// round-trip the charter promises.
// ---------------------------------------------------------------------------

type netscapeEntry struct {
	URL         string
	Title       string
	Description string
	Cover       string // DATA-COVER attribute (Raindrop exports carry it)
	AddDate     int64  // unix seconds, 0 when absent
	FolderPath  []string
	AttrTags    []string
}

var (
	nsTokenRe = regexp.MustCompile(`(?is)</DL\s*>|<DL\b[^>]*>|<H3\b[^>]*>(.*?)</H3\s*>|<A\b([^>]*)>(.*?)</A\s*>|<DD>([^\r\n<]*)`)
	nsHrefRe  = regexp.MustCompile(`(?i)HREF\s*=\s*"([^"]*)"`)
	nsAddRe   = regexp.MustCompile(`(?i)ADD_DATE\s*=\s*"(\d+)"`)
	nsTagsRe  = regexp.MustCompile(`(?i)TAGS\s*=\s*"([^"]*)"`)
	nsCoverRe = regexp.MustCompile(`(?i)DATA-COVER\s*=\s*"([^"]*)"`)
)

var (
	nsNumericRefRe = regexp.MustCompile(`&#(\d+);|&#x([0-9a-fA-F]+);`)
)

// unescapeAttrURL decodes a bookmark HREF attribute value WITHOUT the
// legacy-entity trap: html.UnescapeString decodes semicolon-less named
// entities, so a query string like ?a=1&center=2 comes back as
// ?a=1¢er=2 (&cent → ¢), silently corrupting real URLs — found in the
// wild in Robert's Raindrop export (&center=, &section=, &currency=).
// Per the HTML5 attribute rule, only &amp;, quote refs, and numeric
// references WITH semicolons are decoded here; every other &sequence is
// literal URL text.
func unescapeAttrURL(s string) string {
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&quot;", `"`)
	s = strings.ReplaceAll(s, "&apos;", "'")
	s = nsNumericRefRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := nsNumericRefRe.FindStringSubmatch(m)
		var n int64
		var err error
		if sub[1] != "" {
			n, err = strconv.ParseInt(sub[1], 10, 32)
		} else {
			n, err = strconv.ParseInt(sub[2], 16, 32)
		}
		if err != nil || n <= 0 {
			return m
		}
		return string(rune(n))
	})
	return s
}

// parseNetscapeBookmarks reads the Netscape bookmark-file format (the export
// format of Chrome, Firefox, Edge, Safari and every manager in the category).
func parseNetscapeBookmarks(r io.Reader) ([]netscapeEntry, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	doc := string(raw)
	var entries []netscapeEntry
	var stack []string
	pendingFolder := ""
	lastEntry := -1

	for _, m := range nsTokenRe.FindAllStringSubmatch(doc, -1) {
		tok := m[0]
		lower := strings.ToLower(tok)
		switch {
		case strings.HasPrefix(lower, "</dl"):
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case strings.HasPrefix(lower, "<dl"):
			if pendingFolder != "" {
				stack = append(stack, pendingFolder)
				pendingFolder = ""
			}
		case strings.HasPrefix(lower, "<h3"):
			pendingFolder = cleanNSName(m[1])
		case strings.HasPrefix(lower, "<a"):
			attrs := m[2]
			hrefM := nsHrefRe.FindStringSubmatch(attrs)
			if hrefM == nil {
				continue
			}
			e := netscapeEntry{
				URL:        unescapeAttrURL(hrefM[1]),
				Title:      cleanNSName(m[3]),
				FolderPath: append([]string{}, stack...),
			}
			if am := nsAddRe.FindStringSubmatch(attrs); am != nil {
				e.AddDate, _ = strconv.ParseInt(am[1], 10, 64)
			}
			if tm := nsTagsRe.FindStringSubmatch(attrs); tm != nil {
				for _, t := range strings.Split(html.UnescapeString(tm[1]), ",") {
					if t = strings.TrimSpace(t); t != "" {
						e.AttrTags = append(e.AttrTags, t)
					}
				}
			}
			if cm := nsCoverRe.FindStringSubmatch(attrs); cm != nil {
				e.Cover = unescapeAttrURL(cm[1])
			}
			entries = append(entries, e)
			lastEntry = len(entries) - 1
		case strings.HasPrefix(lower, "<dd"):
			if lastEntry >= 0 {
				entries[lastEntry].Description = strings.TrimSpace(html.UnescapeString(m[4]))
			}
		}
	}
	return entries, nil
}

func cleanNSName(s string) string {
	// Folder and title bodies may carry nested inline tags in the wild.
	tagRe := regexp.MustCompile(`<[^>]*>`)
	return strings.TrimSpace(html.UnescapeString(tagRe.ReplaceAllString(s, "")))
}

// Browser exports wrap everything in a chrome-level pseudo-root folder
// ("Bookmarks Bar", "Bookmarks Toolbar", ...). Those are containers, not
// collections — strip one leading pseudo-root so the first real folder
// becomes the category.
var nsPseudoRoots = map[string]bool{
	"bookmarks bar":      true,
	"other bookmarks":    true,
	"mobile bookmarks":   true,
	"bookmarks toolbar":  true,
	"bookmarks menu":     true,
	"favorites bar":      true,
	"other favorites":    true,
	"mobile favorites":   true,
}

func stripPseudoRoot(path []string) []string {
	if len(path) > 0 && nsPseudoRoots[strings.ToLower(strings.TrimSpace(path[0]))] {
		return path[1:]
	}
	return path
}

func ensureImportSessionsTable() {
	_, _ = database.DB.Exec(`CREATE TABLE IF NOT EXISTS import_sessions (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		source_type VARCHAR(50),
		source_name VARCHAR(255),
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		total_count INTEGER,
		imported_count INTEGER,
		duplicate_count INTEGER
	)`)
}

// POST /api/import/netscape — multipart file field "file", or a raw HTML body.
// orgForEntry maps a parsed Netscape entry to (collection, tags): the
// top-level folder is the collection; deeper folders and the Firefox TAGS
// attribute become tags. Shared by import (slice 1) and sync (slice 3c).
func orgForEntry(e netscapeEntry) (string, []string) {
	path := stripPseudoRoot(e.FolderPath)
	category := "Imported"
	if len(path) > 0 && path[0] != "" {
		category = path[0]
	}
	tagSet := []string{}
	seenTag := map[string]bool{}
	addTag := func(t string) {
		t = strings.TrimSpace(t)
		if t != "" && !seenTag[strings.ToLower(t)] {
			seenTag[strings.ToLower(t)] = true
			tagSet = append(tagSet, t)
		}
	}
	if len(path) > 1 {
		for _, f := range path[1:] {
			addTag(f)
		}
	}
	for _, t := range e.AttrTags {
		addTag(t)
	}
	return category, tagSet
}

func importNetscape(c *fiber.Ctx) error {
	var reader io.Reader
	sourceName := "netscape-import"

	if fh, err := c.FormFile("file"); err == nil {
		f, err := fh.Open()
		if err != nil {
			return c.Status(400).JSON(fiber.Map{"error": "cannot read uploaded file"})
		}
		defer f.Close()
		reader = f
		sourceName = fh.Filename
	} else {
		body := c.Body()
		if len(body) == 0 {
			return c.Status(400).JSON(fiber.Map{"error": "no file field and empty body"})
		}
		reader = strings.NewReader(string(body))
	}

	entries, err := parseNetscapeBookmarks(reader)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "parse failed: " + err.Error()})
	}

	// Slice 3d: imports land in the caller's workspace; a URL owned by
	// another workspace is LINKED into this one, not skipped or duplicated.
	ensureTenancyTables()
	ws := currentWorkspace(c)
	existing := map[string]bool{}
	idByURL := map[string]int{}
	ownerByURL := map[string]string{}
	rows, err := database.DB.Queryx("SELECT id, url, COALESCE(workspace, 'default') FROM bookmarks")
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	for rows.Next() {
		var bid int
		var u, owner string
		if err := rows.Scan(&bid, &u, &owner); err == nil {
			existing[u] = true
			idByURL[u] = bid
			ownerByURL[u] = owner
		}
	}
	rows.Close()
	linked := map[int]bool{}
	{
		var ids []int
		if err := database.DB.Select(&ids, "SELECT bookmark_id FROM bookmark_workspaces WHERE workspace = ?", ws); err == nil {
			for _, bid := range ids {
				linked[bid] = true
			}
		}
	}
	visibleURL := func(u string) bool {
		return ownerByURL[u] == ws || linked[idByURL[u]]
	}

	ensureImportSessionsTable()

	tx, err := database.DB.Beginx()
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	defer tx.Rollback()

	imported, duplicates := 0, 0
	seen := map[string]bool{}
	for _, e := range entries {
		if e.URL == "" || seen[e.URL] {
			duplicates++
			continue
		}
		seen[e.URL] = true
		if existing[e.URL] {
			// Known URL: a duplicate for this workspace — and if it was
			// not visible here yet, link it in (shared corpus).
			if !visibleURL(e.URL) {
				_, _ = tx.Exec("INSERT OR IGNORE INTO bookmark_workspaces (bookmark_id, workspace) VALUES (?, ?)", idByURL[e.URL], ws)
			}
			duplicates++
			continue
		}

		category, tagSet := orgForEntry(e)

		created := time.Now()
		if e.AddDate > 0 {
			created = time.Unix(e.AddDate, 0)
		}

		var res interface{ RowsAffected() (int64, error) }
		if database.IsBorgSchema {
			r, err := tx.Exec(
				"INSERT OR IGNORE INTO bookmarks (url, category, short_description, long_description, tags, created_at, research_level, workspace, cover) VALUES (?, ?, ?, ?, ?, ?, 'heuristic', ?, ?)",
				e.URL, category, e.Title, e.Description, strings.Join(tagSet, ","), created.Format("2006-01-02 15:04:05"), ws, e.Cover,
			)
			if err != nil {
				return c.Status(500).JSON(fiber.Map{"error": err.Error()})
			}
			res = r
		} else {
			r, err := tx.Exec(
				"INSERT OR IGNORE INTO bookmarks (url, title, page_title, research_status, workspace, cover) VALUES (?, ?, ?, 'pending', ?, ?)",
				e.URL, e.Title, e.Title, ws, e.Cover,
			)
			if err != nil {
				return c.Status(500).JSON(fiber.Map{"error": err.Error()})
			}
			res = r
		}
		if n, _ := res.RowsAffected(); n > 0 {
			imported++
		} else {
			duplicates++
		}
	}

	sessRes, err := tx.Exec(
		"INSERT INTO import_sessions (source_type, source_name, total_count, imported_count, duplicate_count) VALUES ('netscape', ?, ?, ?, ?)",
		sourceName, len(entries), imported, duplicates,
	)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	sessionID, _ := sessRes.LastInsertId()
	if err := tx.Commit(); err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	// Bulk import: rebuild the FTS index once rather than per-row.
	_ = database.RebuildFTS(database.DB, database.IsBorgSchema)

	return c.JSON(fiber.Map{
		"status":     "ok",
		"source":     sourceName,
		"total":      len(entries),
		"imported":   imported,
		"duplicates": duplicates,
		"session_id": sessionID,
	})
}

func loadAllBookmarks(includeArchived bool, ws string) ([]models.Bookmark, error) {
	var bookmarks []models.Bookmark
	var err error
	archivedWhere := " WHERE COALESCE(archived, 0) = 0"
	if includeArchived {
		archivedWhere = " WHERE 1=1"
	}
	clause, cargs := visibleClause(ws)
	if database.IsBorgSchema {
		err = database.DB.Select(&bookmarks, borgBookmarkProjection+archivedWhere+clause+" ORDER BY category ASC, id ASC", cargs...)
		if err == nil {
			for i := range bookmarks {
				normalizeBorgBookmark(&bookmarks[i])
			}
		}
	} else {
		err = database.DB.Select(&bookmarks, "SELECT * FROM bookmarks"+archivedWhere+clause+" ORDER BY id ASC", cargs...)
	}
	if bookmarks == nil {
		bookmarks = []models.Bookmark{}
	}
	return bookmarks, err
}

func nsEscapeAttr(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;",
	)
	return r.Replace(s)
}

func nsEscapeText(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;", "<", "&lt;", ">", "&gt;",
	)
	return r.Replace(s)
}

func parseStoredTime(s string) time.Time {
	for _, layout := range []string{
		"2006-01-02 15:04:05", time.RFC3339, "2006-01-02T15:04:05Z",
		"2006-01-02 15:04:05.999999999-07:00", "2006-01-02",
	} {
		if t, err := time.Parse(layout, strings.TrimSpace(s)); err == nil {
			return t
		}
	}
	return time.Now()
}

// renderNetscape renders bookmarks as a Netscape bookmark file: one folder
// per category (first segment of the comma-joined category string; remaining
// segments ride along in the TAGS attribute together with the tags field).
func renderNetscape(bookmarks []models.Bookmark) string {
	var b strings.Builder
	b.WriteString("<!DOCTYPE NETSCAPE-Bookmark-file-1>\n")
	b.WriteString("<!-- This is an automatically generated file.\n     It will be read and overwritten.\n     DO NOT EDIT! -->\n")
	b.WriteString("<META HTTP-EQUIV=\"Content-Type\" CONTENT=\"text/html; charset=UTF-8\">\n")
	b.WriteString("<TITLE>Bookmarks</TITLE>\n<H1>Bookmarks</H1>\n\n<DL><p>\n")

	groups := map[string][]models.Bookmark{}
	order := []string{}
	for _, bm := range bookmarks {
		folder := "Unfiled"
		cats := splitCSV(bm.Category)
		if len(cats) > 0 {
			folder = cats[0]
		}
		if _, ok := groups[folder]; !ok {
			order = append(order, folder)
		}
		groups[folder] = append(groups[folder], bm)
	}

	for _, folder := range order {
		fmt.Fprintf(&b, "    <DT><H3>%s</H3>\n    <DL><p>\n", nsEscapeText(folder))
		for _, bm := range groups[folder] {
			addDate := parseStoredTime(bm.ImportedAt).Unix()
			tagSet := []string{}
			seenTag := map[string]bool{}
			for _, t := range append(splitCSV(bm.Category)[min(1, len(splitCSV(bm.Category))):], splitCSV(bm.Tags)...) {
				if t != "" && !seenTag[strings.ToLower(t)] {
					seenTag[strings.ToLower(t)] = true
					tagSet = append(tagSet, t)
				}
			}
			title := bm.Title
			if title == "" {
				title = bm.URL
			}
			fmt.Fprintf(&b, "        <DT><A HREF=\"%s\" ADD_DATE=\"%d\"", nsEscapeAttr(bm.URL), addDate)
			if len(tagSet) > 0 {
				fmt.Fprintf(&b, " TAGS=\"%s\"", nsEscapeAttr(strings.Join(tagSet, ",")))
			}
			if bm.Cover != "" {
				fmt.Fprintf(&b, " DATA-COVER=\"%s\"", nsEscapeAttr(bm.Cover))
			}
			fmt.Fprintf(&b, ">%s</A>\n", nsEscapeText(title))
			if bm.LongDescription != "" {
				fmt.Fprintf(&b, "        <DD>%s\n", nsEscapeText(bm.LongDescription))
			}
		}
		b.WriteString("    </DL><p>\n")
	}
	b.WriteString("</DL><p>\n")
	return b.String()
}

func splitCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := []string{}
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// GET /api/export/netscape
func exportNetscape(c *fiber.Ctx) error {
	bookmarks, err := loadAllBookmarks(c.Query("archived") == "1", currentWorkspace(c))
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	c.Set("Content-Type", "text/html; charset=utf-8")
	c.Set("Content-Disposition", "attachment; filename=\"bobmarks-bookmarks.html\"")
	return c.SendString(renderNetscape(bookmarks))
}

// GET /api/export/json — manager-shaped export (stable field names for tools).
func exportJSON(c *fiber.Ctx) error {
	bookmarks, err := loadAllBookmarks(c.Query("archived") == "1", currentWorkspace(c))
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	type exportRow struct {
		ID              int      `json:"id"`
		URL             string   `json:"url"`
		Title           string   `json:"title"`
		Description     string   `json:"description,omitempty"`
		Category        string   `json:"category,omitempty"`
		Tags            []string `json:"tags"`
		CreatedAt       string   `json:"created_at,omitempty"`
		ResearchLevel   string   `json:"research_level,omitempty"`
		InnovationScore int      `json:"innovation_score"`
	}
	out := make([]exportRow, 0, len(bookmarks))
	for _, bm := range bookmarks {
		out = append(out, exportRow{
			ID:              bm.ID,
			URL:             bm.URL,
			Title:           bm.Title,
			Description:     bm.LongDescription,
			Category:        bm.Category,
			Tags:            append([]string{}, splitCSV(bm.Tags)...),
			CreatedAt:       bm.ImportedAt,
			ResearchLevel:   bm.ResearchLevel,
			InnovationScore: bm.InnovationScore,
		})
	}
	c.Set("Content-Disposition", "attachment; filename=\"bobmarks-bookmarks.json\"")
	return c.JSON(fiber.Map{
		"product":     "bobmarks",
		"exported_at": time.Now().Format(time.RFC3339),
		"count":       len(out),
		"bookmarks":   out,
	})
}
