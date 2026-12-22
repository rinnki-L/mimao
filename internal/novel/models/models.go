// Package models holds the pure domain values shared by all novel packages.
// It contains no IO, no SQL and no UI.
package models

import (
	"fmt"
	"math"
	"strings"
)

// Projection source name used in core.media_entries.
const SourceName = "legado"

const (
	UnreadText = "尚未阅读"
	ReadText   = "读过"
)

// Ref identifies a book inside the novel module.
type Ref struct {
	ID         string `json:"id"`
	SourceName string `json:"sourceName,omitempty"`
	SourceKey  string `json:"sourceKey,omitempty"`
	BookURL    string `json:"bookUrl,omitempty"`
}

func (r Ref) Normalized() Ref {
	if r.SourceName == "" {
		r.SourceName = SourceName
	}
	return r
}

// Summary is a book in search/explore results or shelf/collect rows.
type Summary struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	CoverURL      string `json:"coverUrl,omitempty"`
	Author        string `json:"author,omitempty"`
	SourceName    string `json:"sourceName,omitempty"`
	SourceKey     string `json:"sourceKey,omitempty"`
	BookURL       string `json:"bookUrl,omitempty"`
	Intro         string `json:"intro,omitempty"`
	Kind          string `json:"kind,omitempty"`
	LatestChapter string `json:"latestChapter,omitempty"`
	WordCount     string `json:"wordCount,omitempty"`
	UpdateTime    string `json:"updateTime,omitempty"`
	Type          int    `json:"type,omitempty"`
}

func (s Summary) Ref() Ref {
	return Ref{
		ID:         s.ID,
		SourceName: s.SourceName,
		SourceKey:  s.SourceKey,
		BookURL:    s.BookURL,
	}
}

// Chapter is one entry of a table of contents.
type Chapter struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Index    int    `json:"index"`
	URL      string `json:"url,omitempty"`
	IsVolume bool   `json:"isVolume,omitempty"`
	IsVip    bool   `json:"isVip,omitempty"`
	Tag      string `json:"tag,omitempty"`
}

// Detail is a book's metadata plus its table of contents.
type Detail struct {
	Ref           Ref       `json:"ref"`
	Title         string    `json:"title"`
	CoverURL      string    `json:"coverUrl,omitempty"`
	Author        string    `json:"author,omitempty"`
	Intro         string    `json:"intro,omitempty"`
	Kind          string    `json:"kind,omitempty"`
	LatestChapter string    `json:"latestChapter,omitempty"`
	WordCount     string    `json:"wordCount,omitempty"`
	UpdateTime    string    `json:"updateTime,omitempty"`
	Chapters      []Chapter `json:"chapters"`
}

func (d Detail) Summary() Summary {
	return Summary{
		ID:            d.Ref.ID,
		Title:         d.Title,
		CoverURL:      d.CoverURL,
		Author:        d.Author,
		SourceName:    d.Ref.SourceName,
		SourceKey:     d.Ref.SourceKey,
		BookURL:       d.Ref.BookURL,
		Intro:         d.Intro,
		Kind:          d.Kind,
		LatestChapter: d.LatestChapter,
		WordCount:     d.WordCount,
		UpdateTime:    d.UpdateTime,
	}
}

// Content is one chapter's paragraph list.
type Content struct {
	ChapterID  string   `json:"chapterId"`
	Title      string   `json:"title"`
	Paragraphs []string `json:"paragraphs"`
}

// ProgressText renders a shelf progress label. chapterIndex is 1-based (0 = unread),
// chapterCount is the total chapter count; non-positive values mean "read but unknown".
func ProgressText(chapterIndex, chapterCount int) string {
	if chapterCount <= 0 || chapterIndex <= 0 {
		return ReadText
	}
	percent := int(math.Round(math.Min(100, math.Max(0, float64(chapterIndex)/float64(chapterCount)*100))))
	return fmt.Sprintf("看到第 %d 章 · %d%%", chapterIndex, percent)
}

// CleanTitle collapses whitespace and strips common site suffixes.
func CleanTitle(s string) string {
	s = strings.TrimSpace(strings.Join(strings.Fields(s), " "))
	return s
}

// Locator is a chapter-internal reading position (0-based chapter index).
type Locator struct {
	ChapterIndex int `json:"chapterIndex"`
	Paragraph    int `json:"paragraph,omitempty"`
	CharOffset   int `json:"charOffset,omitempty"`
}
