package api

import (
	"bobbybookmarks/internal/database"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// ---------------------------------------------------------------------------
// Collections & tags management (bobmarks build slice 2, Dec 16 2026).
//
// Organization model (from the slice-1 Netscape mapping): a bookmark's
// category string is comma-joined; the FIRST segment is its collection and
// the remaining segments plus the tags field are tags. Rename/merge are
// therefore careful string surgeries:
//   - collections: rewrite the first segment only, per distinct category
//     string, so "Dev, Go" renamed Dev→Development becomes "Development, Go"
//     and never touches a tag that happens to share the name.
//   - tags: rewrite whole tokens only (case-insensitive match), in both the
//     tags field and the non-first category segments, deduping after rewrite
//     so a merge can't create "Go,Go".
// Merge is rename-into-an-existing-name; both verbs exist because the UI
// (and the user's intent) distinguishes them.
// ---------------------------------------------------------------------------

type renamePayload struct {
	From string `json:"from"`
	To   string `json:"to"`
	Into string `json:"into"`
}

func parseRename(c *fiber.Ctx) (string, string, error) {
	var body renamePayload
	if err := c.BodyParser(&body); err != nil {
		return "", "", err
	}
	to := body.To
	if to == "" {
		to = body.Into
	}
	return strings.TrimSpace(body.From), strings.TrimSpace(to), nil
}

func validOrgName(s string) bool {
	return s != "" && !strings.Contains(s, ",")
}

// rewriteCollection rewrites the first category segment from→to across all
// distinct category strings. Returns the number of bookmark rows updated.
func rewriteCollection(ws, from, to string) (int, error) {
	clause, cargs := visibleClause(ws)
	var cats []string
	err := database.DB.Select(&cats,
		"SELECT DISTINCT category FROM bookmarks WHERE (category = ? OR category LIKE ?)"+clause,
		append([]interface{}{from, from + ",%"}, cargs...)...)
	if err != nil {
		return 0, err
	}
	updated := 0
	for _, cat := range cats {
		parts := splitCSV(cat)
		if len(parts) == 0 || !strings.EqualFold(parts[0], from) {
			continue
		}
		parts[0] = to
		res, err := database.DB.Exec("UPDATE bookmarks SET category = ? WHERE category = ?"+clause,
			append([]interface{}{strings.Join(parts, ", "), cat}, cargs...)...)
		if err != nil {
			return updated, err
		}
		n, _ := res.RowsAffected()
		updated += int(n)
	}
	return updated, nil
}

func handleCollectionRewrite(c *fiber.Ctx) error {
	from, to, err := parseRename(c)
	if err != nil || !validOrgName(from) || !validOrgName(to) {
		return c.Status(400).JSON(fiber.Map{"error": "from and to are required and may not contain commas"})
	}
	if strings.EqualFold(from, to) {
		return c.Status(400).JSON(fiber.Map{"error": "from and to are the same"})
	}
	ensureTenancyTables()
	updated, err := rewriteCollection(currentWorkspace(c), from, to)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"status": "ok", "from": from, "to": to, "bookmarks_updated": updated})
}

// rewriteTag rewrites whole tag tokens from→to in the tags field and in the
// non-first category segments. Returns the number of bookmark rows updated.
func rewriteTag(ws, from, to string) (int, error) {
	var rows []struct {
		ID       int    `db:"id"`
		Category string `db:"category"`
		Tags     string `db:"tags"`
	}
	clause, cargs := visibleClause(ws)
	err := database.DB.Select(&rows,
		"SELECT id, COALESCE(category,'') AS category, COALESCE(tags,'') AS tags FROM bookmarks WHERE (tags LIKE ? OR category LIKE ?)"+clause,
		append([]interface{}{"%" + from + "%", "%" + from + "%"}, cargs...)...)
	if err != nil {
		return 0, err
	}
	updated := 0
	for _, row := range rows {
		changed := false

		newTags, hit := rewriteTokens(splitCSV(row.Tags), from, to)
		if hit {
			changed = true
		}

		catParts := splitCSV(row.Category)
		newCat := catParts
		if len(catParts) > 1 {
			rest, hit := rewriteTokens(catParts[1:], from, to)
			if hit {
				newCat = append([]string{catParts[0]}, rest...)
				changed = true
			}
		}

		if !changed {
			continue
		}
		_, err := database.DB.Exec("UPDATE bookmarks SET tags = ?, category = ? WHERE id = ?",
			strings.Join(newTags, ","), strings.Join(newCat, ", "), row.ID)
		if err != nil {
			return updated, err
		}
		updated++
	}
	return updated, nil
}

// rewriteTokens replaces tokens equal (case-insensitively) to from with to,
// then dedupes case-insensitively preserving order.
func rewriteTokens(tokens []string, from, to string) ([]string, bool) {
	hit := false
	out := []string{}
	seen := map[string]bool{}
	for _, t := range tokens {
		if strings.EqualFold(t, from) {
			t = to
			hit = true
		}
		key := strings.ToLower(t)
		if !seen[key] {
			seen[key] = true
			out = append(out, t)
		}
	}
	return out, hit
}

func handleTagRewrite(c *fiber.Ctx) error {
	from, to, err := parseRename(c)
	if err != nil || !validOrgName(from) || !validOrgName(to) {
		return c.Status(400).JSON(fiber.Map{"error": "from and to are required and may not contain commas"})
	}
	if strings.EqualFold(from, to) {
		return c.Status(400).JSON(fiber.Map{"error": "from and to are the same"})
	}
	ensureTenancyTables()
	updated, err := rewriteTag(currentWorkspace(c), from, to)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"status": "ok", "from": from, "to": to, "bookmarks_updated": updated})
}
