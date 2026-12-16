package api

import (
	"bobbybookmarks/internal/database"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

// TestAtlasSummaryRealSchema is the regression test for the silent-empty
// layers bug fixed Dec 16, 2026: the summary query used to join layers on
// (id, slug, layer_id) — columns that do not exist in the real atlas.db —
// the error was swallowed, and layers returned [] while counts stayed
// right. This fixture uses the REAL atlas.db schema verbatim (layers:
// name/emoji/sort_order/is_canonical/description/subtitle;
// layer_membership keyed by layer NAME), so the class can't come back.
func TestAtlasSummaryRealSchema(t *testing.T) {
	app := setupSlice2App(t)

	atlas, err := sqlx.Connect("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open atlas fixture: %v", err)
	}
	defer atlas.Close()
	atlas.SetMaxOpenConns(1)
	_, err = atlas.Exec(`
		CREATE TABLE entries (id INTEGER, url TEXT, page_title TEXT, short_description TEXT,
			long_description TEXT, main_features TEXT, tags TEXT, owner TEXT, repo TEXT,
			is_github INTEGER, innovation_raw REAL, innovation REAL, quality REAL,
			signal REAL, is_standout INTEGER, verdict TEXT, created_at TEXT);
		CREATE TABLE layers (name TEXT, emoji TEXT, sort_order INTEGER,
			is_canonical INTEGER, description TEXT, subtitle TEXT);
		CREATE TABLE layer_membership (entry_id INTEGER, layer TEXT, subcategory TEXT,
			is_primary INTEGER, match_score REAL);
		INSERT INTO entries (id, url) VALUES (1, 'https://a.example'), (2, 'https://b.example'), (3, 'https://c.example');
		INSERT INTO layers (name, sort_order, is_canonical) VALUES
			('Agent Orchestration & Workflow', 1, 1),
			('Memory & Persistence Architecture', 3, 1),
			('Empty Layer', 9, 0);
		INSERT INTO layer_membership (entry_id, layer, is_primary) VALUES
			(1, 'Agent Orchestration & Workflow', 1),
			(2, 'Agent Orchestration & Workflow', 0),
			(3, 'Memory & Persistence Architecture', 1);
	`)
	if err != nil {
		t.Fatalf("seed atlas fixture: %v", err)
	}
	prev := database.AtlasDB
	database.AtlasDB = atlas
	defer func() { database.AtlasDB = prev }()

	req := httptest.NewRequest("GET", "/api/atlas/summary", nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("summary request: %v", err)
	}
	defer resp.Body.Close()
	var out struct {
		TotalEntries int `json:"total_entries"`
		TotalLayers  int `json:"total_layers"`
		Layers       []struct {
			Name  string `json:"name"`
			Slug  string `json:"slug"`
			Count int    `json:"count"`
		} `json:"layers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	if out.TotalEntries != 3 || out.TotalLayers != 3 {
		t.Fatalf("totals wrong: %+v", out)
	}
	if len(out.Layers) != 3 {
		t.Fatalf("layers must be populated (the bug returned []), got %d", len(out.Layers))
	}
	if out.Layers[0].Name != "Agent Orchestration & Workflow" || out.Layers[0].Count != 2 {
		t.Fatalf("top layer wrong: %+v", out.Layers[0])
	}
	if out.Layers[0].Slug != "agent-orchestration-workflow" {
		t.Fatalf("slug wrong: %q", out.Layers[0].Slug)
	}
	sum := 0
	for _, l := range out.Layers {
		sum += l.Count
	}
	if sum != 3 {
		t.Fatalf("per-layer counts must sum to total memberships (3), got %d", sum)
	}
	// The zero-membership layer survives the LEFT JOIN with count 0.
	if out.Layers[2].Name != "Empty Layer" || out.Layers[2].Count != 0 {
		t.Fatalf("empty layer wrong: %+v", out.Layers[2])
	}
}

func TestBorgSchemaEndpointsAndSkillEngine(t *testing.T) {
	db, err := sqlx.Connect("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("failed opening in-memory sqlite: %v", err)
	}
	defer db.Close()

	database.DB = db
	database.BorgDB = db
	database.AtlasDB = nil
	database.CatalogDB = nil

	database.EnsureSchema()
	if !database.IsBorgSchema {
		t.Fatalf("expected IsBorgSchema=true after EnsureSchema on fresh DB")
	}
	if err := database.InitSkillEngine(db.DB); err != nil {
		t.Fatalf("InitSkillEngine failed: %v", err)
	}

	_, err = db.Exec(`
		INSERT INTO bookmarks (url, category, short_description, tags, research_level, innovation_score)
		VALUES ('https://github.com/example/agent-tool', 'AI Agents', 'Autonomous test harness', 'agents,mcp,go', 'borg', 92)
	`)
	if err != nil {
		t.Fatalf("insert bookmark failed: %v", err)
	}

	_, err = db.Exec(`
		INSERT INTO skill_executions (skill_name, strategy, execution_count, success_count, win_rate, status)
		VALUES ('github_repo', 'ast_readme_extract', 10, 9, 0.9, 'active')
	`)
	if err != nil {
		t.Fatalf("insert skill_execution failed: %v", err)
	}

	app := fiber.New()
	RegisterRoutes(app)

	for _, path := range []string{
		"/api/analytics/summary",
		"/api/analytics/categories",
		"/api/analytics/tags",
		"/api/analytics/graph",
		"/api/bookmarks?q=agent",
		"/api/live-feed",
		"/api/skills",
	} {
		req := httptest.NewRequest("GET", path, nil)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("GET %s error: %v", path, err)
		}
		if resp.StatusCode != 200 {
			t.Fatalf("GET %s expected 200, got %d", path, resp.StatusCode)
		}
	}

	req := httptest.NewRequest("GET", "/api/analytics/summary", nil)
	resp, _ := app.Test(req, -1)
	var summary map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&summary); err != nil {
		t.Fatalf("decode summary failed: %v", err)
	}
	if int(summary["total"].(float64)) != 1 {
		t.Fatalf("expected total=1, got %v", summary["total"])
	}
}

func TestLiveRealDatabasesIntegration(t *testing.T) {
	database.InitDB()
	database.EnsureSchema()

	app := fiber.New()
	RegisterRoutes(app)

	for _, path := range []string{
		"/api/analytics/summary",
		"/api/analytics/timeline",
		"/api/analytics/categories",
		"/api/analytics/tags",
		"/api/analytics/graph",
		"/api/analytics/nebula",
		"/api/live-feed",
		"/api/system/logs",
		"/api/battle-cards",
		"/api/bookmarks?limit=5&q=mcp",
		"/api/research/status",
		"/api/skills",
		"/api/atlas/summary",
	} {
		req := httptest.NewRequest("GET", path, nil)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("GET %s error: %v", path, err)
		}
		if resp.StatusCode != 200 {
			t.Fatalf("GET %s expected 200, got %d", path, resp.StatusCode)
		}
	}

	req := httptest.NewRequest("GET", "/api/analytics/summary", nil)
	resp, _ := app.Test(req, -1)
	var summary map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&summary)
	t.Logf("Live DB summary: total=%v, clusters=%v, atlas_entries=%v, mcp_catalog_entries=%v",
		summary["total"], summary["clusters"], summary["atlas_entries"], summary["mcp_catalog_entries"])
}

