package api

import (
	"bobbybookmarks/internal/database"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

func setupSlice2App(t *testing.T) *fiber.App {
	t.Helper()
	db, err := sqlx.Connect("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory db: %v", err)
	}
	// A :memory: database lives per-connection; pin the pool to one
	// connection so concurrent handlers/goroutines see the same database.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	database.DB = db
	database.BorgDB = nil
	database.AtlasDB = nil
	database.CatalogDB = nil
	database.EnsureSchema()
	app := fiber.New()
	RegisterRoutes(app)
	return app
}

func doJSON(t *testing.T, app *fiber.App, method, path, body string) (int, map[string]interface{}) {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]interface{}{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return resp.StatusCode, out
}

// doJSONList is doJSON for endpoints that return a bare JSON array.
func doJSONList(t *testing.T, app *fiber.App, method, path, body string) (int, []map[string]interface{}) {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := []map[string]interface{}{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return resp.StatusCode, out
}

func seedBookmark(t *testing.T, url, category, shortDesc, tags string) int64 {
	t.Helper()
	res, err := database.DB.Exec(
		"INSERT INTO bookmarks (url, category, short_description, tags, research_level) VALUES (?, ?, ?, ?, 'heuristic')",
		url, category, shortDesc, tags)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	id, _ := res.LastInsertId()
	return id
}

func TestCaptureCreateExistsAndChannels(t *testing.T) {
	app := setupSlice2App(t)

	code, out := doJSON(t, app, "POST", "/api/capture",
		`{"url":"https://example.com/a","title":"Page A","description":"Desc A","channel":"page","collection":"Reading"}`)
	if code != 201 || out["status"] != "created" {
		t.Fatalf("create: code=%d out=%v", code, out)
	}
	id := out["id"]

	code, out = doJSON(t, app, "POST", "/api/capture",
		`{"url":"https://example.com/a","title":"Page A again","channel":"page"}`)
	if code != 200 || out["status"] != "exists" || out["id"] != id {
		t.Fatalf("re-capture should be exists with same id: code=%d out=%v", code, out)
	}

	// Clipboard channel is recorded as a label — and capture_meta has no
	// signature-shaped columns at all (D-9 by construction).
	code, out = doJSON(t, app, "POST", "/api/capture",
		`{"url":"https://example.com/from-clipboard","title":"Clip","description":"Clip desc","channel":"clipboard"}`)
	if code != 201 {
		t.Fatalf("clipboard capture: code=%d out=%v", code, out)
	}
	var channel string
	_ = database.DB.Get(&channel, "SELECT channel FROM capture_meta WHERE bookmark_id = ?", out["id"])
	if channel != "clipboard" {
		t.Fatalf("capture_meta channel = %q, want clipboard", channel)
	}
	cols := []string{}
	rows, _ := database.DB.Queryx("PRAGMA table_info(capture_meta)")
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt interface{}
		_ = rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk)
		cols = append(cols, name)
	}
	rows.Close()
	for _, col := range cols {
		l := strings.ToLower(col)
		if strings.Contains(l, "sign") || strings.Contains(l, "proof") || strings.Contains(l, "attest") {
			t.Fatalf("capture_meta must never carry signature columns, found %q", col)
		}
	}
}

func TestCaptureSchemeRules(t *testing.T) {
	app := setupSlice2App(t)
	cases := []struct {
		body string
		want int
	}{
		{`{"url":"about:blank"}`, 422},
		{`{"url":"file:///etc/passwd"}`, 422},
		{`{"url":"ftp://example.com/x"}`, 400},
		{`{"url":""}`, 400},
		{`{"title":"no url"}`, 400},
		{`{"url":"https://example.com/ok","channel":"smoke-signal"}`, 400},
		{`{"url":"/relative/path"}`, 400},
	}
	for _, tc := range cases {
		code, out := doJSON(t, app, "POST", "/api/capture", tc.body)
		if code != tc.want {
			t.Fatalf("body %s: code=%d want=%d (out=%v)", tc.body, code, tc.want, out)
		}
	}
	code, out := doJSON(t, app, "POST", "/api/capture", `{"url":"about:blank"}`)
	if code != 422 || out["error"] != "scheme_not_capturable" {
		t.Fatalf("about: should carry the distinct refusal, got %v", out)
	}
}

const metaPage = `<!DOCTYPE html><html><head>
<title>Fetched Title &amp; Co</title>
<meta name="description" content="The fetched description.">
<meta property="og:description" content="OG fallback">
</head><body>hello</body></html>`

func TestCaptureMetadataFetchOnSave(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, metaPage)
	}))
	defer srv.Close()

	app := setupSlice2App(t)
	code, out := doJSON(t, app, "POST", "/api/capture",
		fmt.Sprintf(`{"url":%q,"channel":"page"}`, srv.URL+"/article"))
	if code != 201 || out["metadata_fetch"] != true {
		t.Fatalf("capture with fetch: code=%d out=%v", code, out)
	}
	var short, long string
	err := database.DB.QueryRowx("SELECT short_description, long_description FROM bookmarks WHERE id = ?", out["id"]).Scan(&short, &long)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if short != "Fetched Title & Co" || long != "The fetched description." {
		t.Fatalf("metadata not applied: short=%q long=%q", short, long)
	}

	// Explicit title wins; fetch fills only the gaps (here: nothing missing,
	// so no fetch is needed and stored values are the caller's).
	code, out = doJSON(t, app, "POST", "/api/capture",
		fmt.Sprintf(`{"url":%q,"title":"Given Title","description":"Given Desc"}`, srv.URL+"/other"))
	if code != 201 {
		t.Fatalf("capture 2: code=%d out=%v", code, out)
	}
	_ = database.DB.QueryRowx("SELECT short_description, long_description FROM bookmarks WHERE id = ?", out["id"]).Scan(&short, &long)
	if short != "Given Title" || long != "Given Desc" {
		t.Fatalf("explicit fields must win: short=%q long=%q", short, long)
	}
}

func TestRefreshBookmarkMetadata(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, metaPage)
	}))
	defer srv.Close()

	app := setupSlice2App(t)
	id := seedBookmark(t, srv.URL+"/seeded", "Reading", "", "")
	code, out := doJSON(t, app, "POST", fmt.Sprintf("/api/bookmarks/%d/metadata", id), "")
	if code != 200 || out["title"] != "Fetched Title & Co" {
		t.Fatalf("refresh: code=%d out=%v", code, out)
	}
	var short string
	_ = database.DB.Get(&short, "SELECT short_description FROM bookmarks WHERE id = ?", id)
	if short != "Fetched Title & Co" {
		t.Fatalf("title not filled: %q", short)
	}
	code, _ = doJSON(t, app, "POST", "/api/bookmarks/99999/metadata", "")
	if code != 404 {
		t.Fatalf("missing bookmark should 404, got %d", code)
	}
}

func TestSelectionCaptureCreatesHighlightAndCRUD(t *testing.T) {
	app := setupSlice2App(t)
	code, out := doJSON(t, app, "POST", "/api/capture",
		`{"url":"https://example.com/sel","title":"Sel Page","channel":"selection","selection":"the important sentence"}`)
	if code != 201 || out["highlight_id"] == float64(0) {
		t.Fatalf("selection capture: code=%d out=%v", code, out)
	}
	bmID := int(out["id"].(float64))

	code, out = doJSON(t, app, "GET", fmt.Sprintf("/api/bookmarks/%d/highlights", bmID), "")
	if code != 200 {
		t.Fatalf("list highlights: code=%d", code)
	}
	hl := out["highlights"].([]interface{})
	if len(hl) != 1 || hl[0].(map[string]interface{})["text"] != "the important sentence" {
		t.Fatalf("auto-highlight wrong: %v", hl)
	}

	code, out = doJSON(t, app, "POST", fmt.Sprintf("/api/bookmarks/%d/highlights", bmID),
		`{"text":"manual note text","note":"why it matters"}`)
	if code != 201 {
		t.Fatalf("create highlight: code=%d out=%v", code, out)
	}
	hid := int(out["id"].(float64))

	code, _ = doJSON(t, app, "DELETE", fmt.Sprintf("/api/highlights/%d", hid), "")
	if code != 200 {
		t.Fatalf("delete highlight: code=%d", code)
	}
	code, _ = doJSON(t, app, "DELETE", fmt.Sprintf("/api/highlights/%d", hid), "")
	if code != 404 {
		t.Fatalf("second delete should 404, got %d", code)
	}
	code, _ = doJSON(t, app, "POST", "/api/bookmarks/424242/highlights", `{"text":"x"}`)
	if code != 404 {
		t.Fatalf("highlight on missing bookmark should 404, got %d", code)
	}
}

func TestCollectionRenameAndMerge(t *testing.T) {
	app := setupSlice2App(t)
	seedBookmark(t, "https://example.com/1", "Dev, Go", "one", "")
	seedBookmark(t, "https://example.com/2", "Dev", "two", "")
	seedBookmark(t, "https://example.com/3", "Other", "three", "")

	code, out := doJSON(t, app, "POST", "/api/collections/rename", `{"from":"Dev","to":"Development"}`)
	if code != 200 || out["bookmarks_updated"] != float64(2) {
		t.Fatalf("rename: code=%d out=%v", code, out)
	}
	var cat string
	_ = database.DB.Get(&cat, "SELECT category FROM bookmarks WHERE url = 'https://example.com/1'")
	if cat != "Development, Go" {
		t.Fatalf("first-segment rewrite wrong: %q (tag segment must survive)", cat)
	}

	// Merge Development into Other.
	code, out = doJSON(t, app, "POST", "/api/collections/merge", `{"from":"Development","into":"Other"}`)
	if code != 200 || out["bookmarks_updated"] != float64(2) {
		t.Fatalf("merge: code=%d out=%v", code, out)
	}
	var otherCount int
	_ = database.DB.Get(&otherCount, "SELECT COUNT(*) FROM bookmarks WHERE category = 'Other' OR category LIKE 'Other,%'")
	if otherCount != 3 {
		t.Fatalf("after merge, Other should hold 3, got %d", otherCount)
	}

	code, _ = doJSON(t, app, "POST", "/api/collections/rename", `{"from":"Other","to":"Bad,Name"}`)
	if code != 400 {
		t.Fatalf("comma in name should 400, got %d", code)
	}
}

// The collections sidebar must list collections (the first comma segment of
// the category string), not raw category strings. "Dev, Go" and "Dev, Python"
// roll up into one "Dev" facet whose count matches ?category=Dev.
func TestCollectionFacetRollsUpFirstSegment(t *testing.T) {
	app := setupSlice2App(t)
	seedBookmark(t, "https://example.com/1", "Dev, Go", "one", "")
	seedBookmark(t, "https://example.com/2", "Dev, Python", "two", "")
	seedBookmark(t, "https://example.com/3", "Dev", "three", "")
	seedBookmark(t, "https://example.com/4", "Other", "four", "")
	seedBookmark(t, "https://example.com/5", "", "five", "")

	code, out := doJSONList(t, app, "GET", "/api/analytics/categories", "")
	if code != 200 {
		t.Fatalf("categories: code=%d", code)
	}
	got := map[string]int{}
	for _, m := range out {
		name, _ := m["name"].(string)
		value, _ := m["value"].(float64)
		if strings.Contains(name, ",") {
			t.Fatalf("facet name %q must be a single collection segment", name)
		}
		got[name] = int(value)
	}
	if got["Dev"] != 3 {
		t.Fatalf("Dev should hold 3 (Dev + Dev, Go + Dev, Python), got %v", got)
	}
	if got["Other"] != 1 {
		t.Fatalf("Other should hold 1, got %v", got)
	}
	if got["Uncategorized"] != 1 {
		t.Fatalf("Uncategorized should hold 1, got %v", got)
	}

	// The filter must return exactly the rows the facet counted.
	code, outObj := doJSON(t, app, "GET", "/api/bookmarks?category=Dev", "")
	if code != 200 {
		t.Fatalf("filter Dev: code=%d", code)
	}
	if total, _ := outObj["total"].(float64); int(total) != 3 {
		t.Fatalf("category=Dev should list 3 bookmarks, got total=%v", outObj["total"])
	}

	code, outObj = doJSON(t, app, "GET", "/api/bookmarks?category=Uncategorized", "")
	if code != 200 {
		t.Fatalf("filter Uncategorized: code=%d", code)
	}
	if total, _ := outObj["total"].(float64); int(total) != 1 {
		t.Fatalf("category=Uncategorized should list 1 bookmark, got total=%v", outObj["total"])
	}
}

func TestTagRenameTokenSafetyAndDedupe(t *testing.T) {
	app := setupSlice2App(t)
	seedBookmark(t, "https://example.com/t1", "Dev, go", "t1", "go,golang")
	seedBookmark(t, "https://example.com/t2", "Dev", "t2", "golang")

	// Rename go → go2: the "golang" token must NOT be touched.
	code, out := doJSON(t, app, "POST", "/api/tags/rename", `{"from":"go","to":"go2"}`)
	if code != 200 {
		t.Fatalf("tag rename: code=%d out=%v", code, out)
	}
	var tags string
	_ = database.DB.Get(&tags, "SELECT tags FROM bookmarks WHERE url = 'https://example.com/t1'")
	if tags != "go2,golang" {
		t.Fatalf("token-safe rename failed: tags=%q", tags)
	}

	// Merge golang → go2: t1 would become go2,go2 — must dedupe to one token.
	code, out = doJSON(t, app, "POST", "/api/tags/merge", `{"from":"golang","into":"go2"}`)
	if code != 200 {
		t.Fatalf("tag merge: code=%d out=%v", code, out)
	}
	_ = database.DB.Get(&tags, "SELECT tags FROM bookmarks WHERE url = 'https://example.com/t1'")
	if tags != "go2" {
		t.Fatalf("merge dedupe failed: tags=%q", tags)
	}
	_ = database.DB.Get(&tags, "SELECT tags FROM bookmarks WHERE url = 'https://example.com/t2'")
	if tags != "go2" {
		t.Fatalf("merge on t2 failed: tags=%q", tags)
	}
}
