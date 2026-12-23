package novelui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/audio"
	"github.com/rinnki-L/mimao/internal/novel/backup"
	"github.com/rinnki-L/mimao/internal/novel/data"
	"github.com/rinnki-L/mimao/internal/novel/engine"
	"github.com/rinnki-L/mimao/internal/novel/local"
	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/search"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

type sectionID int

const (
	secHome sectionID = iota
	secShelf
	secDiscover
	secSubscribe
	secAudio
	secProfile
)

type screenID int

const (
	screenSection screenID = iota
	screenDetail
	screenReader
	screenSources
	screenLocal
	screenBackup
)

type shelfLayout int

const (
	layoutGrid shelfLayout = iota
	layoutList
	layoutWaterfall
	layoutFolder
	layoutTablet
)

var shelfLayoutNames = []string{"网格", "列表", "瀑布", "文件夹分组", "平板双列"}
var shelfLayoutKeys = []string{"grid", "list", "waterfall", "folder", "tablet"}

const (
	settingShelfView        = "shelf_view"
	settingReaderFontSize   = "reader_font_size"
	settingReaderBackground = "reader_background"
	settingReaderPageTurn   = "reader_page_turn"
	settingReaderBook       = "reader_book_settings"
)

type jobKind int

const (
	jobNone jobKind = iota
	jobHome
	jobShelf
	jobSearch
	jobDetail
	jobOpenBook
	jobContent
	jobSources
	jobSourceImport
	jobSourceSave
	jobSourceExport
	jobLocalImport
	jobLocalLoad
	jobLocalPick
	jobBackup
	jobBackupExport
	jobBackupExecute
	jobCollect
	jobSettings
	jobAudioSearch
	jobAudioDetail
)

type confirmState struct {
	title  string
	detail string
	action func()
}

type backupChoice struct {
	id         string
	title      string
	detail     string
	localText  string
	remoteText string
	useRemote  bool
}

type sourceStateView struct {
	Key     string
	Name    string
	Err     string
	Books   int
	Page    int
	Loading bool
}

// jobResult is the single payload published by a background job. Only the
// fields matching res.kind are applied under Page.mu.
type jobResult struct {
	kind     jobKind
	err      string
	status   string
	recent   []data.HistoryRow
	shelf    []data.ShelfRow
	progress map[string]data.HistoryRow
	sources  []source.BookSource
	locals   []local.Book
	counts   [3]int // shelf, sources, local books

	merged      []search.MergedBook
	stateViews  []sourceStateView
	canLoadMore bool
	searchRan   bool
	searchBusy  bool

	detail          *models.Detail
	detailSummary   models.Summary
	detailCollected bool
	history         *data.HistoryRow
	reader          *readerState

	content     *models.Content
	missingPath string

	issues     []source.Issue
	exportText string
	imported   string
	editKey    string
	editJSON   string
	clearEdit  bool

	backupLocal        backup.Document
	backupRemote       backup.Document
	backupPlan         *backup.Plan
	backupExport       string
	backupJournal      *backup.Journal
	clearBackupJournal bool

	audioBooks    []audio.Book
	audioBook     audio.Book
	audioChapters []audio.Chapter
	audioErr      string
}

type readerPrefs struct {
	fontSize   float32
	background int
	pageTurn   int
}

// perBookOverride holds only whitelist fields that differ from the global prefs.
type perBookOverride struct {
	FontSize   *float32 `json:"fontSize,omitempty"`
	Background *int     `json:"background,omitempty"`
	PageTurn   *int     `json:"pageTurn,omitempty"`
}

// readerState owns one open book's reader UI state.
type readerState struct {
	ref          models.Ref
	title        string
	sourceKey    string
	chapters     []models.Chapter
	chapterIdx   int
	content      *models.Content
	err          string
	missingPath  string
	loading      bool
	tocOpen      bool
	settingsOpen bool
	pages        [][2]int
	pageIdx      int
}

func (r *readerState) chapter() (models.Chapter, bool) {
	if r == nil || r.chapterIdx < 0 || r.chapterIdx >= len(r.chapters) {
		return models.Chapter{}, false
	}
	return r.chapters[r.chapterIdx], true
}

type jobState struct {
	seq    uint64
	done   chan struct{}
	active bool
}

// Page is persistent UI state for one novel module view. It never stores
// *ui.Context or ui.Element; input fields bound by widgets are touched only on
// the UI thread, while background-published state is guarded by mu.
type Page struct {
	m moduleAccess

	// covers decodes and caches network cover images off the UI thread.
	covers *core.ImageStore

	mu      sync.Mutex
	jobs    map[string]*jobState
	started bool
	wired   bool

	section   sectionID
	screen    screenID
	status    string
	errMsg    string
	confirm   *confirmState
	prefs     readerPrefs
	overrides map[string]perBookOverride

	// UI-thread-only bound inputs (never read by background goroutines)
	shelfQuery       string
	shelfGroup       string
	shelfLayout      shelfLayout
	discoverQuery    string
	scope            search.Scope
	sortChoice       int
	sourceImportText string
	sourceEditKey    string
	sourceEditName   string
	sourceEditJSON   string
	sourceExportText string
	localPath        string
	backupRemoteJSON string
	backupExportText string
	backupChoices    []backupChoice
	readerBookOnly   bool
	openFiles        func(format string) ([]string, error)

	// Background-published state (guarded by mu)
	recent     []data.HistoryRow
	shelf      []data.ShelfRow
	progress   map[string]data.HistoryRow
	locals     []local.Book
	shelfCount int
	srcCount   int
	localCount int

	merged       []search.MergedBook
	stateViews   []sourceStateView
	canLoadMore  bool
	discoverRan  bool
	discoverBusy bool
	discoverErr  string

	detailRef       models.Ref
	detailTitle     string
	detailAuthor    string
	detail          *models.Detail
	detailSummary   models.Summary
	detailCollected bool
	detailProgress  *data.HistoryRow
	detailErr       string
	detailLoading   bool

	reader *readerState

	sources      []source.BookSource
	sourceErr    string
	sourceIssues []source.Issue
	sourceStatus string

	localErr    string
	localStatus string

	backupLocal   backup.Document
	backupRemote  backup.Document
	backupPlan    *backup.Plan
	backupJournal *backup.Journal
	backupErr     string
	backupStatus  string

	audioQuery string
	audioStage int // 0 = search results, 1 = chapters
	audioBusy  bool
	audioWired bool
	audioSnap  audio.Snapshot
	audioSpeed float64

	audioBooks    []audio.Book
	audioBook     audio.Book
	audioChapters []audio.Chapter
	audioErr      string
	audioSource   int
}

// pages keeps one persistent Page per *novel.Module so repeated View calls
// share the same navigation, search and reader state.
var pages sync.Map // map[*novel.Module]*Page

// NewPage returns the persistent UI page bound to an initialized *novel.Module.
// Tests can also pass a module-shaped value with the same exported fields.
func NewPage(m any) *Page {
	if v, ok := pages.Load(m); ok {
		return v.(*Page)
	}
	acc := moduleAccess{raw: m}
	p := &Page{
		m:         acc,
		covers:    core.NewImageStore(),
		jobs:      map[string]*jobState{},
		section:   secHome,
		screen:    screenSection,
		prefs:     readerPrefs{fontSize: 18, background: 0, pageTurn: 0},
		overrides: map[string]perBookOverride{},
		scope:     search.DefaultScope(),
		status:    "选择入口开始阅读或管理书源",
	}
	p.loadSettings()
	actual, _ := pages.LoadOrStore(m, p)
	return actual.(*Page)
}

// WaitIdle blocks until every background job registered on the page has
// published its result (or was superseded). Mainly useful in UI tests.
func (p *Page) WaitIdle() {
	for {
		p.mu.Lock()
		var waits []<-chan struct{}
		for _, st := range p.jobs {
			if st.done != nil {
				waits = append(waits, st.done)
			}
		}
		p.mu.Unlock()
		for _, ch := range waits {
			<-ch
		}
		p.mu.Lock()
		active := false
		for _, st := range p.jobs {
			if st.active {
				active = true
				break
			}
		}
		p.mu.Unlock()
		if !active {
			return
		}
	}
}

func (p *Page) loadSettings() {
	st := p.m.store()
	if st == nil {
		return
	}
	if v, ok, err := st.GetSetting(settingShelfView); err == nil && ok {
		p.shelfLayout = layoutForKey(v)
	}
	if v, ok, err := st.GetSetting(settingReaderFontSize); err == nil && ok {
		if n := parseIntClamp(v, 12, 36); n > 0 {
			p.prefs.fontSize = float32(n)
		}
	}
	if v, ok, err := st.GetSetting(settingReaderBackground); err == nil && ok {
		if n := parseIntClamp(v, 0, 4); n >= 0 {
			p.prefs.background = n
		}
	}
	if v, ok, err := st.GetSetting(settingReaderPageTurn); err == nil && ok {
		if n := parseIntClamp(v, 0, 1); n >= 0 {
			p.prefs.pageTurn = n
		}
	}
	if v, ok, err := st.GetSetting(settingReaderBook); err == nil && ok {
		p.overrides = parseOverrides(v)
	}
}

func layoutForKey(key string) shelfLayout {
	for i, k := range shelfLayoutKeys {
		if k == key {
			return shelfLayout(i)
		}
	}
	return layoutGrid
}

func parseIntClamp(s string, lo, hi int) int {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return 0
	}
	n := 0
	for _, r := range trimmed {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
		if n > hi {
			return 0
		}
	}
	if n < lo {
		return 0
	}
	return n
}

// runJob starts one generation-tagged background job in a named group. Jobs in
// the same group supersede older ones; different groups run independently so a
// settings write never cancels a chapter load. fn receives a plain context and
// must not touch UI elements or the *ui.Context.
func (p *Page) runJob(group string, svc ui.Services, fn func(context.Context) jobResult) {
	p.mu.Lock()
	if p.jobs == nil {
		p.jobs = map[string]*jobState{}
	}
	st := p.jobs[group]
	if st == nil {
		ch := make(chan struct{})
		close(ch)
		st = &jobState{done: ch}
		p.jobs[group] = st
	}
	st.seq++
	seq := st.seq
	if st.active {
		close(st.done)
	}
	st.done = make(chan struct{})
	st.active = true
	p.mu.Unlock()

	go func() {
		res := fn(context.Background())
		p.mu.Lock()
		cur := p.jobs[group]
		if cur == st && seq == st.seq {
			p.applyResultLocked(res)
			st.active = false
			close(st.done)
		}
		p.mu.Unlock()
		svc.Invalidate()
	}()
}

func (p *Page) applyResultLocked(res jobResult) {
	if res.status != "" {
		p.status = res.status
	}
	switch res.kind {
	case jobHome:
		p.recent = res.recent
		p.shelf = res.shelf
		if res.sources != nil {
			p.sources = res.sources
		}
		p.locals = res.locals
		p.shelfCount, p.srcCount, p.localCount = res.counts[0], res.counts[1], res.counts[2]
		if res.err != "" {
			p.errMsg = res.err
		}
	case jobShelf:
		p.shelf = res.shelf
		p.progress = res.progress
		p.shelfCount = res.counts[0]
		if res.err != "" {
			p.errMsg = res.err
		}
	case jobSearch:
		p.merged = res.merged
		p.stateViews = res.stateViews
		p.canLoadMore = res.canLoadMore
		p.discoverRan = res.searchRan
		p.discoverBusy = res.searchBusy
		p.discoverErr = res.err
	case jobDetail:
		p.detailLoading = false
		p.detailErr = res.err
		if res.detail != nil {
			p.detail = res.detail
			p.detailSummary = res.detailSummary
			p.detailCollected = res.detailCollected
			p.detailProgress = res.history
		}
	case jobOpenBook:
		p.detailLoading = false
		p.detailErr = res.err
		if res.detail != nil {
			p.detail = res.detail
			p.detailSummary = res.detailSummary
			p.detailCollected = res.detailCollected
			p.detailProgress = res.history
		}
		if res.reader != nil {
			p.reader = res.reader
			p.screen = screenReader
		}
		if res.shelf != nil {
			p.shelf = res.shelf
			p.shelfCount = len(res.shelf)
		}
		if res.progress != nil {
			p.progress = res.progress
		}
	case jobContent:
		if p.reader != nil {
			p.reader.loading = false
			p.reader.content = res.content
			p.reader.err = res.err
			p.reader.missingPath = res.missingPath
			p.reader.pageIdx = 0
			p.reader.pages = nil
			if res.content != nil {
				p.reader.pages = paginate(res.content.Paragraphs, 1200)
			}
		}
		if res.history != nil {
			p.detailProgress = res.history
		}
		if res.shelf != nil {
			p.shelf = res.shelf
			p.shelfCount = len(res.shelf)
		}
		if res.progress != nil {
			p.progress = res.progress
		}
	case jobSources:
		p.sourceErr = res.err
		p.sourceIssues = res.issues
		if res.status != "" {
			p.sourceStatus = res.status
		}
		p.sources = res.sources
		p.srcCount = len(res.sources)
	case jobSourceImport:
		p.sourceErr = res.err
		p.sourceIssues = res.issues
		p.sources = res.sources
		p.srcCount = len(res.sources)
		if res.imported != "" {
			p.status = res.imported
		}
	case jobSourceSave:
		p.sourceErr = res.err
		p.sourceIssues = res.issues
		p.sources = res.sources
		p.srcCount = len(res.sources)
		if res.clearEdit {
			p.sourceEditKey = ""
			p.sourceEditName = ""
			p.sourceEditJSON = ""
		}
	case jobSourceExport:
		p.sourceErr = res.err
		if res.exportText != "" {
			p.sourceExportText = res.exportText
		}
	case jobLocalImport:
		p.localErr = res.err
		p.localStatus = res.status
		p.locals = res.locals
		p.localCount = len(res.locals)
		if res.shelf != nil {
			p.shelf = res.shelf
			p.shelfCount = len(res.shelf)
		}
		if res.progress != nil {
			p.progress = res.progress
		}
		if res.imported != "" {
			p.status = res.imported
		}
	case jobLocalLoad:
		p.localErr = res.err
		p.locals = res.locals
		p.localCount = len(res.locals)
		if res.shelf != nil {
			p.shelf = res.shelf
			p.shelfCount = len(res.shelf)
		}
		if res.progress != nil {
			p.progress = res.progress
		}
	case jobLocalPick:
		p.localErr = res.err
		if res.status != "" {
			p.localStatus = res.status
		}
	case jobBackup:
		p.backupErr = res.err
		if res.status != "" {
			p.backupStatus = res.status
		}
		if res.err == "" {
			p.backupLocal = res.backupLocal
			p.backupRemote = res.backupRemote
			p.backupPlan = res.backupPlan
			if res.backupPlan != nil {
				choices := make([]backupChoice, 0, len(res.backupPlan.Conflicts))
				for _, c := range res.backupPlan.Conflicts {
					choices = append(choices, backupChoice{
						id: c.ID(), title: c.Title, detail: c.Detail,
						localText: c.LocalText, remoteText: c.RemoteText,
					})
				}
				p.backupChoices = choices
			} else {
				p.backupChoices = nil
			}
		} else {
			p.backupPlan = nil
			p.backupChoices = nil
		}
	case jobBackupExport:
		p.backupErr = res.err
		if res.backupExport != "" {
			p.backupExportText = res.backupExport
		}
	case jobBackupExecute:
		p.backupErr = res.err
		if res.status != "" {
			p.backupStatus = res.status
		}
		if res.backupJournal != nil {
			p.backupJournal = res.backupJournal
		}
		if res.clearBackupJournal {
			p.backupJournal = nil
		}
	case jobCollect:
		if res.err == "" {
			p.detailCollected = res.detailCollected
		} else {
			p.errMsg = res.err
		}
		if res.shelf != nil {
			p.shelf = res.shelf
			p.shelfCount = len(res.shelf)
		}
		if res.progress != nil {
			p.progress = res.progress
		}
	case jobAudioSearch:
		p.audioBusy = false
		p.audioErr = res.audioErr
		p.audioBooks = res.audioBooks
		if res.audioErr == "" {
			p.audioStage = 0
		}
	case jobAudioDetail:
		p.audioBusy = false
		p.audioErr = res.audioErr
		if res.audioBook.ID != "" {
			p.audioBook = res.audioBook
			p.audioChapters = res.audioChapters
			p.audioStage = 1
		}
	case jobSettings:
		if res.err != "" {
			p.errMsg = res.err
		}
	}
}

// View builds one frame of the novel module.
func (p *Page) View(c *ui.Context) {
	svc := c.Services()
	p.mu.Lock()
	if !p.wired {
		p.wired = true
		if s := p.m.search(); s != nil {
			s.OnChanged = func() { svc.Invalidate() }
		}
	}
	if !p.audioWired {
		p.audioWired = true
		if pl := p.m.audioPlayer(); pl != nil {
			pl.Subscribe(func(s audio.Snapshot) {
				p.mu.Lock()
				p.audioSnap = s
				p.mu.Unlock()
				svc.Invalidate()
			})
		}
	}
	start := !p.started
	p.started = true
	p.view(c, svc)
	p.mu.Unlock()
	if start {
		p.loadHome(svc)
	}
}

// cancelJobGroupLocked invalidates in-flight jobs of one group so results from
// a previous page/search are discarded. Caller holds p.mu.
func (p *Page) cancelJobGroupLocked(group string) {
	if p.jobs == nil {
		return
	}
	st := p.jobs[group]
	if st == nil {
		return
	}
	st.seq++
	if st.active {
		st.active = false
		close(st.done)
	}
}

func (p *Page) cancelJobGroup(group string) {
	p.mu.Lock()
	p.cancelJobGroupLocked(group)
	p.mu.Unlock()
}

// setConfirm stores a two-step confirmation and requests a frame.
func (p *Page) setConfirm(cf *confirmState, svc ui.Services) {
	p.mu.Lock()
	p.confirm = cf
	p.mu.Unlock()
	svc.Invalidate()
}

func (p *Page) setError(msg string, svc ui.Services) {
	p.mu.Lock()
	p.errMsg = msg
	p.mu.Unlock()
	svc.Invalidate()
}

func (p *Page) setStatus(status string, svc ui.Services) {
	p.mu.Lock()
	p.status = status
	p.mu.Unlock()
	svc.Invalidate()
}

func (p *Page) view(c *ui.Context, svc ui.Services) {
	w, _ := c.Size()
	wide := w >= 900
	t := c.Theme()
	ui.Themed(c, t).Fill().Children(func() {
		if wide {
			ui.Row(c).Fill().Children(func() {
				p.sidebar(c, t, svc)
				p.main(c, t, svc)
			})
		} else {
			ui.Column(c).Fill().Children(func() {
				p.main(c, t, svc)
				p.bottomNav(c, t, svc)
			})
		}
	})
}

func (p *Page) mainContentKey() string {
	switch p.screen {
	case screenDetail:
		return "novel-screen-detail"
	case screenReader:
		return "novel-screen-reader"
	case screenSources:
		return "novel-screen-sources"
	case screenLocal:
		return "novel-screen-local"
	case screenBackup:
		return "novel-screen-backup"
	default:
		return fmt.Sprintf("novel-section-%d", p.section)
	}
}

type contentBox struct {
	maxWidth float32
	top      float32
	bottom   float32
}

// contentMetrics mirrors each Flutter page's NovelPageContent/NovelFillContent
// padding and maxWidth (narrow windows use 16px horizontal padding).
func (p *Page) contentMetrics(c *ui.Context) (contentBox, float32) {
	w, _ := c.Size()
	avail := w
	if w >= 900 {
		avail = w - 240
	}
	hpad := float32(core.Space24)
	if avail < 720 {
		hpad = core.Space16
	}
	switch p.screen {
	case screenDetail:
		return contentBox{980, 16, 32}, hpad
	case screenSources:
		return contentBox{1100, 16, 24}, hpad
	case screenLocal:
		return contentBox{880, 16, 32}, hpad
	case screenBackup:
		return contentBox{1240, 0, 32}, hpad
	default:
		switch p.section {
		case secProfile:
			return contentBox{980, 8, 24}, hpad
		case secShelf:
			return contentBox{1240, 8, 0}, hpad
		case secDiscover, secSubscribe:
			return contentBox{1240, 8, 0}, hpad
		default:
			return contentBox{1240, 8, 24}, hpad
		}
	}
}

func (p *Page) main(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Column(c).Fill().Children(func() {
		p.feedbackBar(c, t)
		c.Key(p.mainContentKey())
		if p.screen == screenReader {
			ui.Column(c).Fill().Transition(core.PageTransition()).Children(func() {
				p.readerView(c, t, svc)
			})
			return
		}
		box, hpad := p.contentMetrics(c)
		ui.Column(c).Fill().AlignItems(ui.Center).Padding(box.top, hpad, box.bottom, hpad).
			Transition(core.PageTransition()).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(box.maxWidth).FillHeight().Gap(0).Children(func() {
				switch p.screen {
				case screenDetail:
					p.detailView(c, t, svc)
				case screenSources:
					p.sourcesView(c, t, svc)
				case screenLocal:
					p.localView(c, t, svc)
				case screenBackup:
					p.backupView(c, t, svc)
				default:
					p.sectionView(c, t, svc)
				}
			})
		})
	})
}

// feedbackBar renders the floating confirm/error/status strips. The status
// string stays visible because tests and actions rely on it for feedback.
func (p *Page) feedbackBar(c *ui.Context, t *ui.Theme) {
	if p.confirm != nil {
		cf := p.confirm
		card := ui.Row(c).FillWidth().Padding(core.Space12, 18).Gap(12).AlignItems(ui.Center).
			Radius(core.RadiusMD).Background(t.SurfacePressed).Key("novel-confirm")
		card.Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				novelText(c, cf.title, core.TitleSmall).TextColor(t.Text)
				novelText(c, cf.detail, core.BodySmall).TextColor(t.TextMuted)
			})
			c.Key("novel-confirm-cancel")
			core.TextButton(c, "取消", func() {
				p.mu.Lock()
				p.confirm = nil
				p.mu.Unlock()
			})
			c.Key("novel-confirm-ok")
			core.FilledButton(c, "确认", func() {
				p.mu.Lock()
				cf := p.confirm
				p.confirm = nil
				p.mu.Unlock()
				if cf != nil && cf.action != nil {
					cf.action()
				}
			})
		})
	}
	if p.errMsg != "" {
		msg := p.errMsg
		card := ui.Row(c).FillWidth().Padding(core.Space10, core.Space16).Gap(12).AlignItems(ui.Center).
			Radius(core.RadiusMD).Background(t.Inverse).Key("novel-error")
		card.Children(func() {
			novelText(c, "错误："+msg+" · 下一步：检查网络或书源后重试", core.BodySmall).
				TextColor(t.InverseText).Grow(1)
			c.Key("novel-error-dismiss")
			btn := ui.Button(c, "知道了").BorderWidth(0).Radius(core.RadiusPill).
				Padding(core.Space8, core.Space12).TextColor(t.Accent)
			btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed()).OnClick(func() {
				p.mu.Lock()
				p.errMsg = ""
				p.mu.Unlock()
			})
			_ = btn
		})
	}
	if p.status != "" {
		row := ui.Row(c).FillWidth().Padding(core.Space6, core.Space24).Key("novel-status")
		row.Children(func() {
			novelText(c, p.status, core.BodySmall).TextColor(t.TextMuted)
		})
	}
}

type navItem struct {
	key   string
	label string
	icon  *ui.SVG
	id    sectionID
}

var navItems = []navItem{
	{key: "home", label: "首页", icon: core.IconHome, id: secHome},
	{key: "shelf", label: "书架", icon: core.IconGrid, id: secShelf},
	{key: "discover", label: "发现", icon: core.IconExplore, id: secDiscover},
	{key: "subscribe", label: "订阅", icon: core.IconBookmark, id: secSubscribe},
	{key: "audio", label: "听书", icon: core.IconMusic, id: secAudio},
	{key: "profile", label: "我的", icon: core.IconAccount, id: secProfile},
}

func (p *Page) selectSection(id sectionID, svc ui.Services) {
	p.mu.Lock()
	p.section = id
	p.screen = screenSection
	p.errMsg = ""
	p.mu.Unlock()
	svc.Invalidate()
	switch id {
	case secHome:
		p.loadHome(svc)
	case secShelf:
		p.loadShelf(svc)
	case secDiscover:
		p.loadSources(svc)
	case secSubscribe:
		p.loadHome(svc)
	case secAudio:
		p.audioErr = ""
	case secProfile:
		p.loadHome(svc)
	}
}

func (p *Page) navSelected(it navItem) bool {
	return p.screen == screenSection && p.section == it.id
}

// sidebar renders the self-drawn 240px rail mirroring _NovelSidebar: surface
// background, leading menu_book primary, 52px rows, 56x32 selection pill and
// 8/12/8 indents.
func (p *Page) sidebar(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Column(c).Width(240).FillHeight().Padding(0, 0, 0, 0).Gap(0).
		Background(t.Background).BorderWidth(0, 1, 0, 0).BorderColor(t.Border).Key("novel-sidebar").
		Children(func() {
			// Leading module icon: padding (12,10,12,10).
			ui.Row(c).FillWidth().Padding(core.Space10, core.Space12).Children(func() {
				ui.Icon(c, core.IconBook).FontSize(core.IconMD).TextColor(t.Accent)
			})
			navRow := func(key string, icon *ui.SVG, label string, selected bool, action func()) {
				ui.Column(c).FillWidth().PaddingX(core.Space12).Children(func() {
					c.Key(key)
					btn := ui.Button(c, "").FillWidth().Height(52).BorderWidth(0).Radius(core.RadiusPill).
						PaddingX(core.Space8).OnClick(action)
					btn = btn.Children(func() {
						pill := ui.Column(c).Size(56, 32).Radius(core.RadiusPill).Center()
						pillBG := ui.Transparent
						if selected {
							pillBG = t.Accent.Mix(t.Background, 0.78)
						}
						pill = pill.Background(core.AnimatedColor(pill, "nav-pill-bg", pillBG))
						pill.Children(func() {
							fg := t.TextMuted
							if selected {
								fg = t.Text
							}
							ui.Icon(c, icon).FontSize(core.IconSM).TextColor(fg)
						})
						ui.Box(c).Width(12)
						fg := t.TextMuted
						if selected {
							fg = t.Text
						}
						text := novelText(c, label, core.LabelLarge).TextColor(fg).Grow(1).MaxLines(1)
						_ = text
					})
					core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
				})
			}
			for _, it := range navItems {
				item := it
				navRow("novel-nav-"+item.key, item.icon, item.label, p.navSelected(item),
					func() { p.selectSection(item.id, svc) })
			}
			ui.Spacer(c).FillEqually()
			ui.Divider(c).BorderColor(t.Border)
			navRow("novel-nav-sources", core.IconSettings, "书源管理", false,
				func() { p.openScreen(screenSources, svc) })
			hSpace(c, 1)
			ui.Box(c).Height(12)
		})
}

// bottomNav mirrors NavigationBar: surface background, 64px height, 56x32
// selection pill behind the icon, labelMedium caption.
func (p *Page) bottomNav(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Row(c).FillWidth().Height(core.NavBarHeight).Padding(core.Space4, core.Space8).Gap(4).
		Background(t.Surface).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Key("novel-bottom-nav").
		Children(func() {
			for _, it := range navItems {
				item := it
				selected := p.navSelected(item)
				c.Key("novel-bottom-" + item.key)
				btn := ui.Button(c, "").FillEqually().FillHeight().BorderWidth(0).Radius(core.RadiusPill).
					OnClick(func() { p.selectSection(item.id, svc) })
				btn = btn.Children(func() {
					fg := t.TextMuted
					if selected {
						fg = t.Text
					}
					ui.Column(c).Center().Gap(2).Children(func() {
						pill := ui.Column(c).Size(56, 32).Radius(core.RadiusPill).Center()
						pillBG := ui.Transparent
						if selected {
							pillBG = t.Accent.Mix(t.Background, 0.78)
						}
						pill = pill.Background(core.AnimatedColor(pill, "novel-bottom-bg", pillBG))
						pill.Children(func() {
							ui.Icon(c, item.icon).FontSize(core.IconSM).TextColor(fg)
						})
						novelText(c, item.label, core.LabelMedium).TextColor(fg).MaxLines(1)
					})
				})
				core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
			}
		})
}

func (p *Page) openScreen(s screenID, svc ui.Services) {
	p.mu.Lock()
	p.screen = s
	p.errMsg = ""
	p.mu.Unlock()
	svc.Invalidate()
	switch s {
	case screenSources:
		p.loadSources(svc)
	case screenLocal:
		p.loadLocal(svc)
	case screenBackup:
		p.loadBackup(svc)
	}
}

func (p *Page) backToSection(svc ui.Services) {
	p.mu.Lock()
	p.screen = screenSection
	sec := p.section
	p.mu.Unlock()
	svc.Invalidate()
	switch sec {
	case secShelf:
		p.loadShelf(svc)
	case secHome:
		p.loadHome(svc)
	default:
		p.loadHome(svc)
	}
}

func (p *Page) sectionView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	switch p.section {
	case secHome:
		p.homeView(c, t, svc)
	case secShelf:
		p.shelfView(c, t, svc)
	case secDiscover:
		p.discoverView(c, t, svc)
	case secSubscribe:
		p.subscribeView(c, t, svc)
	case secAudio:
		p.audioView(c, t, svc)
	case secProfile:
		p.profileView(c, t, svc)
	}
}

func (p *Page) header(c *ui.Context, t *ui.Theme, title, subtitle string) {
	novelHeader(c, t, title, subtitle, nil, nil)
}

func (p *Page) headerWith(c *ui.Context, t *ui.Theme, title, subtitle string, actions, bottom func()) {
	novelHeader(c, t, title, subtitle, actions, bottom)
}

func (p *Page) emptyState(c *ui.Context, t *ui.Theme, why, next string) {
	novelEmptyState(c, t, core.IconBook, why, next, "", nil)
}

func (p *Page) emptyStateAction(c *ui.Context, t *ui.Theme, why, next, label string, action func()) {
	novelEmptyState(c, t, core.IconBook, why, next, label, action)
}

func (p *Page) card(c *ui.Context, t *ui.Theme, key, title, subtitle string, idx int, action func()) {
	card := novelCard(c, key).OnClick(action)
	if action != nil {
		card = core.ApplyInteraction(card, card.Hovered(), card.Pressed())
	}
	card.Children(func() {
		novelText(c, title, core.TitleSmall).TextColor(t.Text).MaxLines(2)
		if subtitle != "" {
			vSpace(c, 4)
			novelText(c, subtitle, core.BodySmall).TextColor(t.TextMuted).MaxLines(2)
		}
	})
}

// busyIndicator renders a transient loading row with a spinning glyph and
// a breathing opacity, driven by the shared core motion tokens.
func busyIndicator(c *ui.Context, t *ui.Theme, key, label string) {
	row := ui.Column(c).FillWidth().Gap(10).AlignItems(ui.Center).Transition(core.PanelTransition()).
		Key(key).Padding(core.Space20)
	row.Children(func() {
		c.Key(key + "-glyph")
		glyph := ui.Icon(c, core.IconRefresh).FontSize(core.IconMD).TextColor(t.Accent)
		glyph.Rotate(core.Spin(glyph, key+"-spin"))
		novelText(c, label, core.BodySmall).TextColor(t.TextMuted)
	})
	core.PulseOpacity(row, key+"-pulse", 0.55, 1)
}

func (p *Page) sourceFor(ctx context.Context, key string) (source.BookSource, bool, error) {
	all, err := p.m.sourceList(ctx)
	if err != nil {
		return source.BookSource{}, false, err
	}
	for _, src := range all {
		if src.Key == key {
			return src, false, nil
		}
	}
	if key == local.SourceKey {
		return engine.NovelLocalBookSource(), true, nil
	}
	return source.BookSource{}, false, fmt.Errorf("找不到书源 %s；请先在「书源管理」导入并启用它", key)
}

func indexHistory(hist []data.HistoryRow) map[string]data.HistoryRow {
	out := make(map[string]data.HistoryRow, len(hist))
	for _, h := range hist {
		out[h.BookID+"|"+h.SourceKey] = h
	}
	return out
}

func joinDot(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + " · " + b
}

func clampInt(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func parseOverrides(raw string) map[string]perBookOverride {
	out := map[string]perBookOverride{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return map[string]perBookOverride{}
	}
	return out
}

func paginate(paras []string, maxRunes int) [][2]int {
	if len(paras) == 0 {
		return nil
	}
	if maxRunes <= 0 {
		maxRunes = 1200
	}
	var pages [][2]int
	start, count := 0, 0
	for i, para := range paras {
		n := len([]rune(para))
		if i > start && count+n > maxRunes {
			pages = append(pages, [2]int{start, i})
			start, count = i, 0
		}
		count += n
	}
	pages = append(pages, [2]int{start, len(paras)})
	return pages
}
