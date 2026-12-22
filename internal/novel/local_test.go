package novel_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/analyzer"
	"github.com/rinnki-L/mimao/internal/novel/data"
	"github.com/rinnki-L/mimao/internal/novel/engine"
	"github.com/rinnki-L/mimao/internal/novel/local"
)

// TestLocalEncodingAndSplitting verifies BOM / UTF-8 / UTF-16 / GBK sniffing,
// lossy fallback, streaming TXT/Markdown splitting and EPUB spine parsing.
func TestLocalEncodingAndSplitting(t *testing.T) {
	txt := "第一章 开端\n正文内容一。\n\n第二章 发展\n正文内容二。\n\n第三章 结尾\n正文内容三。\n"
	gbkBytes, _, err := transform.Bytes(simplifiedchinese.GBK.NewEncoder(), []byte(txt))
	if err != nil {
		t.Fatal(err)
	}
	guess := analyzer.SniffEncoding(gbkBytes)
	if guess.Encoding != analyzer.EncGBK || guess.Lossy {
		t.Fatalf("GBK guess = %+v", guess)
	}
	decoded := analyzer.DecodeText(gbkBytes, guess.Encoding, false)
	if decoded != txt {
		t.Fatalf("GBK decode mismatch: %q", decoded)
	}

	// UTF-16 LE with BOM.
	utf16LE := append([]byte{0xFF, 0xFE}, utf16Encode(txt, true)...)
	guess = analyzer.SniffEncoding(utf16LE)
	if guess.Encoding != analyzer.EncUTF16LE {
		t.Fatalf("UTF-16LE guess = %+v", guess)
	}
	if got := analyzer.DecodeText(utf16LE, guess.Encoding, false); got != txt {
		t.Fatalf("UTF-16LE decode mismatch: %q", got)
	}
	// UTF-8 BOM.
	if got := analyzer.DecodeText(append([]byte{0xEF, 0xBB, 0xBF}, []byte(txt)...), analyzer.EncUTF8, false); got != txt {
		t.Fatalf("UTF-8 BOM not stripped: %q", got)
	}
	// Undecodable bytes -> lossy fallback with warning.
	lossy := analyzer.SniffEncoding([]byte{0x81, 0x30, 0xFF, 0xFE, 0x02})
	if !lossy.Lossy || lossy.Warning == "" {
		t.Fatalf("expected lossy fallback, got %+v", lossy)
	}

	coreStore, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer coreStore.Close()
	store, err := data.New(coreStore)
	if err != nil {
		t.Fatal(err)
	}
	opener := map[string]local.Bytes{}
	svc := local.NewService(store, func(p string) local.Bytes {
		if b, ok := opener[p]; ok {
			return b
		}
		return local.NewFile(p)
	})

	mem := local.NewMemoryFile("样本.txt", gbkBytes)
	opener[mem.Path()] = mem
	book, err := svc.ImportBook(context.Background(), mem, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if book.Encoding != "gbk" || book.ChapterCount != 3 {
		t.Fatalf("imported book = %+v", book)
	}
	if book.Chapters[0].Title != "第一章 开端" || book.Chapters[2].Title != "第三章 结尾" {
		t.Fatalf("chapters = %+v", book.Chapters)
	}
	paragraphs, err := svc.ReadChapter(context.Background(), book, 1)
	if err != nil || len(paragraphs) != 1 || paragraphs[0] != "第二章 发展\n正文内容二。" {
		t.Fatalf("chapter 1 paragraphs = %#v, err=%v", paragraphs, err)
	}

	// Markdown shallowest heading wins.
	md := local.MemoryFileText("书.md", "# 第一卷\n## 不该切的标题\n# 第二卷\n正文\n")
	opener[md.Path()] = md
	mdBook, err := svc.ImportBook(context.Background(), md, "", nil)
	if err != nil || mdBook.ChapterCount != 2 || mdBook.Chapters[0].Title != "第一卷" {
		t.Fatalf("markdown split = %+v, err=%v", mdBook, err)
	}

	// EPUB: container.xml -> OPF -> spine.
	epubData := buildTestEPUB(t)
	epubFile := local.NewMemoryFile("测试.epub", epubData)
	opener[epubFile.Path()] = epubFile
	epubBook, err := svc.ImportBook(context.Background(), epubFile, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if epubBook.Format != local.FormatEPUB || epubBook.ChapterCount != 2 ||
		epubBook.Chapters[0].Title != "序" || epubBook.Chapters[1].Href != "OEBPS/ch2.xhtml" {
		t.Fatalf("epub book = %+v", epubBook)
	}
	epubParagraphs, err := svc.ReadChapter(context.Background(), epubBook, 1)
	if err != nil || len(epubParagraphs) == 0 || !strings.Contains(epubParagraphs[0], "第二章内容") {
		t.Fatalf("epub chapter = %#v, err=%v", epubParagraphs, err)
	}
}

// TestLocalFileMissingDetection verifies that a moved/deleted local file
// surfaces as *local.FileMissing on detail and chapter reads.
func TestLocalFileMissingDetection(t *testing.T) {
	coreStore, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer coreStore.Close()
	store, err := data.New(coreStore)
	if err != nil {
		t.Fatal(err)
	}
	missing := errors.New("file removed")
	svc := local.NewService(store, func(string) local.Bytes { return missingBytes{err: missing} })
	book := local.Book{
		ID: local.BookIDFromPath("gone.txt"), Path: "gone.txt", Title: "已移走",
		Format: local.FormatTXT, Encoding: "utf-8", ChapterCount: 1,
		Chapters: []local.Chapter{{Title: "第一章", Start: 0, End: 10}},
	}
	if err := store.UpsertLocalBook(context.Background(), data.LocalBookRow{
		ID: book.ID, Path: book.Path, Title: book.Title, Format: "txt",
		Encoding: "utf-8", ChapterCount: 1, TOCJSON: local.EncodeTOC(book.Chapters),
	}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.ReadChapter(context.Background(), book, 0)
	var fileMissing *local.FileMissing
	if !errors.As(err, &fileMissing) {
		t.Fatalf("expected *local.FileMissing, got %v", err)
	}
	// The unified local engine dispatches to the local service by virtual sourceKey.
	combined := &engine.LocalEngine{Local: svc}
	detail, err := combined.BookDetail(context.Background(), engine.NovelLocalBookSource(), engine.LocalRefOf(&book), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Title != "已移走" || len(detail.Chapters) != 1 {
		t.Fatalf("local detail = %+v", detail)
	}
}

type missingBytes struct{ err error }

func (m missingBytes) Path() string { return "gone.txt" }
func (m missingBytes) Length() (int64, error) {
	return 0, &local.FileMissing{Path: "gone.txt", Err: m.err}
}
func (m missingBytes) Read(int64, int) ([]byte, error) {
	return nil, &local.FileMissing{Path: "gone.txt", Err: m.err}
}
func (m missingBytes) ReadAll() ([]byte, error) {
	return nil, &local.FileMissing{Path: "gone.txt", Err: m.err}
}

func utf16Encode(s string, littleEndian bool) []byte {
	var out []byte
	for _, r := range s {
		if r < 0x10000 {
			lo, hi := byte(r&0xff), byte(r>>8)
			if littleEndian {
				out = append(out, lo, hi)
			} else {
				out = append(out, hi, lo)
			}
		}
	}
	return out
}

func buildTestEPUB(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name, body string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	write("META-INF/container.xml", `<?xml version="1.0"?><container><rootfiles><rootfile full-path="OEBPS/content.opf"/></rootfiles></container>`)
	write("OEBPS/content.opf", `<?xml version="1.0"?><package><metadata><dc:title>测试书</dc:title><dc:creator>作者</dc:creator></metadata>`+
		`<manifest><item id="c1" href="ch1.xhtml"/><item id="c2" href="ch2.xhtml"/></manifest>`+
		`<spine><itemref idref="c1"/><itemref idref="c2"/></spine></package>`)
	write("OEBPS/ch1.xhtml", `<html><head><title>序</title></head><body><p>第一章内容</p></body></html>`)
	write("OEBPS/ch2.xhtml", `<html><head><title>第二章</title></head><body><p>第二章内容</p><br/><p>下一段</p></body></html>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
