package api

import (
	"fmt"
	"math"
	"testing"

	"bobbybookmarks/internal/database"
)

// encodeFloat32LE mirrors decodeFloat32LE in similar.go so tests can seed
// exact vectors and assert ranking, not just "something came back".
func encodeFloat32LE(vals []float32) []byte {
	out := make([]byte, 4*len(vals))
	for i, v := range vals {
		bits := math.Float32bits(v)
		out[i*4] = byte(bits)
		out[i*4+1] = byte(bits >> 8)
		out[i*4+2] = byte(bits >> 16)
		out[i*4+3] = byte(bits >> 24)
	}
	return out
}

func seedEmbedding(t *testing.T, bookmarkID int64, vec []float32) {
	t.Helper()
	if _, err := database.DB.Exec(
		"INSERT INTO embeddings (bookmark_id, vector) VALUES (?, ?)",
		bookmarkID, encodeFloat32LE(vec),
	); err != nil {
		t.Fatalf("seed embedding %d: %v", bookmarkID, err)
	}
}

func ensureEmbeddingsTable(t *testing.T) {
	t.Helper()
	if _, err := database.DB.Exec(`CREATE TABLE IF NOT EXISTS embeddings (
		bookmark_id INTEGER PRIMARY KEY,
		vector BLOB NOT NULL,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		t.Fatalf("create embeddings: %v", err)
	}
}

func TestSimilarRanksByCosine(t *testing.T) {
	app := setupSlice2App(t)
	ensureEmbeddingsTable(t)

	seed := seedBookmark(t, "https://example.com/seed", "Dev", "seed", "")
	// near-duplicate direction, orthogonal, opposite
	near := seedBookmark(t, "https://example.com/near", "Dev", "near", "")
	mid := seedBookmark(t, "https://example.com/mid", "Dev", "mid", "")
	far := seedBookmark(t, "https://example.com/far", "Other", "far", "")

	seedEmbedding(t, seed, []float32{1, 0, 0, 0})
	seedEmbedding(t, near, []float32{0.9, 0.1, 0, 0})
	seedEmbedding(t, mid, []float32{0.5, 0.5, 0, 0})
	seedEmbedding(t, far, []float32{-1, 0, 0, 0})

	code, out := doJSON(t, app, "GET", fmt.Sprintf("/api/bookmarks/%d/similar?limit=10", seed), "")
	if code != 200 {
		t.Fatalf("similar: code=%d out=%v", code, out)
	}
	list, _ := out["bookmarks"].([]interface{})
	if len(list) != 3 {
		t.Fatalf("expected 3 neighbors, got %d (%v)", len(list), out)
	}
	if out["scored_with"] != "cosine" {
		t.Fatalf("scored_with=%v", out["scored_with"])
	}
	ids := make([]float64, 0, 3)
	for _, item := range list {
		m := item.(map[string]interface{})
		ids = append(ids, m["id"].(float64))
	}
	// cosine: near (~0.99) > mid (~0.71) > far (-1)
	if ids[0] != float64(near) || ids[1] != float64(mid) || ids[2] != float64(far) {
		t.Fatalf("wrong ranking: %v want [%d %d %d]", ids, near, mid, far)
	}
	scores, _ := out["scores"].([]interface{})
	if len(scores) != 3 {
		t.Fatalf("expected 3 scores, got %v", scores)
	}
	if scores[0].(float64) <= scores[1].(float64) || scores[1].(float64) <= scores[2].(float64) {
		t.Fatalf("scores not descending: %v", scores)
	}
	// Seed must not appear in its own neighbor list.
	for _, id := range ids {
		if id == float64(seed) {
			t.Fatalf("seed appeared in its own neighbor list")
		}
	}
}

func TestSimilarWithoutEmbeddingIsHonest(t *testing.T) {
	app := setupSlice2App(t)
	ensureEmbeddingsTable(t)

	orphan := seedBookmark(t, "https://example.com/orphan", "Dev", "orphan", "")
	other := seedBookmark(t, "https://example.com/other", "Dev", "other", "")
	seedEmbedding(t, other, []float32{1, 0})

	code, out := doJSON(t, app, "GET", fmt.Sprintf("/api/bookmarks/%d/similar", orphan), "")
	if code != 404 {
		t.Fatalf("expected 404 for unembedded seed, got %d %v", code, out)
	}
	if out["code"] != "no_embedding" {
		t.Fatalf("expected no_embedding code, got %v", out)
	}

	code, out = doJSON(t, app, "GET", "/api/bookmarks/999999/similar", "")
	if code != 404 {
		t.Fatalf("expected 404 for unknown id, got %d %v", code, out)
	}
}

func TestSimilarRespectsLimit(t *testing.T) {
	app := setupSlice2App(t)
	ensureEmbeddingsTable(t)

	seed := seedBookmark(t, "https://example.com/seed", "Dev", "seed", "")
	seedEmbedding(t, seed, []float32{1, 0})
	for i := 0; i < 5; i++ {
		id := seedBookmark(t, fmt.Sprintf("https://example.com/n%d", i), "Dev", fmt.Sprintf("n%d", i), "")
		seedEmbedding(t, id, []float32{1, float32(i) * 0.01})
	}

	code, out := doJSON(t, app, "GET", fmt.Sprintf("/api/bookmarks/%d/similar?limit=2", seed), "")
	if code != 200 {
		t.Fatalf("code=%d out=%v", code, out)
	}
	list, _ := out["bookmarks"].([]interface{})
	if len(list) != 2 {
		t.Fatalf("limit=2 returned %d", len(list))
	}
	if out["limit"].(float64) != 2 {
		t.Fatalf("limit echo=%v", out["limit"])
	}
}

func TestSimilarDecodeRoundtrip(t *testing.T) {
	in := []float32{0.25, -1.5, 3.25, 0}
	out := decodeFloat32LE(encodeFloat32LE(in))
	if len(out) != len(in) {
		t.Fatalf("len %d != %d", len(out), len(in))
	}
	for i := range in {
		if out[i] != in[i] {
			t.Fatalf("dim %d: %v != %v", i, out[i], in[i])
		}
	}
	// cosine of a vector with itself is 1
	if got := cosineSimilarity(in, in); math.Abs(got-1) > 1e-6 {
		t.Fatalf("self-cosine=%v", got)
	}
}
