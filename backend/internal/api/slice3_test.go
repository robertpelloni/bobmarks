package api

import (
	"bobbybookmarks/internal/database"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
