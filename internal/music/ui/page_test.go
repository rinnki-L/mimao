package musicui_test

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
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/music"
	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

const searchJSON = `{"status":1,"error_code":0,"data":{"page":1,"pagesize":30,"total":1,"lists":[
	{"MixSongID":"998877","Audioid":555,"FileHash":"0123456789ABCDEF0123456789ABCDEF","SongName":"夜曲",
	 "Singers":[{"id":42,"name":"周杰伦"}],"AlbumID":"321","AlbumName":"十一月的萧邦","Duration":235,
	 "Image":"https://img.kugou.com/{size}/cover.jpg","Privilege":2,"HQFileHash":"aaaa",
	 "HQFileSize":9000,"HQDuration":235,"HQBitrate":320,"HQExtName":"mp3","SQFileHash":"bbbb"}]}}`

type fakeTransport struct {
	requests []string
	handler  func(req *http.Request) []byte
}

func (f *fakeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	f.requests = append(f.requests, req.URL.Path)
	data := f.handler(req)
	return &http.Response{
		StatusCode: 200,
		Header:     http.Header{},
		Body:       io.NopCloser(bytes.NewReader(data)),
		Request:    req,
	}, nil
}

func newTestModule(t *testing.T, tr *fakeTransport) *music.Module {
	t.Helper()
	st, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	dir := t.TempDir()
	identity := client.Identity{
		Mid:  "mid-123456",
		Dfid: "dfid-98765",
		GUID: "12345678-1234-4123-8123-123456789abc",
		Mac:  "02:00:00:00:00:00",
	}
	payload, _ := json.Marshal(identity)
	if err := os.MkdirAll(filepath.Join(dir, "music_device"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "music_device", "music_identity.json"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	m := &music.Module{}
	if err := m.Init(core.Deps{
		Store:   st,
		HTTP:    &http.Client{Transport: tr},
		DataDir: dir,
	}); err != nil {
		t.Fatal(err)
	}
	return m
}

func newFakeTransport() *fakeTransport {
	return &fakeTransport{handler: func(req *http.Request) []byte {
		if strings.Contains(req.URL.Path, "/v2/search/song") {
			return []byte(searchJSON)
		}
		return []byte(`{"status":0,"error_code":1,"data":{}}`)
	}}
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

func typeInto(t *testing.T, tester *ui.Tester, label, text string, replace bool) {
	t.Helper()
	focusInput(t, tester, label)
	if replace {
		tester.Key(ui.Ctrl, ui.KeyA)
	}
	tester.Type(text)
	tester.Frame()
}

func waitFrames(t *testing.T, tester *ui.Tester, cond func() bool) {
	t.Helper()
	for i := 0; i < 300; i++ {
		tester.Frame()
		if cond() {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("condition not met within 300 frames; texts=%v", tester.Texts())
}

// hasExactText reports whether the last frame shows a text node equal to s,
// avoiding HasText's substring matching against status banners.
func hasExactText(tester *ui.Tester, s string) bool {
	for _, text := range tester.Texts() {
		if text == s {
			return true
		}
	}
	return false
}

func TestSidebarSectionSwitching(t *testing.T) {
	tr := newFakeTransport()
	m := newTestModule(t, tr)
	tester := ui.NewTester(m.View, 1100, 760)
	tester.Frame()

	for _, want := range []string{"音乐账号", "匿名设备就绪", "发现", "我喜欢", "播放历史", "云歌单", "设置"} {
		if !tester.HasText(want) {
			t.Fatalf("sidebar missing %q; texts=%v", want, tester.Texts())
		}
	}
	if !tester.HasText("请先登录酷狗账号后播放") {
		// The hint appears on the account page; check it after switching.
		if err := tester.Click("账号与登录"); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		if !tester.HasText("请先登录酷狗账号后播放") {
			t.Fatalf("anonymous warning missing: %v", tester.Texts())
		}
	}
	if err := tester.Click("我喜欢"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("「我喜欢」还是空的") {
		t.Fatalf("favorites section not shown: %v", tester.Texts())
	}
	if err := tester.Click("播放历史"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("播放历史还是空的") {
		t.Fatalf("history section not shown: %v", tester.Texts())
	}
	if err := tester.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("听歌上报") || !tester.HasText("播放引擎") {
		t.Fatalf("settings section missing copy: %v", tester.Texts())
	}
	if err := tester.Click("账号与登录"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("生成登录二维码") || !tester.HasText("请先登录酷狗账号后播放") {
		t.Fatalf("account section missing copy: %v", tester.Texts())
	}
}

func TestEmptyStatesExplainWhyAndNextStep(t *testing.T) {
	m := newTestModule(t, newFakeTransport())
	tester := ui.NewTester(m.View, 1100, 760)
	tester.Frame()
	if err := tester.Click("去搜索"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("还没有搜索关键词") || !tester.HasText("按回车或点「搜索」") {
		t.Fatalf("search empty state missing: %v", tester.Texts())
	}
	if err := tester.Click("播放页"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("播放页还没有曲目") || !tester.HasText("解码引擎已就绪") {
		t.Fatalf("player empty/no-engine state missing: %v", tester.Texts())
	}
	if err := tester.Click("歌词"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("还没有选中要显示歌词的曲目") {
		t.Fatalf("lyrics empty state missing: %v", tester.Texts())
	}
}

func TestSearchAndFavoriteInteraction(t *testing.T) {
	tr := newFakeTransport()
	m := newTestModule(t, tr)
	tester := ui.NewTester(m.View, 1100, 760)
	tester.Frame()
	if err := tester.Click("去搜索"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()

	typeInto(t, tester, "搜索输入框", "夜曲", false)
	if err := tester.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	waitFrames(t, tester, func() bool { return tester.HasText("夜曲") && tester.HasText("周杰伦") })
	for _, want := range []string{"十一月的萧邦", "FLAC", "共 1 首"} {
		if !tester.HasText(want) {
			t.Fatalf("search result missing %q: %v", want, tester.Texts())
		}
	}

	if err := tester.Click("收藏"); err != nil {
		t.Fatal(err)
	}
	waitFrames(t, tester, func() bool { return tester.HasText("已收藏") })
	if err := tester.Click("我喜欢"); err != nil {
		t.Fatal(err)
	}
	waitFrames(t, tester, func() bool { return tester.HasText("夜曲") && tester.HasText("我喜欢（1 首）") })

	if err := tester.Click("已收藏"); err != nil {
		t.Fatal(err)
	}
	waitFrames(t, tester, func() bool { return tester.HasText("我喜欢（0 首）") })
	if hasExactText(tester, "夜曲") {
		t.Fatalf("uncollected song still in favorites: %v", tester.Texts())
	}
	row, err := m.Store.CollectRow(context.Background(), models.MusicRef{ID: "998877"})
	if err != nil {
		t.Fatal(err)
	}
	if row != nil {
		t.Fatalf("expected collect row removed, got %+v", row)
	}
}

func TestErrorStateIsActionableAndStaleSearchIgnored(t *testing.T) {
	tr := newFakeTransport()
	tr.handler = func(req *http.Request) []byte {
		if strings.Contains(req.URL.Path, "/v2/search/song") {
			if strings.Contains(req.URL.RawQuery, "keyword=%E5%A4%B1%E8%B4%A5") {
				return []byte(`{"status":0,"error_code":1,"data":{}}`)
			}
			return []byte(searchJSON)
		}
		return []byte(`{"status":0,"error_code":1,"data":{}}`)
	}
	m := newTestModule(t, tr)
	tester := ui.NewTester(m.View, 1100, 760)
	tester.Frame()
	if err := tester.Click("去搜索"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()

	typeInto(t, tester, "搜索输入框", "夜曲", false)
	if err := tester.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	waitFrames(t, tester, func() bool { return tester.HasText("夜曲") })

	typeInto(t, tester, "搜索输入框", "失败", true)
	if err := tester.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	waitFrames(t, tester, func() bool { return tester.HasText("加载失败") })
	if !tester.HasText("重试") || !tester.HasText("音乐服务返回异常") {
		t.Fatalf("error state not actionable: %v", tester.Texts())
	}
	if tester.HasText("共 1 首") {
		t.Fatalf("stale search result leaked: %v", tester.Texts())
	}
}

func TestSectionSwitchAnimatesAndSettles(t *testing.T) {
	m := newTestModule(t, newFakeTransport())
	tester := ui.NewTester(m.View, 1100, 760)
	tester.Frame()
	// Let the initial async loads and their rebuilds settle first, so the
	// pending frames observed after the click belong to the page swap.
	tester.Advance(200 * time.Millisecond)
	if err := tester.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("听歌上报") {
		t.Fatalf("settings section not shown after click: %v", tester.Texts())
	}
	if !tester.FramePending() {
		t.Fatal("switching sections should start the page transition")
	}
	tester.Advance(2 * time.Second)
	if tester.FramePending() {
		t.Fatal("page transition did not settle after advancing the clock")
	}
	if !tester.HasText("听歌上报") || !tester.HasText("播放引擎") {
		t.Fatalf("settings content missing after transition settled: %v", tester.Texts())
	}
}

func TestLyricParsingAndPlayerNoEngineState(t *testing.T) {
	m := newTestModule(t, newFakeTransport())
	tester := ui.NewTester(m.View, 1100, 760)
	tester.Frame()

	if err := tester.Click("播放页"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("模式：列表循环") || !tester.HasText("音量 100%") {
		t.Fatalf("player controls missing: %v", tester.Texts())
	}
	if err := tester.Click("模式：列表循环"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("模式：单曲循环") {
		t.Fatalf("play mode did not cycle: %v", tester.Texts())
	}
	if st := m.Player.State(); st.PlayMode != "repeatOne" || !st.CanPlay {
		t.Fatalf("unexpected player state: %+v", st)
	}
}
