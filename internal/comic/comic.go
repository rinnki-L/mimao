// Package comic is the MyGo implementation of the comic module. It owns the
// Venera JS source engine, HTTP/cookie fetching, SQLite internal tables and
// double-entry projection into core.media_entries. UI lives in batch 2.
package comic

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	mygoUI "github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/comic/data"
	"github.com/rinnki-L/mimao/internal/comic/engine"
	"github.com/rinnki-L/mimao/internal/comic/request"
	ui "github.com/rinnki-L/mimao/internal/comic/ui"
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

	// ImageCache is the disk-backed image byte cache (<DataDir>/comic_images).
	// Tests may replace it with data.MemoryByteStore.
	ImageCache data.ImageCache
	// Downloads fetches chapter image bytes and writes them under
	// <DataDir>/comic_downloads; engine/fetch seams are injectable for tests.
	Downloads *data.ComicLocalDownloadService
	// CoverRefresh verifies a candidate cover by decoding it before adopting it
	// into the tracked rows and re-syncing the shelf projection.
	CoverRefresh *ComicCoverRefreshService

	// Browser is the optional headless-browser fetcher used as an anti-bot
	// fallback by the shared WebClient (nil when the runtime is unavailable).
	Browser *request.BrowserFetcher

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
	// Optional headless-browser fallback for Cloudflare/gatekeeper-protected
	// sources and connections reset by regional filtering. When the runtime
	// (node + playwright-core + Chromium) is absent the module still works for
	// plain sources; only gated ones will report a fetch error.
	if bf, err := request.NewBrowserFetcher(request.BrowserConfig{}); err == nil {
		m.Client.Browser = bf
		m.Browser = bf
	}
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
	m.ImageCache = data.NewDiskByteStore(filepath.Join(m.DataDir, "comic_images"), 200)
	m.Downloads = m.newDownloadService()
	m.CoverRefresh = &ComicCoverRefreshService{
		DB: db,
		Fetch: func(ctx context.Context, url string) ([]byte, error) {
			return m.fetchImageBytes(ctx, request.Options{}, url)
		},
	}
	_, m.LoadFailures = m.SourceManager.Reload()
	return nil
}

// newDownloadService wires the downloader's engine and byte-fetch seams to this
// module's live SourceEngine and cookie-jar WebClient.
func (m *Module) newDownloadService() *data.ComicLocalDownloadService {
	svc := data.NewComicLocalDownloadService(m.DataDir)
	svc.FetchImages = func(ctx context.Context, sourceKey, comicID, chapterID string) ([]engine.ImageRef, error) {
		res := m.Engine.ImagesWithHeaders(ctx, sourceKey, comicID, chapterID)
		if len(res.Items) == 0 && len(res.Diagnostics) > 0 {
			return nil, fmt.Errorf("%s", strings.Join(res.Diagnostics, "；"))
		}
		return res.Items, nil
	}
	svc.FetchBytes = func(ctx context.Context, ref engine.ImageRef) ([]byte, error) {
		return m.fetchImageBytes(ctx, request.Options{Headers: ref.Headers}, ref.URL)
	}
	return svc
}

// fetchImageBytes fetches one image through the shared cookie-jar WebClient so
// anti-hotlink headers/cookies are honoured. Non-2xx is an error.
func (m *Module) fetchImageBytes(ctx context.Context, opts request.Options, url string) ([]byte, error) {
	resp, err := m.Client.Fetch(ctx, url, opts)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("comic: 图片请求 HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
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

// View renders the comic module's native MyGo UI.
func (m *Module) View(c *mygoUI.Context) {
	ui.NewPage(m).View(c)
}
