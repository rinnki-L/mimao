package data

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/rinnki-L/mimao/internal/core"
)

// SchemaVersion is the logical version of the comic module's internal tables.
// Tables are always created with IF NOT EXISTS so existing installations
// migrate non-destructively, matching the Flutter drift v3 migrations.
const SchemaVersion = 3

const schema = `
CREATE TABLE IF NOT EXISTS comic_sources (
	key             TEXT PRIMARY KEY,
	name            TEXT NOT NULL DEFAULT '',
	version         TEXT NOT NULL DEFAULT '',
	min_app_version TEXT NOT NULL DEFAULT '',
	url             TEXT NOT NULL DEFAULT '',
	enabled         INTEGER NOT NULL DEFAULT 1,
	script          TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS comic_favorites (
	id           TEXT NOT NULL,
	source_name  TEXT NOT NULL,
	title        TEXT NOT NULL,
	cover_url    TEXT NOT NULL DEFAULT '',
	payload      TEXT NOT NULL DEFAULT '{}',
	collected_at INTEGER NOT NULL,
	PRIMARY KEY (id, source_name)
);
CREATE TABLE IF NOT EXISTS comic_history (
	id           TEXT NOT NULL,
	source_name  TEXT NOT NULL,
	title        TEXT NOT NULL,
	cover_url    TEXT NOT NULL DEFAULT '',
	chapter_id   TEXT NOT NULL DEFAULT '',
	page         INTEGER NOT NULL DEFAULT 0,
	page_count   INTEGER NOT NULL DEFAULT 0,
	opened_at    INTEGER NOT NULL,
	PRIMARY KEY (id, source_name)
);
CREATE TABLE IF NOT EXISTS comic_chapter_cache (
	cache_key    TEXT PRIMARY KEY,
	id           TEXT NOT NULL,
	source_name  TEXT NOT NULL,
	chapter_id   TEXT NOT NULL DEFAULT '',
	file_path    TEXT NOT NULL DEFAULT '',
	images_json  TEXT NOT NULL DEFAULT '[]',
	cached_at    INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS comic_image_favorite (
	source_name    TEXT NOT NULL,
	comic_id       TEXT NOT NULL,
	chapter_id     TEXT NOT NULL,
	page           INTEGER NOT NULL,
	comic_title    TEXT NOT NULL DEFAULT '',
	chapter_title  TEXT NOT NULL DEFAULT '',
	image_url      TEXT NOT NULL DEFAULT '',
	cover_url      TEXT NOT NULL DEFAULT '',
	detail_url     TEXT NOT NULL DEFAULT '',
	page_count     INTEGER NOT NULL DEFAULT 0,
	chapter_number INTEGER NOT NULL DEFAULT 0,
	collected_at   INTEGER NOT NULL,
	PRIMARY KEY (source_name, comic_id, chapter_id, page)
);
CREATE TABLE IF NOT EXISTS comic_local (
	id           TEXT NOT NULL,
	source_name  TEXT NOT NULL,
	title        TEXT NOT NULL,
	folder_path  TEXT NOT NULL,
	cover_path   TEXT NOT NULL DEFAULT '',
	page_count   INTEGER NOT NULL DEFAULT 0,
	payload      TEXT NOT NULL DEFAULT '{}',
	imported_at  INTEGER NOT NULL,
	PRIMARY KEY (id, source_name)
);
CREATE TABLE IF NOT EXISTS comic_read_later (
	id           TEXT NOT NULL,
	source_name  TEXT NOT NULL,
	title        TEXT NOT NULL,
	cover_url    TEXT NOT NULL DEFAULT '',
	detail_url   TEXT NOT NULL DEFAULT '',
	payload      TEXT NOT NULL DEFAULT '{}',
	added_at     INTEGER NOT NULL,
	PRIMARY KEY (id, source_name)
);
CREATE TABLE IF NOT EXISTS comic_search_term (
	term        TEXT PRIMARY KEY,
	last_used_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_comic_history_opened ON comic_history (opened_at DESC);
CREATE INDEX IF NOT EXISTS idx_comic_favorites_collected ON comic_favorites (collected_at DESC);
`

// DB is a handle to the comic module's logical database. It shares the single
// SQLite connection with core.Store so authoritative writes and their media
// projection can be committed in the same transaction.
type DB struct {
	Store *core.Store
	db    *sql.DB
}

func New(store *core.Store) (*DB, error) {
	if store == nil {
		return nil, fmt.Errorf("comic/data: core store is required")
	}
	d := &DB{Store: store, db: store.DB()}
	if _, err := d.db.Exec(schema); err != nil {
		return nil, fmt.Errorf("comic/data: migrate: %w", err)
	}
	return d, nil
}

// DB exposes the underlying SQL handle for module-internal operations.
func (d *DB) DB() *sql.DB { return d.db }

func (d *DB) favorite(ctx context.Context, tx *sql.Tx, ref Ref) (*Favorite, error) {
	q := `SELECT title, cover_url, payload, collected_at FROM comic_favorites WHERE id = ? AND source_name = ?`
	var row interface {
		Scan(dest ...any) error
	}
	if tx != nil {
		row = tx.QueryRowContext(ctx, q, ref.ID, ref.SourceName)
	} else {
		row = d.db.QueryRowContext(ctx, q, ref.ID, ref.SourceName)
	}
	var f Favorite
	var at int64
	err := row.Scan(&f.Title, &f.CoverURL, &f.Payload, &at)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f.Ref, f.CollectedAt = ref, fromMillis(at)
	return &f, nil
}

func (d *DB) history(ctx context.Context, tx *sql.Tx, ref Ref) (*History, error) {
	q := `SELECT title, cover_url, chapter_id, page, page_count, opened_at FROM comic_history WHERE id = ? AND source_name = ?`
	var row interface{ Scan(dest ...any) error }
	if tx != nil {
		row = tx.QueryRowContext(ctx, q, ref.ID, ref.SourceName)
	} else {
		row = d.db.QueryRowContext(ctx, q, ref.ID, ref.SourceName)
	}
	var h History
	var at int64
	err := row.Scan(&h.Title, &h.CoverURL, &h.ChapterID, &h.Page, &h.PageCount, &at)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	h.Ref, h.OpenedAt = ref, fromMillis(at)
	return &h, nil
}

func (d *DB) local(ctx context.Context, tx *sql.Tx, ref Ref) (*LocalComic, error) {
	q := `SELECT title, folder_path, cover_path, page_count, payload, imported_at FROM comic_local WHERE id = ? AND source_name = ?`
	var row interface{ Scan(dest ...any) error }
	if tx != nil {
		row = tx.QueryRowContext(ctx, q, ref.ID, ref.SourceName)
	} else {
		row = d.db.QueryRowContext(ctx, q, ref.ID, ref.SourceName)
	}
	var l LocalComic
	var at int64
	err := row.Scan(&l.Title, &l.FolderPath, &l.CoverPath, &l.PageCount, &l.Payload, &at)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	l.Ref, l.ImportedAt = ref, fromMillis(at)
	return &l, nil
}

func toMillis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMillis(ms int64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}
