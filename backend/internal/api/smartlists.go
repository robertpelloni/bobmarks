package api

import (
	"strconv"
	"strings"

	"bobbybookmarks/internal/database"

	"github.com/gofiber/fiber/v2"
)

// Smart lists are named saved (query, category) filters. Karakeep parity
// for "smart lists" at the saved-search level: the list stays live because
// clicking it re-runs the stored filter against current bookmarks, rather
// than freezing a snapshot of ids. The rule-engine tail (auto-organize on
// write) is a later rung.

type smartList struct {
	ID        int    `db:"id" json:"id"`
	Name      string `db:"name" json:"name"`
	Query     string `db:"query" json:"query"`
	Category  string `db:"category" json:"category"`
	CreatedAt string `db:"created_at" json:"created_at"`
}

func getSmartLists(c *fiber.Ctx) error {
	var lists []smartList
	if err := database.DB.Select(&lists, "SELECT id, name, query, category, COALESCE(created_at, '') AS created_at FROM smart_lists ORDER BY name"); err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	if lists == nil {
		lists = []smartList{}
	}
	return c.JSON(lists)
}

func createSmartList(c *fiber.Ctx) error {
	var payload struct {
		Name     string `json:"name"`
		Query    string `json:"query"`
		Category string `json:"category"`
	}
	if err := c.BodyParser(&payload); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "invalid JSON body"})
	}
	name := strings.TrimSpace(payload.Name)
	if name == "" {
		return c.Status(400).JSON(fiber.Map{"error": "name is required"})
	}
	res, err := database.DB.Exec(
		"INSERT INTO smart_lists (name, query, category) VALUES (?, ?, ?)",
		name, strings.TrimSpace(payload.Query), strings.TrimSpace(payload.Category),
	)
	if err != nil {
		// UNIQUE(name) — surface a readable conflict instead of a raw SQLite error.
		return c.Status(409).JSON(fiber.Map{"error": "a smart list with that name already exists"})
	}
	id, _ := res.LastInsertId()
	var created smartList
	if err := database.DB.Get(&created,
		"SELECT id, name, query, category, COALESCE(created_at, '') AS created_at FROM smart_lists WHERE id = ?", id); err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	return c.Status(201).JSON(created)
}

func deleteSmartList(c *fiber.Ctx) error {
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil || id <= 0 {
		return c.Status(400).JSON(fiber.Map{"error": "id must be a positive integer"})
	}
	res, err := database.DB.Exec("DELETE FROM smart_lists WHERE id = ?", id)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return c.Status(404).JSON(fiber.Map{"error": "smart list not found"})
	}
	return c.JSON(fiber.Map{"status": "ok", "id": id})
}
