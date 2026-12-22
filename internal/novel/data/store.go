// Package data owns the novel module's SQLite tables. Internal tables are
// authoritative; core.media_entries is only a projection written in the same
// function as each persistent shelf/history mutation.
package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/models"
)

const schema = `
CREATE TABLE IF NOT EXISTS novel_sources (
	key           TEXT PRIMARY KEY,
	name          TEXT NOT NULL DEFAULT '',
	url           TEXT NOT NULL DEFAULT '',
	type          INTEGER NOT NULL DEFAULT 0,
	enabled       INTEGER NOT NULL DEFAULT 1,
	custom_order  INTEGER NOT NULL DEFAULT 0,
	weight        INTEGER NOT NULL DEFAULT 0,
	raw_json      TEXT NOT NULL DEFAULT '{}'
);
CREATE TABLE IF NOT EXISTS novel_books (
	id            TEXT NOT NULL,
	source_key    TEXT NOT NULL DEFAULT '',
	source_name   TEXT NOT NULL DEFAULT 'legado',
	title         TEXT NOT NULL DEFAULT '',
	author        TEXT NOT NULL DEFAULT '',
	cover_url     TEXT NOT NULL DEFAULT '',
	book_url      TEXT NOT NULL DEFAULT '',
	intro         TEXT NOT NULL DEFAULT '',
	kind          TEXT NOT NULL DEFAULT '',
	last_chapter  TEXT NOT NULL DEFAULT '',
	word_count    TEXT NOT NULL DEFAULT '',
	toc_json      TEXT NOT NULL DEFAULT '[]',
	updated_at    INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (id, source_key)
);
CREATE TABLE IF NOT EXISTS novel_shelf (
	id            TEXT NOT NULL,
	source_key    TEXT NOT NULL DEFAULT '',
	source_name   TEXT NOT NULL DEFAULT 'legado',
	title         TEXT NOT NULL DEFAULT '',
	author        TEXT NOT NULL DEFAULT '',
	cover_url     TEXT NOT NULL DEFAULT '',
	book_url      TEXT NOT NULL DEFAULT '',
	intro         TEXT NOT NULL DEFAULT '',
	kind          TEXT NOT NULL DEFAULT '',
	last_chapter  TEXT NOT NULL DEFAULT '',
	word_count    TEXT NOT NULL DEFAULT '',
	group_name    TEXT NOT NULL DEFAULT '',
	note          TEXT NOT NULL DEFAULT '',
	series_name   TEXT NOT NULL DEFAULT '',
	custom_cover_path TEXT NOT NULL DEFAULT '',
	starred       INTEGER NOT NULL DEFAULT 1,
	collected_at  INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (id, source_key)
);
CREATE TABLE IF NOT EXISTS novel_history (
	book_id       TEXT NOT NULL,
	source_key    TEXT NOT NULL DEFAULT '',
	title         TEXT NOT NULL DEFAULT '',
	cover_url     TEXT NOT NULL DEFAULT '',
	chapter_index INTEGER NOT NULL DEFAULT 0,
	chapter_count INTEGER NOT NULL DEFAULT 0,
	read_count    INTEGER NOT NULL DEFAULT 1,
	locator_json  TEXT NOT NULL DEFAULT '',
	opened_at     INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (book_id, source_key)
);
CREATE TABLE IF NOT EXISTS novel_bookmarks (
	book_id       TEXT NOT NULL,
	source_key    TEXT NOT NULL DEFAULT '',
	chapter_index INTEGER NOT NULL DEFAULT 0,
	paragraph     INTEGER NOT NULL DEFAULT 0,
	char_offset   INTEGER NOT NULL DEFAULT 0,
	book_title    TEXT NOT NULL DEFAULT '',
	book_author   TEXT NOT NULL DEFAULT '',
	book_url      TEXT NOT NULL DEFAULT '',
	chapter_name  TEXT NOT NULL DEFAULT '',
	excerpt       TEXT NOT NULL DEFAULT '',
	unresolved    INTEGER NOT NULL DEFAULT 0,
	created_at    INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (book_id, source_key, chapter_index, paragraph, char_offset)
);
CREATE TABLE IF NOT EXISTS novel_highlights (
	book_id       TEXT NOT NULL,
	source_key    TEXT NOT NULL DEFAULT '',
	chapter_index INTEGER NOT NULL DEFAULT 0,
	paragraph     INTEGER NOT NULL DEFAULT 0,
	start_offset  INTEGER NOT NULL DEFAULT 0,
	end_offset    INTEGER NOT NULL DEFAULT 0,
	book_title    TEXT NOT NULL DEFAULT '',
	book_author   TEXT NOT NULL DEFAULT '',
	book_url      TEXT NOT NULL DEFAULT '',
	chapter_name  TEXT NOT NULL DEFAULT '',
	style_json    TEXT NOT NULL DEFAULT '{}',
	note          TEXT NOT NULL DEFAULT '',
	unresolved    INTEGER NOT NULL DEFAULT 0,
	created_at    INTEGER NOT NULL DEFAULT 0,
	updated_at    INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (book_id, source_key, chapter_index, paragraph, start_offset, end_offset)
);
CREATE TABLE IF NOT EXISTS novel_local_books (
	id            TEXT PRIMARY KEY,
	path          TEXT NOT NULL,
	title         TEXT NOT NULL,
	author        TEXT NOT NULL DEFAULT '',
	format        TEXT NOT NULL,
	encoding      TEXT NOT NULL DEFAULT '',
	byte_size     INTEGER NOT NULL DEFAULT 0,
	chapter_count INTEGER NOT NULL DEFAULT 0,
	toc_json      TEXT NOT NULL DEFAULT '[]',
	added_at      INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS novel_settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS novel_txt_rules (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	name       TEXT NOT NULL,
	pattern    TEXT NOT NULL,
	enabled    INTEGER NOT NULL DEFAULT 1,
	builtin    INTEGER NOT NULL DEFAULT 0,
	sort_order INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS novel_search_history (
	keyword TEXT PRIMARY KEY,
	used_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS novel_series (
	name       TEXT PRIMARY KEY,
	created_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS novel_read_records (
	device_id     TEXT NOT NULL,
	book_id       TEXT NOT NULL,
	chapter_index INTEGER NOT NULL DEFAULT 0,
	day           TEXT NOT NULL,
	book_title    TEXT NOT NULL DEFAULT '',
	chapter_name  TEXT NOT NULL DEFAULT '',
	seconds       INTEGER NOT NULL DEFAULT 0,
	first_read_at INTEGER NOT NULL DEFAULT 0,
	last_read_at  INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (device_id, book_id, chapter_index, day)
);
CREATE TABLE IF NOT EXISTS novel_tombstones (
	kind       TEXT NOT NULL,
	key        TEXT NOT NULL,
	device_id  TEXT NOT NULL DEFAULT '',
	deleted_at INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (kind, key)
);
CREATE INDEX IF NOT EXISTS idx_novel_shelf_order ON novel_shelf (starred, collected_at DESC);
CREATE INDEX IF NOT EXISTS idx_novel_history_opened ON novel_history (opened_at DESC);
`

// Store wraps the shared core Store and owns the novel tables.
type Store struct {
	core *core.Store
	db   *sql.DB
}

func New(coreStore *core.Store) (*Store, error) {
	if coreStore == nil {
		return nil, fmt.Errorf("novel/data: nil core store")
	}
	db := coreStore.DB()
	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("novel/data: migrate: %w", err)
	}
	return &Store{core: coreStore, db: db}, nil
}

func (s *Store) DB() *sql.DB       { return s.db }
func (s *Store) Core() *core.Store { return s.core }

func (s *Store) GetSetting(key string) (string, bool, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM novel_settings WHERE key = ?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	return v, err == nil, err
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO novel_settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func timeFromMS(v int64) time.Time {
	if v <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(v)
}

func marshal(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// SyncProjection recomputes the single core.media_entries row from internal
// authoritative tables (shelf + history). Called from every persistence point.
func (s *Store) SyncProjection(ctx context.Context, ref models.Ref) error {
	ref = ref.Normalized()
	var (
		title, coverURL, intro, kind, lastChapter, wordCount, bookURL, author string
		collectedAt                                                           int64
		starred                                                               int
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT title, cover_url, author, book_url, intro, kind, last_chapter, word_count, collected_at, starred
		FROM novel_shelf WHERE id = ? AND source_key = ?`, ref.ID, ref.SourceKey).
		Scan(&title, &coverURL, &author, &bookURL, &intro, &kind, &lastChapter, &wordCount, &collectedAt, &starred)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	var (
		hTitle, hCover, locatorJSON                     string
		chapterIndex, chapterCount, readCount, openedAt int64
	)
	err = s.db.QueryRowContext(ctx, `
		SELECT title, cover_url, chapter_index, chapter_count, read_count, locator_json, opened_at
		FROM novel_history WHERE book_id = ? AND source_key = ?`, ref.ID, ref.SourceKey).
		Scan(&hTitle, &hCover, &chapterIndex, &chapterCount, &readCount, &locatorJSON, &openedAt)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if title == "" {
		title = hTitle
	}
	if title == "" {
		return nil // no authoritative row: never create a ghost shelf entry
	}
	if coverURL == "" {
		coverURL = hCover
	}
	lastOpened := timeFromMS(openedAt)
	if lastOpened.IsZero() {
		lastOpened = timeFromMS(collectedAt)
	}
	if lastOpened.IsZero() {
		lastOpened = time.Now()
	}
	created := timeFromMS(collectedAt)
	if created.IsZero() {
		created = lastOpened
	}
	payload := marshal(map[string]any{
		"id": ref.ID, "sourceKey": ref.SourceKey, "sourceName": ref.SourceName,
		"title": title, "author": author, "coverUrl": coverURL, "bookUrl": bookURL,
		"intro": intro, "kind": kind, "latestChapter": lastChapter, "wordCount": wordCount,
		"chapterIndex": chapterIndex, "chapterCount": chapterCount, "readCount": readCount,
		"locator": locatorJSON,
	})
	progressText := models.UnreadText
	if openedAt > 0 {
		progressText = models.ProgressText(int(chapterIndex), int(chapterCount))
	}
	return s.core.SyncMediaEntry(ctx, core.MediaRef{
		ID:           ref.ID,
		MediaType:    core.MediaNovel,
		SourceName:   models.SourceName,
		Title:        title,
		CoverURL:     coverURL,
		LastOpenedAt: lastOpened,
		CreatedAt:    created,
		ProgressText: progressText,
		Starred:      starred != 0,
		Payload:      payload,
	})
}
