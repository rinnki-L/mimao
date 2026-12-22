package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/rinnki-L/mimao/internal/core"
)

// UnreadText is the fixed progress text when no reading history exists. The
// shell only displays it and never parses payload.
const UnreadText = "尚未阅读"

// ComicProgressText is the single generator of progress text for comics.
// chapterId is the source's stable epId; numeric IDs display as "第 N 章".
func ComicProgressText(chapterID string, page, pageCount int) string {
	if page <= 0 {
		return UnreadText
	}
	chapterPart := ""
	if chapterID != "" {
		chapterPart = chapterLabel(chapterID) + " · "
	}
	if pageCount > 0 {
		percent := page * 100 / pageCount
		if percent < 0 {
			percent = 0
		}
		if percent > 100 {
			percent = 100
		}
		return fmt.Sprintf("%s第 %d 页 · %d%%", chapterPart, page, percent)
	}
	return fmt.Sprintf("%s看到第 %d 页", chapterPart, page)
}

func chapterLabel(chapterID string) string {
	if _, err := strconv.Atoi(chapterID); err == nil {
		return "第 " + chapterID + " 章"
	}
	return chapterID
}

// SyncComicProjection is the single double-entry projection writer: it re-reads
// the authoritative internal rows and writes one core.media_entries row.
// Called both at persistence points (after an internal write) and at open
// points (to correct a stale or forked projection).
func SyncComicProjection(ctx context.Context, db *DB, ref Ref, fallback ...Fallback) error {
	tx, err := db.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var fb Fallback
	if len(fallback) > 0 {
		fb = fallback[0]
	}
	if err := syncProjectionTx(ctx, tx, db, ref, fb); err != nil {
		return err
	}
	return tx.Commit()
}

// Fallback supplies metadata for the "removed favorite" case where the
// internal row is already gone but the projection still needs a title.
type Fallback struct {
	Title     string
	CoverURL  string
	TouchedAt time.Time
}

func syncProjectionTx(ctx context.Context, tx *sql.Tx, db *DB, ref Ref, fb Fallback) error {
	collect, err := db.favorite(ctx, tx, ref)
	if err != nil {
		return err
	}
	hist, err := db.history(ctx, tx, ref)
	if err != nil {
		return err
	}
	local, err := db.local(ctx, tx, ref)
	if err != nil {
		return err
	}
	if collect == nil && hist == nil && local == nil && fb.Title == "" {
		return nil // Never create a phantom shelf entry.
	}
	now := time.Now()
	title := firstNonEmpty(collectTitle(collect), histTitle(hist), localTitle(local), fb.Title)
	lastOpened := now
	switch {
	case hist != nil && !hist.OpenedAt.IsZero():
		lastOpened = hist.OpenedAt
	case collect != nil && !collect.CollectedAt.IsZero():
		lastOpened = collect.CollectedAt
	case local != nil && !local.ImportedAt.IsZero():
		lastOpened = local.ImportedAt
	case !fb.TouchedAt.IsZero():
		lastOpened = fb.TouchedAt
	}
	created := now
	switch {
	case collect != nil && !collect.CollectedAt.IsZero():
		created = collect.CollectedAt
	case local != nil && !local.ImportedAt.IsZero():
		created = local.ImportedAt
	case hist != nil && !hist.OpenedAt.IsZero():
		created = hist.OpenedAt
	case !fb.TouchedAt.IsZero():
		created = fb.TouchedAt
	}
	progress := UnreadText
	if hist != nil {
		progress = ComicProgressText(hist.ChapterID, hist.Page, hist.PageCount)
	}
	payload, err := json.Marshal(map[string]any{
		"chapterId": chapterIDOf(hist),
		"page":      pageOf(hist),
		"pageCount": pageCountOf(hist),
	})
	if err != nil {
		return err
	}
	cover := ""
	if collect != nil && collect.CoverURL != "" {
		cover = collect.CoverURL
	} else if hist != nil && hist.CoverURL != "" {
		cover = hist.CoverURL
	} else {
		cover = fb.CoverURL
	}
	// Local coverPath is module-private and never enters the public cover_url.
	return upsertMediaEntryTx(ctx, tx, core.MediaRef{
		ID:           ref.ID,
		MediaType:    core.MediaComic,
		SourceName:   ref.SourceName,
		Title:        title,
		CoverURL:     cover,
		LastOpenedAt: lastOpened,
		CreatedAt:    created,
		ProgressText: progress,
		Starred:      collect != nil,
		Payload:      string(payload),
	})
}

// upsertMediaEntryTx mirrors core.Store.UpsertMediaEntry inside the caller's
// transaction so authoritative writes and projection are atomic.
func upsertMediaEntryTx(ctx context.Context, tx *sql.Tx, ref core.MediaRef) error {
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
	_, err := tx.ExecContext(ctx, `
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

// RemoveComicProjection is the projection cleanup after deleting a history row:
// re-project if favorites/local/history still exist, otherwise delete the core
// row so the unified shelf never keeps a ghost entry.
func RemoveComicProjection(ctx context.Context, db *DB, ref Ref) error {
	tx, err := db.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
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
		if err := syncProjectionTx(ctx, tx, db, ref, Fallback{}); err != nil {
			return err
		}
	} else {
		_, err := tx.ExecContext(ctx,
			`DELETE FROM media_entries WHERE id = ? AND media_type = ? AND source_name = ?`,
			ref.ID, string(core.MediaComic), ref.SourceName)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func collectTitle(f *Favorite) string {
	if f == nil {
		return ""
	}
	return f.Title
}

func histTitle(h *History) string {
	if h == nil {
		return ""
	}
	return h.Title
}

func localTitle(l *LocalComic) string {
	if l == nil {
		return ""
	}
	return l.Title
}

func chapterIDOf(h *History) string {
	if h == nil {
		return ""
	}
	return h.ChapterID
}

func pageOf(h *History) int {
	if h == nil {
		return 0
	}
	return h.Page
}

func pageCountOf(h *History) int {
	if h == nil {
		return 0
	}
	return h.PageCount
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
