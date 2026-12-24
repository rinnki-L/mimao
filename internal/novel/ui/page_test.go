package novelui_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel"
	"github.com/rinnki-L/mimao/internal/novel/backup"
	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

// fakeSite is an in-memory HTTP transport: no network is touched.
type fakeSite struct {
	mu       sync.Mutex
	requests []string
}

func (f *fakeSite) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req.URL.String())
	f.mu.Unlock()
	path := req.URL.Path
	body := ""
	status := http.StatusOK
	switch path {
	case "/search":
		body = `<ul class="books"><li><a href="/book/1">三体</a><span>刘慈欣</span></li></ul>`
	case "/book/1":
		body = `<div id="info"><h1>三体</h1><p class="author">刘慈欣</p><div class="intro">科幻小说</div><a class="toc" href="/toc/1">目录</a></div>`
	case "/toc/1":
		body = `<ul class="chapters"><li><a href="/chapter/1">第一章</a></li><li><a href="/chapter/2">第二章</a></li></ul>`
	case "/chapter/1":
		body = `<div id="content"><p>这是第一段。</p><p>这是第二段。</p></div>`
	case "/chapter/2":
		body = `<div id="content"><p>这是第二章正文。</p></div>`
	case "/api/v3/voice/book":
		body = `{"code":0,"data":{"list":[{"id":3331832,"name":"好书快读（1年级）","cover":"http://c/1.jpg","total":2,"extra":{"author":"主播A"}}]}}`
	case "/voice/album/units":
		body = `{"code":0,"data":{"total":2,"list":[{"id":1,"title":"第一章 红旗飞扬","duration":60,"file":"http://a/1.m4a"},{"id":2,"title":"第二章 爱的传递","duration":61,"file":"http://a/2.m4a"}]}}`
	default:
		status = http.StatusNotFound
		body = "not found"
	}
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

func (f *fakeSite) sawPath(path string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.requests {
		if strings.Contains(u, path) {
			return true
		}
	}
	return false
}

func testSourceRaw() map[string]any {
	return map[string]any{
		"bookSourceName": "测试书源", "bookSourceUrl": "https://site.test",
		"bookSourceGroup": "玄幻",
		"searchUrl":       "/search?q={{key}}&page={{page}}",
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
}

func newTestModule(t *testing.T, tr http.RoundTripper) *novel.Module {
	t.Helper()
	st, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	m := &novel.Module{}
	if err := m.Init(core.Deps{Store: st, HTTP: &http.Client{Transport: tr}, DataDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	return m
}

func seedSource(t *testing.T, m *novel.Module) {
	t.Helper()
	if err := m.Store.UpsertSource(context.Background(), source.FromLegado(testSourceRaw())); err != nil {
		t.Fatal(err)
	}
}

func click(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	if err := tester.Click(label); err != nil {
		t.Fatalf("click %q: %v (texts=%v)", label, err, tester.Texts())
	}
	tester.Frame()
	tester.Advance(core.MotionSlow)
	tester.Frame()
}

func waitFor(t *testing.T, tester *ui.Tester, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 400; i++ {
		tester.Frame()
		if cond() {
			tester.Advance(core.MotionSlow)
			tester.Frame()
			return
		}
		runtime.Gosched()
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; texts=%v", what, tester.Texts())
}

func waitSetting(t *testing.T, tester *ui.Tester, m *novel.Module, key, want string) {
	t.Helper()
	waitFor(t, tester, key+"="+want, func() bool {
		v, ok, err := m.Store.GetSetting(key)
		return err == nil && ok && v == want
	})
}

func focusInput(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	info, ok := tester.Access(label)
	if !ok {
		t.Fatalf("input %q not found in access tree: %v", label, tester.Texts())
	}
	r := info.Bounds
	tester.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tester.Frame()
}

func typeInto(t *testing.T, tester *ui.Tester, label, text string) {
	t.Helper()
	focusInput(t, tester, label)
	tester.Type(text)
	tester.Frame()
}

func TestFiveEntriesSwitch(t *testing.T) {
	m := newTestModule(t, &fakeSite{})
	tester := ui.NewTester(m.View, 1100, 760)
	tester.Frame()
	waitFor(t, tester, "home empty state", func() bool { return tester.HasText("还没有阅读记录") })
	for _, want := range []string{"首页", "书架", "发现", "订阅", "我的"} {
		if !tester.HasText(want) {
			t.Fatalf("sidebar missing %q: %v", want, tester.Texts())
		}
	}
	if !tester.HasText("书架藏书") || !tester.HasText("已导入书源") || !tester.HasText("本地书") {
		t.Fatalf("home stats missing: %v", tester.Texts())
	}

	click(t, tester, "书架")
	waitFor(t, tester, "shelf empty state", func() bool {
		return tester.HasText("书架还是空的，因为还没有收藏任何小说。") && tester.HasText("下一步：")
	})

	click(t, tester, "发现")
	waitFor(t, tester, "discover empty state", func() bool {
		return tester.HasText("跨源搜索 · 结果合并排序") && tester.HasText("还没有开始搜索，所以这里空着。")
	})

	click(t, tester, "订阅")
	waitFor(t, tester, "subscribe empty state", func() bool {
		return tester.HasText("按书源分组快速定位") && tester.HasText("还没有可用的书源分组，订阅页因此没有内容。")
	})

	click(t, tester, "我的")
	waitFor(t, tester, "profile entries", func() bool {
		return tester.HasText("书源管理") && tester.HasText("本地书导入") && tester.HasText("备份与同步")
	})
}

func TestShelfFiveLayoutsPersist(t *testing.T) {
	m := newTestModule(t, &fakeSite{})
	ctx := context.Background()
	book := models.Summary{
		ID: "b1", Title: "测试书", Author: "作者", SourceName: models.SourceName,
		SourceKey: "k1", BookURL: "https://site.test/book/1", Kind: "科幻",
	}
	if err := m.Store.Collect(ctx, book, "玄幻", "", ""); err != nil {
		t.Fatal(err)
	}

	tester := ui.NewTester(m.View, 1100, 760)
	tester.Frame()
	click(t, tester, "书架")
	waitFor(t, tester, "shelf book", func() bool {
		return tester.HasText("测试书") && tester.HasText("网格") && tester.HasText("平板双列")
	})

	cases := []struct {
		label string
		key   string
		check string
	}{
		{"列表", "list", "测试书"},
		{"瀑布", "waterfall", "测试书"},
		{"文件夹分组", "folder", "玄幻（1）"},
		{"平板双列", "tablet", "测试书"},
		{"网格", "grid", "测试书"},
	}
	for _, tc := range cases {
		click(t, tester, tc.label)
		waitSetting(t, tester, m, "shelf_view", tc.key)
		waitFor(t, tester, "layout "+tc.label, func() bool { return tester.HasText(tc.check) })
	}
}

func TestEmptyStatesAndSearchInteraction(t *testing.T) {
	tr := &fakeSite{}
	m := newTestModule(t, tr)
	seedSource(t, m)
	ctx := context.Background()

	tester := ui.NewTester(m.View, 1100, 760)
	tester.Frame()
	waitFor(t, tester, "home empty state", func() bool {
		return tester.HasText("还没有阅读记录，所以这里空着。") && tester.HasText("下一步：")
	})
	click(t, tester, "发现")
	waitFor(t, tester, "discover empty state", func() bool {
		return tester.HasText("还没有开始搜索，所以这里空着。") && tester.HasText("下一步：")
	})

	typeInto(t, tester, "搜索书名", "三体")
	click(t, tester, "搜索")
	waitFor(t, tester, "merged search result", func() bool {
		return tester.HasText("查看详情") && tester.HasText("加入书架") &&
			tester.HasText("共 1 本合并结果（来自 1 个源）") && tester.HasText("刘慈欣")
	})
	if !tr.sawPath("/search") {
		t.Fatalf("fake HTTP did not receive a search request: %v", tr.requests)
	}

	click(t, tester, "加入书架")
	waitFor(t, tester, "book collected", func() bool {
		rows, err := m.Store.ListShelf(ctx)
		return err == nil && len(rows) == 1 && rows[0].Book.Title == "三体"
	})

	// A module with no searchable sources must show an actionable error state.
	empty := newTestModule(t, &fakeSite{})
	tester2 := ui.NewTester(empty.View, 1100, 760)
	tester2.Frame()
	click(t, tester2, "发现")
	typeInto(t, tester2, "搜索书名", "三体")
	click(t, tester2, "搜索")
	waitFor(t, tester2, "no-source error", func() bool {
		return tester2.HasText("没有可搜索的书源") && tester2.HasText("下一步：")
	})
}

func TestDetailReaderProgressAndPerBookSettings(t *testing.T) {
	tr := &fakeSite{}
	m := newTestModule(t, tr)
	seedSource(t, m)
	ctx := context.Background()

	tester := ui.NewTester(m.View, 1100, 760)
	tester.Frame()
	click(t, tester, "发现")
	typeInto(t, tester, "搜索书名", "三体")
	click(t, tester, "搜索")
	waitFor(t, tester, "search result", func() bool { return tester.HasText("查看详情") })
	click(t, tester, "查看详情")
	waitFor(t, tester, "detail loaded", func() bool {
		return tester.HasText("开始阅读") && tester.HasText("第一章") &&
			tester.HasText("第二章") && tester.HasText("科幻小说")
	})
	click(t, tester, "加入书架")
	waitFor(t, tester, "collected", func() bool {
		rows, err := m.Store.ListShelf(ctx)
		return err == nil && len(rows) == 1
	})

	click(t, tester, "开始阅读")
	waitFor(t, tester, "chapter 1 content", func() bool {
		return tester.HasText("这是第一段。") && tester.HasText("第 1/2 章")
	})
	rows, err := m.Store.ListShelf(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("shelf rows = %v, err=%v", rows, err)
	}
	ref := rows[0].Book.Ref()
	waitFor(t, tester, "progress chapter 1", func() bool {
		h, err := m.Store.History(ctx, ref)
		return err == nil && h != nil && h.ChapterIndex == 1 && h.ChapterCount == 2
	})

	click(t, tester, "下一章")
	waitFor(t, tester, "chapter 2 content", func() bool {
		return tester.HasText("这是第二章正文。") && tester.HasText("第 2/2 章")
	})
	waitFor(t, tester, "progress chapter 2", func() bool {
		h, err := m.Store.History(ctx, ref)
		return err == nil && h != nil && h.ChapterIndex == 2
	})

	click(t, tester, "设置")
	waitFor(t, tester, "reader settings panel", func() bool {
		return tester.HasText("阅读设置（字号 / 背景 / 翻页）")
	})
	click(t, tester, "仅对本书生效")
	click(t, tester, "字号 +")
	waitFor(t, tester, "per-book font size override", func() bool {
		v, ok, err := m.Store.GetSetting("reader_book_settings")
		if err != nil || !ok {
			return false
		}
		var parsed map[string]map[string]any
		if json.Unmarshal([]byte(v), &parsed) != nil {
			return false
		}
		ov, exists := parsed[ref.SourceKey+"|"+ref.ID]
		if !exists {
			return false
		}
		_, hasFont := ov["fontSize"]
		return hasFont
	})
	if v, ok, _ := m.Store.GetSetting("reader_font_size"); ok && v == "19" {
		t.Fatalf("per-book override must not change global font size, got %q", v)
	}
	click(t, tester, "恢复全局设置")
	waitSetting(t, tester, m, "reader_book_settings", "{}")

	click(t, tester, "目录")
	waitFor(t, tester, "toc drawer", func() bool { return tester.HasText("目录（2 章）") })
	click(t, tester, "第一章")
	waitFor(t, tester, "chapter 1 again", func() bool { return tester.HasText("这是第一段。") })
}

func TestLocalImportAndMissingFileMessage(t *testing.T) {
	m := newTestModule(t, &fakeSite{})
	dir := t.TempDir()
	path := filepath.Join(dir, "本地书.txt")
	content := "第一章 开始\n正文内容。\n第二章 继续\n更多正文。\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	tester := ui.NewTester(m.View, 1100, 760)
	tester.Frame()
	click(t, tester, "我的")
	click(t, tester, "本地书导入")
	waitFor(t, tester, "local empty state", func() bool {
		return tester.HasText("本地书导入（0）") && tester.HasText("还没有导入本地书，所以这里空着。") &&
			tester.HasText("下一步：")
	})
	typeInto(t, tester, "本地文件路径", path)
	click(t, tester, "导入")
	waitFor(t, tester, "local book imported", func() bool {
		return tester.HasText("本地书导入（1）") && tester.HasText("本地书") && tester.HasText("2 章")
	})

	click(t, tester, "阅读")
	waitFor(t, tester, "local detail", func() bool {
		return tester.HasText("本地文件") && tester.HasText("开始阅读")
	})
	click(t, tester, "开始阅读")
	waitFor(t, tester, "local chapter content", func() bool {
		return tester.HasText("正文内容")
	})

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	click(t, tester, "下一章")
	waitFor(t, tester, "missing file message", func() bool {
		return tester.HasText("本地文件已缺失或无法读取") && tester.HasText("下一步：") &&
			tester.HasText("重试本章") && tester.HasText("打开本地书导入")
	})
}

func TestSourceImportExportAndBackupPreview(t *testing.T) {
	m := newTestModule(t, &fakeSite{})
	ctx := context.Background()
	if err := m.Store.Collect(ctx, models.Summary{
		ID: "b1", Title: "三体", Author: "刘慈欣", SourceName: models.SourceName,
		SourceKey: "k1", BookURL: "https://site.test/book/1",
	}, "本地分组", "", ""); err != nil {
		t.Fatal(err)
	}

	tester := ui.NewTester(m.View, 1100, 1400)
	tester.Frame()
	click(t, tester, "我的")
	click(t, tester, "书源管理")
	waitFor(t, tester, "source empty state", func() bool {
		return tester.HasText("还没有导入任何书源，所以书源列表是空的。") && tester.HasText("下一步：")
	})

	raw, err := json.Marshal(testSourceRaw())
	if err != nil {
		t.Fatal(err)
	}
	typeInto(t, tester, "书源 JSON", string(raw))
	click(t, tester, "导入书源")
	waitFor(t, tester, "source imported", func() bool {
		return tester.HasText("已导入 1 个书源") && tester.HasText("测试书源") && tester.HasText("编辑 JSON")
	})
	click(t, tester, "编辑 JSON")
	waitFor(t, tester, "source editor", func() bool {
		return tester.HasText("编辑书源原始 JSON：测试书源")
	})
	click(t, tester, "校验")
	waitFor(t, tester, "source validated", func() bool { return tester.HasText("校验通过") })
	click(t, tester, "保存")
	waitFor(t, tester, "source saved", func() bool { return tester.HasText("已保存书源：测试书源") })

	click(t, tester, "导出 JSON")
	waitFor(t, tester, "export box", func() bool { return tester.HasText("导出结果（可复制保存）") })
	click(t, tester, "复制到剪贴板")
	waitFor(t, tester, "export copied", func() bool {
		return strings.Contains(tester.Clipboard(), "测试书源")
	})

	// Backup page: real execute/undo with PlanRestore preview and a conflict.
	click(t, tester, "← 返回")
	click(t, tester, "备份与同步")
	waitFor(t, tester, "backup page", func() bool {
		return tester.HasText("备份执行") && tester.HasText("还没有合并预览，所以这里没有差异可看。")
	})
	remote := backup.NewDocument()
	remote.Collects = []backup.Collect{{
		Book: models.Summary{
			ID: "b1", Title: "三体", Author: "刘慈欣", SourceName: models.SourceName,
			SourceKey: "k1", BookURL: "https://site.test/book/1",
		},
		GroupName: "远端分组",
	}}
	remoteJSON, err := remote.Encode()
	if err != nil {
		t.Fatal(err)
	}
	typeInto(t, tester, "远端备份 JSON", remoteJSON)
	click(t, tester, "预览合并")
	waitFor(t, tester, "backup preview", func() bool {
		return tester.HasText("合并预览已生成") && tester.HasText("冲突（1 条）") &&
			tester.HasText("保留本地") && tester.HasText("使用远端")
	})
	click(t, tester, "使用远端")
	click(t, tester, "执行恢复")
	waitFor(t, tester, "confirm bar", func() bool {
		return tester.HasText("执行恢复？") && tester.HasText("记录快照")
	})
	click(t, tester, "确认")
	waitFor(t, tester, "restore applied", func() bool {
		return tester.HasText("已执行恢复：写入 1 条")
	})
	click(t, tester, "撤销（回滚）")
	waitFor(t, tester, "undo confirm", func() bool { return tester.HasText("撤销本次恢复？") })
	click(t, tester, "确认")
	waitFor(t, tester, "restore undone", func() bool {
		return tester.HasText("已撤销本次恢复的写入")
	})
}

func TestMotionPageTransitionSettles(t *testing.T) {
	m := newTestModule(t, &fakeSite{})
	tester := ui.NewTester(m.View, 1100, 760)
	tester.Frame()
	waitFor(t, tester, "home ready", func() bool { return tester.HasText("还没有阅读记录") })

	// Switch sections without advancing the clock first, so the new page is
	// captured at the start of its PageTransition.
	if err := tester.Click("书架"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	for i := 0; i < 400 && !tester.HasText("书架还是空的"); i++ {
		tester.Frame()
		runtime.Gosched()
		time.Sleep(time.Millisecond)
	}
	if !tester.HasText("书架还是空的") {
		t.Fatalf("shelf empty state missing: %v", tester.Texts())
	}
	entering := tester.Image()

	tester.Advance(core.MotionSlow * 3)
	tester.Frame()
	settled := tester.Image()
	if bytes.Equal(entering.Pix, settled.Pix) {
		t.Fatal("expected PageTransition to animate the section swap")
	}

	tester.Advance(core.MotionSlow * 3)
	tester.Frame()
	again := tester.Image()
	if !bytes.Equal(settled.Pix, again.Pix) {
		t.Fatal("page transition did not settle after advancing the clock")
	}
}

func TestAudioSourceSearchAndChapters(t *testing.T) {
	m := newTestModule(t, &fakeSite{})
	tester := ui.NewTester(m.View, 1100, 760)
	tester.Frame()
	waitFor(t, tester, "home", func() bool { return tester.HasText("还没有阅读记录") })

	click(t, tester, "听书")
	waitFor(t, tester, "audio section", func() bool {
		return tester.HasText("飞鸟听书源 · 搜索专辑、选择章节并播放音频")
	})
	click(t, tester, "小博听书")
	typeInto(t, tester, "搜索书名", "好书快读")
	click(t, tester, "搜索")
	waitFor(t, tester, "audio results", func() bool {
		return tester.HasText("好书快读（1年级）") && tester.HasText("主播A")
	})
	click(t, tester, "好书快读（1年级）")
	waitFor(t, tester, "audio chapters", func() bool {
		return tester.HasText("第一章 红旗飞扬") && tester.HasText("第二章 爱的传递")
	})
}
