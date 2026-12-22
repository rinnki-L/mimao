package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/shell"
)

func TestShellStartsWithoutModules(t *testing.T) {
	st, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sh := shell.New(st, &http.Client{}, t.TempDir())
	tt := ui.NewTester(sh.View, 1024, 720)
	tt.Frame()
	if !tt.HasText("mimao") || !tt.HasText("本地媒体聚合") {
		t.Fatalf("unexpected startup view: %v", tt.Texts())
	}
	if _, ok, err := st.GetSetting("theme_seed"); err != nil || ok {
		t.Fatalf("unexpected theme seed: ok=%v err=%v", ok, err)
	}
	if err := st.SyncMediaEntry(context.Background(), core.MediaRef{
		ID: "n1", MediaType: core.MediaNovel, SourceName: "local", Title: "本地书",
	}); err != nil {
		t.Fatal(err)
	}
}
