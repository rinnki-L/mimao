// Package novel implements the novel module of the MyGo rewrite.
// UI in this batch is a placeholder; batch 2 owns the full MyGo UI.
package novel

import (
	"context"
	"errors"
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/data"
	"github.com/rinnki-L/mimao/internal/novel/engine"
	"github.com/rinnki-L/mimao/internal/novel/local"
	"github.com/rinnki-L/mimao/internal/novel/search"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

// Module implements core.Module.
type Module struct {
	deps   core.Deps
	Store  *data.Store
	Local  *local.Service
	Engine engine.NovelOnlineEngine
	Search *search.Session
}

var _ core.Module = (*Module)(nil)

func (m *Module) ID() string   { return "novel" }
func (m *Module) Name() string { return "小说" }

func (m *Module) Init(deps core.Deps) error {
	if deps.Store == nil {
		return errors.New("novel: 缺少共享数据库")
	}
	store, err := data.New(deps.Store)
	if err != nil {
		return err
	}
	transport := &engine.NetTransport{Client: deps.HTTP, UA: core.UserAgent}
	legado := engine.NewLegadoEngine(transport, core.UserAgent)
	localSvc := local.NewService(store, nil)
	m.deps = deps
	m.Store = store
	m.Local = localSvc
	m.Engine = &engine.LocalEngine{Local: localSvc, Online: legado}
	m.Search = search.NewSession(m.Engine)
	return nil
}

// SourceList returns all imported Legado book sources (virtual local source excluded).
func (m *Module) SourceList(ctx context.Context) ([]source.BookSource, error) {
	if m.Store == nil {
		return nil, errors.New("novel: 模块尚未初始化")
	}
	return m.Store.ListSources(ctx)
}

// View builds a minimal placeholder frame; batch 2 replaces it with the full UI.
func (m *Module) View(c *ui.Context) {
	ui.Themed(c, c.Theme()).Fill().Children(func() {
		ui.Column(c).Fill().Padding(24).Gap(10).Children(func() {
			ui.Text(c, "小说").FontSize(22).Bold()
			ui.Text(c, "业务内核已就绪：Legado 书源引擎 · 本地书 · 跨源搜索 · 备份合并")
			srcCount, shelfCount := m.counts()
			ui.Text(c, fmt.Sprintf("书源 %d · 书架 %d", srcCount, shelfCount)).TextColor(c.Theme().TextMuted)
		})
	})
}

func (m *Module) counts() (int, int) {
	if m.Store == nil {
		return 0, 0
	}
	ctx := context.Background()
	sources, err := m.Store.ListSources(ctx)
	if err != nil {
		return 0, 0
	}
	shelf, err := m.Store.ListShelf(ctx)
	if err != nil {
		return len(sources), 0
	}
	return len(sources), len(shelf)
}
