package shell

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/core"
)

type fakeModule struct {
	id, name string
	initErr  error
}

func (m *fakeModule) ID() string   { return m.id }
func (m *fakeModule) Name() string { return m.name }
func (m *fakeModule) Init(core.Deps) error {
	return m.initErr
}
func (m *fakeModule) View(c *ui.Context) {
	ui.Text(c, m.name+" 页面").FontSize(18).Bold()
}

func newTestShell(t *testing.T) *Shell {
	t.Helper()
	st, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return New(st, &http.Client{}, t.TempDir())
}

func TestShellNavigationAndSettings(t *testing.T) {
	s := newTestShell(t)
	if err := s.Register(&fakeModule{id: "comic", name: "漫画"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Register(&fakeModule{id: "novel", name: "小说"}); err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(s.View, 1024, 720)
	tester.Frame()
	if !tester.HasText("漫画") || !tester.HasText("小说") || !tester.HasText("音乐") || !tester.HasText("统一书架") {
		t.Fatalf("home view missing expected text: %v", tester.Texts())
	}
	// 点击入口斜切带的“漫画”进入漫画模块。
	if err := tester.Click("漫画"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if s.State() != StateModule || !tester.HasText("漫画 页面") {
		t.Fatalf("module view not entered: state=%v texts=%v", s.State(), tester.Texts())
	}
	// 回到入口，点右上「统一书架」。
	s.state = StateHome
	tester.Frame()
	if err := tester.Click("统一书架"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if s.State() != StateLibrary || !tester.HasText("统一时间线") {
		t.Fatalf("library empty state missing: %v", tester.Texts())
	}
	// 回到入口，点右上「设置」打开抽屉。
	s.state = StateHome
	tester.Frame()
	if err := tester.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("主题种子色") || !tester.HasText("跟随系统") {
		t.Fatalf("settings panel missing: %v", tester.Texts())
	}
	if err := tester.Click("青绿"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if v, ok, _ := s.store.GetSetting("theme_seed"); !ok || v != "green" {
		t.Fatalf("seed not persisted: %q %v", v, ok)
	}
	if err := tester.Click("深色"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if v, ok, _ := s.store.GetSetting("theme_mode"); !ok || v != "dark" {
		t.Fatalf("theme mode not persisted: %q %v", v, ok)
	}
}

func TestShellProjectionInLibrary(t *testing.T) {
	s := newTestShell(t)
	if err := s.Register(&fakeModule{id: "music", name: "音乐"}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.SyncMediaEntry(context.Background(), core.MediaRef{
		ID: "s1", MediaType: core.MediaMusic, SourceName: "kugou",
		Title: "某首歌", ProgressText: "02:14", Starred: true,
		LastOpenedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(s.View, 1024, 720)
	tester.Frame()
	if err := tester.Click("统一书架"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	for _, want := range []string{"某首歌", "02:14"} {
		if !tester.HasText(want) {
			t.Fatalf("library missing %q: %v", want, tester.Texts())
		}
	}
}

func TestShellModuleInitFailureIsolated(t *testing.T) {
	s := newTestShell(t)
	bad := &fakeModule{id: "bad", name: "坏模块", initErr: context.Canceled}
	if err := s.Register(bad); err == nil {
		t.Fatal("expected init error")
	}
	if err := s.Register(&fakeModule{id: "comic", name: "漫画"}); err != nil {
		t.Fatal(err)
	}
	if len(s.Modules()) != 1 {
		t.Fatalf("want 1 good module, got %d", len(s.Modules()))
	}
}
