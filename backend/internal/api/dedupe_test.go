package api

import (
	"bobbybookmarks/internal/database"
	"fmt"
	"testing"
)

func TestNormalizeURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://Example.COM/Path/", "https://example.com/Path"},
		{"http://example.com:80/a", "http://example.com/a"},
		{"https://example.com:443/a", "https://example.com/a"},
		{"https://example.com/a?utm_source=x&id=7", "https://example.com/a?id=7"},
		{"https://example.com/a?b=2&a=1", "https://example.com/a?a=1&b=2"},
		{"https://example.com/a#frag", "https://example.com/a"},
		{"https://example.com/", "https://example.com/"},
		{"example.com/x", "https://example.com/x"},
		{"", ""},
	}
	for _, c := range cases {
		if got := normalizeURL(c.in); got != c.want {
			t.Errorf("normalizeURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestDeduplicateBookmarksReal(t *testing.T) {
	app := setupSlice2App(t)

	urls := []string{
		"https://example.com/a",
		"https://EXAMPLE.com/a/", // same after normalize — must be marked
		"https://example.com/a?utm_source=tw", // same after normalize
		"https://example.com/b",
	}
	for i, u := range urls {
		// Borg schema (the live corpus) keys research_level, not research_status.
		if _, err := database.DB.Exec(
			"INSERT INTO bookmarks (url, research_level) VALUES (?, 'heuristic')", u,
		); err != nil {
			t.Fatalf("seed %d: %v", i, err)
		}
	}

	code, out := doJSON(t, app, "POST", "/api/bookmarks/deduplicate", "")
	if code != 200 {
		t.Fatalf("dedupe code=%d out=%v", code, out)
	}
	if out["status"] != "ok" {
		t.Fatalf("status=%v", out["status"])
	}
	// scanned=4, unique_urls=2 (a + b), marked=2, unmarked=0
	if fmt.Sprintf("%v", out["scanned"]) != "4" {
		t.Fatalf("scanned=%v", out["scanned"])
	}
	if fmt.Sprintf("%v", out["unique_urls"]) != "2" {
		t.Fatalf("unique_urls=%v", out["unique_urls"])
	}
	if fmt.Sprintf("%v", out["marked"]) != "2" {
		t.Fatalf("marked=%v", out["marked"])
	}

	// Earliest id survives; later normalized-equal rows are flagged.
	var dups int
	_ = database.DB.Get(&dups, "SELECT COUNT(*) FROM bookmarks WHERE is_duplicate = 1")
	if dups != 2 {
		t.Fatalf("is_duplicate=1 count=%d, want 2", dups)
	}
	var survivor int
	_ = database.DB.Get(&survivor, "SELECT is_duplicate FROM bookmarks WHERE url = ?", "https://example.com/a")
	if survivor != 0 {
		t.Fatalf("earliest row must stay canonical, is_duplicate=%d", survivor)
	}

	// Re-run is idempotent: nothing new marked, nothing unmarked.
	code, out = doJSON(t, app, "POST", "/api/bookmarks/deduplicate", "")
	if code != 200 {
		t.Fatalf("re-run code=%d", code)
	}
	if fmt.Sprintf("%v", out["marked"]) != "0" || fmt.Sprintf("%v", out["unmarked"]) != "0" {
		t.Fatalf("re-run not idempotent: %v", out)
	}
}

func TestUnimplementedStubsAreHonest(t *testing.T) {
	app := setupSlice2App(t)
	for _, path := range []string{
		"/api/research/start",
		"/api/research/stop",
		"/api/categories/refresh",
	} {
		code, out := doJSON(t, app, "POST", path, "")
		if code != 501 {
			t.Fatalf("%s: code=%d out=%v, want 501 (silent no-op would be 200)", path, code, out)
		}
		if out["status"] != "not_implemented" {
			t.Fatalf("%s: status=%v", path, out["status"])
		}
	}
}
