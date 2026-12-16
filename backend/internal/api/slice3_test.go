package api

import (
	"bobbybookmarks/internal/database"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

// --- Slice 3a: merge-on-recapture -------------------------------------------

const titleOnlyPage = `<!DOCTYPE html><html><head><title>Original Title</title></head><body>x</body></html>`

func TestMergeOnRecapture(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, titleOnlyPage)
	}))
	defer srv.Close()

	app := setupSlice2App(t)
	pageURL := srv.URL + "/m"

	// First capture: metadata fetch fills the title; description stays empty.
	code, out := doJSON(t, app, "POST", "/api/capture", fmt.Sprintf(`{"url":%q,"channel":"page"}`, pageURL))
	if code != 201 {
		t.Fatalf("first capture: code=%d out=%v", code, out)
	}
	id := out["id"]

	// Recapture with new material: description, tags, a real collection —
	// and a CONFLICTING title that must not overwrite the stored one.
	code, out = doJSON(t, app, "POST", "/api/capture", fmt.Sprintf(
		`{"url":%q,"title":"Conflicting Title","description":"Now described","tags":["alpha","beta"],"collection":"Reading","channel":"page"}`, pageURL))
	if code != 200 || out["status"] != "merged" {
		t.Fatalf("recapture should merge: code=%d out=%v", code, out)
	}
	merged := fmt.Sprintf("%v", out["merged_fields"])
	for _, want := range []string{"description", "tags", "collection"} {
		if !strings.Contains(merged, want) {
			t.Fatalf("merged_fields %v missing %q", out["merged_fields"], want)
		}
	}
	if strings.Contains(merged, "title") {
		t.Fatalf("title must never be overwritten on merge: %v", out["merged_fields"])
	}

	var title, desc, cat, tags string
	err := database.DB.QueryRowx(
		"SELECT short_description, long_description, category, tags FROM bookmarks WHERE id = ?", id,
	).Scan(&title, &desc, &cat, &tags)
	if err != nil {
		t.Fatalf("read merged row: %v", err)
	}
	if title != "Original Title" || desc != "Now described" || cat != "Reading" || tags != "alpha,beta" {
		t.Fatalf("merged row wrong: title=%q desc=%q cat=%q tags=%q", title, desc, cat, tags)
	}

	// Third capture with nothing new: plain exists.
	code, out = doJSON(t, app, "POST", "/api/capture", fmt.Sprintf(
		`{"url":%q,"title":"Conflicting Title","description":"Now described","tags":["alpha"],"collection":"Reading","channel":"page"}`, pageURL))
	if code != 200 || out["status"] != "exists" {
		t.Fatalf("no-new-material recapture should be exists: code=%d out=%v", code, out)
	}

	// A selection recapture adds a highlight even with all fields filled.
	code, out = doJSON(t, app, "POST", "/api/capture", fmt.Sprintf(
		`{"url":%q,"channel":"selection","selection":"merged highlight"}`, pageURL))
	if code != 200 || out["status"] != "merged" || out["highlight_id"] == float64(0) {
		t.Fatalf("selection recapture: code=%d out=%v", code, out)
	}
	code, out = doJSON(t, app, "GET", fmt.Sprintf("/api/bookmarks/%v/highlights", id), "")
	hl := out["highlights"].([]interface{})
	if len(hl) != 1 || hl[0].(map[string]interface{})["text"] != "merged highlight" {
		t.Fatalf("highlight from merge wrong: %v", hl)
	}
}

// --- Slice 3b: dead-link checker ----------------------------------------------

func linkTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("/gone", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/ok", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(1500 * time.Millisecond)
		w.WriteHeader(200)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestLinkCheckRunAndClassification(t *testing.T) {
	srv := linkTestServer(t)
	app := setupSlice2App(t)

	okID := seedBookmark(t, srv.URL+"/ok", "T", "ok", "")
	goneID := seedBookmark(t, srv.URL+"/gone", "T", "gone", "")
	seedBookmark(t, srv.URL+"/moved", "T", "moved", "")
	seedBookmark(t, srv.URL+"/slow", "T", "slow", "")
	seedBookmark(t, "http://127.0.0.1:1/refused", "T", "refused", "")

	// Single synchronous check first.
	code, out := doJSON(t, app, "POST", fmt.Sprintf("/api/bookmarks/%d/linkcheck", goneID), "")
	if code != 200 || out["status"] != "dead" || out["http_code"] != float64(404) {
		t.Fatalf("single check: code=%d out=%v", code, out)
	}
	code, out = doJSON(t, app, "POST", fmt.Sprintf("/api/bookmarks/%d/linkcheck", okID), "")
	if code != 200 || out["status"] != "alive" {
		t.Fatalf("single check ok: code=%d out=%v", code, out)
	}

	// Full run with a short timeout so /slow lands in error, not alive.
	code, out = doJSON(t, app, "POST", "/api/linkcheck/start", `{"timeout_ms":250,"concurrency":4}`)
	if code != 200 || out["status"] != "started" {
		t.Fatalf("start: code=%d out=%v", code, out)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		_, st := doJSON(t, app, "GET", "/api/linkcheck/status", "")
		run := st["run"].(map[string]interface{})
		if run["running"] == false {
			if run["total"] != float64(5) || run["checked"] != float64(5) {
				t.Fatalf("run totals wrong: %v", run)
			}
			if run["alive"] != float64(2) || run["dead"] != float64(1) || run["errors"] != float64(2) {
				t.Fatalf("classification wrong (want alive=2 dead=1 errors=2): %v", run)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("run did not finish in time: %v", run)
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Dead list contains exactly the 404.
	code, out = doJSON(t, app, "GET", "/api/linkcheck/dead", "")
	if code != 200 || out["count"] != float64(1) {
		t.Fatalf("dead list: code=%d out=%v", code, out)
	}
	dead := out["dead"].([]interface{})
	if dead[0].(map[string]interface{})["url"] != srv.URL+"/gone" {
		t.Fatalf("dead entry wrong: %v", dead[0])
	}

	// A second start while one is running → 409. Start a slow run and
	// immediately try again.
	_, _ = doJSON(t, app, "POST", "/api/linkcheck/start", `{"timeout_ms":5000,"concurrency":1}`)
	code, _ = doJSON(t, app, "POST", "/api/linkcheck/start", `{}`)
	if code != 409 {
		t.Fatalf("concurrent start should 409, got %d", code)
	}
	// Drain: wait for the second run to finish so later tests are unaffected.
	for {
		_, st := doJSON(t, app, "GET", "/api/linkcheck/status", "")
		if st["run"].(map[string]interface{})["running"] == false {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// --- Raindrop CSV enrichment -----------------------------------------------------

const raindropCSV = `id,title,note,excerpt,url,folder,tags,created,cover,highlights,favorite
1,One,,The excerpt for one.,https://rd.example/1,Folder,,2025-01-01T00:00:00.000Z,https://img.example/1.png,,false
2,Two,,The excerpt for two.,https://rd.example/2,Folder,,2025-01-01T00:00:00.000Z,https://img.example/2.png,,false
3,Three,,The excerpt for three.,https://rd.example/3,Folder,,2025-01-01T00:00:00.000Z,,,false
`

func doRaindrop(t *testing.T, app *fiber.App, csvContent string, allowlist string) (int, map[string]interface{}) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "raindrop.csv")
	fmt.Fprint(fw, csvContent)
	if allowlist != "" {
		uw, _ := mw.CreateFormFile("urls", "urls.txt")
		fmt.Fprint(uw, allowlist)
	}
	mw.Close()
	req := httptest.NewRequest("POST", "/api/import/raindrop", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("raindrop request: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode raindrop response: %v", err)
	}
	return resp.StatusCode, out
}

func TestRaindropEnrichFillOnlyAndScope(t *testing.T) {
	app := setupSlice2App(t)
	seedBookmark(t, "https://rd.example/1", "T", "One", "")     // empty long desc -> fills
	seedBookmark(t, "https://rd.example/2", "T", "Two", "keep") // placeholder; set long below
	// rd.example/2 gets a real long_description so it must be skipped as filled.
	if _, err := database.DB.Exec("UPDATE bookmarks SET long_description = 'Already curated' WHERE url = 'https://rd.example/2'"); err != nil {
		t.Fatalf("seed long desc: %v", err)
	}
	// rd.example/3 is NOT in the library -> skipped_missing without allowlist,
	// skipped_scope with an allowlist that excludes a present one.

	code, out := doRaindrop(t, app, raindropCSV, "")
	if code != 200 || out["filled"] != float64(1) || out["skipped_filled"] != float64(1) || out["skipped_missing"] != float64(1) {
		t.Fatalf("enrich counts: code=%d out=%v", code, out)
	}
	// Cover fills independently of excerpt state (v1.7.0): both seeded
	// rows had empty covers, so both fill — including rd.example/2,
	// whose excerpt was skipped as already-filled.
	if out["covers_filled"] != float64(2) {
		t.Fatalf("covers_filled: out=%v", out)
	}
	var cover2 string
	_ = database.DB.Get(&cover2, "SELECT cover FROM bookmarks WHERE url = 'https://rd.example/2'")
	if cover2 != "https://img.example/2.png" {
		t.Fatalf("cover not filled: %q", cover2)
	}
	var long1 string
	_ = database.DB.Get(&long1, "SELECT long_description FROM bookmarks WHERE url = 'https://rd.example/1'")
	if long1 != "The excerpt for one." {
		t.Fatalf("excerpt not filled: %q", long1)
	}

	// With an allowlist naming only the missing URL, present rows are
	// out of scope entirely.
	code, out = doRaindrop(t, app, raindropCSV, "https://rd.example/3\n")
	if code != 200 || out["skipped_scope"] != float64(2) || out["skipped_missing"] != float64(1) || out["filled"] != float64(0) {
		t.Fatalf("allowlist scoping: code=%d out=%v", code, out)
	}
}

// --- Cover storage across capture paths (v1.7.0) ---------------------------------

func TestCaptureCoverStoreAndMerge(t *testing.T) {
	app := setupSlice2App(t)

	code, out := doJSON(t, app, "POST", "/api/capture", `{"url":"https://cov.example/a","title":"A","description":"da","cover":"https://img.example/a.png"}`)
	if code != 201 {
		t.Fatalf("capture with cover: code=%d out=%v", code, out)
	}
	var cover string
	_ = database.DB.Get(&cover, "SELECT cover FROM bookmarks WHERE url = 'https://cov.example/a'")
	if cover != "https://img.example/a.png" {
		t.Fatalf("cover not stored: %q", cover)
	}

	// A different cover on recapture never overwrites.
	_, _ = doJSON(t, app, "POST", "/api/capture", `{"url":"https://cov.example/a","title":"A","description":"da","cover":"https://img.example/other.png"}`)
	_ = database.DB.Get(&cover, "SELECT cover FROM bookmarks WHERE url = 'https://cov.example/a'")
	if cover != "https://img.example/a.png" {
		t.Fatalf("cover overwritten: %q", cover)
	}

	// A cover arriving later fills an empty one and reports the merge.
	_, _ = doJSON(t, app, "POST", "/api/capture", `{"url":"https://cov.example/b","title":"B","description":"db"}`)
	code, out = doJSON(t, app, "POST", "/api/capture", `{"url":"https://cov.example/b","title":"B","description":"db","cover":"https://img.example/b.png"}`)
	if code != 200 || out["status"] != "merged" {
		t.Fatalf("cover merge: code=%d out=%v", code, out)
	}
	fields, _ := out["merged_fields"].([]interface{})
	found := false
	for _, f := range fields {
		if f == "cover" {
			found = true
		}
	}
	if !found {
		t.Fatalf("merged_fields should include cover: %v", out)
	}
}

// --- Slice 3d: workspaces + bearer-key auth -------------------------------------

func doReq(t *testing.T, app *fiber.App, method, path, body string, headers map[string]string) (int, map[string]interface{}) {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	var out map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestWorkspaceAuthAndIsolation(t *testing.T) {
	t.Setenv("BOBMARKS_REQUIRE_AUTH", "1")
	app := setupSlice2App(t)

	// No key: the API refuses.
	code, _ := doReq(t, app, "GET", "/api/bookmarks", "", nil)
	if code != 401 {
		t.Fatalf("no-key list should be 401, got %d", code)
	}

	// Bootstrap: the first key mints without a key.
	code, out := doReq(t, app, "POST", "/api/admin/keys", `{"workspace":"alpha","label":"first"}`, nil)
	if code != 201 || out["key"] == nil {
		t.Fatalf("bootstrap mint: code=%d out=%v", code, out)
	}
	keyA := out["key"].(string)
	authA := map[string]string{"Authorization": "Bearer " + keyA}

	// After bootstrap, minting requires a key.
	code, _ = doReq(t, app, "POST", "/api/admin/keys", `{"workspace":"beta"}`, nil)
	if code != 401 {
		t.Fatalf("second mint without key should be 401, got %d", code)
	}
	code, out = doReq(t, app, "POST", "/api/admin/keys", `{"workspace":"beta"}`, authA)
	if code != 201 {
		t.Fatalf("mint with key: code=%d out=%v", code, out)
	}
	keyB := out["key"].(string)
	authB := map[string]string{"Authorization": "Bearer " + keyB}

	// Alpha captures X; beta cannot see it.
	code, out = doReq(t, app, "POST", "/api/capture",
		`{"url":"https://ws.example/x","title":"X","description":"dx"}`, authA)
	if code != 201 {
		t.Fatalf("alpha capture: code=%d out=%v", code, out)
	}
	_, list := doReq(t, app, "GET", "/api/bookmarks", "", authB)
	if list["total"] != float64(0) {
		t.Fatalf("beta must not see alpha's bookmark, total=%v", list["total"])
	}

	// Beta captures the same URL: shared corpus links it in.
	code, out = doReq(t, app, "POST", "/api/capture",
		`{"url":"https://ws.example/x","title":"X","description":"dx"}`, authB)
	if code != 200 {
		t.Fatalf("beta recapture of shared URL: code=%d out=%v", code, out)
	}
	_, list = doReq(t, app, "GET", "/api/bookmarks", "", authB)
	if list["total"] != float64(1) {
		t.Fatalf("beta should see the linked bookmark, total=%v", list["total"])
	}

	// Alpha captures Y; beta still sees only X.
	_, _ = doReq(t, app, "POST", "/api/capture",
		`{"url":"https://ws.example/y","title":"Y","description":"dy"}`, authA)
	_, list = doReq(t, app, "GET", "/api/bookmarks", "", authB)
	if list["total"] != float64(1) {
		t.Fatalf("beta isolation broken, total=%v", list["total"])
	}
	_, list = doReq(t, app, "GET", "/api/bookmarks", "", authA)
	if list["total"] != float64(2) {
		t.Fatalf("alpha should see both, total=%v", list["total"])
	}

	// Wrong key refuses; key listing shows metadata only.
	code, _ = doReq(t, app, "GET", "/api/bookmarks", "", map[string]string{"Authorization": "Bearer bmk_wrong"})
	if code != 401 {
		t.Fatalf("wrong key should be 401, got %d", code)
	}
	code, out = doReq(t, app, "GET", "/api/admin/keys", "", authA)
	if code != 200 || len(out["keys"].([]interface{})) != 2 {
		t.Fatalf("key list: code=%d out=%v", code, out)
	}

	// Beta's sync dry-run counts only beta-visible rows as missing:
	// X is visible (linked), Y is not — an empty-ish file (one new URL)
	// must report missing=1, never 2.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "b.html")
	fmt.Fprint(fw, "<DL><p><DT><A HREF=\"https://ws.example/z\">Z</A></DL><p>")
	_ = mw.WriteField("dry_run", "1")
	mw.Close()
	req := httptest.NewRequest("POST", "/api/sync/netscape", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+keyB)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("beta sync: %v", err)
	}
	var syncOut map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&syncOut)
	resp.Body.Close()
	if syncOut["missing"] != float64(1) || syncOut["added"] != float64(1) {
		t.Fatalf("beta sync must only reconcile visible rows: %v", syncOut)
	}
}

// --- Slice 3c: browser-bookmark sync -------------------------------------------

func doSync(t *testing.T, app *fiber.App, html string, fields map[string]string) (int, map[string]interface{}) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "bookmarks.html")
	if err != nil {
		t.Fatalf("form file: %v", err)
	}
	if _, err := fw.Write([]byte(html)); err != nil {
		t.Fatalf("write form: %v", err)
	}
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	mw.Close()
	req := httptest.NewRequest("POST", "/api/sync/netscape", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("sync request: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode sync response: %v", err)
	}
	return resp.StatusCode, out
}

const syncFileA = `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<DL><p>
<DT><A HREF="https://a.example/1">One</A>
<DT><A HREF="https://a.example/2">Two</A>
<DT><A HREF="https://a.example/3">Three</A>
</DL><p>`

const syncFileB = `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<DL><p>
<DT><A HREF="https://a.example/2">Two</A>
<DT><A HREF="https://a.example/4">Four</A>
</DL><p>`

func TestSyncReconcileDryRunArchiveRevive(t *testing.T) {
	app := setupSlice2App(t)

	// Seed the library by importing file A through the sync endpoint itself.
	code, out := doSync(t, app, syncFileA, nil)
	if code != 200 || out["added"] != float64(3) {
		t.Fatalf("seed sync: code=%d out=%v", code, out)
	}

	// Dry-run against file B: 1 added, 1 present, 2 missing — and NO writes.
	code, out = doSync(t, app, syncFileB, map[string]string{"dry_run": "1"})
	if code != 200 || out["added"] != float64(1) || out["present"] != float64(1) || out["missing"] != float64(2) {
		t.Fatalf("dry-run counts: code=%d out=%v", code, out)
	}
	_, list := doJSON(t, app, "GET", "/api/bookmarks?per_page=50", "")
	if list["total"] != float64(3) {
		t.Fatalf("dry-run must not write; total=%v", list["total"])
	}

	// Apply with on_missing=archive: u4 added, u1+u3 archived (not deleted).
	code, out = doSync(t, app, syncFileB, map[string]string{"on_missing": "archive"})
	if code != 200 || out["added"] != float64(1) || out["missing_archived"] != float64(2) {
		t.Fatalf("apply sync: code=%d out=%v", code, out)
	}
	_, list = doJSON(t, app, "GET", "/api/bookmarks?per_page=50", "")
	if list["total"] != float64(2) {
		t.Fatalf("after archive, visible total should be 2, got %v", list["total"])
	}
	_, listAll := doJSON(t, app, "GET", "/api/bookmarks?per_page=50&archived=1", "")
	if listAll["total"] != float64(4) {
		t.Fatalf("archived=1 should show all 4, got %v", listAll["total"])
	}

	// Syncing file A again revives u1+u3; u4 becomes missing but is kept.
	code, out = doSync(t, app, syncFileA, nil)
	if code != 200 || out["revived"] != float64(2) || out["missing"] != float64(1) {
		t.Fatalf("revive sync: code=%d out=%v", code, out)
	}
	_, list = doJSON(t, app, "GET", "/api/bookmarks?per_page=50", "")
	if list["total"] != float64(4) {
		t.Fatalf("after revive, visible total should be 4, got %v", list["total"])
	}
}
