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
