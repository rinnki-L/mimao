package local

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rinnki-L/mimao/internal/novel/analyzer"
	"github.com/rinnki-L/mimao/internal/novel/data"
)

// Service is the persistence + read facade for local books.
// The opener parameter lets tests inject MemoryFile instances.
type Service struct {
	store  *data.Store
	opener func(string) Bytes
}

func NewService(store *data.Store, opener func(string) Bytes) *Service {
	if opener == nil {
		opener = func(p string) Bytes { return NewFile(p) }
	}
	return &Service{store: store, opener: opener}
}

func (s *Service) List(ctx context.Context) ([]Book, error) {
	rows, err := s.store.ListLocalBooks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Book, 0, len(rows))
	for _, r := range rows {
		out = append(out, bookFromRow(r))
	}
	return out, nil
}

func (s *Service) ByID(ctx context.Context, id string) (*Book, error) {
	row, err := s.store.LocalBook(ctx, id)
	if err != nil || row == nil {
		return nil, err
	}
	b := bookFromRow(*row)
	return &b, nil
}

func (s *Service) RulesOrDefault(ctx context.Context) ([]data.TxtTocRule, error) {
	rules, err := s.store.LoadTxtRules(ctx)
	if err != nil || len(rules) == 0 {
		return data.DefaultTxtRules, err
	}
	return rules, nil
}

// Probe inspects a file without writing to the database.
func (s *Service) Probe(ctx context.Context, src Bytes, titleHint string, rules []data.TxtTocRule) (Probe, error) {
	format, ok := FormatFromPath(src.Path())
	if !ok {
		return Probe{}, &FormatException{"不支持的文件类型：" + src.Path() + "。目前支持 TXT / EPUB / Markdown。"}
	}
	size, err := src.Length()
	if err != nil {
		return Probe{}, err
	}
	title := TitleFromPath(src.Path(), titleHint)
	switch format {
	case FormatEPUB:
		epub, err := ParseEPUB(src)
		if err != nil {
			return Probe{}, err
		}
		if title == "" {
			title = epub.Title
		}
		return Probe{
			Format: format, Title: title, Author: epub.Author, ByteSize: size,
			TOC: TOC{Chapters: epub.Chapters, Warning: epub.Warning}, Warning: epub.Warning,
		}, nil
	default:
		head, err := src.Read(0, analyzer.SniffWindow)
		if err != nil {
			return Probe{}, err
		}
		guess := analyzer.SniffEncoding(head)
		enc := guess.Encoding
		if rules == nil {
			rules, err = s.RulesOrDefault(ctx)
			if err != nil {
				return Probe{}, err
			}
		}
		var split SplitResult
		if format == FormatMarkdown {
			split, err = SplitMarkdown(src, enc)
		} else {
			split, err = SplitTXT(src, enc, rules)
		}
		if err != nil {
			return Probe{}, err
		}
		var warnings []string
		if guess.Warning != "" {
			warnings = append(warnings, guess.Warning)
		}
		if split.Warning != "" {
			warnings = append(warnings, split.Warning)
		}
		return Probe{
			Format: format, Title: title, ByteSize: size, Encoding: string(enc),
			Lossy: guess.Lossy, TOC: TOC{Chapters: split.Chapters, Warning: split.Warning},
			Warning: strings.Join(warnings, "\n"),
		}, nil
	}
}

// ImportBook probes and persists a book; importing the same path updates its
// TOC and metadata while keeping its ID and reading progress.
func (s *Service) ImportBook(ctx context.Context, src Bytes, titleHint string, rules []data.TxtTocRule) (Book, error) {
	probed, err := s.Probe(ctx, src, titleHint, rules)
	if err != nil {
		return Book{}, err
	}
	row := data.LocalBookRow{
		ID:           BookIDFromPath(src.Path()),
		Path:         src.Path(),
		Title:        probed.Title,
		Author:       probed.Author,
		Format:       string(probed.Format),
		Encoding:     probed.Encoding,
		ByteSize:     probed.ByteSize,
		ChapterCount: len(probed.TOC.Chapters),
		TOCJSON:      EncodeTOC(probed.TOC.Chapters),
		AddedAt:      time.Now(),
	}
	if err := s.store.UpsertLocalBook(ctx, row); err != nil {
		return Book{}, err
	}
	return bookFromRow(row), nil
}

// Resplit re-runs TOC rules on the stored path (does not touch progress).
func (s *Service) Resplit(ctx context.Context, id string, rules []data.TxtTocRule) (Book, error) {
	book, err := s.ByID(ctx, id)
	if err != nil {
		return Book{}, err
	}
	if book == nil {
		return Book{}, &FileMissing{Path: id, Err: fmt.Errorf("这本书不在本地书库里")}
	}
	src := s.opener(book.Path)
	probed, err := s.Probe(ctx, src, book.Title, rules)
	if err != nil {
		return Book{}, err
	}
	book.Format = probed.Format
	book.Encoding = probed.Encoding
	book.ByteSize = probed.ByteSize
	book.ChapterCount = len(probed.TOC.Chapters)
	book.Chapters = probed.TOC.Chapters
	if err := s.store.UpsertLocalBook(ctx, rowFromBook(*book)); err != nil {
		return Book{}, err
	}
	return *book, nil
}

// Relocate validates the new path before updating the DB.
func (s *Service) Relocate(ctx context.Context, id, newPath string) (Book, error) {
	book, err := s.ByID(ctx, id)
	if err != nil {
		return Book{}, err
	}
	if book == nil {
		return Book{}, &FileMissing{Path: id, Err: fmt.Errorf("这本书不在本地书库里")}
	}
	src := s.opener(newPath)
	probed, err := s.Probe(ctx, src, book.Title, nil)
	if err != nil {
		return Book{}, err
	}
	book.Path = newPath
	book.Format = probed.Format
	book.Encoding = probed.Encoding
	book.ByteSize = probed.ByteSize
	book.ChapterCount = len(probed.TOC.Chapters)
	book.Chapters = probed.TOC.Chapters
	if err := s.store.UpsertLocalBook(ctx, rowFromBook(*book)); err != nil {
		return Book{}, err
	}
	return *book, nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	return s.store.DeleteLocalBook(ctx, id)
}

// ReadChapter returns the paragraphs of one chapter from the cached TOC.
// Missing files surface as *FileMissing so pages can offer "relocate file".
func (s *Service) ReadChapter(ctx context.Context, book Book, chapterIndex int) ([]string, error) {
	if chapterIndex < 0 || chapterIndex >= len(book.Chapters) {
		return nil, nil
	}
	ch := book.Chapters[chapterIndex]
	src := s.opener(book.Path)
	if book.Format == FormatEPUB {
		if ch.Href == "" {
			return nil, nil
		}
		return ReadEPUBChapter(src, ch.Href)
	}
	enc, ok := analyzer.TextEncodingFromKey(book.Encoding)
	if !ok {
		enc = analyzer.EncUTF8
	}
	total, err := src.Length()
	if err != nil {
		return nil, err
	}
	start := int64(ch.Start)
	if start < 0 {
		start = 0
	}
	if start > total {
		start = total
	}
	end := int64(ch.End)
	if end < start {
		end = start
	}
	if end > total {
		end = total
	}
	if end <= start {
		return nil, nil
	}
	// Read 4 extra bytes and trim at a safe boundary so multi-byte characters
	// split across chapter ranges never become U+FFFD.
	raw, err := src.Read(start, int(end-start)+4)
	if err != nil {
		return nil, err
	}
	want := int(end - start)
	if want > len(raw) {
		want = len(raw)
	}
	safe := analyzer.SafeDecodeEnd(raw, 0, want, enc)
	if safe < 0 {
		safe = 0
	}
	if safe > len(raw) {
		safe = len(raw)
	}
	return ParagraphsFromText(analyzer.DecodeText(raw[:safe], enc, true)), nil
}

func bookFromRow(r data.LocalBookRow) Book {
	format, _ := FormatFromKey(r.Format)
	return Book{
		ID: r.ID, Path: r.Path, Title: r.Title, Author: r.Author,
		Format: format, Encoding: r.Encoding, ByteSize: r.ByteSize,
		ChapterCount: r.ChapterCount, Chapters: DecodeTOC(r.TOCJSON), AddedAt: r.AddedAt,
	}
}

func rowFromBook(b Book) data.LocalBookRow {
	return data.LocalBookRow{
		ID: b.ID, Path: b.Path, Title: b.Title, Author: b.Author,
		Format: string(b.Format), Encoding: b.Encoding, ByteSize: b.ByteSize,
		ChapterCount: b.ChapterCount, TOCJSON: EncodeTOC(b.Chapters), AddedAt: b.AddedAt,
	}
}
