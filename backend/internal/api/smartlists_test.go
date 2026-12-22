package api

import (
	"strconv"
	"testing"
)

func TestSmartListCRUD(t *testing.T) {
	app := setupSlice2App(t)

	// Empty list to start.
	code, lists := doJSONList(t, app, "GET", "/api/smart-lists", "")
	if code != 200 {
		t.Fatalf("list code=%d", code)
	}
	if len(lists) != 0 {
		t.Fatalf("expected empty list, got %v", lists)
	}

	// Create.
	code, created := doJSON(t, app, "POST", "/api/smart-lists", `{"name":"MCP deep cuts","query":"mcp","category":"Connectivity"}`)
	if code != 201 {
		t.Fatalf("create code=%d out=%v", code, created)
	}
	if created["name"] != "MCP deep cuts" || created["query"] != "mcp" || created["category"] != "Connectivity" {
		t.Fatalf("created mismatch: %v", created)
	}

	// Duplicate name is a 409, not a silent overwrite.
	code, out := doJSON(t, app, "POST", "/api/smart-lists", `{"name":"MCP deep cuts","query":"x"}`)
	if code != 409 {
		t.Fatalf("duplicate code=%d out=%v", code, out)
	}

	// Missing name is a 400.
	code, out = doJSON(t, app, "POST", "/api/smart-lists", `{"query":"x"}`)
	if code != 400 {
		t.Fatalf("missing name code=%d out=%v", code, out)
	}

	// List returns what we created.
	code, lists = doJSONList(t, app, "GET", "/api/smart-lists", "")
	if code != 200 || len(lists) != 1 {
		t.Fatalf("list code=%d len=%d out=%v", code, len(lists), lists)
	}
	if lists[0]["name"] != "MCP deep cuts" {
		t.Fatalf("list row mismatch: %v", lists[0])
	}

	// Delete.
	id := int(lists[0]["id"].(float64))
	code, out = doJSON(t, app, "DELETE", "/api/smart-lists/"+strconv.Itoa(id), "")
	if code != 200 {
		t.Fatalf("delete code=%d out=%v", code, out)
	}

	// Delete again is 404 (honest, not a silent ok).
	code, out = doJSON(t, app, "DELETE", "/api/smart-lists/"+strconv.Itoa(id), "")
	if code != 404 {
		t.Fatalf("re-delete code=%d out=%v", code, out)
	}

	// Empty after delete.
	code, lists = doJSONList(t, app, "GET", "/api/smart-lists", "")
	if code != 200 || len(lists) != 0 {
		t.Fatalf("post-delete list code=%d len=%d", code, len(lists))
	}
}

func TestSmartListEmptyQueryAllowed(t *testing.T) {
	app := setupSlice2App(t)
	// A saved "everything in category X" list has an empty query — that is a
	// real filter, not a validation failure.
	code, created := doJSON(t, app, "POST", "/api/smart-lists", `{"name":"All MCP","category":"MCP"}`)
	if code != 201 {
		t.Fatalf("create code=%d out=%v", code, created)
	}
	if created["query"] != "" {
		t.Fatalf("query should default empty, got %v", created)
	}
}
