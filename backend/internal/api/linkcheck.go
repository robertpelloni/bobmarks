package api

import (
	"bobbybookmarks/internal/database"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
)

func logLinkCheckError(err error) {
	log.Printf("linkcheck: %v", err)
}

// ---------------------------------------------------------------------------
// Dead-link checker (bobmarks build slice 3b, Dec 16 2026).
//
// POST /api/linkcheck/start kicks an in-process run over the corpus
// (HEAD first, GET fallback, redirects followed): each bookmark lands in
// link_checks as alive (2xx/3xx), dead (404/410), or error (anything else,
// including timeouts and DNS failures — an unreachable host is not proof of
// a dead link, so it is never classified "dead"). One run at a time.
// GET /api/linkcheck/status reports the live run + stored totals;
// GET /api/linkcheck/dead lists the confirmed-dead; POST
// /api/bookmarks/:id/linkcheck checks a single bookmark synchronously.
// ---------------------------------------------------------------------------

func ensureLinkCheckTable() {
	_, _ = database.DB.Exec(`CREATE TABLE IF NOT EXISTS link_checks (
		bookmark_id INTEGER PRIMARY KEY,
		status TEXT,
		http_code INTEGER,
		final_url TEXT,
		error TEXT,
		checked_at DATETIME
	)`)
}

type linkResult struct {
	Status   string
	HTTPCode int
	FinalURL string
	Err      string
}

func checkOneURL(ctx context.Context, rawURL string, timeout time.Duration) linkResult {
	client := &http.Client{Timeout: timeout}
	attempt := func(method string) linkResult {
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, method, rawURL, nil)
		if err != nil {
			return linkResult{Status: "error", Err: err.Error()}
		}
		req.Header.Set("User-Agent", "bobmarks/1.5 linkcheck")
		resp, err := client.Do(req)
		if err != nil {
			return linkResult{Status: "error", Err: err.Error()}
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
		code := resp.StatusCode
		res := linkResult{HTTPCode: code, FinalURL: resp.Request.URL.String()}
		switch {
		case code == 404 || code == 410:
			res.Status = "dead"
		case code >= 200 && code < 400:
			res.Status = "alive"
		default:
			res.Status = "error"
			res.Err = fmt.Sprintf("HTTP %d", code)
		}
		return res
	}

	res := attempt(http.MethodHead)
	// Many servers refuse or mishandle HEAD; only an inconclusive HEAD
	// (error class without a definitive code) earns a GET retry.
	if res.Status == "error" && (res.HTTPCode == 405 || res.HTTPCode == 501 || res.HTTPCode == 0) {
		if getRes := attempt(http.MethodGet); getRes.HTTPCode != 0 || res.HTTPCode == 0 {
			return getRes
		}
	}
	return res
}

func storeLinkResult(bookmarkID int, res linkResult) {
	_, _ = database.DB.Exec(
		"INSERT OR REPLACE INTO link_checks (bookmark_id, status, http_code, final_url, error, checked_at) VALUES (?, ?, ?, ?, ?, ?)",
		bookmarkID, res.Status, res.HTTPCode, res.FinalURL, res.Err, time.Now().Format("2006-01-02 15:04:05"),
	)
}

// --- run state ---------------------------------------------------------------

type linkRunState struct {
	mu         sync.Mutex
	Running    bool       `json:"running"`
	Total      int        `json:"total"`
	Checked    int        `json:"checked"`
	Alive      int        `json:"alive"`
	Dead       int        `json:"dead"`
	Errors     int        `json:"errors"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

var linkRun linkRunState

func (s *linkRunState) snapshot() linkRunState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return linkRunState{Running: s.Running, Total: s.Total, Checked: s.Checked, Alive: s.Alive, Dead: s.Dead, Errors: s.Errors, StartedAt: s.StartedAt, FinishedAt: s.FinishedAt}
}

// POST /api/linkcheck/start { limit?, timeout_ms?, concurrency? }
func startLinkCheck(c *fiber.Ctx) error {
	var body struct {
		Limit       int `json:"limit"`
		TimeoutMs   int `json:"timeout_ms"`
		Concurrency int `json:"concurrency"`
	}
	_ = c.BodyParser(&body)
	if body.TimeoutMs <= 0 {
		body.TimeoutMs = 6000
	}
	if body.Concurrency <= 0 {
		body.Concurrency = 8
	}
	if body.Concurrency > 32 {
		body.Concurrency = 32
	}

	linkRun.mu.Lock()
	if linkRun.Running {
		linkRun.mu.Unlock()
		return c.Status(409).JSON(fiber.Map{"error": "a link check run is already in progress"})
	}
	linkRun.Running = true
	linkRun.Checked, linkRun.Alive, linkRun.Dead, linkRun.Errors = 0, 0, 0, 0
	now := time.Now()
	linkRun.StartedAt = &now
	linkRun.FinishedAt = nil
	linkRun.mu.Unlock()

	ensureLinkCheckTable()
	ensureTenancyTables()
	ws := currentWorkspace(c)

	go func() {
		defer func() {
			linkRun.mu.Lock()
			linkRun.Running = false
			fin := time.Now()
			linkRun.FinishedAt = &fin
			linkRun.mu.Unlock()
		}()

		var rows []struct {
			ID  int    `db:"id"`
			URL string `db:"url"`
		}
		clause, cargs := visibleClause(ws)
		q := "SELECT id, url FROM bookmarks WHERE url LIKE 'http%'" + clause + " ORDER BY id ASC"
		if body.Limit > 0 {
			q += " LIMIT " + strconv.Itoa(body.Limit)
		}
		if err := database.DB.Select(&rows, q, cargs...); err != nil {
			logLinkCheckError(err)
			return
		}
		linkRun.mu.Lock()
		linkRun.Total = len(rows)
		linkRun.mu.Unlock()

		timeout := time.Duration(body.TimeoutMs) * time.Millisecond
		sem := make(chan struct{}, body.Concurrency)
		var wg sync.WaitGroup
		for _, row := range rows {
			wg.Add(1)
			sem <- struct{}{}
			go func(id int, u string) {
				defer wg.Done()
				defer func() { <-sem }()
				res := checkOneURL(context.Background(), u, timeout)
				storeLinkResult(id, res)
				linkRun.mu.Lock()
				linkRun.Checked++
				switch res.Status {
				case "alive":
					linkRun.Alive++
				case "dead":
					linkRun.Dead++
				default:
					linkRun.Errors++
				}
				linkRun.mu.Unlock()
			}(row.ID, row.URL)
		}
		wg.Wait()
	}()

	return c.JSON(fiber.Map{"status": "started", "timeout_ms": body.TimeoutMs, "concurrency": body.Concurrency, "limit": body.Limit})
}

// GET /api/linkcheck/status
func linkCheckStatus(c *fiber.Ctx) error {
	ensureLinkCheckTable()
	stored := map[string]int{}
	rows, err := database.DB.Queryx("SELECT status, COUNT(*) AS n FROM link_checks GROUP BY status")
	if err == nil {
		for rows.Next() {
			var s string
			var n int
			if err := rows.Scan(&s, &n); err == nil {
				stored[s] = n
			}
		}
		rows.Close()
	}
	return c.JSON(fiber.Map{
		"run":    linkRun.snapshot(),
		"stored": stored,
	})
}

// GET /api/linkcheck/dead?limit=
func listDeadLinks(c *fiber.Ctx) error {
	limit, _ := strconv.Atoi(c.Query("limit", "200"))
	if limit < 1 || limit > 2000 {
		limit = 200
	}
	ensureLinkCheckTable()
	type deadRow struct {
		ID        int    `db:"id" json:"id"`
		URL       string `db:"url" json:"url"`
		Title     string `db:"title" json:"title"`
		HTTPCode  int    `db:"http_code" json:"http_code"`
		CheckedAt string `db:"checked_at" json:"checked_at"`
	}
	ensureTenancyTables()
	clause, cargs := visibleClause(currentWorkspace(c))
	var rows []deadRow
	err := database.DB.Select(&rows, `
		SELECT b.id, b.url, COALESCE(b.short_description, '') AS title, lc.http_code,
		       COALESCE(CAST(lc.checked_at AS TEXT), '') AS checked_at
		FROM link_checks lc JOIN bookmarks b ON b.id = lc.bookmark_id
		WHERE lc.status = 'dead'`+clause+` ORDER BY lc.checked_at DESC LIMIT ?`, append(cargs, limit)...)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	if rows == nil {
		rows = []deadRow{}
	}
	return c.JSON(fiber.Map{"count": len(rows), "dead": rows})
}

// POST /api/bookmarks/:id/linkcheck — synchronous single check.
func checkOneBookmark(c *fiber.Ctx) error {
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "invalid id"})
	}
	ensureTenancyTables()
	if !bookmarkVisible(currentWorkspace(c), id) {
		return c.Status(404).JSON(fiber.Map{"error": "bookmark not found"})
	}
	var rawURL string
	if err := database.DB.Get(&rawURL, "SELECT url FROM bookmarks WHERE id = ?", id); err != nil {
		return c.Status(404).JSON(fiber.Map{"error": "bookmark not found"})
	}
	if !strings.HasPrefix(rawURL, "http") {
		return c.Status(422).JSON(fiber.Map{"error": "bookmark URL is not http(s)"})
	}
	ensureLinkCheckTable()
	res := checkOneURL(c.Context(), rawURL, 8*time.Second)
	storeLinkResult(id, res)
	return c.JSON(fiber.Map{
		"id": id, "url": rawURL, "status": res.Status,
		"http_code": res.HTTPCode, "final_url": res.FinalURL, "error": res.Err,
	})
}
