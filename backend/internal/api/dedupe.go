package api

import (
	"bobbybookmarks/internal/database"
	"net/url"
	"sort"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// Tracking params stripped for dedupe (mirrors deduplicator.py). Meaningful
// params (q, id, v, page, …) are kept so distinct resources stay distinct.
var trackingParams = map[string]bool{
	"utm_source": true, "utm_medium": true, "utm_campaign": true,
	"utm_term": true, "utm_content": true, "utm_id": true,
	"utm_reader": true, "utm_name": true, "utm_cid": true,
	"fbclid": true, "gclid": true, "gclsrc": true, "dclid": true,
	"msclkid": true, "adrefer": true, "ref": true, "source": true,
	"mc_cid": true, "mc_eid": true, "zanpid": true, "openid": true,
	"_ga": true, "_gid": true, "igshid": true, "yclid": true,
	"twclid": true, "li_fat_id": true, "epik": true, "rdid": true,
	"ttclid": true, "wbraid": true, "gbraid": true, "srsltid": true,
}

// normalizeURL is the Go port of deduplicator.normalize_url: lowercase
// scheme/host, drop default ports and tracking params, sort remaining query
// pairs, strip fragment and trailing slash (keep bare "/").
func normalizeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return raw
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return strings.ToLower(raw)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	// url.Parse puts host:port in Host; drop default ports explicitly.
	if u.Scheme == "http" && strings.HasSuffix(u.Host, ":80") {
		u.Host = strings.TrimSuffix(u.Host, ":80")
	}
	if u.Scheme == "https" && strings.HasSuffix(u.Host, ":443") {
		u.Host = strings.TrimSuffix(u.Host, ":443")
	}
	q := u.Query()
	for k := range q {
		if trackingParams[strings.ToLower(k)] {
			q.Del(k)
		}
	}
	if len(q) == 0 {
		u.RawQuery = ""
	} else {
		keys := make([]string, 0, len(q))
		for k := range q {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var parts []string
		for _, k := range keys {
			vals := q[k]
			sort.Strings(vals)
			for _, v := range vals {
				parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
			}
		}
		u.RawQuery = strings.Join(parts, "&")
	}
	u.Fragment = ""
	// Strip trailing slash, but keep a bare "/" path.
	if u.Path != "/" {
		u.Path = strings.TrimRight(u.Path, "/")
	}
	return u.String()
}

// deduplicateBookmarks marks later rows whose normalized URL already appeared
// on an earlier row. Re-runnable: rows that are no longer duplicates are
// unmarked. The earliest id always wins so curated metadata on the survivor
// is never discarded.
func deduplicateBookmarks(c *fiber.Ctx) error {
	type row struct {
		ID  int64  `db:"id"`
		URL string `db:"url"`
	}
	var rows []row
	if err := database.DB.Select(&rows, "SELECT id, url FROM bookmarks ORDER BY id"); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"status": "error",
			"error":  err.Error(),
		})
	}

	seen := make(map[string]int64, len(rows))
	var marked, unmarked int
	for _, r := range rows {
		key := normalizeURL(r.URL)
		if key == "" {
			continue
		}
		keeper, ok := seen[key]
		if !ok {
			seen[key] = r.ID
			// Re-runnable: a previously marked row that is now the
			// earliest match gets unmarked.
			res, err := database.DB.Exec("UPDATE bookmarks SET is_duplicate = 0 WHERE id = ? AND is_duplicate = 1", r.ID)
			if err == nil {
				if n, _ := res.RowsAffected(); n > 0 {
					unmarked++
				}
			}
			continue
		}
		_ = keeper
		res, err := database.DB.Exec("UPDATE bookmarks SET is_duplicate = 1 WHERE id = ? AND (is_duplicate = 0 OR is_duplicate IS NULL)", r.ID)
		if err == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				marked++
			}
		}
	}

	return c.JSON(fiber.Map{
		"status":         "ok",
		"scanned":        len(rows),
		"marked":         marked,
		"unmarked":       unmarked,
		"unique_urls":    len(seen),
		"duplicate_urls": len(rows) - len(seen),
	})
}
