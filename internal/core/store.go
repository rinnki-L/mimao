// Package core holds the shared contracts of the MyGo rewrite of mimao.
// It must never import any module package.
package core

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// MediaType identifies the owning module of a unified library entry.
type MediaType string

const (
	MediaComic MediaType = "comic"
	MediaMusic MediaType = "music"
	MediaNovel MediaType = "novel"
)

// MediaRef is the unified bookshelf projection row. Each module's own tables
// are authoritative; this row is a read-only projection for the shell.
type MediaRef struct {
	ID           string
	MediaType    MediaType
	SourceName   string
	Title        string
	CoverURL     string
	LastOpenedAt time.Time
	CreatedAt    time.Time
	ProgressText string
	Starred      bool
	Payload      string
}

// Store opens the shared SQLite database and owns migrations for core tables.
type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS app_settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS media_entries (
	id             TEXT NOT NULL,
	media_type     TEXT NOT NULL,
	source_name    TEXT NOT NULL,
	title          TEXT NOT NULL DEFAULT '',
	cover_url      TEXT NOT NULL DEFAULT '',
	last_opened_at INTEGER NOT NULL DEFAULT 0,
	created_at     INTEGER NOT NULL DEFAULT 0,
	progress_text  TEXT NOT NULL DEFAULT '',
	starred        INTEGER NOT NULL DEFAULT 0,
	payload        TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (id, media_type, source_name)
);
CREATE INDEX IF NOT EXISTS idx_media_entries_type
	ON media_entries (media_type, last_opened_at DESC);
`

// OpenStore opens (or creates) the SQLite database at path. Use ":memory:" for tests.
func OpenStore(path string) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("core: create db dir: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("core: open db: %w", err)
	}
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"PRAGMA busy_timeout = 5000",
		"PRAGMA foreign_keys = ON",
		"PRAGMA journal_mode = WAL",
	} {
		if _, err := db.Exec(pragma); err != nil && path != ":memory:" {
			_ = db.Close()
			return nil, fmt.Errorf("core: %s: %w", pragma, err)
		}
	}
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("core: migrate: %w", err)
	}
	return &Store{db: db}, nil
}

// DB exposes the underlying connection for module-owned tables.
func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) Close() error { return s.db.Close() }

// GetSetting returns a key/value setting.
func (s *Store) GetSetting(key string) (string, bool, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

// SetSetting writes a key/value setting.
func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(
		`INSERT INTO app_settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// UpsertMediaEntry projects a module's authoritative row into the unified shelf.
func (s *Store) UpsertMediaEntry(ctx context.Context, ref MediaRef) error {
	if ref.ID == "" || ref.SourceName == "" || ref.MediaType == "" {
		return fmt.Errorf("core: media entry needs id, media_type and source_name")
	}
	var lastOpened, created int64
	if !ref.LastOpenedAt.IsZero() {
		lastOpened = ref.LastOpenedAt.UnixMilli()
	}
	if !ref.CreatedAt.IsZero() {
		created = ref.CreatedAt.UnixMilli()
	} else {
		created = time.Now().UnixMilli()
	}
	starred := 0
	if ref.Starred {
		starred = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO media_entries
			(id, media_type, source_name, title, cover_url, last_opened_at, created_at, progress_text, starred, payload)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id, media_type, source_name) DO UPDATE SET
			title = excluded.title,
			cover_url = excluded.cover_url,
			last_opened_at = excluded.last_opened_at,
			created_at = media_entries.created_at,
			progress_text = excluded.progress_text,
			starred = excluded.starred,
			payload = excluded.payload`,
		ref.ID, string(ref.MediaType), ref.SourceName, ref.Title, ref.CoverURL,
		lastOpened, created, ref.ProgressText, starred, ref.Payload)
	return err
}

// SyncMediaEntry is the projection entry point used by module persistence hooks.
func (s *Store) SyncMediaEntry(ctx context.Context, ref MediaRef) error {
	return s.UpsertMediaEntry(ctx, ref)
}

// DeleteMediaEntry removes a projection row.
func (s *Store) DeleteMediaEntry(ctx context.Context, id string, mt MediaType, sourceName string) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM media_entries WHERE id = ? AND media_type = ? AND source_name = ?`,
		id, string(mt), sourceName)
	return err
}

// ListMediaEntries returns projection rows for a module ordered by last opened.
func (s *Store) ListMediaEntries(ctx context.Context, mt MediaType) ([]MediaRef, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, media_type, source_name, title, cover_url, last_opened_at, created_at, progress_text, starred, payload
		FROM media_entries WHERE media_type = ? ORDER BY last_opened_at DESC`, string(mt))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MediaRef
	for rows.Next() {
		var r MediaRef
		var mtStr string
		var lastOpened, created int64
		var starred int
		if err := rows.Scan(&r.ID, &mtStr, &r.SourceName, &r.Title, &r.CoverURL,
			&lastOpened, &created, &r.ProgressText, &starred, &r.Payload); err != nil {
			return nil, err
		}
		r.MediaType = MediaType(mtStr)
		r.Starred = starred != 0
		if lastOpened > 0 {
			r.LastOpenedAt = time.UnixMilli(lastOpened)
		}
		if created > 0 {
			r.CreatedAt = time.UnixMilli(created)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
