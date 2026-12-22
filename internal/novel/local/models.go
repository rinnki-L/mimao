// Package local implements TXT / EPUB / Markdown import and reading.
// It is a second content path that joins the online engine through a virtual
// source (novelLocalSourceKey), so progress, bookmarks and highlights stay on
// one code path.
package local

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"time"
)

const (
	SourceName   = "local"
	SourceKey    = "mimao-local-file"
	SourceURL    = "mimao://local"
	SourceLabel  = "本地文件"
	BookIDPrefix = "local:"
)

type Format string

const (
	FormatTXT      Format = "txt"
	FormatEPUB     Format = "epub"
	FormatMarkdown Format = "md"
)

func (f Format) Label() string {
	switch f {
	case FormatEPUB:
		return "EPUB"
	case FormatMarkdown:
		return "Markdown"
	default:
		return "TXT"
	}
}

func FormatFromPath(path string) (Format, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".txt":
		return FormatTXT, true
	case ".epub":
		return FormatEPUB, true
	case ".md", ".markdown":
		return FormatMarkdown, true
	}
	return "", false
}

func FormatFromKey(key string) (Format, bool) {
	switch key {
	case "txt":
		return FormatTXT, true
	case "epub":
		return FormatEPUB, true
	case "md":
		return FormatMarkdown, true
	}
	return "", false
}

// Chapter locates a chapter by byte range (TXT/Markdown) or archive href (EPUB).
type Chapter struct {
	Title string `json:"t"`
	Start int    `json:"s,omitempty"`
	End   int    `json:"e,omitempty"`
	Href  string `json:"h,omitempty"`
}

func (c Chapter) ByteLength() int {
	if c.End > c.Start {
		return c.End - c.Start
	}
	return 0
}

func (c Chapter) IsEmptyRange() bool {
	return c.Href == "" && c.ByteLength() <= 0
}

// EncodeTOC / DecodeTOC serialize the TOC cached in novel_local_books.toc_json.
func EncodeTOC(chapters []Chapter) string {
	b, _ := json.Marshal(chapters)
	return string(b)
}

func DecodeTOC(raw string) []Chapter {
	if raw == "" {
		return nil
	}
	var out []Chapter
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

type TOC struct {
	Chapters []Chapter
	Warning  string
}

type Probe struct {
	Format   Format
	Title    string
	Author   string
	ByteSize int64
	TOC      TOC
	Encoding string // empty for EPUB
	Lossy    bool
	Warning  string
}

type Book struct {
	ID           string
	Path         string
	Title        string
	Author       string
	Format       Format
	Encoding     string
	ByteSize     int64
	ChapterCount int
	Chapters     []Chapter
	AddedAt      time.Time
}

func (b Book) SourceKey() string   { return SourceKey }
func (b Book) SourceName() string  { return SourceName }
func (b Book) SourceLabel() string { return SourceLabel }

func IsLocalBookID(id string) bool { return strings.HasPrefix(id, BookIDPrefix) }
