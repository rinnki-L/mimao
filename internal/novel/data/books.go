package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

// ---------------------------------------------------------------------------
// Sources (Legado raw JSON is authoritative)

func (s *Store) UpsertSource(ctx context.Context, src source.BookSource) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO novel_sources (key, name, url, type, enabled, custom_order, weight, raw_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET
			name=excluded.name, url=excluded.url, type=excluded.type,
			enabled=excluded.enabled, custom_order=excluded.custom_order,
			weight=excluded.weight, raw_json=excluded.raw_json`,
		src.Key, src.Name, src.URL, src.Type, boolInt(src.Enabled), src.CustomOrder(), src.Weight(), marshal(src.Raw))
	return err
}

func (s *Store) ListSources(ctx context.Context) ([]source.BookSource, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT raw_json, enabled FROM novel_sources ORDER BY custom_order ASC, name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []source.BookSource
	for rows.Next() {
		var raw, en string
		if err := rows.Scan(&raw, &en); err != nil {
			return nil, err
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(raw), &obj); err != nil {
			continue
		}
		src := source.FromLegado(obj)
		src.Enabled = en != "0"
		out = append(out, src)
	}
	return out, rows.Err()
}

func (s *Store) DeleteSource(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM novel_sources WHERE key = ?`, key)
	return err
}

func (s *Store) SetSourceEnabled(ctx context.Context, key string, enabled bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE novel_sources SET enabled = ? WHERE key = ?`, boolInt(enabled), key)
	return err
}

// ---------------------------------------------------------------------------
// Shelf / Collect / History (projection is written in the same function)

func (s *Store) SaveBook(ctx context.Context, book models.Summary, chapters []models.Chapter) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO novel_books (id, source_key, source_name, title, author, cover_url, book_url,
			intro, kind, last_chapter, word_count, toc_json, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id, source_key) DO UPDATE SET
			title=excluded.title, author=excluded.author, cover_url=excluded.cover_url,
			book_url=excluded.book_url, intro=excluded.intro, kind=excluded.kind,
			last_chapter=excluded.last_chapter, word_count=excluded.word_count,
			toc_json=excluded.toc_json, updated_at=excluded.updated_at`,
		book.ID, book.SourceKey, book.SourceName, book.Title, book.Author, book.CoverURL,
		book.BookURL, book.Intro, book.Kind, book.LatestChapter, book.WordCount,
		marshal(chapters), ms(time.Now()))
	return err
}

func (s *Store) Book(ctx context.Context, ref models.Ref) (models.Summary, []models.Chapter, error) {
	ref = ref.Normalized()
	var title, author, cover, bookURL, intro, kind, lastChapter, wordCount, toc string
	err := s.db.QueryRowContext(ctx, `
		SELECT title, author, cover_url, book_url, intro, kind, last_chapter, word_count, toc_json
		FROM novel_books WHERE id = ? AND source_key = ?`, ref.ID, ref.SourceKey).
		Scan(&title, &author, &cover, &bookURL, &intro, &kind, &lastChapter, &wordCount, &toc)
	if err != nil {
		return models.Summary{}, nil, err
	}
	var chapters []models.Chapter
	_ = json.Unmarshal([]byte(toc), &chapters)
	return models.Summary{
		ID: ref.ID, Title: title, Author: author, CoverURL: cover, BookURL: bookURL,
		Intro: intro, Kind: kind, LatestChapter: lastChapter, WordCount: wordCount,
		SourceName: ref.SourceName, SourceKey: ref.SourceKey,
	}, chapters, nil
}

// Collect writes the authoritative shelf row and projects it in the same call.
func (s *Store) Collect(ctx context.Context, book models.Summary, groupName, note, seriesName string) error {
	book.SourceName = orDefault(book.SourceName, models.SourceName)
	now := ms(time.Now())
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO novel_shelf (id, source_key, source_name, title, author, cover_url, book_url,
			intro, kind, last_chapter, word_count, group_name, note, series_name, starred, collected_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?)
		ON CONFLICT(id, source_key) DO UPDATE SET
			title=excluded.title, author=excluded.author, cover_url=excluded.cover_url,
			book_url=excluded.book_url, intro=excluded.intro, kind=excluded.kind,
			last_chapter=excluded.last_chapter, word_count=excluded.word_count,
			group_name=excluded.group_name, note=excluded.note, series_name=excluded.series_name,
			starred=1, collected_at=novel_shelf.collected_at`,
		book.ID, book.SourceKey, book.SourceName, book.Title, book.Author, book.CoverURL,
		book.BookURL, book.Intro, book.Kind, book.LatestChapter, book.WordCount,
		groupName, note, seriesName, now)
	if err != nil {
		return err
	}
	return s.SyncProjection(ctx, book.Ref())
}

// Uncollect keeps the shelf row with starred=0 (legado-style index row) and
// projects starred=false in the same call.
func (s *Store) Uncollect(ctx context.Context, ref models.Ref) error {
	ref = ref.Normalized()
	_, err := s.db.ExecContext(ctx, `UPDATE novel_shelf SET starred = 0 WHERE id = ? AND source_key = ?`,
		ref.ID, ref.SourceKey)
	if err != nil {
		return err
	}
	return s.SyncProjection(ctx, ref)
}

type ShelfRow struct {
	Book            models.Summary
	GroupName       string
	Note            string
	SeriesName      string
	CustomCoverPath string
	Starred         bool
	CollectedAt     time.Time
}

func (s *Store) ListShelf(ctx context.Context) ([]ShelfRow, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, source_key, source_name, title, author, cover_url, book_url, intro, kind,
			last_chapter, word_count, group_name, note, series_name, custom_cover_path, starred, collected_at
		FROM novel_shelf WHERE starred = 1 ORDER BY collected_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ShelfRow
	for rows.Next() {
		var r ShelfRow
		var starred int
		var collected int64
		if err := rows.Scan(&r.Book.ID, &r.Book.SourceKey, &r.Book.SourceName, &r.Book.Title,
			&r.Book.Author, &r.Book.CoverURL, &r.Book.BookURL, &r.Book.Intro, &r.Book.Kind,
			&r.Book.LatestChapter, &r.Book.WordCount, &r.GroupName, &r.Note, &r.SeriesName,
			&r.CustomCoverPath, &starred, &collected); err != nil {
			return nil, err
		}
		r.Starred = starred != 0
		r.CollectedAt = timeFromMS(collected)
		out = append(out, r)
	}
	return out, rows.Err()
}

// SaveProgress writes the authoritative history row and projects it in the
// same function. chapterIndex is 1-based (0 = unread), matching Flutter.
func (s *Store) SaveProgress(ctx context.Context, ref models.Ref, title, coverURL string,
	chapterIndex, chapterCount int, locator *models.Locator) error {
	ref = ref.Normalized()
	now := ms(time.Now())
	locStr := ""
	if locator != nil {
		locStr = marshal(locator)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO novel_history (book_id, source_key, title, cover_url, chapter_index,
			chapter_count, read_count, locator_json, opened_at)
		VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?)
		ON CONFLICT(book_id, source_key) DO UPDATE SET
			title=excluded.title,
			cover_url=CASE WHEN excluded.cover_url <> '' THEN excluded.cover_url ELSE novel_history.cover_url END,
			chapter_index=excluded.chapter_index,
			chapter_count=excluded.chapter_count,
			read_count=novel_history.read_count + 1,
			locator_json=excluded.locator_json,
			opened_at=excluded.opened_at`,
		ref.ID, ref.SourceKey, title, coverURL, chapterIndex, chapterCount, locStr, now)
	if err != nil {
		return err
	}
	return s.SyncProjection(ctx, ref)
}

type HistoryRow struct {
	BookID       string
	SourceKey    string
	Title        string
	CoverURL     string
	ChapterIndex int
	ChapterCount int
	ReadCount    int
	Locator      *models.Locator
	OpenedAt     time.Time
}

func (s *Store) History(ctx context.Context, ref models.Ref) (*HistoryRow, error) {
	ref = ref.Normalized()
	var row HistoryRow
	var loc string
	var opened int64
	err := s.db.QueryRowContext(ctx, `
		SELECT book_id, source_key, title, cover_url, chapter_index, chapter_count, read_count, locator_json, opened_at
		FROM novel_history WHERE book_id = ? AND source_key = ?`, ref.ID, ref.SourceKey).
		Scan(&row.BookID, &row.SourceKey, &row.Title, &row.CoverURL, &row.ChapterIndex,
			&row.ChapterCount, &row.ReadCount, &loc, &opened)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if loc != "" {
		var l models.Locator
		if json.Unmarshal([]byte(loc), &l) == nil {
			row.Locator = &l
		}
	}
	row.OpenedAt = timeFromMS(opened)
	return &row, nil
}

func (s *Store) ListHistory(ctx context.Context, limit int) ([]HistoryRow, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT book_id, source_key, title, cover_url, chapter_index, chapter_count, read_count, locator_json, opened_at
		FROM novel_history ORDER BY opened_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HistoryRow
	for rows.Next() {
		var r HistoryRow
		var loc string
		var opened int64
		if err := rows.Scan(&r.BookID, &r.SourceKey, &r.Title, &r.CoverURL, &r.ChapterIndex,
			&r.ChapterCount, &r.ReadCount, &loc, &opened); err != nil {
			return nil, err
		}
		if loc != "" {
			var l models.Locator
			if json.Unmarshal([]byte(loc), &l) == nil {
				r.Locator = &l
			}
		}
		r.OpenedAt = timeFromMS(opened)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// Bookmarks & Highlights (natural anchor keys, no auto-increment IDs)

type Bookmark struct {
	BookID       string
	SourceKey    string
	ChapterIndex int
	Paragraph    int
	CharOffset   int
	BookTitle    string
	BookAuthor   string
	BookURL      string
	ChapterName  string
	Excerpt      string
	Unresolved   bool
	CreatedAt    time.Time
}

func (b Bookmark) Key() string {
	return fmt.Sprintf("%s|%s|%d|%d|%d|%d", b.BookID, b.SourceKey, b.ChapterIndex, b.Paragraph, b.CharOffset, b.CharOffset)
}

func (s *Store) UpsertBookmark(ctx context.Context, b Bookmark) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO novel_bookmarks (book_id, source_key, chapter_index, paragraph, char_offset,
			book_title, book_author, book_url, chapter_name, excerpt, unresolved, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(book_id, source_key, chapter_index, paragraph, char_offset) DO UPDATE SET
			excerpt=excluded.excerpt, chapter_name=excluded.chapter_name,
			unresolved=excluded.unresolved, created_at=excluded.created_at`,
		b.BookID, b.SourceKey, b.ChapterIndex, b.Paragraph, b.CharOffset,
		b.BookTitle, b.BookAuthor, b.BookURL, b.ChapterName, b.Excerpt,
		boolInt(b.Unresolved), ms(b.CreatedAt))
	return err
}

func (s *Store) ListBookmarks(ctx context.Context, bookID string) ([]Bookmark, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT book_id, source_key, chapter_index, paragraph, char_offset, book_title,
			book_author, book_url, chapter_name, excerpt, unresolved, created_at
		FROM novel_bookmarks WHERE book_id = ? ORDER BY chapter_index, paragraph, char_offset`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Bookmark
	for rows.Next() {
		var b Bookmark
		var unresolved int
		var created int64
		if err := rows.Scan(&b.BookID, &b.SourceKey, &b.ChapterIndex, &b.Paragraph, &b.CharOffset,
			&b.BookTitle, &b.BookAuthor, &b.BookURL, &b.ChapterName, &b.Excerpt, &unresolved, &created); err != nil {
			return nil, err
		}
		b.Unresolved = unresolved != 0
		b.CreatedAt = timeFromMS(created)
		out = append(out, b)
	}
	return out, rows.Err()
}

type Highlight struct {
	BookID       string
	SourceKey    string
	ChapterIndex int
	Paragraph    int
	StartOffset  int
	EndOffset    int
	BookTitle    string
	BookAuthor   string
	BookURL      string
	ChapterName  string
	StyleJSON    string
	Note         string
	Unresolved   bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (h Highlight) Key() string {
	return fmt.Sprintf("%s|%s|%d|%d|%d|%d", h.BookID, h.SourceKey, h.ChapterIndex, h.Paragraph, h.StartOffset, h.EndOffset)
}

func (h Highlight) ContentSignature() string { return h.StyleJSON + "\x00" + h.Note }

func (s *Store) UpsertHighlight(ctx context.Context, h Highlight) error {
	if h.StyleJSON == "" {
		h.StyleJSON = "{}"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO novel_highlights (book_id, source_key, chapter_index, paragraph, start_offset, end_offset,
			book_title, book_author, book_url, chapter_name, style_json, note, unresolved, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(book_id, source_key, chapter_index, paragraph, start_offset, end_offset) DO UPDATE SET
			style_json=excluded.style_json, note=excluded.note,
			unresolved=excluded.unresolved, updated_at=excluded.updated_at`,
		h.BookID, h.SourceKey, h.ChapterIndex, h.Paragraph, h.StartOffset, h.EndOffset,
		h.BookTitle, h.BookAuthor, h.BookURL, h.ChapterName, h.StyleJSON, h.Note,
		boolInt(h.Unresolved), ms(h.CreatedAt), ms(h.UpdatedAt))
	return err
}

func (s *Store) ListHighlights(ctx context.Context, bookID string) ([]Highlight, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT book_id, source_key, chapter_index, paragraph, start_offset, end_offset,
			book_title, book_author, book_url, chapter_name, style_json, note, unresolved, created_at, updated_at
		FROM novel_highlights WHERE book_id = ? ORDER BY chapter_index, paragraph, start_offset`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Highlight
	for rows.Next() {
		var h Highlight
		var unresolved int
		var created, updated int64
		if err := rows.Scan(&h.BookID, &h.SourceKey, &h.ChapterIndex, &h.Paragraph, &h.StartOffset,
			&h.EndOffset, &h.BookTitle, &h.BookAuthor, &h.BookURL, &h.ChapterName, &h.StyleJSON,
			&h.Note, &unresolved, &created, &updated); err != nil {
			return nil, err
		}
		h.Unresolved = unresolved != 0
		h.CreatedAt, h.UpdatedAt = timeFromMS(created), timeFromMS(updated)
		out = append(out, h)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// Auxiliary tables

func (s *Store) AddSearchKeyword(ctx context.Context, keyword string) error {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO novel_search_history (keyword, used_at) VALUES (?, ?)
		ON CONFLICT(keyword) DO UPDATE SET used_at = excluded.used_at`, keyword, ms(time.Now()))
	return err
}

func (s *Store) SearchKeywords(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT keyword FROM novel_search_history ORDER BY used_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) AddSeries(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO novel_series (name, created_at) VALUES (?, ?)`, name, ms(time.Now()))
	return err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}
