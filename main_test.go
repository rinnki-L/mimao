package main

import (
	"net/http"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/comic"
	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/music"
	"github.com/rinnki-L/mimao/internal/novel"
	"github.com/rinnki-L/mimao/internal/shell"
)

func newApp(t *testing.T) *shell.Shell {
	t.Helper()
	st, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	sh := shell.New(st, &http.Client{}, t.TempDir())
	for _, m := range []core.Module{comic.NewModule(), &music.Module{}, &novel.Module{}} {
		if err := sh.Register(m); err != nil {
			t.Fatalf("register %s: %v", m.ID(), err)
		}
	}
	return sh
}

func TestAllModulesRegisterAndRender(t *testing.T) {
	sh := newApp(t)
	if got := len(sh.Modules()); got != 3 {
		t.Fatalf("want 3 modules, got %d", got)
	}
	tt := ui.NewTester(sh.View, 1200, 800)
	tt.Frame()
	// Flutter 入口页去掉了品牌标题块（home.dart:103-104），入口是三条斜切带 +
	// 右上「统一书架/设置」；这里断言真实入口文案。
	for _, want := range []string{"漫画", "音乐", "小说", "统一书架"} {
		if !tt.HasText(want) {
			t.Fatalf("home missing %q: %v", want, tt.Texts())
		}
	}
}

func TestUnifiedLibraryEmptyState(t *testing.T) {
	sh := newApp(t)
	tt := ui.NewTester(sh.View, 1200, 800)
	tt.Frame()
	if err := tt.Click("统一书架"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("书架还是空的") {
		t.Fatalf("library empty state missing: %v", tt.Texts())
	}
}
