// Package comicui is the MyGo native UI for the comic module. It renders a
// self-drawn four-section sidebar, home/search/favorites/history, source
// management, detail, reader, explore/category and CBZ import screens.
//
// Lifetime rules (see .agents/skills/mygo-maintenance/SKILL.md): Page never
// stores *ui.Context or ui.Element, and no goroutine captures either. Slow
// work runs in explicit goroutines launched through runJob, which carries a
// generation number so results from a previous page/source are discarded.
package comicui

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/comic/cbz"
	"github.com/rinnki-L/mimao/internal/comic/data"
	"github.com/rinnki-L/mimao/internal/comic/engine"
	"github.com/rinnki-L/mimao/internal/core"
)

type sectionID int

const (
	secHome sectionID = iota
	secFavorites
	secDiscover
	secCategories
)

type screenID int

const (
	screenSection screenID = iota
	screenDetail
	screenReader
	screenSources
	screenSettings
	screenImageFavorites
)

type jobKind int

const (
	jobNone jobKind = iota
	jobLibrary
	jobSearch
	jobExplore
	jobCategories
	jobCategoryComics
	jobSources
	jobSourceImport
	jobDetail
	jobReaderPage
	jobCBZImport
	jobDetailFavorite
	jobImageFavorite
)

type searchHit struct {
	engine.Summary
	SourceKey string
}

type readerState struct {
	ref          data.Ref
	sourceKey    string
	comicID      string
	title        string
	cover        string
	chapters     []engine.Chapter
	chapterIndex int
	pages        []engine.ImageRef
	pageIndex    int // 0-based
	recorder     data.ProgressRecorder
	isLocal      bool
}

func (r *readerState) currentChapter() (engine.Chapter, bool) {
	if r == nil || r.chapterIndex < 0 || r.chapterIndex >= len(r.chapters) {
		return engine.Chapter{}, false
	}
	return r.chapters[r.chapterIndex], true
}

func (r *readerState) currentPage() (engine.ImageRef, bool) {
	if r == nil || r.pageIndex < 0 || r.pageIndex >= len(r.pages) {
		return engine.ImageRef{}, false
	}
	return r.pages[r.pageIndex], true
}

type confirmState struct {
	title  string
	detail string
	action func()
}

// jobResult is the single payload published by a background job. Only the
// fields matching res.kind are applied under Page.mu.
type jobResult struct {
	kind        jobKind
	hasSnapshot bool
	err         string
	status      string
	diag        []string

	hits       []searchHit
	searched   bool
	sources    []engine.SourceScript
	sourceDiag map[string][]string
	favs       []data.Favorite
	history    []data.History
	locals     []data.LocalComic
	imageFavs  []data.ImageFavorite

	groups    []engine.ExploreGroup
	category  *engine.Category
	catComics []engine.Summary
	detail    *engine.Detail
	detailFav bool
	progress  *data.History
	coverSrc  ui.ImageSource
	manifest  *cbz.Manifest

	readerPages  []engine.ImageRef
	imageSrc     ui.ImageSource
	imageErr     string
	imageFavored bool
	progressErr  string
	imported     *data.LocalComic
}

// Page is persistent UI state for one comic module view. It may be shared by
// several windows; each View call renders one frame with that window's Context.
type Page struct {
	m moduleAccess // wraps *comic.Module without an import cycle

	mu       sync.Mutex // guards every field below except readerMu
	readerMu sync.Mutex // serializes authoritative progress writes
	pending  []func()   // deferred actions, executed after View releases mu
	job      uint64
	active   bool
	idle     chan struct{} // closed when no job is active
	started  bool
	flushing bool

	section     sectionID
	screen      screenID
	status      string
	busy        string
	confirm     *confirmState
	confirmOpen bool

	// covers lazily loads real cover images off the UI thread. It is guarded
	// by coversOnce so the store exists before the first frame that needs it;
	// the store itself is safe for concurrent use.
	covers     *core.ImageStore
	coversOnce sync.Once

	// Reader appearance, persisted through the module's app_settings keys
	// (comic.reader.*). readerSaved mirrors the last persisted value so a
	// change saves once.
	readerCfg      readerSettings
	readerCfgSaved readerSettings
	readerLoaded   bool

	readerSettingsOpen bool

	// Search
	query      string
	searchAll  bool
	searchHits []searchHit
	searchErr  string
	searchDiag []string
	searched   bool

	// Internal library snapshot
	sources      []engine.SourceScript
	sourceDiag   map[string][]string
	loadFailures []string
	favs         []data.Favorite
	history      []data.History
	locals       []data.LocalComic
	imageFavs    []data.ImageFavorite
	recentTerms  []string

	// Explore / categories
	exploreGroups   []engine.ExploreGroup
	exploreErr      string
	category        *engine.Category
	catComics       []engine.Summary
	catErr          string
	catSelected     *engine.CategoryItem
	browseSourceKey string

	// Source management
	sourceURL string
	sourceErr string

	// Detail
	detailRef       data.Ref
	detailSourceKey string
	detailComicID   string
	detailTitle     string
	detailCover     string
	detail          *engine.Detail
	detailErr       string
	detailFav       bool
	detailProgress  *data.History
	detailCoverSrc  ui.ImageSource
	detailLocal     bool
	detailManifest  *cbz.Manifest
	detailOrder     int // 0 ascending, 1 descending

	// Reader
	reader       *readerState
	imageSrc     ui.ImageSource
	imageErr     string
	imageFavored bool
	progressErr  string

	// CBZ
	cbzPath string
	cbzErr  string
}

// pages keeps one persistent Page per comic.Module so repeated View calls
// (every frame) share the same navigation, search and reader state.
var pages sync.Map // map[*comic.Module]*Page

// NewPage returns the persistent UI page bound to an initialized *comic.Module.
func NewPage(m any) *Page {
	if v, ok := pages.Load(m); ok {
		return v.(*Page)
	}
	ch := make(chan struct{})
	close(ch)
	access := moduleAccess{raw: m}
	p := &Page{
		m:            access,
		idle:         ch,
		section:      secHome,
		screen:       screenSection,
		searchAll:    true,
		sourceDiag:   make(map[string][]string),
		status:       "选择分区或搜索漫画",
		loadFailures: access.loadFailures(),
	}
	actual, _ := pages.LoadOrStore(m, p)
	actual.(*Page).loadReaderSettings(access.store())
	return actual.(*Page)
}

// WaitIdle blocks until the current background job, if any, has published its
// result. It is mainly useful for deterministic UI tests.
func (p *Page) WaitIdle() {
	p.mu.Lock()
	ch := p.idle
	p.mu.Unlock()
	if ch != nil {
		<-ch
	}
}

func (p *Page) deferAction(fn func()) {
	p.pending = append(p.pending, fn)
}

func (p *Page) idleChanLocked() <-chan struct{} {
	if p.idle == nil {
		ch := make(chan struct{})
		close(ch)
		p.idle = ch
	}
	return p.idle
}

// bumpJobLocked invalidates every in-flight result, e.g. after a page or
// source change.
func (p *Page) bumpJobLocked() {
	p.job++
	if p.active {
		close(p.idle)
		p.active = false
	}
	p.idleChanLocked()
}

// runJob starts one generation-tagged background job. fn receives a plain
// context and must not touch UI elements or the *ui.Context.
func (p *Page) runJob(svc ui.Services, fn func(context.Context) jobResult) {
	p.startJob(svc, func(ctx context.Context, _ uint64) jobResult { return fn(ctx) })
}

// startJob is runJob with the job generation number, for jobs that must avoid
// writing stale state (the reader checks it before persisting progress).
func (p *Page) startJob(svc ui.Services, fn func(context.Context, uint64) jobResult) {
	p.mu.Lock()
	p.job++
	seq := p.job
	if p.active {
		close(p.idle)
	}
	p.idle = make(chan struct{})
	p.active = true
	p.busy = "加载中…"
	p.mu.Unlock()
	go func() {
		res := fn(context.Background(), seq)
		p.mu.Lock()
		if seq == p.job {
			p.applyResultLocked(res)
			p.active = false
			p.busy = ""
			close(p.idle)
		}
		p.mu.Unlock()
		svc.Invalidate()
	}()
}

// flushPending runs deferred actions outside p.mu. Actions scheduled while a
// frame is being built (or while a state method holds p.mu) land in p.pending
// and are drained here; nested scheduling is picked up by the outer loop.
func (p *Page) flushPending() {
	p.mu.Lock()
	if p.flushing {
		p.mu.Unlock()
		return
	}
	p.flushing = true
	for len(p.pending) > 0 {
		actions := p.pending
		p.pending = nil
		p.mu.Unlock()
		for _, fn := range actions {
			fn()
		}
		p.mu.Lock()
	}
	p.flushing = false
	p.mu.Unlock()
}

func (p *Page) applyLibraryLocked(res jobResult) {
	p.sources = res.sources
	p.sourceDiag = res.sourceDiag
	p.favs = res.favs
	p.history = res.history
	p.locals = res.locals
	p.imageFavs = res.imageFavs
	p.recentTerms = res.diag
	p.loadFailures = p.m.loadFailures()
}

func (p *Page) applyResultLocked(res jobResult) {
	if res.status != "" {
		p.status = res.status
	}
	switch res.kind {
	case jobLibrary:
		p.applyLibraryLocked(res)
	case jobSearch:
		p.searchHits = res.hits
		p.searchErr = res.err
		p.searchDiag = res.diag
		p.searched = res.searched
	case jobExplore:
		p.exploreGroups = res.groups
		p.exploreErr = res.err
		p.searchDiag = res.diag
	case jobCategories:
		p.category = res.category
		p.catComics = nil
		p.catErr = res.err
	case jobCategoryComics:
		p.catComics = res.catComics
		p.catErr = res.err
	case jobSources:
		p.sources = res.sources
		p.sourceDiag = res.sourceDiag
		p.sourceErr = res.err
		p.loadFailures = p.m.loadFailures()
	case jobSourceImport:
		p.sourceErr = res.err
		p.sources = res.sources
		p.sourceDiag = res.sourceDiag
		if res.status != "" {
			p.status = res.status
		}
	case jobDetail:
		p.detail = res.detail
		p.detailErr = res.err
		p.detailFav = res.detailFav
		p.detailProgress = res.progress
		p.detailCoverSrc = res.coverSrc
		p.detailManifest = res.manifest
		if res.err == "" {
			p.status = ""
		}
	case jobReaderPage:
		if p.reader != nil {
			p.reader.pages = res.readerPages
		}
		p.imageSrc = res.imageSrc
		p.imageErr = res.imageErr
		p.imageFavored = res.imageFavored
		p.progressErr = res.progressErr
		if res.imageErr == "" && res.progressErr == "" {
			p.status = ""
		}
	case jobDetailFavorite:
		p.detailFav = res.detailFav
		if res.progress != nil {
			p.detailProgress = res.progress
		}
	case jobImageFavorite:
		p.imageFavored = res.imageFavored
	case jobCBZImport:
		p.cbzErr = res.err
		if res.hasSnapshot {
			p.applyLibraryLocked(res)
		}
	}
}

// View builds one frame of the comic module.
func (p *Page) View(c *ui.Context) {
	p.mu.Lock()
	svc := c.Services()
	if !p.started {
		p.started = true
		p.deferAction(func() { p.loadLibrary(svc) })
	}
	p.view(c, svc)
	p.confirmations(c, svc)
	p.readerSettingsDialog(c, svc)
	p.mu.Unlock()
	p.flushPending()
}

func (p *Page) view(c *ui.Context, svc ui.Services) {
	w, _ := c.Size()
	wide := w >= 720
	t := c.Theme()
	ui.Row(c).Fill().Background(t.Background).Children(func() {
		p.sidebar(c, t, wide, svc)
		ui.Column(c).Key(fmt.Sprintf("comic-content-%d-%d", p.screen, p.section)).
			Fill().Transition(core.PageTransition()).Children(func() {
			switch p.screen {
			case screenDetail:
				p.detailView(c, t, svc)
			case screenReader:
				p.readerView(c, t, svc)
			case screenSources:
				p.sourcesView(c, t, svc)
			case screenSettings:
				p.settingsView(c, t, svc)
			case screenImageFavorites:
				p.imageFavoritesView(c, t, svc)
			default:
				p.sectionView(c, t, svc)
			}
		})
	})
}

type sidebarItem struct {
	key   string
	label string
	icon  *ui.SVG
	id    sectionID
}

var sidebarItems = []sidebarItem{
	{key: "home", label: "主页", icon: core.IconHome, id: secHome},
	{key: "favorites", label: "收藏", icon: core.IconStar, id: secFavorites},
	{key: "discover", label: "发现", icon: core.IconExplore, id: secDiscover},
	{key: "categories", label: "分类", icon: core.IconGrid, id: secCategories},
}

// sidebar renders the self-drawn 240px / 84px rail, faithful to the Flutter
// _ComicSidebar: four 52-high destination rows with an M3 rail-style 56x32
// indicator pill behind the icon, and a bottom settings row after a divider.
func (p *Page) sidebar(c *ui.Context, t *ui.Theme, wide bool, svc ui.Services) {
	width := float32(84)
	if wide {
		width = 240
	}
	inner := width - core.Space24
	ui.Column(c).Key("comic-sidebar").Width(width).FillHeight().
		Background(t.Background).BorderWidth(0, 1, 0, 0).BorderColor(t.Border).Children(func() {
		ui.Box(c).Height(core.Space12)
		for _, item := range sidebarItems {
			it := item
			selected := p.screen == screenSection && p.section == it.id
			c.Key("comic-nav-" + it.key)
			btn := ui.Button(c, "").Width(inner).Height(52).MarginX(core.Space12).
				BorderWidth(0).Radius(core.RadiusPill).Padding(0).Background(t.Background).Label(it.label)
			if !wide {
				btn = btn.Justify(ui.Center)
			} else {
				btn = btn.Justify(ui.Start)
			}
			btn = btn.Children(func() {
				if wide {
					ui.Box(c).Width(8)
				}
				pill := ui.Column(c).Width(56).Height(32).Center().Radius(core.RadiusPill)
				pillBg := ui.Transparent
				if selected {
					pillBg = t.Accent.Mix(t.Background, 0.80)
				}
				pill = pill.Background(core.AnimatedColor(pill, "comic-nav-pill-"+it.key, pillBg))
				pill.Children(func() {
					fg := t.TextMuted
					if selected {
						fg = t.Text
					}
					icon := ui.Icon(c, it.icon).FontSize(core.IconMD).TextColor(fg)
					icon.TextColor(core.AnimatedColor(icon, "comic-nav-icon-"+it.key, fg))
				})
				if wide {
					ui.Box(c).Width(12)
					labelColor := t.TextMuted
					if selected {
						labelColor = t.Text
					}
					label := core.Text(c, it.label, core.LabelLarge).TextColor(labelColor)
					if selected {
						label = label.Bold()
					}
					label.TextColor(core.AnimatedColor(label, "comic-nav-label-"+it.key, labelColor))
				}
			})
			if btn.Clicked() {
				p.deferAction(func() { p.selectSection(it.id, svc) })
			}
		}
		ui.Spacer(c).FillEqually()
		ui.Divider(c).BorderColor(t.Border)
		c.Key("comic-nav-settings")
		settingsBtn := ui.Button(c, "").Width(inner).Height(52).MarginX(core.Space12).
			BorderWidth(0).Radius(core.RadiusPill).Padding(0).Background(t.Background).Tooltip("设置").Label("设置")
		if !wide {
			settingsBtn = settingsBtn.Justify(ui.Center)
		} else {
			settingsBtn = settingsBtn.Justify(ui.Start)
		}
		settingsBtn = settingsBtn.Children(func() {
			if wide {
				ui.Box(c).Width(8)
			}
			ui.Column(c).Width(56).Height(32).Center().Radius(core.RadiusPill).Children(func() {
				ui.Icon(c, core.IconSettings).FontSize(core.IconMD).TextColor(t.TextMuted)
			})
			if wide {
				ui.Box(c).Width(12)
				core.Text(c, "设置", core.LabelLarge).TextColor(t.TextMuted)
			}
		})
		if settingsBtn.Clicked() {
			p.deferAction(func() { p.openScreen(screenSettings, svc) })
		}
	})
}

// confirmations renders the pending destructive confirmation as an MD3 modal
// alert (dimmed backdrop + animation) instead of an inline bar, mirroring the
// music module's pattern.
func (p *Page) confirmations(c *ui.Context, svc ui.Services) {
	if p.confirm == nil {
		return
	}
	p.confirmOpen = true
	cf := p.confirm
	choice := ui.AlertDialogWith(c, &p.confirmOpen, cf.title, cf.detail,
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "确认", Destructive: true})
	if !p.confirmOpen {
		// Closed this frame (a button, Escape, or the backdrop).
		p.confirm = nil
		switch choice {
		case 0:
			p.status = "已取消操作"
		case 1:
			action := cf.action
			if action != nil {
				p.deferAction(action)
			}
		}
	}
}

func (p *Page) selectSection(id sectionID, svc ui.Services) {
	p.mu.Lock()
	p.section = id
	p.screen = screenSection
	p.confirm = nil
	p.status = "已切换到" + sectionLabel(id)
	p.bumpJobLocked()
	p.deferAction(func() { p.loadSection(svc) })
	p.mu.Unlock()
	p.flushPending()
}

func (p *Page) openScreen(s screenID, svc ui.Services) {
	p.mu.Lock()
	p.screen = s
	p.confirm = nil
	p.bumpJobLocked()
	switch s {
	case screenSources:
		p.deferAction(func() { p.loadSources(svc) })
	case screenImageFavorites:
		p.deferAction(func() { p.loadLibrary(svc) })
	default:
		p.deferAction(func() { p.loadLibrary(svc) })
	}
	p.mu.Unlock()
	p.flushPending()
}

func (p *Page) back(svc ui.Services) {
	p.mu.Lock()
	p.screen = screenSection
	p.reader = nil
	p.imageSrc = nil
	p.confirm = nil
	p.status = "已返回"
	p.bumpJobLocked()
	p.deferAction(func() { p.loadSection(svc) })
	p.mu.Unlock()
	p.flushPending()
}

func sectionLabel(id sectionID) string {
	switch id {
	case secFavorites:
		return "收藏"
	case secDiscover:
		return "发现"
	case secCategories:
		return "分类"
	default:
		return "主页"
	}
}

func (p *Page) loadSection(svc ui.Services) {
	p.mu.Lock()
	sec := p.section
	p.mu.Unlock()
	switch sec {
	case secDiscover:
		p.loadExplore(svc)
	case secCategories:
		p.loadCategories(svc)
	default:
		p.loadLibrary(svc)
	}
}

func (p *Page) currentBrowseKeyLocked() string {
	if p.browseSourceKey != "" {
		return p.browseSourceKey
	}
	for _, s := range p.sources {
		if s.Enabled {
			return s.Key
		}
	}
	return ""
}

func (p *Page) setBrowseSource(key string, svc ui.Services) {
	p.mu.Lock()
	if key == "" || p.browseSourceKey == key {
		p.mu.Unlock()
		return
	}
	p.browseSourceKey = key
	p.status = "当前源：" + displaySource(key, p.sources)
	p.bumpJobLocked()
	p.deferAction(func() { p.loadSection(svc) })
	p.mu.Unlock()
	p.flushPending()
}

func (p *Page) cycleBrowseSource(svc ui.Services) {
	p.mu.Lock()
	var enabled []string
	for _, s := range p.sources {
		if s.Enabled {
			enabled = append(enabled, s.Key)
		}
	}
	cur := p.currentBrowseKeyLocked()
	next := ""
	for i, k := range enabled {
		if k == cur {
			next = enabled[(i+1)%len(enabled)]
			break
		}
	}
	if next == "" && len(enabled) > 0 {
		next = enabled[0]
	}
	p.browseSourceKey = next
	p.status = "当前源：" + displaySource(next, p.sources)
	p.bumpJobLocked()
	p.deferAction(func() { p.loadSection(svc) })
	p.mu.Unlock()
	p.flushPending()
}

func enabledSources(sources []engine.SourceScript) []engine.SourceScript {
	var out []engine.SourceScript
	for _, s := range sources {
		if s.Enabled {
			out = append(out, s)
		}
	}
	return out
}

func displaySource(key string, sources []engine.SourceScript) string {
	if key == "" {
		return "无"
	}
	for _, s := range sources {
		if s.Key == key {
			if s.Name != "" {
				return s.Name + " (" + s.Key + ")"
			}
			return s.Key
		}
	}
	return key
}

func (p *Page) loadLibrary(svc ui.Services) {
	p.runJob(svc, func(ctx context.Context) jobResult {
		return p.librarySnapshot(ctx)
	})
}

// librarySnapshot reads the authoritative internal tables in one job so a
// mutation can publish the refreshed view together with its status.
func (p *Page) librarySnapshot(ctx context.Context) jobResult {
	m := p.m
	sources, serr := m.sources().List()
	favs, ferr := m.collect().All(ctx)
	hist, herr := m.history().Recent(ctx, 30)
	locals, lerr := m.local().All(ctx)
	imageFavs, iferr := m.imageFavs().All(ctx)
	terms, _ := m.searchHistory().Recent(8)
	diag := make(map[string][]string)
	if serr == nil {
		for _, s := range sources {
			var lines []string
			if initErr := m.pool().TakeInitError(s.Key); initErr != "" {
				lines = append(lines, "初始化错误："+initErr)
			}
			lines = append(lines, m.pool().Diagnostics(s.Key)...)
			if len(lines) > 0 {
				diag[s.Key] = lines
			}
		}
	}
	res := jobResult{
		kind:        jobLibrary,
		hasSnapshot: true,
		sources:     sources,
		sourceDiag:  diag,
		favs:        favs,
		history:     hist,
		locals:      locals,
		imageFavs:   imageFavs,
		diag:        terms,
	}
	for _, err := range []error{serr, ferr, herr, lerr, iferr} {
		if err != nil {
			res.err = err.Error()
			break
		}
	}
	return res
}

func (p *Page) loadSources(svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		sources, err := m.sources().List()
		diag := make(map[string][]string)
		if err == nil {
			for _, s := range sources {
				var lines []string
				if initErr := m.pool().TakeInitError(s.Key); initErr != "" {
					lines = append(lines, "初始化错误："+initErr)
				}
				lines = append(lines, m.pool().Diagnostics(s.Key)...)
				if len(lines) > 0 {
					diag[s.Key] = lines
				}
			}
		}
		if err != nil {
			return jobResult{kind: jobSources, err: "读取源列表失败：" + err.Error()}
		}
		return jobResult{kind: jobSources, sources: sources, sourceDiag: diag}
	})
}

func (p *Page) loadExplore(svc ui.Services) {
	p.mu.Lock()
	key := p.currentBrowseKeyLocked()
	if key == "" {
		p.exploreGroups = nil
		p.exploreErr = ""
		p.searchDiag = nil
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		res := m.engine().ExploreGroups(ctx, key, 1)
		return jobResult{
			kind:   jobExplore,
			groups: res.Items,
			diag:   res.Diagnostics,
		}
	})
}

func (p *Page) loadCategories(svc ui.Services) {
	p.mu.Lock()
	key := p.currentBrowseKeyLocked()
	if key == "" {
		p.category = nil
		p.catComics = nil
		p.catErr = ""
		p.catSelected = nil
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		cat := m.engine().Category(ctx, key)
		return jobResult{kind: jobCategories, category: cat}
	})
}

func (p *Page) runSearch(svc ui.Services) {
	p.mu.Lock()
	term := strings.TrimSpace(p.query)
	if term == "" {
		p.status = "请输入关键词后再搜索"
		p.mu.Unlock()
		return
	}
	m := p.m
	all := p.searchAll
	key := p.currentBrowseKeyLocked()
	keys := []string{key}
	if all {
		keys = nil
		for _, s := range p.sources {
			if s.Enabled {
				keys = append(keys, s.Key)
			}
		}
	}
	if len(keys) == 0 {
		p.searchErr = "还没有可用的漫画源；请先在设置 → 源管理中导入并启用源"
		p.searchHits = nil
		p.searched = true
		p.status = "无可用源"
		p.mu.Unlock()
		return
	}
	p.status = "正在搜索「" + term + "」…"
	p.mu.Unlock()
	_ = p.m.searchHistory().Record(term)
	p.runJob(svc, func(ctx context.Context) jobResult {
		var hits []searchHit
		var diag []string
		for _, k := range keys {
			res := m.engine().Search(ctx, k, term, 1, nil)
			for _, it := range res.Items {
				hits = append(hits, searchHit{Summary: it, SourceKey: k})
			}
			for _, d := range res.Diagnostics {
				diag = append(diag, k+"："+d)
			}
		}
		status := fmt.Sprintf("「%s」找到 %d 本漫画", term, len(hits))
		return jobResult{kind: jobSearch, hits: hits, searched: true, diag: diag, status: status}
	})
}

// errorBanner renders an actionable inline error panel.
func (p *Page) errorBanner(c *ui.Context, t *ui.Theme, title string, retry func()) {
	ui.Column(c).Key("comic-error-" + title).FillWidth().Gap(core.Space8).Padding(core.Space16).
		Radius(core.RadiusMD).Background(t.Danger.Mix(t.Surface, 0.88)).
		Transition(core.PanelTransition()).Children(func() {
		core.Text(c, title, core.BodyMedium).TextColor(t.Danger)
		if retry != nil {
			c.Key("comic-error-" + title)
			btn := core.TonalButton(c, "重试")
			if btn.Clicked() {
				p.deferAction(retry)
			}
		}
	})
}

// emptyState renders "why it is empty + what to do next".
func (p *Page) emptyState(c *ui.Context, t *ui.Theme, title, next string, actionLabel string, action func()) {
	p.centeredMessage(c, t, nil, title, next, actionLabel, action, false)
}

func (p *Page) statusLine(c *ui.Context, t *ui.Theme) {
	p.statusBar(c, t)
}
