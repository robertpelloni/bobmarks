package api

import (
	"bobbybookmarks/internal/database"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

const netscapeFixture = `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<META HTTP-EQUIV="Content-Type" CONTENT="text/html; charset=UTF-8">
<TITLE>Bookmarks</TITLE>
<H1>Bookmarks</H1>
<DL><p>
    <DT><H3 ADD_DATE="1700000000">Bookmarks Bar</H3>
    <DL><p>
        <DT><H3 ADD_DATE="1700000001">Dev</H3>
        <DL><p>
            <DT><H3 ADD_DATE="1700000002">Go</H3>
            <DL><p>
                <DT><A HREF="https://go.dev/doc/" ADD_DATE="1700000100">Go Documentation</A>
                <DT><A HREF="https://pkg.go.dev/" ADD_DATE="1700000101" TAGS="reference,go">pkg.go.dev &amp; Friends</A>
                <DD>The package index
            </DL><p>
            <DT><A HREF="https://example.com/dup" ADD_DATE="1700000102">Dup One</A>
        </DL><p>
        <DT><A HREF="https://example.com/dup" ADD_DATE="1700000103">Dup Two (same URL)</A>
    </DL><p>
    <DT><A HREF="https://example.com/loose" ADD_DATE="1700000104">Loose &amp; Free</A>
</DL><p>
`

func setupNetscapeApp(t *testing.T) *fiber.App {
	t.Helper()
	db, err := sqlx.Connect("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory db: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	database.DB = db
	database.BorgDB = nil
	database.AtlasDB = nil
	database.CatalogDB = nil
	database.EnsureSchema()
	if !database.IsBorgSchema {
		t.Fatalf("expected Borg schema after EnsureSchema")
	}
	app := fiber.New()
	RegisterRoutes(app)
	return app
}

func postNetscape(t *testing.T, app *fiber.App, body string) map[string]interface{} {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/import/netscape", strings.NewReader(body))
	req.Header.Set("Content-Type", "text/html")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("POST /api/import/netscape: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("import status %d: %s", resp.StatusCode, raw)
	}
	var out map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode import response: %v", err)
	}
	return out
}

func TestNetscapeCoverRoundTrip(t *testing.T) {
	// DATA-COVER (Raindrop-style) is parsed on import, stored, and
	// re-emitted on export so covers survive a full round trip (v1.7.0).
	const fixture = `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<DL><p>
<DT><H3>Folder</H3>
<DL><p>
<DT><A HREF="https://cover.example/page" ADD_DATE="1700000000" TAGS="x" DATA-COVER="https://img.example/cover.png">Covered</A>
<DT><A HREF="https://cover.example/plain" ADD_DATE="1700000000">Plain</A>
</DL><p>
</DL><p>`
	entries, err := parseNetscapeBookmarks(strings.NewReader(fixture))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(entries) != 2 || entries[0].Cover != "https://img.example/cover.png" || entries[1].Cover != "" {
		t.Fatalf("cover parse wrong: %+v", entries)
	}

	app := setupNetscapeApp(t)
	out := postNetscape(t, app, fixture)
	if out["imported"] != float64(2) {
		t.Fatalf("import: %v", out)
	}
	var cover string
	if err := database.DB.Get(&cover, "SELECT COALESCE(cover, '') FROM bookmarks WHERE url = 'https://cover.example/page'"); err != nil {
		t.Fatalf("read cover: %v", err)
	}
	if cover != "https://img.example/cover.png" {
		t.Fatalf("stored cover wrong: %q", cover)
	}

	req := httptest.NewRequest("GET", "/api/export/netscape", nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), `DATA-COVER="https://img.example/cover.png"`) {
		t.Fatalf("export missing DATA-COVER:\n%s", body)
	}
}

func TestParseNetscapePreservesQueryEntities(t *testing.T) {
	// URLs whose query strings contain semicolon-less entity lookalikes
	// (&center=, &section=, &currency=) must survive parsing byte-exact;
	// a genuine &amp; must still decode to &.
	const fixture = `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<DL><p>
<DT><A HREF="https://maps.example/?a=1&center=2&section=3&currency=USD" ADD_DATE="1700000000">Map</A>
<DT><A HREF="https://x.example/?a=1&amp;b=2" ADD_DATE="1700000000">Amp</A>
</DL><p>`
	entries, err := parseNetscapeBookmarks(strings.NewReader(fixture))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("want 2 entries, got %d", len(entries))
	}
	if entries[0].URL != "https://maps.example/?a=1&center=2&section=3&currency=USD" {
		t.Fatalf("query entities corrupted: %q", entries[0].URL)
	}
	if entries[1].URL != "https://x.example/?a=1&b=2" {
		t.Fatalf("&amp; not decoded: %q", entries[1].URL)
	}
}

func TestParseNetscapeBookmarks(t *testing.T) {
	entries, err := parseNetscapeBookmarks(strings.NewReader(netscapeFixture))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(entries) != 5 {
		t.Fatalf("expected 5 entries, got %d", len(entries))
	}
	go1 := entries[0]
	if go1.URL != "https://go.dev/doc/" || go1.Title != "Go Documentation" {
		t.Fatalf("entry 0 wrong: %+v", go1)
	}
	if strings.Join(go1.FolderPath, "/") != "Bookmarks Bar/Dev/Go" {
		t.Fatalf("entry 0 folder path: %v", go1.FolderPath)
	}
	if entries[1].Title != "pkg.go.dev & Friends" {
		t.Fatalf("entity unescape failed: %q", entries[1].Title)
	}
	if len(entries[1].AttrTags) != 2 || entries[1].Description != "The package index" {
		t.Fatalf("entry 1 tags/desc wrong: %+v", entries[1])
	}
	if entries[4].Title != "Loose & Free" || len(entries[4].FolderPath) != 0 {
		t.Fatalf("loose entry wrong: %+v", entries[4])
	}
}

func TestNetscapeImportDedupeAndMapping(t *testing.T) {
	app := setupNetscapeApp(t)

	res := postNetscape(t, app, netscapeFixture)
	if res["total"] != float64(5) || res["imported"] != float64(4) || res["duplicates"] != float64(1) {
		t.Fatalf("first import accounting wrong: %v", res)
	}

	// Re-import: everything is a duplicate now.
	res = postNetscape(t, app, netscapeFixture)
	if res["imported"] != float64(0) || res["duplicates"] != float64(5) {
		t.Fatalf("second import should be all duplicates: %v", res)
	}

	var count int
	if err := database.DB.Get(&count, "SELECT COUNT(*) FROM bookmarks"); err != nil || count != 4 {
		t.Fatalf("bookmark count = %d, err = %v", count, err)
	}

	// Folder mapping: pseudo-root stripped, top folder = category, deeper = tags.
	var category, tags string
	err := database.DB.QueryRowx("SELECT category, tags FROM bookmarks WHERE url = 'https://go.dev/doc/'").Scan(&category, &tags)
	if err != nil {
		t.Fatalf("read mapped row: %v", err)
	}
	if category != "Dev" || tags != "Go" {
		t.Fatalf("mapping wrong: category=%q tags=%q (want Dev / Go)", category, tags)
	}

	// Import sessions recorded both runs.
	var sessions, importedSum int
	_ = database.DB.Get(&sessions, "SELECT COUNT(*) FROM import_sessions WHERE source_type = 'netscape'")
	_ = database.DB.Get(&importedSum, "SELECT COALESCE(SUM(imported_count),0) FROM import_sessions")
	if sessions != 2 || importedSum != 4 {
		t.Fatalf("sessions=%d importedSum=%d (want 2 / 4)", sessions, importedSum)
	}
}

func TestNetscapeRoundTrip(t *testing.T) {
	app := setupNetscapeApp(t)
	postNetscape(t, app, netscapeFixture)

	// Export.
	req := httptest.NewRequest(http.MethodGet, "/api/export/netscape", nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("GET export: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	exported := string(raw)
	if !strings.Contains(exported, "NETSCAPE-Bookmark-file-1") {
		t.Fatalf("export missing doctype header")
	}

	// The export must re-parse to the same URL set.
	entries, err := parseNetscapeBookmarks(strings.NewReader(exported))
	if err != nil {
		t.Fatalf("re-parse export: %v", err)
	}
	gotURLs := []string{}
	for _, e := range entries {
		gotURLs = append(gotURLs, e.URL)
	}
	sort.Strings(gotURLs)
	wantURLs := []string{
		"https://example.com/dup",
		"https://example.com/loose",
		"https://go.dev/doc/",
		"https://pkg.go.dev/",
	}
	if strings.Join(gotURLs, "|") != strings.Join(wantURLs, "|") {
		t.Fatalf("round-trip URL set mismatch:\n got %v\nwant %v", gotURLs, wantURLs)
	}

	// And into a FRESH database: full fidelity import of our own export.
	app2 := setupNetscapeApp(t)
	res := postNetscape(t, app2, exported)
	if res["imported"] != float64(4) || res["duplicates"] != float64(0) {
		t.Fatalf("fresh-db import of export wrong: %v", res)
	}
}

func TestExportJSONShape(t *testing.T) {
	app := setupNetscapeApp(t)
	postNetscape(t, app, netscapeFixture)

	req := httptest.NewRequest(http.MethodGet, "/api/export/json", nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("GET export json: %v", err)
	}
	defer resp.Body.Close()
	var out struct {
		Product string `json:"product"`
		Count   int    `json:"count"`
		Rows    []struct {
			URL   string   `json:"url"`
			Title string   `json:"title"`
			Tags  []string `json:"tags"`
		} `json:"bookmarks"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Product != "bobmarks" || out.Count != 4 || len(out.Rows) != 4 {
		t.Fatalf("json export wrong: product=%q count=%d rows=%d", out.Product, out.Count, len(out.Rows))
	}
}
