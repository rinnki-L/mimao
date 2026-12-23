package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"time"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

func itoa(n int) string { return strconv.Itoa(n) }

func decodeObject(raw string) (map[string]any, error) {
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return nil, err
	}
	return obj, nil
}

// This file exposes the narrow set of exact-value writers and single-row readers
// that the backup restore executor needs. Compared with the UI-facing writers
// (SaveProgress bumps read_count, Collect stamps collected_at=now), these methods
// write the caller-supplied values verbatim so that a restore can be undone.

// ReadRecord is one authoritative daily reading-time row.
type ReadRecord struct {
	DeviceID     string
	BookID       string
	BookTitle    string
	ChapterIndex int
	ChapterName  string
	Day          string
	Seconds      int
	FirstReadAt  time.Time
	LastReadAt   time.Time
}

func (r ReadRecord) Key() string {
	return r.DeviceID + "|" + r.BookID + "|" + itoa(r.ChapterIndex) + "|" + r.Day
}

// Tombstone records a cross-device deletion so merges stay convergent.
type Tombstone struct {
	Kind      string
	Key       string
	DeviceID  string
	DeletedAt time.Time
}

// ---------------------------------------------------------------------------
// Progress (history is authoritative)

// RestoreProgress upserts a history row with exact values (no read_count bump,
// caller-supplied opened_at) then re-projects the shelf row in the same call.
func (s *Store) RestoreProgress(ctx context.Context, ref models.Ref, title, coverURL string,
	chapterIndex, chapterCount, readCount int, locator *models.Locator, openedAt time.Time) error {
	ref = ref.Normalized()
	locStr := ""
	if locator != nil {
		locStr = marshal(locator)
	}
	if readCount < 1 {
		readCount = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO novel_history (book_id, source_key, title, cover_url, chapter_index,
			chapter_count, read_count, locator_json, opened_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(book_id, source_key) DO UPDATE SET
			title=excluded.title,
			cover_url=excluded.cover_url,
			chapter_index=excluded.chapter_index,
			chapter_count=excluded.chapter_count,
			read_count=excluded.read_count,
			locator_json=excluded.locator_json,
			opened_at=excluded.opened_at`,
		ref.ID, ref.SourceKey, title, coverURL, chapterIndex, chapterCount, readCount, locStr, ms(openedAt))
	if err != nil {
		return err
	}
	return s.SyncProjection(ctx, ref)
}

// DeleteHistory removes a history row; if a shelf row remains the projection is
// refreshed (unread), otherwise the projection row is dropped.
func (s *Store) DeleteHistory(ctx context.Context, ref models.Ref) error {
	ref = ref.Normalized()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM novel_history WHERE book_id = ? AND source_key = ?`,
		ref.ID, ref.SourceKey); err != nil {
		return err
	}
	return s.projectAfterRemoval(ctx, ref)
}

// ---------------------------------------------------------------------------
// Shelf

// ShelfRowFor returns a single shelf row, or nil when absent.
func (s *Store) ShelfRowFor(ctx context.Context, ref models.Ref) (*ShelfRow, error) {
	ref = ref.Normalized()
	var r ShelfRow
	var starred int
	var collected int64
	err := s.db.QueryRowContext(ctx, `
		SELECT id, source_key, source_name, title, author, cover_url, book_url, intro, kind,
			last_chapter, word_count, group_name, note, series_name, custom_cover_path, starred, collected_at
		FROM novel_shelf WHERE id = ? AND source_key = ?`, ref.ID, ref.SourceKey).
		Scan(&r.Book.ID, &r.Book.SourceKey, &r.Book.SourceName, &r.Book.Title, &r.Book.Author,
			&r.Book.CoverURL, &r.Book.BookURL, &r.Book.Intro, &r.Book.Kind, &r.Book.LatestChapter,
			&r.Book.WordCount, &r.GroupName, &r.Note, &r.SeriesName, &r.CustomCoverPath, &starred, &collected)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.Starred = starred != 0
	r.CollectedAt = timeFromMS(collected)
	return &r, nil
}

// RestoreShelf upserts a shelf row with exact values then re-projects it.
func (s *Store) RestoreShelf(ctx context.Context, row ShelfRow) error {
	book := row.Book
	book.SourceName = orDefault(book.SourceName, models.SourceName)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO novel_shelf (id, source_key, source_name, title, author, cover_url, book_url,
			intro, kind, last_chapter, word_count, group_name, note, series_name, custom_cover_path,
			starred, collected_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id, source_key) DO UPDATE SET
			source_name=excluded.source_name, title=excluded.title, author=excluded.author,
			cover_url=excluded.cover_url, book_url=excluded.book_url, intro=excluded.intro,
			kind=excluded.kind, last_chapter=excluded.last_chapter, word_count=excluded.word_count,
			group_name=excluded.group_name, note=excluded.note, series_name=excluded.series_name,
			custom_cover_path=excluded.custom_cover_path, starred=excluded.starred,
			collected_at=excluded.collected_at`,
		book.ID, book.SourceKey, book.SourceName, book.Title, book.Author, book.CoverURL,
		book.BookURL, book.Intro, book.Kind, book.LatestChapter, book.WordCount,
		row.GroupName, row.Note, row.SeriesName, row.CustomCoverPath, boolInt(row.Starred), ms(row.CollectedAt))
	if err != nil {
		return err
	}
	return s.SyncProjection(ctx, book.Ref())
}

// DeleteShelf removes a shelf row; if a history row remains the projection is
// refreshed, otherwise the projection row is dropped.
func (s *Store) DeleteShelf(ctx context.Context, ref models.Ref) error {
	ref = ref.Normalized()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM novel_shelf WHERE id = ? AND source_key = ?`,
		ref.ID, ref.SourceKey); err != nil {
		return err
	}
	return s.projectAfterRemoval(ctx, ref)
}

// projectAfterRemoval refreshes the projection for ref, or deletes it when no
// authoritative row (shelf or history) remains.
func (s *Store) projectAfterRemoval(ctx context.Context, ref models.Ref) error {
	ref = ref.Normalized()
	var one int
	err := s.db.QueryRowContext(ctx, `
		SELECT 1 FROM novel_shelf WHERE id = ? AND source_key = ?
		UNION ALL
		SELECT 1 FROM novel_history WHERE book_id = ? AND source_key = ? LIMIT 1`,
		ref.ID, ref.SourceKey, ref.ID, ref.SourceKey).Scan(&one)
	if err == sql.ErrNoRows {
		return s.core.DeleteMediaEntry(ctx, ref.ID, core.MediaNovel, models.SourceName)
	}
	if err != nil {
		return err
	}
	return s.SyncProjection(ctx, ref)
}

// ---------------------------------------------------------------------------
// Series

func (s *Store) RestoreSeries(ctx context.Context, name string, createdAt time.Time) error {
	if name == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO novel_series (name, created_at) VALUES (?, ?)
		ON CONFLICT(name) DO UPDATE SET created_at = excluded.created_at`, name, ms(createdAt))
	return err
}

func (s *Store) SeriesCreatedAt(ctx context.Context, name string) (time.Time, bool, error) {
	var created int64
	err := s.db.QueryRowContext(ctx, `SELECT created_at FROM novel_series WHERE name = ?`, name).Scan(&created)
	if err == sql.ErrNoRows {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	return timeFromMS(created), true, nil
}

func (s *Store) DeleteSeries(ctx context.Context, name string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM novel_series WHERE name = ?`, name)
	return err
}

// ---------------------------------------------------------------------------
// Bookmarks

// FindBookmark returns the bookmark with the same natural key, or nil.
func (s *Store) FindBookmark(ctx context.Context, b Bookmark) (*Bookmark, error) {
	var out Bookmark
	var unresolved int
	var created int64
	err := s.db.QueryRowContext(ctx, `
		SELECT book_id, source_key, chapter_index, paragraph, char_offset, book_title,
			book_author, book_url, chapter_name, excerpt, unresolved, created_at
		FROM novel_bookmarks
		WHERE book_id = ? AND source_key = ? AND chapter_index = ? AND paragraph = ? AND char_offset = ?`,
		b.BookID, b.SourceKey, b.ChapterIndex, b.Paragraph, b.CharOffset).
		Scan(&out.BookID, &out.SourceKey, &out.ChapterIndex, &out.Paragraph, &out.CharOffset,
			&out.BookTitle, &out.BookAuthor, &out.BookURL, &out.ChapterName, &out.Excerpt,
			&unresolved, &created)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out.Unresolved = unresolved != 0
	out.CreatedAt = timeFromMS(created)
	return &out, nil
}

func (s *Store) DeleteBookmark(ctx context.Context, b Bookmark) error {
	_, err := s.db.ExecContext(ctx, `
		DELETE FROM novel_bookmarks
		WHERE book_id = ? AND source_key = ? AND chapter_index = ? AND paragraph = ? AND char_offset = ?`,
		b.BookID, b.SourceKey, b.ChapterIndex, b.Paragraph, b.CharOffset)
	return err
}

// ---------------------------------------------------------------------------
// Highlights

func (s *Store) FindHighlight(ctx context.Context, h Highlight) (*Highlight, error) {
	var out Highlight
	var unresolved int
	var created, updated int64
	err := s.db.QueryRowContext(ctx, `
		SELECT book_id, source_key, chapter_index, paragraph, start_offset, end_offset,
			book_title, book_author, book_url, chapter_name, style_json, note, unresolved, created_at, updated_at
		FROM novel_highlights
		WHERE book_id = ? AND source_key = ? AND chapter_index = ? AND paragraph = ? AND start_offset = ? AND end_offset = ?`,
		h.BookID, h.SourceKey, h.ChapterIndex, h.Paragraph, h.StartOffset, h.EndOffset).
		Scan(&out.BookID, &out.SourceKey, &out.ChapterIndex, &out.Paragraph, &out.StartOffset,
			&out.EndOffset, &out.BookTitle, &out.BookAuthor, &out.BookURL, &out.ChapterName,
			&out.StyleJSON, &out.Note, &unresolved, &created, &updated)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out.Unresolved = unresolved != 0
	out.CreatedAt, out.UpdatedAt = timeFromMS(created), timeFromMS(updated)
	return &out, nil
}

func (s *Store) DeleteHighlight(ctx context.Context, h Highlight) error {
	_, err := s.db.ExecContext(ctx, `
		DELETE FROM novel_highlights
		WHERE book_id = ? AND source_key = ? AND chapter_index = ? AND paragraph = ? AND start_offset = ? AND end_offset = ?`,
		h.BookID, h.SourceKey, h.ChapterIndex, h.Paragraph, h.StartOffset, h.EndOffset)
	return err
}

// ---------------------------------------------------------------------------
// Read records

func (s *Store) UpsertReadRecord(ctx context.Context, r ReadRecord) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO novel_read_records (device_id, book_id, chapter_index, day, book_title,
			chapter_name, seconds, first_read_at, last_read_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(device_id, book_id, chapter_index, day) DO UPDATE SET
			book_title=excluded.book_title, chapter_name=excluded.chapter_name,
			seconds=excluded.seconds, first_read_at=excluded.first_read_at,
			last_read_at=excluded.last_read_at`,
		r.DeviceID, r.BookID, r.ChapterIndex, r.Day, r.BookTitle, r.ChapterName,
		r.Seconds, ms(r.FirstReadAt), ms(r.LastReadAt))
	return err
}

func (s *Store) FindReadRecord(ctx context.Context, key ReadRecord) (*ReadRecord, error) {
	var out ReadRecord
	var first, last int64
	err := s.db.QueryRowContext(ctx, `
		SELECT device_id, book_id, chapter_index, day, book_title, chapter_name, seconds,
			first_read_at, last_read_at
		FROM novel_read_records
		WHERE device_id = ? AND book_id = ? AND chapter_index = ? AND day = ?`,
		key.DeviceID, key.BookID, key.ChapterIndex, key.Day).
		Scan(&out.DeviceID, &out.BookID, &out.ChapterIndex, &out.Day, &out.BookTitle,
			&out.ChapterName, &out.Seconds, &first, &last)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out.FirstReadAt, out.LastReadAt = timeFromMS(first), timeFromMS(last)
	return &out, nil
}

func (s *Store) DeleteReadRecord(ctx context.Context, key ReadRecord) error {
	_, err := s.db.ExecContext(ctx, `
		DELETE FROM novel_read_records WHERE device_id = ? AND book_id = ? AND chapter_index = ? AND day = ?`,
		key.DeviceID, key.BookID, key.ChapterIndex, key.Day)
	return err
}

// ---------------------------------------------------------------------------
// Tombstones

func (s *Store) UpsertTombstone(ctx context.Context, t Tombstone) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO novel_tombstones (kind, key, device_id, deleted_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(kind, key) DO UPDATE SET
			device_id=excluded.device_id, deleted_at=excluded.deleted_at`,
		t.Kind, t.Key, t.DeviceID, ms(t.DeletedAt))
	return err
}

func (s *Store) FindTombstone(ctx context.Context, kind, key string) (*Tombstone, error) {
	var out Tombstone
	var deleted int64
	err := s.db.QueryRowContext(ctx, `
		SELECT kind, key, device_id, deleted_at FROM novel_tombstones WHERE kind = ? AND key = ?`,
		kind, key).Scan(&out.Kind, &out.Key, &out.DeviceID, &deleted)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out.DeletedAt = timeFromMS(deleted)
	return &out, nil
}

func (s *Store) DeleteTombstone(ctx context.Context, kind, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM novel_tombstones WHERE kind = ? AND key = ?`, kind, key)
	return err
}

// ---------------------------------------------------------------------------
// Sources / keywords / settings

// Source returns a single book source, or nil when absent.
func (s *Store) Source(ctx context.Context, key string) (*source.BookSource, error) {
	var raw, enabled string
	err := s.db.QueryRowContext(ctx, `SELECT raw_json, enabled FROM novel_sources WHERE key = ?`, key).
		Scan(&raw, &enabled)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	obj, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	src := source.FromLegado(obj)
	src.Enabled = enabled != "0"
	return &src, nil
}

func (s *Store) HasSearchKeyword(ctx context.Context, keyword string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM novel_search_history WHERE keyword = ?`, keyword).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) DeleteSearchKeyword(ctx context.Context, keyword string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM novel_search_history WHERE keyword = ?`, keyword)
	return err
}

func (s *Store) DeleteSetting(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM novel_settings WHERE key = ?`, key)
	return err
}
