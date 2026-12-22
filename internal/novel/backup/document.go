// Package backup implements the v2 backup document, v1 compatibility read,
// pure restore planning (planNovelRestore), upload merge and the WebDAV client
// interface. No network implementation is bundled.
package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

const (
	Format            = "mimao-novel-backup"
	EncryptedFormat   = "mimao-novel-backup-encrypted"
	Version           = 2
	SchemaVersion     = 9
	TombstoneBookmark = "bookmark"
	TombstoneMarking  = "marking"
)

type Kind string

const (
	KindFull     Kind = "full"
	KindProgress Kind = "progress"
)

// Progress.chapterIndex is 1-based (0 = unread); Locator.ChapterIndex is 0-based.
type Progress struct {
	BookID       string          `json:"bookId"`
	SourceKey    string          `json:"sourceKey,omitempty"`
	ChapterIndex int             `json:"chapterIndex"`
	ChapterCount int             `json:"chapterCount"`
	ReadCount    int             `json:"readCount"`
	Locator      *models.Locator `json:"locator,omitempty"`
	UpdatedAt    *time.Time      `json:"updatedAt,omitempty"`
}

func (p Progress) Key() string { return BookKey(p.BookID, p.SourceKey) }

func BookKey(bookID, sourceKey string) string {
	if sourceKey == "" {
		return bookID
	}
	return bookID + "|" + sourceKey
}

type Collect struct {
	Book         models.Summary `json:"book"`
	GroupName    string         `json:"groupName,omitempty"`
	Note         string         `json:"note,omitempty"`
	SeriesName   string         `json:"seriesName,omitempty"`
	ChapterIndex int            `json:"chapterIndex"`
	ChapterCount int            `json:"chapterCount"`
	UpdatedAt    *time.Time     `json:"updatedAt,omitempty"`
}

func (c Collect) Key() string { return BookKey(c.Book.ID, c.Book.SourceKey) }

type History struct {
	Book         models.Summary `json:"book"`
	ChapterIndex int            `json:"chapterIndex"`
	ChapterCount int            `json:"chapterCount"`
	ReadCount    int            `json:"readCount"`
	OpenedAt     *time.Time     `json:"openedAt,omitempty"`
}

func (h History) Key() string { return h.Book.ID }

type Series struct {
	Name      string     `json:"name"`
	CreatedAt *time.Time `json:"createdAt,omitempty"`
}

type Bookmark struct {
	BookID       string    `json:"bookId"`
	SourceKey    string    `json:"sourceKey,omitempty"`
	BookTitle    string    `json:"bookTitle,omitempty"`
	BookAuthor   string    `json:"bookAuthor,omitempty"`
	BookURL      string    `json:"bookUrl,omitempty"`
	ChapterIndex int       `json:"chapterIndex"`
	Paragraph    int       `json:"paragraph"`
	CharOffset   int       `json:"charOffset"`
	ChapterName  string    `json:"chapterName,omitempty"`
	Excerpt      string    `json:"excerpt,omitempty"`
	Unresolved   bool      `json:"unresolved,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
}

func (b Bookmark) Key() string {
	return AnchorKey(b.BookID, b.SourceKey, b.ChapterIndex, b.Paragraph, b.CharOffset, b.CharOffset)
}
func (b Bookmark) Stamp() time.Time { return b.CreatedAt }

func AnchorKey(bookID, sourceKey string, chapterIndex, paragraph, start, end int) string {
	return fmt.Sprintf("%s|%s|%d|%d|%d|%d", bookID, sourceKey, chapterIndex, paragraph, start, end)
}

type Marking struct {
	BookID       string    `json:"bookId"`
	SourceKey    string    `json:"sourceKey,omitempty"`
	BookTitle    string    `json:"bookTitle,omitempty"`
	BookAuthor   string    `json:"bookAuthor,omitempty"`
	BookURL      string    `json:"bookUrl,omitempty"`
	ChapterIndex int       `json:"chapterIndex"`
	Paragraph    int       `json:"paragraph"`
	StartOffset  int       `json:"startOffset"`
	EndOffset    int       `json:"endOffset"`
	ChapterName  string    `json:"chapterName,omitempty"`
	StyleJSON    string    `json:"styleJson,omitempty"`
	Note         string    `json:"note,omitempty"`
	Unresolved   bool      `json:"unresolved,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

func (m Marking) Key() string {
	return AnchorKey(m.BookID, m.SourceKey, m.ChapterIndex, m.Paragraph, m.StartOffset, m.EndOffset)
}
func (m Marking) Stamp() time.Time         { return m.UpdatedAt }
func (m Marking) ContentSignature() string { return m.StyleJSON + "\x00" + m.Note }

type ReadRecord struct {
	DeviceID     string    `json:"deviceId"`
	BookID       string    `json:"bookId"`
	BookTitle    string    `json:"bookTitle,omitempty"`
	ChapterIndex int       `json:"chapterIndex"`
	ChapterName  string    `json:"chapterName,omitempty"`
	Day          string    `json:"day"`
	Seconds      int       `json:"seconds"`
	FirstReadAt  time.Time `json:"firstReadAt"`
	LastReadAt   time.Time `json:"lastReadAt"`
}

func (r ReadRecord) Key() string {
	return fmt.Sprintf("%s|%s|%d|%s", r.DeviceID, r.BookID, r.ChapterIndex, r.Day)
}

type Tombstone struct {
	Kind      string    `json:"kind"`
	Key       string    `json:"key"`
	DeviceID  string    `json:"deviceId"`
	DeletedAt time.Time `json:"deletedAt"`
}

func (t Tombstone) ID() string { return t.Kind + "|" + t.Key }

// Document is the local snapshot and the remote document (same type for merge).
type Document struct {
	Format         string              `json:"format"`
	Version        int                 `json:"version"`
	SchemaVersion  int                 `json:"schemaVersion"`
	Kind           Kind                `json:"kind"`
	DeviceID       string              `json:"deviceId,omitempty"`
	DeviceName     string              `json:"deviceName,omitempty"`
	ExportedAt     time.Time           `json:"exportedAt"`
	Collects       []Collect           `json:"collects"`
	Histories      []History           `json:"histories"`
	SearchKeywords []string            `json:"searchKeywords"`
	Sources        []source.BookSource `json:"sources"`
	Prefs          map[string]string   `json:"prefs"`
	Progress       []Progress          `json:"progress"`
	Series         []Series            `json:"series"`
	Bookmarks      []Bookmark          `json:"bookmarks"`
	Markings       []Marking           `json:"markings"`
	ReadRecords    []ReadRecord        `json:"readRecords"`
	Tombstones     []Tombstone         `json:"tombstones"`
	LegacyV1       bool                `json:"-"`
}

func NewDocument() Document {
	return Document{
		Format: Format, Version: Version, SchemaVersion: SchemaVersion,
		Kind: KindFull, ExportedAt: time.Now(),
		Collects: []Collect{}, Histories: []History{}, SearchKeywords: []string{},
		Sources: []source.BookSource{}, Prefs: map[string]string{},
		Progress: []Progress{}, Series: []Series{}, Bookmarks: []Bookmark{},
		Markings: []Marking{}, ReadRecords: []ReadRecord{}, Tombstones: []Tombstone{},
	}
}

func (d Document) ProgressOnly() Document {
	out := NewDocument()
	out.Kind = KindProgress
	out.ExportedAt = d.ExportedAt
	out.DeviceID = d.DeviceID
	out.DeviceName = d.DeviceName
	out.Progress = append([]Progress(nil), d.Progress...)
	return out
}

func (d Document) ItemCount() int {
	return len(d.Collects) + len(d.Histories) + len(d.Bookmarks) +
		len(d.Markings) + len(d.ReadRecords) + len(d.Progress)
}

func (d Document) Encode() (string, error) {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b) + "\n", nil
}

// Decode validates the format and normalizes v1 documents into v2.
func Decode(text string) (Document, error) {
	var doc Document
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		return Document{}, fmt.Errorf("备份文件不是合法 JSON：%w", err)
	}
	if doc.Format == EncryptedFormat {
		return Document{}, errors.New("这是加密备份，需要先输入密码解开")
	}
	if doc.Format != Format {
		return Document{}, errors.New("不是 mimao 小说备份文件")
	}
	if doc.Version < 1 || doc.Version > Version {
		return Document{}, errors.New("备份版本不兼容")
	}
	if doc.Kind != KindProgress {
		doc.Kind = KindFull
	}
	if doc.Prefs == nil {
		doc.Prefs = map[string]string{}
	}
	if doc.Version == 1 {
		doc.LegacyV1 = true
		doc.Progress = synthesizeV1Progress(doc)
	}
	return doc, nil
}

// synthesizeV1Progress derives progress from collects/histories for v1 docs.
func synthesizeV1Progress(doc Document) []Progress {
	byKey := make(map[string]Progress)
	put := func(bookID, sourceKey string, chapterIndex, chapterCount int, at *time.Time) {
		if bookID == "" || chapterIndex <= 0 {
			return
		}
		key := BookKey(bookID, sourceKey)
		existing, ok := byKey[key]
		if !ok || chapterIndex > existing.ChapterIndex ||
			(chapterIndex == existing.ChapterIndex && isAfter(at, existing.UpdatedAt)) {
			byKey[key] = Progress{
				BookID: bookID, SourceKey: sourceKey, ChapterIndex: chapterIndex,
				ChapterCount: chapterCount, ReadCount: 1, UpdatedAt: at,
			}
		}
	}
	for _, c := range doc.Collects {
		put(c.Book.ID, c.Book.SourceKey, c.ChapterIndex, c.ChapterCount, c.UpdatedAt)
	}
	for _, h := range doc.Histories {
		put(h.Book.ID, h.Book.SourceKey, h.ChapterIndex, h.ChapterCount, h.OpenedAt)
	}
	out := make([]Progress, 0, len(byKey))
	for _, p := range byKey {
		out = append(out, p)
	}
	return out
}

func isAfter(left, right *time.Time) bool {
	if left == nil {
		return false
	}
	if right == nil {
		return true
	}
	return left.After(*right)
}

func parseTime(s string) *time.Time {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil
	}
	return &t
}

func timePtr(t time.Time) *time.Time { return &t }
