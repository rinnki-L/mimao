package engine

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/rinnki-L/mimao/internal/novel/local"
	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

// NovelLocalBookSource is the virtual source that lets local files travel
// through the same NovelOnlineEngine pipeline as online books.
func NovelLocalBookSource() source.BookSource {
	return source.BookSource{
		Key:     local.SourceKey,
		Name:    local.SourceLabel,
		URL:     local.SourceURL,
		Type:    3,
		Enabled: true,
		Raw: map[string]any{
			"bookSourceName":  local.SourceLabel,
			"bookSourceUrl":   local.SourceURL,
			"bookSourceType":  3,
			"bookSourceGroup": "本地",
			"enabled":         true,
		},
	}
}

// LocalSourceStore appends the virtual source to the source list used by
// detail / reader pages (never to source management or online search).
type LocalSourceStore struct {
	Inner func(context.Context) ([]source.BookSource, error)
}

func (s LocalSourceStore) LoadAll(ctx context.Context) ([]source.BookSource, error) {
	base, err := s.Inner(ctx)
	if err != nil {
		return nil, err
	}
	for _, src := range base {
		if src.Key == local.SourceKey {
			return base, nil
		}
	}
	return append(append([]source.BookSource(nil), base...), NovelLocalBookSource()), nil
}

// LocalEngine dispatches by sourceKey: virtual source -> local.Service,
// everything else -> wrapped online engine.
type LocalEngine struct {
	Local  *local.Service
	Online NovelOnlineEngine
}

func (e *LocalEngine) isLocal(src source.BookSource) bool {
	return src.Key == local.SourceKey
}

func (e *LocalEngine) online() (NovelOnlineEngine, error) {
	if e.Online == nil {
		return nil, fmt.Errorf("在线书源引擎未启用，无法加载在线内容。重启应用后再试。")
	}
	return e.Online, nil
}

func (e *LocalEngine) SearchSource(ctx context.Context, src source.BookSource, keyword string, page int) ([]models.Summary, error) {
	if e.isLocal(src) {
		return nil, nil
	}
	inner, err := e.online()
	if err != nil {
		return nil, err
	}
	return inner.SearchSource(ctx, src, keyword, page)
}

func (e *LocalEngine) ExploreKinds(ctx context.Context, src source.BookSource) ([]ExploreKind, error) {
	if e.isLocal(src) {
		return nil, nil
	}
	inner, err := e.online()
	if err != nil {
		return nil, nil
	}
	return inner.ExploreKinds(ctx, src)
}

func (e *LocalEngine) ExploreSource(ctx context.Context, src source.BookSource, kind ExploreKind, page int) ([]models.Summary, error) {
	if e.isLocal(src) {
		return nil, nil
	}
	inner, err := e.online()
	if err != nil {
		return nil, err
	}
	return inner.ExploreSource(ctx, src, kind, page)
}

func (e *LocalEngine) BookDetail(ctx context.Context, src source.BookSource, ref models.Ref,
	titleHint, authorHint string) (models.Detail, error) {
	if !e.isLocal(src) {
		inner, err := e.online()
		if err != nil {
			return models.Detail{}, err
		}
		return inner.BookDetail(ctx, src, ref, titleHint, authorHint)
	}
	book, err := e.requireBook(ctx, ref.ID)
	if err != nil {
		return models.Detail{}, err
	}
	chapters := make([]models.Chapter, 0, len(book.Chapters))
	for i, ch := range book.Chapters {
		chapters = append(chapters, models.Chapter{
			ID: chapterIDOf(book, i), Title: ch.Title, Index: i, URL: "",
		})
	}
	sizeText := fmt.Sprintf("%d KB", (book.ByteSize+1023)/1024)
	if book.ByteSize >= 1024*1024 {
		sizeText = fmt.Sprintf("%.1f MB", float64(book.ByteSize)/1024/1024)
	}
	encoding := ""
	if enc, ok := localEncodingLabel(book.Encoding); ok {
		encoding = " · " + enc
	}
	return models.Detail{
		Ref: LocalRefOf(book), Title: book.Title, Author: book.Author,
		Intro: fmt.Sprintf("本地文件 · %s%s · %s\n%s", book.Format.Label(), encoding, sizeText, book.Path),
		Kind:  book.Format.Label(), LatestChapter: lastOrEmpty(chapters), Chapters: chapters,
	}, nil
}

func (e *LocalEngine) ContentFor(ctx context.Context, src source.BookSource, ref models.Ref, chapter models.Chapter) (models.Content, error) {
	if !e.isLocal(src) {
		inner, err := e.online()
		if err != nil {
			return models.Content{}, err
		}
		return inner.ContentFor(ctx, src, ref, chapter)
	}
	book, err := e.requireBook(ctx, ref.ID)
	if err != nil {
		return models.Content{}, err
	}
	idx := -1
	for i := range book.Chapters {
		if chapter.ID != "" && chapterIDOf(book, i) == chapter.ID {
			idx = i
			break
		}
	}
	if idx < 0 && chapter.Index >= 0 && chapter.Index < len(book.Chapters) {
		idx = chapter.Index
	}
	if idx < 0 {
		return models.Content{}, fmt.Errorf("这一章不在本地书的目录里（文件可能换过版本）。回到详情页刷新目录，或重新导入这个文件。")
	}
	paragraphs, err := e.Local.ReadChapter(ctx, *book, idx)
	if err != nil {
		return models.Content{}, err
	}
	return models.Content{ChapterID: chapterIDOf(book, idx), Title: book.Chapters[idx].Title, Paragraphs: paragraphs}, nil
}

func (e *LocalEngine) Close() {
	if e.Online != nil {
		e.Online.Close()
	}
}

func (e *LocalEngine) requireBook(ctx context.Context, id string) (*local.Book, error) {
	book, err := e.Local.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if book == nil {
		return nil, fmt.Errorf("这本书不在本地书库里（导入记录可能已被删除）。回到书架重新导入这个文件。")
	}
	return book, nil
}

func chapterIDOf(book *local.Book, i int) string {
	if href := book.Chapters[i].Href; href != "" {
		return href
	}
	return fmt.Sprint(i)
}

func lastOrEmpty(ch []models.Chapter) string {
	if len(ch) == 0 {
		return ""
	}
	return ch[len(ch)-1].Title
}

func localEncodingLabel(key string) (string, bool) {
	switch strings.ToLower(key) {
	case "utf-8", "utf8":
		return "UTF-8", true
	case "utf-16le":
		return "UTF-16 LE", true
	case "utf-16be":
		return "UTF-16 BE", true
	case "gbk":
		return "GBK", true
	case "gb18030":
		return "GB18030", true
	case "big5":
		return "Big5", true
	}
	return "", false
}

// LocalRefOf builds the canonical ref of an imported local book.
func LocalRefOf(book *local.Book) models.Ref {
	return models.Ref{
		ID: book.ID, SourceName: local.SourceName, SourceKey: local.SourceKey,
		BookURL: local.SourceURL + "/" + book.ID,
	}
}

// LocalSummaryOf builds a summary suitable for shelf projection.
func LocalSummaryOf(book *local.Book) models.Summary {
	return models.Summary{
		ID: book.ID, Title: book.Title, Author: book.Author,
		SourceName: local.SourceName, SourceKey: local.SourceKey,
		BookURL: local.SourceURL + "/" + book.ID,
	}
}

var _ = base64.RawURLEncoding
