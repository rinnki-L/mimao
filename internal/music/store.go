package music

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// Progress text constants shared with the shell projection (music_projection.dart).
const (
	MusicUnplayedText = "尚未播放"
	MusicPlayedText   = "听过"
)

const musicSchema = `
CREATE TABLE IF NOT EXISTS music_collect (
	id           TEXT PRIMARY KEY,
	title        TEXT NOT NULL DEFAULT '',
	cover_url    TEXT NOT NULL DEFAULT '',
	payload      TEXT NOT NULL DEFAULT '{}',
	collected_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS music_history (
	id           TEXT PRIMARY KEY,
	title        TEXT NOT NULL DEFAULT '',
	cover_url    TEXT NOT NULL DEFAULT '',
	position_ms  INTEGER NOT NULL DEFAULT 0,
	duration_ms  INTEGER NOT NULL DEFAULT 0,
	opened_at    INTEGER NOT NULL DEFAULT 0,
	play_count   INTEGER NOT NULL DEFAULT 1,
	payload      TEXT NOT NULL DEFAULT '{}'
);
CREATE TABLE IF NOT EXISTS music_search_term (
	keyword     TEXT PRIMARY KEY,
	searched_at INTEGER NOT NULL DEFAULT 0,
	hits        INTEGER NOT NULL DEFAULT 1
);
CREATE TABLE IF NOT EXISTS music_playlist_cache (
	cloud_list_id INTEGER PRIMARY KEY,
	global_id     TEXT NOT NULL DEFAULT '',
	title         TEXT NOT NULL DEFAULT '',
	cover_url     TEXT NOT NULL DEFAULT '',
	song_count    INTEGER NOT NULL DEFAULT 0,
	payload       TEXT NOT NULL DEFAULT '{}',
	updated_at    INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS music_play_progress (
	id           TEXT PRIMARY KEY,
	position_ms  INTEGER NOT NULL DEFAULT 0,
	duration_ms  INTEGER NOT NULL DEFAULT 0,
	updated_at   INTEGER NOT NULL DEFAULT 0
);
`

// Store owns the music module's authoritative SQLite tables. Every persistence
// point writes the internal table and then calls core.Store.SyncMediaEntry in
// the same function (dual bookkeeping).
type Store struct {
	db   *sql.DB
	core *core.Store
}

func NewStore(coreStore *core.Store) (*Store, error) {
	if coreStore == nil {
		return nil, fmt.Errorf("music: core store is nil")
	}
	s := &Store{db: coreStore.DB(), core: coreStore}
	if _, err := s.db.Exec(musicSchema); err != nil {
		return nil, fmt.Errorf("music: migrate: %w", err)
	}
	return s, nil
}

// CollectRow is an authoritative favorite row.
type CollectRow struct {
	ID          string
	Title       string
	CoverURL    string
	Payload     string
	CollectedAt time.Time
}

// HistoryRow is an authoritative play-history row.
type HistoryRow struct {
	ID         string
	Title      string
	CoverURL   string
	PositionMs int
	DurationMs int
	OpenedAt   time.Time
	PlayCount  int
	Payload    string
}

// CachedPlaylist is a cloud playlist cache row (not projected to media_entries).
type CachedPlaylist struct {
	CloudListID int
	GlobalID    string
	Title       string
	CoverURL    string
	SongCount   int
	Payload     string
	UpdatedAt   time.Time
}

func songPayload(song models.Song) string {
	data, err := json.Marshal(song)
	if err != nil {
		return "{}"
	}
	return string(data)
}

func (s *Store) Collect(ctx context.Context, song models.Song) error {
	ref, err := models.MusicRefOf(song)
	if err != nil {
		return err
	}
	now := time.Now()
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO music_collect (id, title, cover_url, payload, collected_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			title = excluded.title,
			cover_url = excluded.cover_url,
			payload = excluded.payload,
			collected_at = music_collect.collected_at`,
		ref.ID, song.Title, song.CoverURL, songPayload(song), now.UnixMilli())
	if err != nil {
		return err
	}
	return s.syncProjection(ctx, ref)
}

// Uncollect marks the song as unstarred by removing its collect row and
// projecting the remaining authoritative history row (starred=false).
func (s *Store) Uncollect(ctx context.Context, ref models.MusicRef) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM music_collect WHERE id = ?`, ref.ID); err != nil {
		return err
	}
	return s.syncProjection(ctx, ref)
}

// RecordPlay writes history and progress at a persistence point, then projects.
func (s *Store) RecordPlay(ctx context.Context, song models.Song, positionMs, durationMs int) error {
	ref, err := models.MusicRefOf(song)
	if err != nil {
		return err
	}
	now := time.Now()
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO music_history
			(id, title, cover_url, position_ms, duration_ms, opened_at, play_count, payload)
		VALUES (?, ?, ?, ?, ?, ?, 1, ?)
		ON CONFLICT(id) DO UPDATE SET
			title = excluded.title,
			cover_url = excluded.cover_url,
			position_ms = excluded.position_ms,
			duration_ms = excluded.duration_ms,
			opened_at = excluded.opened_at,
			play_count = music_history.play_count + 1,
			payload = excluded.payload`,
		ref.ID, song.Title, song.CoverURL, positionMs, durationMs, now.UnixMilli(), songPayload(song))
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO music_play_progress (id, position_ms, duration_ms, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			position_ms = excluded.position_ms,
			duration_ms = excluded.duration_ms,
			updated_at = excluded.updated_at`,
		ref.ID, positionMs, durationMs, now.UnixMilli()); err != nil {
		return err
	}
	return s.syncProjection(ctx, ref)
}

// SaveProgress updates the playback progress table and history position, then
// projects using the internal authoritative rows.
func (s *Store) SaveProgress(ctx context.Context, ref models.MusicRef, positionMs, durationMs int) error {
	now := time.Now()
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO music_play_progress (id, position_ms, duration_ms, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			position_ms = excluded.position_ms,
			duration_ms = excluded.duration_ms,
			updated_at = excluded.updated_at`,
		ref.ID, positionMs, durationMs, now.UnixMilli()); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `
		UPDATE music_history SET position_ms = ?, duration_ms = ? WHERE id = ?`,
		positionMs, durationMs, ref.ID); err != nil {
		return err
	}
	return s.syncProjection(ctx, ref)
}

// CachePlaylist persists a cloud playlist snapshot (not projected).
func (s *Store) CachePlaylist(ctx context.Context, p models.UserPlaylist) error {
	if p.CloudListID == nil {
		return fmt.Errorf("music: playlist has no cloudListId")
	}
	payload, err := json.Marshal(p)
	if err != nil {
		return err
	}
	songCount := 0
	if p.SongCount != nil {
		songCount = *p.SongCount
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO music_playlist_cache
			(cloud_list_id, global_id, title, cover_url, song_count, payload, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(cloud_list_id) DO UPDATE SET
			global_id = excluded.global_id,
			title = excluded.title,
			cover_url = excluded.cover_url,
			song_count = excluded.song_count,
			payload = excluded.payload,
			updated_at = excluded.updated_at`,
		*p.CloudListID, p.GlobalID, p.Title, p.CoverURL, songCount, string(payload), time.Now().UnixMilli())
	return err
}

// ListCachedPlaylists returns cached playlists ordered by update time.
func (s *Store) ListCachedPlaylists(ctx context.Context) ([]CachedPlaylist, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT cloud_list_id, global_id, title, cover_url, song_count, payload, updated_at
		FROM music_playlist_cache ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CachedPlaylist
	for rows.Next() {
		var p CachedPlaylist
		var updated int64
		if err := rows.Scan(&p.CloudListID, &p.GlobalID, &p.Title, &p.CoverURL,
			&p.SongCount, &p.Payload, &updated); err != nil {
			return nil, err
		}
		p.UpdatedAt = time.UnixMilli(updated)
		out = append(out, p)
	}
	return out, rows.Err()
}

// RecordSearchTerm records a search keyword hit (not projected).
func (s *Store) RecordSearchTerm(ctx context.Context, keyword string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO music_search_term (keyword, searched_at, hits) VALUES (?, ?, 1)
		ON CONFLICT(keyword) DO UPDATE SET
			searched_at = excluded.searched_at,
			hits = music_search_term.hits + 1`, keyword, time.Now().UnixMilli())
	return err
}

// CollectRow and HistoryRow expose the authoritative rows for projection and tests.
func (s *Store) CollectRow(ctx context.Context, ref models.MusicRef) (*CollectRow, error) {
	var row CollectRow
	var collected int64
	err := s.db.QueryRowContext(ctx,
		`SELECT id, title, cover_url, payload, collected_at FROM music_collect WHERE id = ?`,
		ref.ID).Scan(&row.ID, &row.Title, &row.CoverURL, &row.Payload, &collected)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	row.CollectedAt = time.UnixMilli(collected)
	return &row, nil
}

func (s *Store) HistoryRow(ctx context.Context, ref models.MusicRef) (*HistoryRow, error) {
	var row HistoryRow
	var opened int64
	err := s.db.QueryRowContext(ctx,
		`SELECT id, title, cover_url, position_ms, duration_ms, opened_at, play_count, payload
		 FROM music_history WHERE id = ?`, ref.ID).
		Scan(&row.ID, &row.Title, &row.CoverURL, &row.PositionMs, &row.DurationMs,
			&opened, &row.PlayCount, &row.Payload)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	row.OpenedAt = time.UnixMilli(opened)
	return &row, nil
}

// MusicProgressText renders the shell-visible progress text from a history row.
func MusicProgressText(positionMs, durationMs int) string {
	if durationMs > 0 {
		percent := positionMs * 100 / durationMs
		if percent < 0 {
			percent = 0
		}
		if percent > 100 {
			percent = 100
		}
		return fmt.Sprintf("已听 %d%%", percent)
	}
	return MusicPlayedText
}

// syncProjection re-reads authoritative rows and writes exactly one media_entries
// projection row (music_projection.dart syncMusicProjection).
func (s *Store) syncProjection(ctx context.Context, ref models.MusicRef) error {
	collect, err := s.CollectRow(ctx, ref)
	if err != nil {
		return err
	}
	history, err := s.HistoryRow(ctx, ref)
	if err != nil {
		return err
	}
	title := ""
	if collect != nil {
		title = collect.Title
	} else if history != nil {
		title = history.Title
	}
	if title == "" {
		return nil // never fabricate a shelf row without an authoritative row
	}
	now := time.Now()
	lastOpened := now
	if history != nil {
		lastOpened = history.OpenedAt
	} else if collect != nil {
		lastOpened = collect.CollectedAt
	}
	created := now
	if collect != nil {
		created = collect.CollectedAt
	} else if history != nil {
		created = history.OpenedAt
	}
	coverURL := ""
	if collect != nil {
		coverURL = collect.CoverURL
	} else if history != nil {
		coverURL = history.CoverURL
	}
	positionMs, durationMs := 0, 0
	if history != nil {
		positionMs = history.PositionMs
		durationMs = history.DurationMs
	}
	payload, _ := json.Marshal(map[string]int{
		"positionMs": positionMs,
		"durationMs": durationMs,
	})
	progressText := MusicUnplayedText
	if history != nil {
		progressText = MusicProgressText(positionMs, durationMs)
	}
	return s.core.SyncMediaEntry(ctx, core.MediaRef{
		ID:           ref.ID,
		MediaType:    core.MediaMusic,
		SourceName:   models.KugouSourceName,
		Title:        title,
		CoverURL:     coverURL,
		LastOpenedAt: lastOpened,
		CreatedAt:    created,
		ProgressText: progressText,
		Starred:      collect != nil,
		Payload:      string(payload),
	})
}
