package comicui_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/comic"
	"github.com/rinnki-L/mimao/internal/comic/cbz"
	"github.com/rinnki-L/mimao/internal/comic/data"
	comicui "github.com/rinnki-L/mimao/internal/comic/ui"
	"github.com/rinnki-L/mimao/internal/core"
)

type fixtureTransport struct {
	script string
	png    []byte
}

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body, ct string
	switch {
	case req.URL.Path == "/sources/fixture.js":
		body, ct = f.script, "application/javascript"
	case req.URL.Path == "/search":
		body = `<ul><li class="comic" data-id="c1"><a class="title">测试漫画</a><img src="https://fixture.invalid/c1.png"></li></ul>`
		ct = "text/html; charset=utf-8"
	case req.URL.Path == "/detail/c1":
		body = `{"title":"测试漫画","cover":"https://fixture.invalid/c1.png","chapters":[{"id":"ep1","title":"第1话"},{"id":"ep2","title":"第2话"}]}`
		ct = "application/json"
	case strings.HasPrefix(req.URL.Path, "/images/c1/"):
		body = `{"images":["https://fixture.invalid/1.png","https://fixture.invalid/2.png"]}`
		ct = "application/json"
	case strings.HasPrefix(req.URL.Path, "/explore"):
		body = `<ul><li class="comic" data-id="c1"><a class="title">探索漫画</a></li></ul>`
		ct = "text/html; charset=utf-8"
	case strings.HasSuffix(req.URL.Path, ".png"):
		return &http.Response{
			StatusCode: 200, Header: http.Header{"Content-Type": []string{"image/png"}},
			Body: io.NopCloser(bytes.NewReader(f.png)), Request: req,
		}, nil
	default:
		return &http.Response{
			StatusCode: 404, Header: http.Header{},
			Body: io.NopCloser(strings.NewReader("missing")), Request: req,
		}, nil
	}
	return &http.Response{
		StatusCode: 200, Header: http.Header{"Content-Type": []string{ct}},
		Body: io.NopCloser(strings.NewReader(body)), Request: req,
	}, nil
}

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 200, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func newTestUI(t *testing.T, withSource bool) (*comic.Module, *comicui.Page, *ui.Tester) {
	t.Helper()
	script, err := os.ReadFile("../engine/testdata/fixture_source.js")
	if err != nil {
		t.Fatal(err)
	}
	store, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	m := comic.NewModule()
	client := &http.Client{Transport: fixtureTransport{script: string(script), png: tinyPNG(t)}}
	if err := m.Init(core.Deps{Store: store, HTTP: client, DataDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if withSource {
		if _, err := m.SourceManager.ImportSource(context.Background(),
			"https://scripts.invalid/sources/fixture.js"); err != nil {
			t.Fatal(err)
		}
	}
	page := comicui.NewPage(m)
	tester := ui.NewTester(page.View, 1024, 720)
	tester.Frame()
	page.WaitIdle()
	tester.Frame()
	return m, page, tester
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func frameAfter(t *testing.T, page *comicui.Page, tester *ui.Tester) {
	t.Helper()
	page.WaitIdle()
	tester.Frame()
}

func click(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	if err := tester.Click(label); err != nil {
		t.Fatalf("click %q: %v (texts: %v)", label, err, tester.Texts())
	}
	tester.Frame()
}

func TestFourSectionSwitchAndSidebarModes(t *testing.T) {
	_, page, tester := newTestUI(t, true)
	for _, label := range []string{"主页", "收藏", "发现", "分类", "设置"} {
		if !tester.HasText(label) {
			t.Fatalf("wide sidebar missing %q: %v", label, tester.Texts())
		}
	}
	click(t, tester, "收藏")
	if !tester.HasText("收藏还是空的") || !tester.HasText("去主页搜索并点「收藏」") {
		t.Fatalf("favorites section not selected: %v", tester.Texts())
	}
	click(t, tester, "发现")
	frameAfter(t, page, tester)
	if !tester.HasText("热门") || !tester.HasText("探索漫画") {
		t.Fatalf("discover section failed: %v", tester.Texts())
	}
	click(t, tester, "分类")
	frameAfter(t, page, tester)
	if !tester.HasText("当前源没有分类树") {
		t.Fatalf("categories section failed: %v", tester.Texts())
	}
	click(t, tester, "设置")
	if !tester.HasText("漫画设置") || !tester.HasText("源管理（导入 / 启用 / 诊断）") {
		t.Fatalf("settings not opened: %v", tester.Texts())
	}
	click(t, tester, "返回")
	frameAfter(t, page, tester)
	if !tester.HasText("当前源没有分类树") {
		t.Fatalf("settings back should return to the previous section: %v", tester.Texts())
	}
	click(t, tester, "主页")
	frameAfter(t, page, tester)
	if !tester.HasText("搜索漫画") {
		t.Fatalf("did not return to home: %v", tester.Texts())
	}

	// Narrow window: 84px rail shows icons only. Destination text is hidden
	// visually but each destination keeps an accessible name (the icon button
	// is labeled), so navigation is still reachable by that name.
	tester.SetSize(600, 720)
	tester.Frame()
	if tester.HasText("★") || tester.HasText("⌂") {
		t.Fatalf("narrow rail should not render Unicode glyphs: %v", tester.Texts())
	}
	click(t, tester, "收藏")
	if !tester.HasText("收藏还是空的") {
		t.Fatalf("narrow navigation failed: %v", tester.Texts())
	}
	click(t, tester, "主页")
	if !tester.HasText("搜索漫画") {
		t.Fatalf("narrow home navigation failed: %v", tester.Texts())
	}
	tester.SetSize(1024, 720)
	tester.Frame()
	if !tester.HasText("分类") || !tester.HasText("设置") {
		t.Fatalf("wide labels did not return: %v", tester.Texts())
	}
}

func TestEmptyStatesAndDestructiveConfirmation(t *testing.T) {
	m, page, tester := newTestUI(t, false)
	for _, want := range []string{
		"还没有收藏的漫画", "在上面搜索后打开作品",
		"还没有阅读记录", "打开任意漫画并开始阅读后",
	} {
		if !tester.HasText(want) {
			t.Fatalf("home empty state missing %q: %v", want, tester.Texts())
		}
	}
	click(t, tester, "发现")
	if !tester.HasText("还没有可用的漫画源") || !tester.HasText("先在源管理中导入并启用一个源") {
		t.Fatalf("discover empty state missing: %v", tester.Texts())
	}
	click(t, tester, "分类")
	if !tester.HasText("分类树来自源脚本的 category 定义") {
		t.Fatalf("categories empty state missing: %v", tester.Texts())
	}
	click(t, tester, "源管理")
	frameAfter(t, page, tester)
	if !tester.HasText("还没有导入漫画源") || !tester.HasText("从 URL 导入 Venera 源") {
		t.Fatalf("sources empty state missing: %v", tester.Texts())
	}
	click(t, tester, "返回")
	frameAfter(t, page, tester)
	click(t, tester, "主页")
	frameAfter(t, page, tester)

	// Seed an authoritative history row so「清空历史」is offered.
	if _, err := m.History.SaveProgress(context.Background(), data.Progress{
		Ref:       data.Ref{ID: "c1", SourceName: "fixture"},
		Title:     "测试漫画",
		ChapterID: "ep1",
		Page:      1,
		PageCount: 2,
	}); err != nil {
		t.Fatal(err)
	}
	click(t, tester, "刷新")
	frameAfter(t, page, tester)
	if !tester.HasText("测试漫画") || !tester.HasText("清空历史") {
		t.Fatalf("seeded history not shown: %v", tester.Texts())
	}

	click(t, tester, "清空历史")
	if !tester.HasText("清空阅读历史？") || !tester.HasText("将删除所有阅读进度记录") {
		t.Fatalf("confirmation not shown: %v", tester.Texts())
	}
	click(t, tester, "取消")
	if tester.HasText("清空阅读历史？") {
		t.Fatalf("confirmation not dismissed: %v", tester.Texts())
	}
	frameAfter(t, page, tester)
	hist, err := m.History.Latest(context.Background(), data.Ref{ID: "c1", SourceName: "fixture"})
	if err != nil || hist == nil {
		t.Fatalf("canceled clear removed history: %+v %v", hist, err)
	}
}

func TestSearchAndFavoriteInteraction(t *testing.T) {
	m, page, tester := newTestUI(t, true)
	if err := tester.Click("搜索关键词"); err != nil {
		t.Fatalf("focus search: %v", err)
	}
	tester.Type("测试")
	tester.Frame()
	click(t, tester, "搜索")
	frameAfter(t, page, tester)
	if !tester.HasText("「测试」找到 1 本漫画") || !tester.HasText("测试漫画") {
		t.Fatalf("search results missing: %v", tester.Texts())
	}

	// Collect from search results → authoritative favorite + shelf projection.
	click(t, tester, "加入收藏")
	waitFor(t, 3*time.Second, func() bool {
		favs, err := m.Collect.All(context.Background())
		return err == nil && len(favs) == 1 && favs[0].Ref.ID == "c1"
	})
	frameAfter(t, page, tester)
	entries, err := m.Store.ListMediaEntries(context.Background(), core.MediaComic)
	if err != nil || len(entries) != 1 || !entries[0].Starred || entries[0].Title != "测试漫画" {
		t.Fatalf("projection mismatch: %+v %v", entries, err)
	}

	click(t, tester, "收藏")
	frameAfter(t, page, tester)
	if !tester.HasText("测试漫画") {
		t.Fatalf("favorites section missing collected comic: %v", tester.Texts())
	}
	click(t, tester, "打开")
	frameAfter(t, page, tester)
	if !tester.HasText("第1话") || !tester.HasText("已收藏") {
		t.Fatalf("detail not loaded: %v", tester.Texts())
	}
	click(t, tester, "开始阅读")
	frameAfter(t, page, tester)
	if !tester.HasText("第 1 / 2 页") {
		t.Fatalf("reader not loaded: %v", tester.Texts())
	}
	hist, err := m.History.Latest(context.Background(), data.Ref{ID: "c1", SourceName: "fixture"})
	if err != nil || hist == nil || hist.ChapterID != "ep1" || hist.Page != 1 || hist.PageCount != 2 {
		t.Fatalf("reader did not persist progress: %+v %v", hist, err)
	}
	click(t, tester, "收藏本页")
	waitFor(t, 3*time.Second, func() bool {
		favs, err := m.ImageFavs.All(context.Background())
		return err == nil && len(favs) == 1 && favs[0].Page == 1
	})
	click(t, tester, "下一页")
	frameAfter(t, page, tester)
	hist, _ = m.History.Latest(context.Background(), data.Ref{ID: "c1", SourceName: "fixture"})
	if hist == nil || hist.Page != 2 {
		t.Fatalf("page turn did not persist progress: %+v", hist)
	}
	if !tester.HasText("第 2 / 2 页") {
		t.Fatalf("page counter did not advance: %v", tester.Texts())
	}
	click(t, tester, "下一章")
	frameAfter(t, page, tester)
	hist, _ = m.History.Latest(context.Background(), data.Ref{ID: "c1", SourceName: "fixture"})
	if hist == nil || hist.ChapterID != "ep2" {
		t.Fatalf("chapter switch did not persist progress: %+v", hist)
	}
}

func TestSourceImportToggleAndCBZImport(t *testing.T) {
	m, page, tester := newTestUI(t, false)
	click(t, tester, "源管理")
	frameAfter(t, page, tester)
	if err := tester.Click("源脚本 URL"); err != nil {
		t.Fatalf("focus source url: %v", err)
	}
	tester.Type("https://scripts.invalid/sources/fixture.js")
	tester.Frame()
	click(t, tester, "从 URL 导入")
	frameAfter(t, page, tester)
	if !tester.HasText("Fixture Manga (fixture)") || !tester.HasText("已导入源：fixture") {
		t.Fatalf("source import failed: %v", tester.Texts())
	}
	click(t, tester, "禁用")
	frameAfter(t, page, tester)
	sources, err := m.Sources.List()
	if err != nil || len(sources) != 1 || sources[0].Enabled {
		t.Fatalf("source not disabled: %+v %v", sources, err)
	}
	if !tester.HasText("启用") {
		t.Fatalf("enable button missing: %v", tester.Texts())
	}
	click(t, tester, "启用")
	frameAfter(t, page, tester)
	sources, _ = m.Sources.List()
	if len(sources) != 1 || !sources[0].Enabled {
		t.Fatalf("source not re-enabled: %+v", sources)
	}
	click(t, tester, "删除")
	if !tester.HasText("删除源") {
		t.Fatalf("delete confirmation missing: %v", tester.Texts())
	}
	click(t, tester, "取消")
	sources, _ = m.Sources.List()
	if len(sources) != 1 {
		t.Fatalf("cancel should not delete source: %+v", sources)
	}

	archive, err := cbz.Build([]cbz.BuildChapter{{
		DirName: "", FileName: "001.png", Bytes: tinyPNG(t),
	}}, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	cbzPath := filepath.Join(t.TempDir(), "local.cbz")
	if err := os.WriteFile(cbzPath, archive, 0o644); err != nil {
		t.Fatal(err)
	}
	click(t, tester, "返回")
	frameAfter(t, page, tester)
	click(t, tester, "主页")
	frameAfter(t, page, tester)
	// Enlarge the window so the CBZ entry sits inside the scroll viewport.
	tester.SetSize(1024, 1000)
	tester.Frame()
	if err := tester.Click("CBZ 文件路径"); err != nil {
		t.Fatalf("focus cbz path: %v", err)
	}
	tester.Type(cbzPath)
	tester.Frame()
	click(t, tester, "导入 CBZ")
	waitFor(t, 3*time.Second, func() bool {
		locals, err := m.Local.All(context.Background())
		return err == nil && len(locals) == 1
	})
	frameAfter(t, page, tester)
	locals, _ := m.Local.All(context.Background())
	if locals[0].Title != "local" || locals[0].PageCount != 1 {
		t.Fatalf("unexpected local comic: %+v", locals[0])
	}
	entries, _ := m.Store.ListMediaEntries(context.Background(), core.MediaComic)
	if len(entries) != 1 || entries[0].SourceName != data.LocalSource {
		t.Fatalf("local comic not projected: %+v", entries)
	}
}

func TestReaderSettingsPanel(t *testing.T) {
	m, page, tester := newTestUI(t, true)

	// Reach the reader: search → open detail → start reading.
	if err := tester.Click("搜索关键词"); err != nil {
		t.Fatalf("focus search: %v", err)
	}
	tester.Type("测试")
	tester.Frame()
	click(t, tester, "搜索")
	frameAfter(t, page, tester)
	click(t, tester, "打开")
	frameAfter(t, page, tester)
	click(t, tester, "开始阅读")
	frameAfter(t, page, tester)
	if !tester.HasText("第 1 / 2 页") {
		t.Fatalf("reader not loaded: %v", tester.Texts())
	}

	// The gear opens the MD3 modal settings panel.
	click(t, tester, "阅读设置")
	if !tester.HasText("字号") || !tester.HasText("背景") || !tester.HasText("翻页方式") {
		t.Fatalf("reader settings panel missing: %v", tester.Texts())
	}

	// Change the background and confirm it is persisted through app_settings.
	click(t, tester, "黑色")
	frameAfter(t, page, tester)
	if v, ok, err := m.Store.GetSetting("comic.reader.background"); err != nil || !ok || v != "2" {
		t.Fatalf("background setting not persisted: %q %v %v", v, ok, err)
	}

	// Close returns to the reader.
	click(t, tester, "关闭")
	if tester.HasText("字号") {
		t.Fatalf("settings panel did not close: %v", tester.Texts())
	}
	if !tester.HasText("第 1 / 2 页") {
		t.Fatalf("reader lost after closing settings: %v", tester.Texts())
	}
}

func TestSectionSwitchMotionSettles(t *testing.T) {
	_, page, tester := newTestUI(t, true)
	click(t, tester, "收藏")
	frameAfter(t, page, tester)
	if !tester.FramePending() {
		t.Fatalf("page transition should request frames after switching section")
	}
	tester.Advance(2 * time.Second)
	if tester.FramePending() {
		t.Fatalf("page transition should settle after advancing time")
	}
	if !tester.HasText("收藏还是空的") {
		t.Fatalf("favorites section missing after motion settles: %v", tester.Texts())
	}

	// ReduceMotion still swaps pages and shows their content.
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	click(t, tester, "发现")
	frameAfter(t, page, tester)
	if !tester.HasText("探索漫画") {
		t.Fatalf("discover section failed under ReduceMotion: %v", tester.Texts())
	}
	tester.Advance(2 * time.Second)
	if !tester.HasText("探索漫画") {
		t.Fatalf("discover content disappeared after settling: %v", tester.Texts())
	}
}
