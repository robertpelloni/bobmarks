package api

import (
	"bobbybookmarks/internal/database"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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
