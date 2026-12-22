// Package comic is the MyGo implementation of the comic module. It owns the
// Venera JS source engine, HTTP/cookie fetching, SQLite internal tables and
// double-entry projection into core.media_entries. UI lives in batch 2.
package comic

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/comic/data"
	"github.com/rinnki-L/mimao/internal/comic/engine"
	"github.com/rinnki-L/mimao/internal/comic/request"
	"github.com/rinnki-L/mimao/internal/core"
)

// Module implements core.Module. All services are constructed in Init from
// core.Deps so tests can inject an in-memory core.Store and a fake HTTP client.
type Module struct {
	Store   *core.Store
	HTTP    *http.Client
	DataDir string

	DB            *data.DB
	Client        *request.WebClient
	Pool          *engine.Pool
	Engine        *engine.SourceEngine
	KV            *engine.MemoryKVStore
	Sources       *data.SourceService
	SourceManager *engine.SourceManager
	Collect       *data.CollectService
	History       *data.HistoryService
	ChapterCache  *data.ChapterCacheService
	ImageFavs     *data.ImageFavoriteService
	Local         *data.LocalService
	SearchHistory *data.SearchHistoryService

	// LoadFailures records broken persisted sources on Init without blocking startup.
	LoadFailures []string
}

var _ core.Module = (*Module)(nil)

func NewModule() *Module { return &Module{} }

func (m *Module) ID() string   { return "comic" }
func (m *Module) Name() string { return "漫画" }

func (m *Module) Init(deps core.Deps) error {
	if deps.Store == nil {
		return fmt.Errorf("comic: core.Store is required")
	}
	m.Store, m.HTTP, m.DataDir = deps.Store, deps.HTTP, deps.DataDir
	db, err := data.New(deps.Store)
	if err != nil {
		return err
	}
	m.DB = db
	m.Client = request.NewWebClient(deps.HTTP)
	m.KV = engine.NewMemoryKVStore()
	m.Pool = engine.NewPool(m.Client, m.KV, 30*time.Second)
	m.Engine = engine.NewSourceEngine(m.Pool)
	m.Sources = data.NewSourceService(db)
	m.SourceManager = &engine.SourceManager{
		Pool:   m.Pool,
		Repo:   m.Sources,
		Client: m.Client,
	}
	m.Collect = data.NewCollectService(db)
	m.History = data.NewHistoryService(db)
	m.ChapterCache = data.NewChapterCacheService(db)
	m.ImageFavs = data.NewImageFavoriteService(db)
	m.Local = data.NewLocalService(db)
	m.SearchHistory = data.NewSearchHistoryService(db)
	_, m.LoadFailures = m.SourceManager.Reload()
	return nil
}

// NewRecorder returns the sole production ProgressRecorder for a comic.
// Never throttles: every page/chapter change writes the authoritative row and
// syncs the projection in one transaction.
func (m *Module) NewRecorder(ref data.Ref, title, coverURL string) data.ProgressRecorder {
	return &data.LibraryProgressRecorder{
		History:  m.History,
		Ref:      ref,
		Title:    title,
		CoverURL: coverURL,
	}
}

// OpenCorrectsProjection is the open-point hook called when a comic is opened
// from the reader or detail page. It only writes when internal history exists.
func (m *Module) OpenCorrectsProjection(ctx context.Context, ref data.Ref) error {
	return m.History.Open(ctx, ref)
}

// View is a placeholder for batch 1; batch 2 builds the full sidebar,
// source management, detail, reader, favorites and CBZ screens.
func (m *Module) View(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Center().Gap(12).Padding(24).Children(func() {
		ui.Text(c, "漫画").FontSize(26).Bold()
		ui.Text(c, "Venera JS 源引擎与本地书架已就绪，界面由批次 2 接入。").TextColor(t.TextMuted)
	})
}
