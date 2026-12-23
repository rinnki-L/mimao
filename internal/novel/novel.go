// Package novel implements the novel module of the MyGo rewrite.
// UI in this batch is a placeholder; batch 2 owns the full MyGo UI.
package novel

import (
	"context"
	"errors"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/audio"
	"github.com/rinnki-L/mimao/internal/novel/data"
	"github.com/rinnki-L/mimao/internal/novel/engine"
	"github.com/rinnki-L/mimao/internal/novel/local"
	"github.com/rinnki-L/mimao/internal/novel/search"
	"github.com/rinnki-L/mimao/internal/novel/source"
	novelui "github.com/rinnki-L/mimao/internal/novel/ui"
)

// Module implements core.Module.
type Module struct {
	deps    core.Deps
	Store   *data.Store
	Local   *local.Service
	Engine  engine.NovelOnlineEngine
	Search  *search.Session
	Audio   *audio.Player
	Sources []audio.Source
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
	m.Audio = audio.NewPlayer(deps.HTTP)
	m.Sources = audio.DefaultSources(deps.HTTP)
	return nil
}

// SourceList returns all imported Legado book sources (virtual local source excluded).
func (m *Module) SourceList(ctx context.Context) ([]source.BookSource, error) {
	if m.Store == nil {
		return nil, errors.New("novel: 模块尚未初始化")
	}
	return m.Store.ListSources(ctx)
}

// View renders the novel module's native MyGo UI.
func (m *Module) View(c *ui.Context) {
	novelui.NewPage(m).View(c)
}
