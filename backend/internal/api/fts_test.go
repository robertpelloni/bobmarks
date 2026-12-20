package api

import (
	"bobbybookmarks/internal/database"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func TestFTSSearchFindsBodyAndTags(t *testing.T) {
	app := setupSlice2App(t)

	seed := []struct{ url, title, body, tags string }{
		{"https://go.dev/doc", "Go documentation", "Learn the Go programming language", "golang,docs"},
		{"https://example.com/karakeep", "Karakeep", "Self-hosted bookmark manager with AI tagging", "bookmarks,ai"},
		{"https://example.com/other", "Unrelated", "Nothing in common", "misc"},
	}
	for i, s := range seed {
		res, err := database.DB.Exec(
			"INSERT INTO bookmarks (url, short_description, long_description, tags, research_level) VALUES (?, ?, ?, ?, 'heuristic')",
			s.url, s.title, s.body, s.tags,
		)
		if err != nil {
			t.Fatalf("seed %d: %v", i, err)
		}
		id, _ := res.LastInsertId()
		if err := database.IndexBookmark(database.DB, id, database.IsBorgSchema); err != nil {
			t.Fatalf("index %d: %v", i, err)
		}
	}

	// Body text must match (this is what LIKE over short fields missed).
	code, out := doJSON(t, app, "GET", "/api/bookmarks?q=self-hosted", "")
	if code != 200 {
		t.Fatalf("search code=%d out=%v", code, out)
	}
	total := fmt.Sprintf("%v", out["total"])
	if total != "1" {
		t.Fatalf("q=self-hosted total=%v bookmarks=%v", out["total"], out["bookmarks"])
	}

	// Tags must match too.
	code, out = doJSON(t, app, "GET", "/api/bookmarks?q=golang", "")
	if code != 200 {
		t.Fatalf("tags search code=%d", code)
	}
	if fmt.Sprintf("%v", out["total"]) != "1" {
		t.Fatalf("q=golang total=%v", out["total"])
	}

	// No hit.
	code, out = doJSON(t, app, "GET", "/api/bookmarks?q=zzzznotfound", "")
	if code != 200 {
		t.Fatalf("miss search code=%d", code)
	}
	if fmt.Sprintf("%v", out["total"]) != "0" {
		t.Fatalf("q=zzzznotfound total=%v", out["total"])
	}
}

func TestFTSMatchQueryIsInjectionSafe(t *testing.T) {
	// FTS5 operators in user input must be neutralized, not executed.
	dangerous := []string{
		`" OR bookmarks_fts MATCH 'secret' --`,
		`NEAR(a b)`,
		`title:foo`,
		`a OR b`,
		`"`,
		``,
	}
	for _, d := range dangerous {
		mq := database.MatchQuery(d)
		// Empty, or a conjunction of quoted tokens. Quoted phrases cannot
		// introduce FTS5 operators — `"title:foo"` is a literal phrase, not
		// a column filter. What must never appear is an unquoted token.
		if mq != "" {
			for _, tok := range strings.Fields(mq) {
				if !strings.HasPrefix(tok, `"`) || !strings.HasSuffix(tok, `"`) || len(tok) < 2 {
					t.Fatalf("MatchQuery(%q)=%q has unquoted token %q", d, mq, tok)
				}
			}
		}
	}
	// Must not error the search endpoint either.
	app := setupSlice2App(t)
	code, _ := doJSON(t, app, "GET", "/api/bookmarks?q="+url.QueryEscape(dangerous[0]), "")
	if code != 200 {
		t.Fatalf("dangerous query code=%d", code)
	}
}

func TestFTSRanksByBM25(t *testing.T) {
	app := setupSlice2App(t)

	// Three rows: the word "zebra" is the title of one, buried in the body
	// of another, and absent from the third. bm25 must put the title hit
	// first (lower score = better).
	seeds := []struct{ url, title, body string }{
		{"https://x.test/1", "Zebra", "nothing else here"},
		{"https://x.test/2", "Other", "a long body that mentions zebra once among many other words to dilute the term frequency of the match so it ranks lower"},
		{"https://x.test/3", "Unrelated", "no match at all"},
	}
	for i, s := range seeds {
		res, err := database.DB.Exec(
			"INSERT INTO bookmarks (url, short_description, long_description, research_level) VALUES (?, ?, ?, 'heuristic')",
			s.url, s.title, s.body,
		)
		if err != nil {
			t.Fatalf("seed %d: %v", i, err)
		}
		id, _ := res.LastInsertId()
		if err := database.IndexBookmark(database.DB, id, database.IsBorgSchema); err != nil {
			t.Fatalf("index %d: %v", i, err)
		}
	}

	code, out := doJSON(t, app, "GET", "/api/bookmarks?q=zebra&per_page=10", "")
	if code != 200 {
		t.Fatalf("code=%d out=%v", code, out)
	}
	list, _ := out["bookmarks"].([]interface{})
	if len(list) != 2 {
		t.Fatalf("want 2 hits, got %d (%v)", len(list), out)
	}
	first := list[0].(map[string]interface{})
	if first["url"] != "https://x.test/1" {
		t.Fatalf("bm25 ranking: title hit should be first, got %v", first["url"])
	}
}

func TestReindexEndpoint(t *testing.T) {
	app := setupSlice2App(t)
	if _, err := database.DB.Exec(
		"INSERT INTO bookmarks (url, short_description, long_description, research_level) VALUES ('https://x.test/', 'Title here', 'Body text here', 'heuristic')",
	); err != nil {
		t.Fatalf("seed: %v", err)
	}
	code, out := doJSON(t, app, "POST", "/api/search/reindex", "")
	if code != 200 || out["status"] != "ok" {
		t.Fatalf("reindex code=%d out=%v", code, out)
	}
	if fmt.Sprintf("%v", out["indexed"]) != "1" {
		t.Fatalf("indexed=%v want 1", out["indexed"])
	}
	code, out = doJSON(t, app, "GET", "/api/bookmarks?q="+url.QueryEscape("body text"), "")
	if code != 200 || fmt.Sprintf("%v", out["total"]) != "1" {
		t.Fatalf("post-reindex search code=%d out=%v", code, out)
	}
}

// TestEnsureFTSRepairsPartialIndex guards the live failure mode: an aborted
// row-at-a-time rebuild leaves a shorter FTS table, and FTSReady(n>0) then
// hides every missing row from search. EnsureFTS must notice the gap.
func TestEnsureFTSRepairsPartialIndex(t *testing.T) {
	setupSlice2App(t)
	for _, u := range []string{"https://a.test/", "https://b.test/", "https://c.test/"} {
		if _, err := database.DB.Exec(
			"INSERT INTO bookmarks (url, short_description, long_description, research_level) VALUES (?, ?, ?, 'heuristic')",
			u, "seed "+u, "body "+u,
		); err != nil {
			t.Fatalf("seed %s: %v", u, err)
		}
	}
	if err := database.RebuildFTS(database.DB, database.IsBorgSchema); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	var full int
	if err := database.DB.Get(&full, "SELECT COUNT(*) FROM bookmarks_fts"); err != nil {
		t.Fatalf("count: %v", err)
	}
	if full != 3 {
		t.Fatalf("full index=%d want 3", full)
	}
	// Simulate the aborted rebuild: index is non-empty but short.
	if _, err := database.DB.Exec("DELETE FROM bookmarks_fts WHERE rowid = (SELECT id FROM bookmarks ORDER BY id DESC LIMIT 1)"); err != nil {
		t.Fatalf("partial: %v", err)
	}
	if err := database.EnsureFTS(database.DB, database.IsBorgSchema); err != nil {
		t.Fatalf("EnsureFTS: %v", err)
	}
	var repaired int
	if err := database.DB.Get(&repaired, "SELECT COUNT(*) FROM bookmarks_fts"); err != nil {
		t.Fatalf("count2: %v", err)
	}
	if repaired != 3 {
		t.Fatalf("repaired index=%d want 3", repaired)
	}
}
