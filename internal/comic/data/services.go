package data

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/rinnki-L/mimao/internal/comic/engine"
)

// CollectService owns comic_favorites. Removing a favorite keeps the internal
// row's starred=false semantics by deleting the row and re-projecting with
// fallback metadata (history remains authoritative if present).
type CollectService struct {
	db *DB
}

func NewCollectService(db *DB) *CollectService { return &CollectService{db: db} }

func (s *CollectService) Collect(ctx context.Context, ref Ref, title, coverURL, payload string, at time.Time) error {
	if ref.ID == "" || ref.SourceName == "" || title == "" {
		return errors.New("comic/data: collect needs id, sourceName and title")
	}
	if payload == "" {
		payload = "{}"
	}
	if at.IsZero() {
		at = time.Now()
	}
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `
		INSERT INTO comic_favorites (id, source_name, title, cover_url, payload, collected_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(id, source_name) DO UPDATE SET
			title = excluded.title,
			cover_url = excluded.cover_url,
			payload = excluded.payload,
			collected_at = excluded.collected_at`,
		ref.ID, ref.SourceName, title, coverURL, payload, toMillis(at))
	if err != nil {
		return err
	}
	if err := syncProjectionTx(ctx, tx, s.db, ref, Fallback{}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *CollectService) Remove(ctx context.Context, ref Ref) error {
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	existing, err := s.db.favorite(ctx, tx, ref)
	if err != nil || existing == nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM comic_favorites WHERE id = ? AND source_name = ?`,
		ref.ID, ref.SourceName); err != nil {
		return err
	}
	if err := syncProjectionTx(ctx, tx, s.db, ref, Fallback{
		Title:     existing.Title,
		CoverURL:  existing.CoverURL,
		TouchedAt: existing.CollectedAt,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *CollectService) IsCollected(ctx context.Context, ref Ref) (bool, error) {
	f, err := s.db.favorite(ctx, nil, ref)
	return f != nil, err
}

func (s *CollectService) Find(ctx context.Context, ref Ref) (*Favorite, error) {
	return s.db.favorite(ctx, nil, ref)
}

func (s *CollectService) All(ctx context.Context) ([]Favorite, error) {
	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT id, source_name, title, cover_url, payload, collected_at
		FROM comic_favorites ORDER BY collected_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Favorite
	for rows.Next() {
		var f Favorite
		var at int64
		if err := rows.Scan(&f.Ref.ID, &f.Ref.SourceName, &f.Title, &f.CoverURL, &f.Payload, &at); err != nil {
			return nil, err
		}
		f.CollectedAt = fromMillis(at)
		out = append(out, f)
	}
	return out, rows.Err()
}

// HistoryService owns comic_history: SaveProgress is the single authoritative
// progress write and Open is the open-point projection correction.
type HistoryService struct {
	db *DB
}

func NewHistoryService(db *DB) *HistoryService { return &HistoryService{db: db} }

// SaveProgress writes the authoritative history row and, in the same
// transaction/function, calls syncComicProjection. starred/coverUrl/createdAt
// from favorites are preserved because the projection re-reads all tables.
func (s *HistoryService) SaveProgress(ctx context.Context, p Progress) (History, error) {
	if p.Page < 0 || p.PageCount < 0 {
		return History{}, errors.New("comic/data: 阅读进度不能为负数")
	}
	if p.Ref.ID == "" || p.Ref.SourceName == "" {
		return History{}, errors.New("comic/data: history needs id and sourceName")
	}
	at := p.OpenedAt
	if at.IsZero() {
		at = time.Now()
	}
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return History{}, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `
		INSERT INTO comic_history (id, source_name, title, cover_url, chapter_id, page, page_count, opened_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id, source_name) DO UPDATE SET
			title = excluded.title,
			cover_url = excluded.cover_url,
			chapter_id = excluded.chapter_id,
			page = excluded.page,
			page_count = excluded.page_count,
			opened_at = excluded.opened_at`,
		p.Ref.ID, p.Ref.SourceName, p.Title, p.CoverURL, p.ChapterID, p.Page, p.PageCount, toMillis(at))
	if err != nil {
		return History{}, err
	}
	if err := syncProjectionTx(ctx, tx, s.db, p.Ref, Fallback{}); err != nil {
		return History{}, err
	}
	if err := tx.Commit(); err != nil {
		return History{}, err
	}
	return History{
		Ref: p.Ref, Title: p.Title, CoverURL: p.CoverURL,
		ChapterID: p.ChapterID, Page: p.Page, PageCount: p.PageCount, OpenedAt: at,
	}, nil
}

// Open corrects the projection from the internal authoritative rows when a
// comic is opened. It does nothing if no reading history exists so merely
// viewing a detail page never adds a phantom shelf entry.
func (s *HistoryService) Open(ctx context.Context, ref Ref) error {
	h, err := s.db.history(ctx, nil, ref)
	if err != nil || h == nil {
		return err
	}
	return SyncComicProjection(ctx, s.db, ref)
}

func (s *HistoryService) Latest(ctx context.Context, ref Ref) (*History, error) {
	return s.db.history(ctx, nil, ref)
}

func (s *HistoryService) Recent(ctx context.Context, limit int) ([]History, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT id, source_name, title, cover_url, chapter_id, page, page_count, opened_at
		FROM comic_history ORDER BY opened_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []History
	for rows.Next() {
		var h History
		var at int64
		if err := rows.Scan(&h.Ref.ID, &h.Ref.SourceName, &h.Title, &h.CoverURL,
			&h.ChapterID, &h.Page, &h.PageCount, &at); err != nil {
			return nil, err
		}
		h.OpenedAt = fromMillis(at)
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *HistoryService) Remove(ctx context.Context, ref Ref) error {
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	h, err := s.db.history(ctx, tx, ref)
	if err != nil || h == nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM comic_history WHERE id = ? AND source_name = ?`, ref.ID, ref.SourceName); err != nil {
		return err
	}
	// RemoveComicProjection needs its own check inside this transaction.
	if err := removeProjectionTx(ctx, tx, s.db, ref); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *HistoryService) Clear(ctx context.Context) error {
	rows, err := s.db.DB().QueryContext(ctx, `SELECT id, source_name FROM comic_history`)
	if err != nil {
		return err
	}
	var refs []Ref
	for rows.Next() {
		var r Ref
		if err := rows.Scan(&r.ID, &r.SourceName); err != nil {
			rows.Close()
			return err
		}
		refs = append(refs, r)
	}
	rows.Close()
	if _, err := s.db.DB().ExecContext(ctx, `DELETE FROM comic_history`); err != nil {
		return err
	}
	for _, ref := range refs {
		if err := RemoveComicProjection(ctx, s.db, ref); err != nil {
			return err
		}
	}
	return nil
}

func removeProjectionTx(ctx context.Context, tx *sql.Tx, db *DB, ref Ref) error {
	f, err := db.favorite(ctx, tx, ref)
	if err != nil {
		return err
	}
	h, err := db.history(ctx, tx, ref)
	if err != nil {
		return err
	}
	l, err := db.local(ctx, tx, ref)
	if err != nil {
		return err
	}
	if f != nil || h != nil || l != nil {
		return syncProjectionTx(ctx, tx, db, ref, Fallback{})
	}
	_, err = tx.ExecContext(ctx,
		`DELETE FROM media_entries WHERE id = ? AND media_type = 'comic' AND source_name = ?`,
		ref.ID, ref.SourceName)
	return err
}

// ProgressRecorder is the narrow reader → persistence interface. The only
// production implementation delegates to HistoryService.SaveProgress.
type ProgressRecorder interface {
	Persist(ctx context.Context, p Progress) error
}

// LibraryProgressRecorder is the sole production ProgressRecorder. Every page
// and chapter change calls Persist; it never throttles writes.
type LibraryProgressRecorder struct {
	History  *HistoryService
	Ref      Ref
	Title    string
	CoverURL string
	Now      func() time.Time
}

func (r *LibraryProgressRecorder) Persist(ctx context.Context, p Progress) error {
	p.Ref = r.Ref
	if p.Title == "" {
		p.Title = r.Title
	}
	if p.CoverURL == "" {
		p.CoverURL = r.CoverURL
	}
	if p.OpenedAt.IsZero() && r.Now != nil {
		p.OpenedAt = r.Now()
	}
	_, err := r.History.SaveProgress(ctx, p)
	return err
}

// SourceService persists Venera scripts in the comic_sources table and
// implements engine.SourceRepository.
type SourceService struct {
	db *DB
}

func NewSourceService(db *DB) *SourceService { return &SourceService{db: db} }

func (s *SourceService) List() ([]engine.SourceScript, error) {
	rows, err := s.db.DB().Query(`
		SELECT key, name, version, min_app_version, url, enabled, script
		FROM comic_sources ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []engine.SourceScript
	for rows.Next() {
		var src engine.SourceScript
		var enabled int
		if err := rows.Scan(&src.Key, &src.Name, &src.Version, &src.MinAppVersion,
			&src.URL, &enabled, &src.Script); err != nil {
			return nil, err
		}
		src.Enabled = enabled != 0
		out = append(out, src)
	}
	return out, rows.Err()
}

func (s *SourceService) Save(src engine.SourceScript) error {
	if strings.TrimSpace(src.Key) == "" || strings.TrimSpace(src.Script) == "" {
		return errors.New("comic/data: 源 key/正文不能为空")
	}
	enabled := 0
	if src.Enabled {
		enabled = 1
	}
	_, err := s.db.DB().Exec(`
		INSERT INTO comic_sources (key, name, version, min_app_version, url, enabled, script)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET
			name = excluded.name,
			version = excluded.version,
			min_app_version = excluded.min_app_version,
			url = excluded.url,
			enabled = excluded.enabled,
			script = excluded.script`,
		src.Key, src.Name, src.Version, src.MinAppVersion, src.URL, enabled, src.Script)
	return err
}

func (s *SourceService) Delete(key string) error {
	_, err := s.db.DB().Exec(`DELETE FROM comic_sources WHERE key = ?`, key)
	return err
}

// SetEnabled toggles a source's participation in search without touching script text.
func (s *SourceService) SetEnabled(key string, enabled bool) error {
	v := 0
	if enabled {
		v = 1
	}
	_, err := s.db.DB().Exec(`UPDATE comic_sources SET enabled = ? WHERE key = ?`, v, key)
	return err
}

// ChapterCacheService stores chapter image lists and/or downloaded directories.
type ChapterCacheService struct {
	db *DB
}

func NewChapterCacheService(db *DB) *ChapterCacheService {
	return &ChapterCacheService{db: db}
}

func (s *ChapterCacheService) Save(c ChapterCache) error {
	_, err := s.db.DB().Exec(`
		INSERT INTO comic_chapter_cache (cache_key, id, source_name, chapter_id, file_path, images_json, cached_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(cache_key) DO UPDATE SET
			id = excluded.id, source_name = excluded.source_name,
			chapter_id = excluded.chapter_id, file_path = excluded.file_path,
			images_json = excluded.images_json, cached_at = excluded.cached_at`,
		c.CacheKey, c.Ref.ID, c.Ref.SourceName, c.ChapterID, c.FilePath,
		c.ImagesJSON, toMillis(c.CachedAt))
	return err
}

func (s *ChapterCacheService) Find(cacheKey string) (*ChapterCache, error) {
	var c ChapterCache
	var at int64
	err := s.db.DB().QueryRow(`
		SELECT cache_key, id, source_name, chapter_id, file_path, images_json, cached_at
		FROM comic_chapter_cache WHERE cache_key = ?`, cacheKey).
		Scan(&c.CacheKey, &c.Ref.ID, &c.Ref.SourceName, &c.ChapterID, &c.FilePath, &c.ImagesJSON, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.CachedAt = fromMillis(at)
	return &c, nil
}

// ImageFavoriteService owns comic_image_favorite. Re-favoriting the same
// {source, comic, chapter, page} is idempotent.
type ImageFavoriteService struct {
	db *DB
}

func NewImageFavoriteService(db *DB) *ImageFavoriteService {
	return &ImageFavoriteService{db: db}
}

func (s *ImageFavoriteService) Save(f ImageFavorite) error {
	if f.SourceName == "" || f.ComicID == "" || f.ChapterID == "" || f.Page < 1 {
		return errors.New("comic/data: image favorite needs source, comic, chapter and 1-based page")
	}
	if f.CollectedAt.IsZero() {
		f.CollectedAt = time.Now()
	}
	_, err := s.db.DB().Exec(`
		INSERT INTO comic_image_favorite
			(source_name, comic_id, chapter_id, page, comic_title, chapter_title,
			 image_url, cover_url, detail_url, page_count, chapter_number, collected_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(source_name, comic_id, chapter_id, page) DO NOTHING`,
		f.SourceName, f.ComicID, f.ChapterID, f.Page, f.ComicTitle, f.ChapterTitle,
		f.ImageURL, f.CoverURL, f.DetailURL, f.PageCount, f.ChapterNumber, toMillis(f.CollectedAt))
	return err
}

func (s *ImageFavoriteService) Remove(sourceName, comicID, chapterID string, page int) error {
	_, err := s.db.DB().Exec(`
		DELETE FROM comic_image_favorite
		WHERE source_name = ? AND comic_id = ? AND chapter_id = ? AND page = ?`,
		sourceName, comicID, chapterID, page)
	return err
}

func (s *ImageFavoriteService) All(ctx context.Context) ([]ImageFavorite, error) {
	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT source_name, comic_id, chapter_id, page, comic_title, chapter_title,
		       image_url, cover_url, detail_url, page_count, chapter_number, collected_at
		FROM comic_image_favorite ORDER BY collected_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ImageFavorite
	for rows.Next() {
		var f ImageFavorite
		var at int64
		if err := rows.Scan(&f.SourceName, &f.ComicID, &f.ChapterID, &f.Page,
			&f.ComicTitle, &f.ChapterTitle, &f.ImageURL, &f.CoverURL, &f.DetailURL,
			&f.PageCount, &f.ChapterNumber, &at); err != nil {
			return nil, err
		}
		f.CollectedAt = fromMillis(at)
		out = append(out, f)
	}
	return out, rows.Err()
}

// LocalService owns comic_local (CBZ/folder imports) and projects like any
// other authoritative comic row. Local coverPath never enters cover_url.
type LocalService struct {
	db *DB
}

func NewLocalService(db *DB) *LocalService { return &LocalService{db: db} }

func (s *LocalService) Import(ctx context.Context, l LocalComic) error {
	if l.Ref.ID == "" {
		return errors.New("comic/data: local comic needs id")
	}
	if l.Ref.SourceName == "" {
		l.Ref.SourceName = LocalSource
	}
	if l.Payload == "" {
		l.Payload = "{}"
	}
	if l.ImportedAt.IsZero() {
		l.ImportedAt = time.Now()
	}
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `
		INSERT INTO comic_local (id, source_name, title, folder_path, cover_path, page_count, payload, imported_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id, source_name) DO UPDATE SET
			title = excluded.title, folder_path = excluded.folder_path,
			cover_path = excluded.cover_path, page_count = excluded.page_count,
			payload = excluded.payload, imported_at = excluded.imported_at`,
		l.Ref.ID, l.Ref.SourceName, l.Title, l.FolderPath, l.CoverPath,
		l.PageCount, l.Payload, toMillis(l.ImportedAt))
	if err != nil {
		return err
	}
	if err := syncProjectionTx(ctx, tx, s.db, l.Ref, Fallback{}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *LocalService) Find(ctx context.Context, ref Ref) (*LocalComic, error) {
	return s.db.local(ctx, nil, ref)
}

func (s *LocalService) All(ctx context.Context) ([]LocalComic, error) {
	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT id, source_name, title, folder_path, cover_path, page_count, payload, imported_at
		FROM comic_local ORDER BY imported_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LocalComic
	for rows.Next() {
		var l LocalComic
		var at int64
		if err := rows.Scan(&l.Ref.ID, &l.Ref.SourceName, &l.Title, &l.FolderPath,
			&l.CoverPath, &l.PageCount, &l.Payload, &at); err != nil {
			return nil, err
		}
		l.ImportedAt = fromMillis(at)
		out = append(out, l)
	}
	return out, rows.Err()
}

// SearchHistoryService is deliberately internal-only and never projected.
type SearchHistoryService struct {
	db *DB
}

func NewSearchHistoryService(db *DB) *SearchHistoryService {
	return &SearchHistoryService{db: db}
}

func (s *SearchHistoryService) Record(term string) error {
	term = strings.TrimSpace(term)
	if term == "" {
		return nil
	}
	_, err := s.db.DB().Exec(`
		INSERT INTO comic_search_term (term, last_used_at) VALUES (?, ?)
		ON CONFLICT(term) DO UPDATE SET last_used_at = excluded.last_used_at`,
		term, time.Now().UnixMilli())
	return err
}

func (s *SearchHistoryService) Recent(limit int) ([]string, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.DB().Query(
		`SELECT term FROM comic_search_term ORDER BY last_used_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var term string
		if err := rows.Scan(&term); err != nil {
			return nil, err
		}
		out = append(out, term)
	}
	return out, rows.Err()
}

// Verify at compile time that SourceService satisfies the engine repository.
var _ engine.SourceRepository = (*SourceService)(nil)
