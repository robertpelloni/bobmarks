package api

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"bobbybookmarks/internal/database"
	"bobbybookmarks/internal/models"

	"github.com/gofiber/fiber/v2"
)

// Similar-bookmark search ranks the existing embeddings table by cosine
// similarity to a seed bookmark. Query-text embedding is a separate problem
// (needs the same model that produced the stored vectors); this endpoint
// only ever compares stored vectors, so it cannot silently mix spaces.

type similarScore struct {
	id    int
	score float64
}

func decodeFloat32LE(blob []byte) []float32 {
	n := len(blob) / 4
	out := make([]float32, n)
	for i := 0; i < n; i++ {
		bits := uint32(blob[i*4]) | uint32(blob[i*4+1])<<8 | uint32(blob[i*4+2])<<16 | uint32(blob[i*4+3])<<24
		out[i] = math.Float32frombits(bits)
	}
	return out
}

func cosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		fa, fb := float64(a[i]), float64(b[i])
		dot += fa * fb
		na += fa * fa
		nb += fb * fb
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

func getSimilarBookmarks(c *fiber.Ctx) error {
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil || id <= 0 {
		return c.Status(400).JSON(fiber.Map{"error": "id must be a positive integer"})
	}
	limit, _ := strconv.Atoi(c.Query("limit", "12"))
	if limit < 1 {
		limit = 12
	}
	if limit > 50 {
		limit = 50
	}

	var seedBlob []byte
	err = database.DB.Get(&seedBlob, "SELECT vector FROM embeddings WHERE bookmark_id = ?", id)
	if err != nil {
		// Missing table or missing row: the caller asked for neighbors of
		// something with no stored vector. Say so instead of inventing an
		// unranked list.
		return c.Status(404).JSON(fiber.Map{
			"error": fmt.Sprintf("bookmark %d has no stored embedding", id),
			"code":  "no_embedding",
		})
	}
	seed := decodeFloat32LE(seedBlob)
	if len(seed) == 0 {
		return c.Status(404).JSON(fiber.Map{
			"error": fmt.Sprintf("bookmark %d has an empty embedding", id),
			"code":  "no_embedding",
		})
	}

	type idBlob struct {
		BookmarkID int    `db:"bookmark_id"`
		Vector     []byte `db:"vector"`
	}
	var rows []idBlob
	if err := database.DB.Select(&rows, "SELECT bookmark_id, vector FROM embeddings WHERE bookmark_id != ?", id); err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}

	scores := make([]similarScore, 0, len(rows))
	for _, row := range rows {
		scores = append(scores, similarScore{
			id:    row.BookmarkID,
			score: cosineSimilarity(seed, decodeFloat32LE(row.Vector)),
		})
	}
	sort.Slice(scores, func(i, j int) bool {
		if scores[i].score == scores[j].score {
			return scores[i].id < scores[j].id
		}
		return scores[i].score > scores[j].score
	})
	if len(scores) > limit {
		scores = scores[:limit]
	}

	bookmarks := make([]models.Bookmark, 0, len(scores))
	scoresOut := make([]float64, 0, len(scores))
	if len(scores) > 0 {
		ids := make([]interface{}, len(scores))
		ph := make([]string, len(scores))
		scoreByID := make(map[int]float64, len(scores))
		for i, s := range scores {
			ids[i] = s.id
			ph[i] = "?"
			scoreByID[s.id] = s.score
		}
		where := " WHERE id IN (" + strings.Join(ph, ", ") + ")"
		args := append([]interface{}{}, ids...)
		if database.IsBorgSchema {
			clause, cargs := visibleClause(currentWorkspace(c))
			where += clause
			args = append(args, cargs...)
		}
		if c.Query("archived") != "1" {
			where += " AND COALESCE(archived, 0) = 0"
		}
		proj := "SELECT * FROM bookmarks"
		if database.IsBorgSchema {
			proj = borgBookmarkProjection
		}
		var fetched []models.Bookmark
		if err := database.DB.Select(&fetched, proj+where, args...); err != nil {
			return c.Status(500).JSON(fiber.Map{"error": err.Error()})
		}
		byID := make(map[int]models.Bookmark, len(fetched))
		for _, b := range fetched {
			byID[b.ID] = b
		}
		// Keep the cosine ranking, not the SQL IN-order.
		for _, s := range scores {
			b, ok := byID[s.id]
			if !ok {
				continue
			}
			if database.IsBorgSchema {
				normalizeBorgBookmark(&b)
			}
			bookmarks = append(bookmarks, b)
			scoresOut = append(scoresOut, s.score)
		}
	}

	return c.JSON(fiber.Map{
		"bookmarks":  bookmarks,
		"scores":     scoresOut,
		"seed_id":    id,
		"limit":      limit,
		"scored_with": "cosine",
	})
}
