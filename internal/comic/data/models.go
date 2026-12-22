// Package data is the comic module's authoritative SQLite store. It owns the
// internal tables (sources, favorites, history, chapter_cache, image_favorite,
// plus local/read-later/search history) and the single double-entry projection
// into core.media_entries.
package data

import "time"

// LocalSource is the reserved source name for locally imported comics (CBZ/folder).
const LocalSource = "local"

// Ref is the module's composite primary key {id, sourceName}. sourceName holds
// the registered Venera source key (e.g. "bilimanga"), not the display name.
type Ref struct {
	ID         string
	SourceName string
}

// Favorite is an authoritative comic_collect row.
type Favorite struct {
	Ref         Ref
	Title       string
	CoverURL    string
	Payload     string
	CollectedAt time.Time
}

// History is an authoritative comic_history row; progress is page-based.
type History struct {
	Ref       Ref
	Title     string
	CoverURL  string
	ChapterID string
	Page      int
	PageCount int
	OpenedAt  time.Time
}

// LocalComic is an authoritative comic_local row (CBZ / local folder).
type LocalComic struct {
	Ref        Ref
	Title      string
	FolderPath string
	CoverPath  string
	PageCount  int
	Payload    string
	ImportedAt time.Time
}

// Progress is the runtime value written by the reader on every page/chapter
// change (never throttled). ChapterID is the source's stable epId.
type Progress struct {
	Ref       Ref
	Title     string
	CoverURL  string
	ChapterID string
	Page      int
	PageCount int
	OpenedAt  time.Time
}

// ImageFavorite is one favorited image, keyed by {source, comic, chapter, page}.
type ImageFavorite struct {
	SourceName    string
	ComicID       string
	ChapterID     string
	Page          int
	ComicTitle    string
	ChapterTitle  string
	ImageURL      string
	CoverURL      string
	DetailURL     string
	PageCount     int
	ChapterNumber int
	CollectedAt   time.Time
}

// ChapterCache caches chapter image URLs/headers or downloaded files.
type ChapterCache struct {
	CacheKey   string
	Ref        Ref
	ChapterID  string
	FilePath   string
	ImagesJSON string
	CachedAt   time.Time
}

// SourceInfo is the stored metadata of a Venera source script.
type SourceInfo struct {
	Key           string
	Name          string
	Version       string
	MinAppVersion string
	URL           string
	Enabled       bool
	Script        string
}
