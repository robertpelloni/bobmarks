package database

import (
	"strings"

	"github.com/jmoiron/sqlx"
)

// FTS5 index over the bookmark corpus (Karakeep/Raindrop full-text parity).
// Standalone table whose rowid is bookmarks.id so the index can be rebuilt
// from either schema without virtual-table content coupling. Column mapping
// is applied at index time (see bookmarkText).

const ftsSchema = `
CREATE VIRTUAL TABLE IF NOT EXISTS bookmarks_fts USING fts5(
	url, title, body, tags,
	tokenize = 'unicode61 remove_diacritics 2'
);`

// EnsureFTS creates the FTS table and populates it when missing or stale.
// A prior partial rebuild (index row count != bookmarks row count) is
// repaired here rather than treated as ready — otherwise search silently
// loses every row the aborted rebuild never reached.
func EnsureFTS(db *sqlx.DB, isBorg bool) error {
	if _, err := db.Exec(ftsSchema); err != nil {
		return err
	}
	var indexed, total int
	if err := db.Get(&indexed, "SELECT COUNT(*) FROM bookmarks_fts"); err != nil {
		return err
	}
	if err := db.Get(&total, "SELECT COUNT(*) FROM bookmarks"); err != nil {
		return err
	}
	if indexed == total {
		return nil
	}
	return RebuildFTS(db, isBorg)
}

// RebuildFTS re-indexes every bookmark in one transaction via INSERT…SELECT.
// Row-at-a-time rebuilds abort on the first error and leave a partial index
// that FTSReady then mistakes for a healthy one; a set-based pass is atomic
// and finishes in one table scan even at 100k+ rows.
func RebuildFTS(db *sqlx.DB, isBorg bool) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec("DELETE FROM bookmarks_fts"); err != nil {
		return err
	}
	if _, err := tx.Exec(rebuildSelectSQL(isBorg)); err != nil {
		// Legacy schemas disagree on where the title lives; retry the
		// alternate column layout before giving up.
		if isBorg {
			return err
		}
		alt := legacyRebuildSelectSQL(true)
		if _, err2 := tx.Exec(alt); err2 != nil {
			return err
		}
	}
	return tx.Commit()
}

// rebuildSelectSQL maps the live schema onto the four FTS columns. Mirrors
// bookmarkText so a full rebuild and an incremental IndexBookmark agree.
func rebuildSelectSQL(isBorg bool) string {
	if isBorg {
		return `INSERT INTO bookmarks_fts(rowid, url, title, body, tags)
			SELECT id,
				COALESCE(url, ''),
				COALESCE(short_description, ''),
				COALESCE(long_description, ''),
				COALESCE(tags, '')
			FROM bookmarks`
	}
	return legacyRebuildSelectSQL(false)
}

// legacyRebuildSelectSQL covers the two legacy title layouts: page_title as
// the display title (normal Netscape-era shape) or a bare title column.
func legacyRebuildSelectSQL(useTitleColumn bool) string {
	title := "COALESCE(page_title, '')"
	if useTitleColumn {
		title = "COALESCE(title, '')"
	}
	return `INSERT INTO bookmarks_fts(rowid, url, title, body, tags)
		SELECT id,
			COALESCE(url, ''),
			` + title + `,
			COALESCE(page_description, ''),
			COALESCE(tags, '')
		FROM bookmarks`
}

// bookmarkText pulls the indexable fields for one row. Tries the Borg column
// names first, then the legacy names, so either schema indexes cleanly
// (legacy stores the title in page_title and may also carry a title column).
func bookmarkText(db *sqlx.DB, id int64, isBorg bool) (url, title, body, tags string, err error) {
	if err = db.QueryRowx("SELECT COALESCE(url,'') FROM bookmarks WHERE id = ?", id).Scan(&url); err != nil {
		return
	}
	if isBorg {
		err = db.QueryRowx(
			`SELECT COALESCE(short_description,''), COALESCE(long_description,''), COALESCE(tags,'')
			 FROM bookmarks WHERE id = ?`, id,
		).Scan(&title, &body, &tags)
		return
	}
	// Legacy: page_title/page_description are the primary title fields;
	// fall back to a title column when the legacy pair is absent.
	err = db.QueryRowx(
		`SELECT COALESCE(page_title,''), COALESCE(page_description,'') FROM bookmarks WHERE id = ?`, id,
	).Scan(&title, &body)
	if err == nil {
		return
	}
	err = db.QueryRowx(
		`SELECT COALESCE(title,''), COALESCE(page_description,'') FROM bookmarks WHERE id = ?`, id,
	).Scan(&title, &body)
	return
}

// IndexBookmark (re)indexes one bookmark. Called after every create/update so
// search stays fresh without a full rebuild.
func IndexBookmark(db *sqlx.DB, id int64, isBorg bool) error {
	url, title, body, tags, err := bookmarkText(db, id, isBorg)
	if err != nil {
		return err
	}
	if _, err := db.Exec("DELETE FROM bookmarks_fts WHERE rowid = ?", id); err != nil {
		return err
	}
	_, err = db.Exec(
		"INSERT INTO bookmarks_fts(rowid, url, title, body, tags) VALUES (?, ?, ?, ?, ?)",
		id, url, title, body, tags,
	)
	return err
}

// UnindexBookmark drops a row (hard deletes; archives keep their index entry
// because archived bookmarks still answer ?archived=1 queries).
func UnindexBookmark(db *sqlx.DB, id int64) error {
	_, err := db.Exec("DELETE FROM bookmarks_fts WHERE rowid = ?", id)
	return err
}

// MatchQuery exposes the sanitized FTS5 MATCH expression for a free-text
// query. Empty string means nothing to match.
func MatchQuery(q string) string { return ftsMatchQuery(q) }

// ftsMatchQuery turns free text into a safe MATCH expression: every token is
// quoted so user input cannot inject FTS5 operators (AND/OR/NOT/NEAR/colons).
func ftsMatchQuery(q string) string {
	fields := strings.Fields(q)
	if len(fields) == 0 {
		return ""
	}
	quoted := make([]string, 0, len(fields))
	for _, f := range fields {
		f = strings.Trim(f, `"'`)
		if f == "" {
			continue
		}
		quoted = append(quoted, `"`+strings.ReplaceAll(f, `"`, `""`)+`"`)
	}
	// Implicit AND between quoted terms — FTS5 default conjunction.
	return strings.Join(quoted, " ")
}

// SearchFTSIDs returns bookmark ids ranked by bm25 (best first) for a free-text
// query. Empty result means either no matches or the query sanitized away.
func SearchFTSIDs(db *sqlx.DB, q string, limit int) ([]int64, error) {
	mq := ftsMatchQuery(q)
	if mq == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 500
	}
	var ids []int64
	err := db.Select(&ids,
		`SELECT rowid FROM bookmarks_fts WHERE bookmarks_fts MATCH ? ORDER BY bm25(bookmarks_fts) LIMIT ?`,
		mq, limit,
	)
	return ids, err
}

// FTSReady reports whether the index exists and has rows.
func FTSReady(db *sqlx.DB) bool {
	if db == nil {
		return false
	}
	var n int
	if err := db.Get(&n, "SELECT COUNT(*) FROM bookmarks_fts"); err != nil {
		return false
	}
	return n > 0
}
