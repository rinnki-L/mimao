package novel_test

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/data"
	"github.com/rinnki-L/mimao/internal/novel/engine"
	"github.com/rinnki-L/mimao/internal/novel/local"
	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

type fakeTransport struct {
	responses map[string]string
	calls     []string
}

func (f *fakeTransport) Send(req engine.Request) (engine.Response, error) {
	f.calls = append(f.calls, req.Method+" "+req.URL)
	body, ok := f.responses[req.URL]
	if !ok {
		if decoded, err := url.QueryUnescape(req.URL); err == nil {
			body, ok = f.responses[decoded]
		}
	}
	if !ok {
		return engine.Response{URL: req.URL, StatusCode: 404, Body: "not found"}, nil
	}
	return engine.Response{URL: req.URL, StatusCode: 200, Body: body}, nil
}

// TestLegadoEngineFourStepChain verifies search -> detail/toc -> content with
// real rule parsing and goja, plus the virtual local source dispatch.
func TestLegadoEngineFourStepChain(t *testing.T) {
	tr := &fakeTransport{responses: map[string]string{
		"https://site.test/search?q=三体&page=1": `<ul class="books"><li><a href="/book/1">三体</a><span>刘慈欣</span></li></ul>`,
		"https://site.test/book/1":             `<div id="info"><h1>三体</h1><p class="author">刘慈欣</p><div class="intro">科幻小说</div><a class="toc" href="/toc/1">目录</a></div>`,
		"https://site.test/toc/1":              `<ul class="chapters"><li><a href="/chapter/1">第一章</a></li><li><a href="/chapter/2">第二章</a></li></ul>`,
		"https://site.test/chapter/1":          `<div id="content"><p>这是第一段。</p><p>这是第二段。</p></div>`,
	}}
	raw := map[string]any{
		"bookSourceName": "测试书源", "bookSourceUrl": "https://site.test",
		"searchUrl": "/search?q={{key}}&page={{page}}",
		"ruleSearch": map[string]any{
			"bookList": "ul.books > li", "name": "a@text", "author": "span@text",
			"bookUrl": "a@href",
		},
		"ruleBookInfo": map[string]any{
			"init": "#info", "name": "h1@text", "author": ".author@text",
			"intro": ".intro@text", "tocUrl": ".toc@href",
		},
		"ruleToc": map[string]any{
			"chapterList": "ul.chapters > li", "chapterName": "a@text", "chapterUrl": "a@href",
		},
		"ruleContent": map[string]any{"content": "#content@html"},
	}
	src := source.FromLegado(raw)
	eng := engine.NewLegadoEngine(tr, "mimao-test")
	defer eng.Close()
	ctx := context.Background()

	books, err := eng.SearchSource(ctx, src, "三体", 1)
	if err != nil || len(books) != 1 || books[0].Title != "三体" || books[0].Author != "刘慈欣" {
		t.Fatalf("search = %+v, err=%v", books, err)
	}
	ref := models.Ref{ID: books[0].ID, SourceKey: src.Key, BookURL: books[0].BookURL}
	detail, err := eng.BookDetail(ctx, src, ref, "", "")
	if err != nil || detail.Title != "三体" || len(detail.Chapters) != 2 {
		t.Fatalf("detail = %+v, err=%v", detail, err)
	}
	if detail.Chapters[0].Title != "第一章" || detail.Chapters[1].URL != "https://site.test/chapter/2" {
		t.Fatalf("chapters = %+v", detail.Chapters)
	}
	content, err := eng.ContentFor(ctx, src, ref, detail.Chapters[0])
	if err != nil || len(content.Paragraphs) != 2 || content.Paragraphs[0] != "这是第一段。" {
		t.Fatalf("content = %+v, err=%v", content, err)
	}

	// URL expansions: @js, {{key}}, <1,2,3> and ,{method,body,headers}
	u, err := engine.ResolveURL("https://site.test/list/<1,2,3>", "https://site.test", engine.URLOptions{Page: 2})
	if err != nil || u.URL != "https://site.test/list/2" {
		t.Fatalf("page selection = %q, err=%v", u.URL, err)
	}
	if !engine.SupportsPageSelection("https://site.test/list/<1,2,3>") {
		t.Fatalf("expected page selection support")
	}
	if got := engine.ApplyExplorePageParam("https://site.test/list", "p", 3); !strings.HasSuffix(got, "?p=3") {
		t.Fatalf("explore page param = %q", got)
	}

	// Virtual local source is dispatched to the local service and excluded from online search.
	coreStore, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer coreStore.Close()
	dataStore, err := data.New(coreStore)
	if err != nil {
		t.Fatal(err)
	}
	mem := local.MemoryFileText("本地书.txt", "第一章 本地\n本地正文。\n第二章 本地二\n更多正文。\n")
	localSvc := local.NewService(dataStore, func(string) local.Bytes { return mem })
	book, err := localSvc.ImportBook(ctx, mem, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	combined := &engine.LocalEngine{Local: localSvc, Online: eng}
	virtual := engine.NovelLocalBookSource()
	res, err := combined.SearchSource(ctx, virtual, "三体", 1)
	if err != nil || len(res) != 0 {
		t.Fatalf("local virtual source should not appear in online search: %+v, err=%v", res, err)
	}
	localRef := engine.LocalRefOf(&book)
	localDetail, err := combined.BookDetail(ctx, virtual, localRef, "", "")
	if err != nil || localDetail.Title != "本地书" || len(localDetail.Chapters) != 2 {
		t.Fatalf("local detail = %+v, err=%v", localDetail, err)
	}
	localContent, err := combined.ContentFor(ctx, virtual, localRef, localDetail.Chapters[0])
	if err != nil || len(localContent.Paragraphs) == 0 || !strings.Contains(localContent.Paragraphs[0], "第一章 本地") {
		t.Fatalf("local content = %+v, err=%v", localContent, err)
	}
	// Online source still goes through the Legado engine.
	onlineDetail, err := combined.BookDetail(ctx, src, ref, "", "")
	if err != nil || onlineDetail.Title != "三体" {
		t.Fatalf("online detail via combined engine = %+v, err=%v", onlineDetail, err)
	}
}
