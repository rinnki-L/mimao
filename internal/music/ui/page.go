package musicui

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

type section int

const (
	secDiscover section = iota
	secFavorites
	secHistory
	secAccount
	secSettings
	secSearch
	secPlaylist
	secRank
	secAlbum
	secArtist
	secLyrics
	secPlayer
)

type pendingResult struct {
	stale func(*Page) bool
	apply func(*Page)
}

type confirmRequest struct {
	kind        string // "deletePlaylist" | "removeTrack"
	title       string
	message     string
	cloudListID int
	fileID      int
}

// Page owns all music UI state. It never holds *ui.Context or ui.Element;
// only the persistent ui.Services value is kept for background redraws.
type Page struct {
	module   any
	access   moduleAccess
	db       *sql.DB
	services ui.Services
	results  chan pendingResult

	// covers loads song/playlist/avatar pictures off the UI thread and caches
	// them; coverFailed remembers URLs that could not be fetched so a broken
	// image is not retried every frame.
	covers      *core.ImageStore
	coverFailed sync.Map

	// queueOpen shows the play-queue drawer over the player content.
	queueOpen bool

	section       section
	returnSection section

	searchInput   string
	searchKeyword string
	searchResults []models.Song
	searchErr     error
	searchLoading bool
	searchGen     uint64

	discoverTab     int // 0 推荐, 1 榜单, 2 每日推荐
	discoverSongs   []models.Song
	discoverRanks   []models.Rank
	rankSongs       []models.RankSong
	activeRank      *models.Rank
	discoverErr     error
	discoverLoading bool
	discoverGen     uint64
	discoverLoaded  bool

	album          *models.AlbumDetail
	albumTracks    []models.AlbumTrack
	artist         *models.ArtistDetail
	artistSongs    []models.ArtistSong
	catalogErr     error
	catalogLoading bool
	catalogGen     uint64

	favorites     []models.Song
	history       []models.Song
	libraryLoaded bool
	libraryErr    error
	libraryGen    uint64
	collected     map[string]bool

	playlists        []cachedPlaylist
	selectedPlaylist *cachedPlaylist
	cloudTracks      []cloudTrack
	playlistErr      error
	playlistLoading  bool
	playlistGen      uint64
	playlistsLoaded  bool
	showPlaylistForm bool
	formTitle        string
	formCloudID      int
	formErr          string
	showAddSongs     bool
	addSongQuery     string
	addSongResults   []models.Song
	addSongErr       error
	addSongLoading   bool
	addSongGen       uint64
	playlistWriteErr string

	lyricSongKey  string
	lyricTitle    string
	lyricLines    []lyricLine
	lyricErr      string
	lyricLoading  bool
	lyricGen      uint64
	seekPercent   float64
	volumePercent float64

	identity       client.Identity
	identityLoaded bool
	qr             *models.QrLoginSession
	qrImage        ui.ImageSource
	qrStatus       string
	qrErr          string
	qrGen          uint64
	qrPolling      bool
	qrStop         chan struct{}
	qrLoopGen      uint64

	listenReport bool
	statusNote   string
	confirm      *confirmRequest
	confirmOpen  bool
}

// NewPage wraps m (expected *music.Module) and returns the persistent Page for
// that module instance, so Module.View can call musicui.NewPage(m).View(c) on
// every frame without losing UI state. See module.go for why package musicui
// does not import package music.
var pageCache sync.Map // uintptr -> *Page

func NewPage(m any) *Page {
	v := reflect.ValueOf(m)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return newPage(m)
	}
	key := v.Pointer()
	if cached, ok := pageCache.Load(key); ok {
		return cached.(*Page)
	}
	p := newPage(m)
	actual, _ := pageCache.LoadOrStore(key, p)
	return actual.(*Page)
}

func newPage(m any) *Page {
	acc := moduleAccess{raw: m}
	listenReport := true
	if st := acc.coreStore(); st != nil {
		if v, ok, _ := st.GetSetting("music_listen_report"); ok {
			listenReport = v != "0"
		}
	}
	return &Page{
		module:        m,
		access:        acc,
		db:            acc.db(),
		results:       make(chan pendingResult, 64),
		covers:        core.NewImageStore(),
		section:       secDiscover,
		returnSection: secDiscover,
		collected:     make(map[string]bool),
		listenReport:  listenReport,
	}
}

// publish queues a state change produced on a worker goroutine. It is applied
// on the UI thread by drain at the beginning of the next View pass.
func (p *Page) publish(svc ui.Services, stale func(*Page) bool, apply func(*Page)) {
	if apply == nil {
		return
	}
	item := pendingResult{stale: stale, apply: apply}
	select {
	case p.results <- item:
	default:
		select {
		case <-p.results:
		default:
		}
		select {
		case p.results <- item:
		default:
		}
	}
	svc.Invalidate()
}

func (p *Page) drain() {
	for {
		select {
		case r := <-p.results:
			if r.stale != nil && r.stale(p) {
				continue
			}
			if r.apply != nil {
				r.apply(p)
			}
		default:
			return
		}
	}
}

func (p *Page) note(text string) { p.statusNote = text }

func (p *Page) identityStatus() string {
	if !p.identityLoaded {
		return "读取身份状态…"
	}
	if p.identity.HasAccount() {
		return "已登录：" + p.identity.AccountLabel()
	}
	if p.identity.GUID == "" {
		return "尚未注册设备；首次搜索或播放时自动引导"
	}
	return "匿名设备就绪 · 请先登录酷狗账号后播放"
}

// View builds one frame of the music module on the UI thread.
func (p *Page) View(c *ui.Context) {
	p.services = c.Services()
	p.drain()
	if p.section != secAccount {
		p.stopQrPolling()
	}
	p.ensureInitialLoads(c.Services())
	t := c.Theme()
	ui.Row(c).Fill().Background(t.Background).Children(func() {
		p.sidebar(c)
		ui.Column(c).Fill().Children(func() {
			p.header(c)
			ui.Scroll(c).Fill().Children(func() {
				if p.statusNote != "" {
					ui.Column(c).FillWidth().Padding(core.Space12, core.Space16, 0, core.Space16).Children(func() {
						core.SnackBar(c, p.statusNote, "知道了", func() {
							p.statusNote = ""
							p.services.Invalidate()
						}).Key("music-status-note")
					})
				}
				ui.Column(c).Key(p.contentKey()).FillWidth().Transition(core.PageTransition()).Children(func() {
					p.content(c)
				})
			})
			p.miniBar(c)
		})
	})
	p.confirmations(c)
	p.queueDrawer(c)
}

// contentKey gives the main content container a stable identity per
// section (and per discover tab), so page transitions can animate swaps.
func (p *Page) contentKey() string {
	if p.section == secDiscover {
		return fmt.Sprintf("music-content-%d-tab-%d", p.section, p.discoverTab)
	}
	return fmt.Sprintf("music-content-%d", p.section)
}

func (p *Page) ensureInitialLoads(svc ui.Services) {
	if !p.identityLoaded {
		p.reloadIdentity()
	}
	if !p.libraryLoaded {
		p.libraryLoaded = true
		p.loadLibrary(svc)
	}
	if !p.playlistsLoaded {
		p.playlistsLoaded = true
		p.loadCachedPlaylists(svc)
	}
	if p.section == secDiscover && !p.discoverLoaded {
		p.loadDiscover(svc)
	}
	if p.section == secLyrics && p.lyricSongKey != "" && len(p.lyricLines) == 0 &&
		p.lyricErr == "" && !p.lyricLoading {
		p.loadLyrics(svc, p.lyricSongKey, p.lyricTitle)
	}
}

func (p *Page) reloadIdentity() {
	if a := p.access.api(); a != nil {
		id, err := a.LoadIdentity()
		if err == nil {
			p.identity = id
		}
	}
	p.identityLoaded = true
}

func (p *Page) sidebar(c *ui.Context) {
	t := c.Theme()
	// Flutter _MusicSidebar: 240 wide (>=720 window), surface background,
	// 1px outlineVariant right border.
	ui.Column(c).Key("music-sidebar").Width(240).FillHeight().
		BorderWidth(0, 1, 0, 0).BorderColor(t.Border).
		Background(t.Background).Children(func() {
		ui.Box(c).Height(12)
		// Account card (Flutter _accountCard / MusicSidebarAccountCard):
		// outer padding LTRB 12/0/12/8, height 56, r14, surfaceContainerLow
		// (secondaryContainer when selected); whole card taps into account.
		ui.Column(c).Padding(0, core.Space12, core.Space8, core.Space12).Children(func() {
			accountBg := t.Surface
			if p.section == secAccount {
				accountBg = secondaryContainer(t)
			}
			card := ui.Row(c).Key("account-card").FillWidth().Height(56).PaddingX(core.Space10).Gap(core.Space10).
				AlignItems(ui.Center).Radius(core.RadiusMD).Transition(core.RowTransition())
			card = card.Background(core.AnimatedColor(card, "account-card-bg", accountBg))
			card.Children(func() {
				p.cover(c, 36, core.RadiusPill, p.identity.AvatarURL, core.IconAccount)
				ui.Column(c).Grow(1).Gap(core.Space2).Children(func() {
					core.TitleSmallText(c, "音乐账号").MaxLines(1)
					core.BodySmallText(c, p.identityStatus()).TextColor(t.TextMuted).MaxLines(1)
				})
			})
			card = card.OnClick(func() { p.selectSection(secAccount) })
			core.ApplyInteraction(card, card.Hovered(), card.Pressed())
		})
		p.navRow(c, "discover", core.IconSparkle, "发现", secDiscover)
		p.navRow(c, "favorites", core.IconHeart, "我喜欢", secFavorites)
		p.navRow(c, "history", core.IconHistory, "播放历史", secHistory)
		ui.Column(c).Padding(core.Space4, core.Space4, 0, core.Space16).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				core.TitleSmallText(c, "云歌单").Grow(1)
				core.TextButton(c, "刷新", func() { p.loadPlaylists(c.Services()) })
				core.TextButton(c, "新建", func() { p.openPlaylistForm(0) })
			})
		})
		if len(p.playlists) == 0 {
			ui.Column(c).Padding(core.Space8, core.Space16, core.Space8, core.Space16).Children(func() {
				core.BodySmallText(c, "登录后点「刷新」同步云歌单，或点「新建」创建。").
					TextColor(t.TextMuted)
			})
		} else {
			ui.Scroll(c).Fill().PaddingTop(core.Space4).PaddingBottom(core.Space12).Children(func() {
				for _, pl := range p.playlists {
					item := pl
					selected := p.section == secPlaylist && p.selectedPlaylist != nil &&
						p.selectedPlaylist.CloudListID == item.CloudListID
					bg := t.Background
					if selected {
						bg = secondaryContainer(t)
					}
					row := ui.Row(c).Key(fmt.Sprintf("sidebar-playlist-%d", item.CloudListID)).
						FillWidth().Height(44).Padding(0, core.Space12).Gap(10).AlignItems(ui.Center).
						Radius(core.RadiusSM).Transition(core.RowTransition())
					row = row.Background(core.AnimatedColor(row, "sidebar-playlist-bg", bg))
					row.Children(func() {
						p.cover(c, 32, core.RadiusSM, item.CoverURL, core.IconPlaylist)
						core.BodyMediumText(c, fmt.Sprintf("%s (%d)", item.Title, item.SongCount)).Grow(1).MaxLines(1)
					})
					row = row.OnClick(func() { p.openPlaylist(item) })
					core.ApplyInteraction(row, row.Hovered(), row.Pressed())
				}
			})
		}
		ui.Spacer(c).FillEqually()
		ui.Divider(c)
		p.navRow(c, "settings", core.IconSettings, "设置", secSettings)
	})
}

func (p *Page) navRow(c *ui.Context, key string, icon *ui.SVG, label string, target section) {
	t := c.Theme()
	selected := p.section == target
	fg := t.TextMuted
	role := core.LabelLarge
	if selected {
		fg = t.Text
		role.Bold = true
	}
	ui.Column(c).PaddingLeft(core.Space12).PaddingRight(core.Space12).Children(func() {
		// Flutter _destinationRow: 52 high pill, 8 left inset, 56x32 icon
		// indicator pill (secondaryContainer when selected), 12 gap, labelLarge.
		row := ui.Row(c).Key("nav-" + key).FillWidth().Height(52).Radius(core.RadiusPill).
			AlignItems(ui.Center).Gap(core.Space12).Background(t.Background)
		row.Children(func() {
			ui.Box(c).Width(8)
			indicator := ui.Row(c).Width(56).Height(32).Radius(core.RadiusPill).Center()
			if selected {
				indicator = indicator.Background(secondaryContainer(t))
			}
			indicator.Children(func() {
				ui.Icon(c, icon).FontSize(core.IconSM).TextColor(fg)
			})
			core.Text(c, label, role).TextColor(fg)
		})
		row = row.OnClick(func() { p.selectSection(target) })
		core.ApplyInteraction(row, row.Hovered(), row.Pressed())
	})
}

func (p *Page) selectSection(s section) {
	p.section = s
	if s != secPlaylist {
		p.selectedPlaylist = nil
	}
	switch s {
	case secFavorites, secHistory, secDiscover, secAccount, secSettings:
		p.returnSection = s
	}
	if s == secDiscover {
		p.discoverLoaded = false
		p.loadDiscover(p.services)
	}
	if s == secFavorites || s == secHistory {
		p.loadLibrary(p.services)
	}
	if s == secAccount {
		p.reloadIdentity()
	}
}

func (p *Page) header(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Padding(core.Space8, core.Space16).Gap(core.Space4).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Background(t.Background).Children(func() {
		core.TitleLargeText(c, p.sectionTitle())
		ui.Spacer(c).FillEqually()
		core.TextButton(c, "去搜索", func() { p.selectSection(secSearch) })
		core.TextButton(c, "播放页", func() { p.section = secPlayer })
		core.TextButton(c, "歌词", func() { p.openLyrics() })
		if p.section != secDiscover {
			core.TextButton(c, "返回发现", func() { p.selectSection(secDiscover) })
		}
		core.TextButton(c, "刷新", func() { p.refreshCurrent(svcOf(c)) })
	})
}

func svcOf(c *ui.Context) ui.Services { return c.Services() }

func (p *Page) sectionTitle() string {
	switch p.section {
	case secDiscover:
		return "发现"
	case secFavorites:
		return "我喜欢"
	case secHistory:
		return "播放历史"
	case secAccount:
		return "账号与登录"
	case secSettings:
		return "设置"
	case secSearch:
		return "歌曲搜索"
	case secPlaylist:
		return "云歌单"
	case secRank:
		return "排行榜"
	case secAlbum:
		return "专辑"
	case secArtist:
		return "歌手"
	case secLyrics:
		return "歌词"
	case secPlayer:
		return "播放页"
	default:
		return "音乐"
	}
}

func (p *Page) refreshCurrent(svc ui.Services) {
	switch p.section {
	case secDiscover:
		p.loadDiscover(svc)
	case secFavorites, secHistory:
		p.loadLibrary(svc)
	case secPlaylist:
		if p.selectedPlaylist != nil {
			p.loadCloudTracks(svc, p.selectedPlaylist.CloudListID)
		} else {
			p.loadPlaylists(svc)
		}
	case secSearch:
		if p.searchKeyword != "" {
			p.startSearch(svc, p.searchKeyword)
		}
	case secLyrics:
		if p.lyricSongKey != "" {
			p.loadLyrics(svc, p.lyricSongKey, p.lyricTitle)
		}
	case secAccount:
		p.reloadIdentity()
	}
}

func (p *Page) content(c *ui.Context) {
	switch p.section {
	case secDiscover:
		p.discoverView(c)
	case secFavorites:
		p.libraryView(c, true)
	case secHistory:
		p.libraryView(c, false)
	case secAccount:
		p.accountView(c)
	case secSettings:
		p.settingsView(c)
	case secSearch:
		p.searchView(c)
	case secPlaylist:
		p.playlistView(c)
	case secRank:
		p.rankView(c)
	case secAlbum:
		p.albumView(c)
	case secArtist:
		p.artistView(c)
	case secLyrics:
		p.lyricsView(c)
	case secPlayer:
		p.playerView(c)
	}
}

func (p *Page) askConfirm(req *confirmRequest) {
	p.confirm = req
	p.confirmOpen = true
}

func (p *Page) confirmations(c *ui.Context) {
	if p.confirm == nil {
		return
	}
	req := p.confirm
	choice := ui.AlertDialogWith(c, &p.confirmOpen, req.title, req.message,
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "确认删除", Destructive: true})
	if !p.confirmOpen {
		p.confirm = nil
		return
	}
	if choice == 1 {
		p.confirm = nil
		p.confirmOpen = false
		switch req.kind {
		case "deletePlaylist":
			p.deletePlaylist(c.Services(), req.cloudListID)
		case "removeTrack":
			p.removeCloudTrack(c.Services(), req.cloudListID, req.fileID)
		}
	}
}

func (p *Page) emptyState(c *ui.Context, title, next string) {
	t := c.Theme()
	ui.Column(c).Key(fmt.Sprintf("empty-%d-%s", p.section, title)).FillWidth().
		Gap(core.Space8).Padding(core.Space24).AlignItems(ui.Center).
		Background(t.Background).Transition(core.PanelTransition()).Children(func() {
		core.TitleSmallText(c, title).TextColor(t.Text)
		core.BodyMediumText(c, next).TextColor(t.TextMuted).TextAlign(ui.Center)
	})
}

func (p *Page) errorState(c *ui.Context, err error, retry func()) {
	t := c.Theme()
	ui.Column(c).Key(fmt.Sprintf("error-%d", p.section)).FillWidth().
		Gap(core.Space12).Padding(core.Space24).AlignItems(ui.Center).
		Background(t.Background).Transition(core.PanelTransition()).Children(func() {
		core.TitleMediumText(c, "加载失败").TextColor(t.Text)
		core.BodyMediumText(c, actionableError(err)).TextColor(t.TextMuted).TextAlign(ui.Center)
		if retry != nil {
			core.OutlinedButton(c, "重试", retry)
		}
		core.OutlinedButton(c, "切换到发现页", func() { p.selectSection(secDiscover) })
	})
}

func actionableError(err error) string {
	if err == nil {
		return "未知错误，请点「重试」。"
	}
	if apiErr, ok := client.AsAPIError(err); ok {
		switch apiErr.Kind {
		case client.KindAuthentication:
			return "请先登录酷狗账号：在左侧账号卡片打开「账号与登录」扫码；匿名设备可搜索但不可播放或管理云歌单。"
		case client.KindHTTP:
			return "网络请求失败：" + apiErr.Message + "。请检查网络后点「重试」。"
		case client.KindInput:
			return apiErr.Message + "。请检查输入后重试。"
		case client.KindBusiness, client.KindDecode:
			return "音乐服务返回异常：" + apiErr.Message + "。稍后点「重试」，或换一首曲目。"
		}
	}
	return err.Error() + "。请点「重试」，失败持续时切换到其他分区。"
}

// songRow renders a track as a Flutter MusicSongCard row: r20 card with a
// subtle 1px outlineVariant/50% hairline + elevation-1 shadow, 14/16 padding,
// 44x44 cover thumb, bodyLarge title, bodyMedium muted artist·album and the
// quality badge, duration on the trailing edge, plus per-row actions.
func (p *Page) songRow(c *ui.Context, key string, index int, song models.Song, extra ...func()) {
	t := c.Theme()
	ref, err := models.MusicRefOf(song)
	id := ""
	if err == nil {
		id = ref.ID
	}
	isCollected := id != "" && p.collected[id]
	c.Key(key)
	row := ui.Column(c).FillWidth().Gap(core.Space6).Padding(core.Space12, core.Space16).MarginBottom(core.Space8).
		Radius(core.RadiusLG).Background(t.Surface).
		BorderWidth(1).BorderColor(ui.RGBA(t.Border.R, t.Border.G, t.Border.B, 0.5)).
		Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.10)).
		Transition(core.RowTransition())
	row.Children(func() {
		ui.Row(c).FillWidth().Gap(core.Space12).AlignItems(ui.Center).Children(func() {
			p.cover(c, 44, core.RadiusSM, song.CoverURL, core.IconMusic)
			ui.Column(c).Grow(1).Gap(core.Space2).Children(func() {
				ui.Row(c).FillWidth().Gap(core.Space8).AlignItems(ui.Center).Children(func() {
					core.BodyLargeText(c, song.Title).MaxLines(1)
					ui.Badge(c, qualityTag(song))
					ui.Spacer(c).FillEqually()
					if song.DurationMs != nil {
						core.BodySmallText(c, formatDuration(time.Duration(*song.DurationMs)*time.Millisecond)).
							TextColor(t.TextMuted)
					}
				})
				sub := song.ArtistText()
				if song.AlbumTitle != "" {
					sub += " · " + song.AlbumTitle
				}
				if sub != "" {
					core.BodyMediumText(c, sub).TextColor(t.TextMuted).MaxLines(1)
				}
			})
		})
		ui.Row(c).FillWidth().Gap(core.Space4).Wrap().AlignItems(ui.Center).Children(func() {
			core.TextButton(c, "播放", func() { p.playSong(svcOf(c), song) })
			if id != "" {
				label := "收藏"
				if isCollected {
					label = "已收藏"
				}
				core.TonalButton(c, label, func() { p.toggleCollect(svcOf(c), song, isCollected) })
			}
			if isNumeric(song.AlbumID) {
				core.TextButton(c, "专辑", func() { p.openAlbum(svcOf(c), song.AlbumID, song.Title) })
			}
			for _, a := range song.Artists {
				if a.ID != nil {
					artistID, artistName := *a.ID, a.Name
					core.TextButton(c, "歌手:"+artistName, func() {
						p.openArtist(svcOf(c), artistID, artistName)
					})
					break
				}
			}
			core.TextButton(c, "歌词", func() { p.openLyricsFor(svcOf(c), song) })
			ui.Spacer(c).FillEqually()
			for _, fn := range extra {
				fn()
			}
		})
	})
	core.ApplyInteraction(row, row.Hovered(), row.Pressed())
}

// qualityTag shows the highest quality available among the song's resources.
// Endpoint packages use both wire codes ("128"/"320"/"flac"/"high"/"super")
// and enum names ("standard"/"higher"/"hiRes"/...), so both are mapped here.
func qualityTag(song models.Song) string {
	best, label := 0, ""
	for _, r := range song.Resources {
		rank, name := qualityRank(r.Quality)
		if rank > best {
			best, label = rank, name
		}
	}
	if label != "" {
		return label
	}
	if song.Privilege != nil && *song.Privilege >= 1 {
		return "HQ"
	}
	return "标准"
}

func qualityRank(q string) (int, string) {
	switch q {
	case "viperAtmos":
		return 120, "蝰蛇全景声"
	case "viperClear":
		return 110, "蝰蛇母带"
	case "viperTape":
		return 100, "蝰蛇磁带"
	case "hiRes", "super":
		return 90, "Hi-Res"
	case "flac":
		return 80, "FLAC"
	case "higher", "320":
		return 60, "HQ 320k"
	case "high":
		return 50, "高品"
	case "standard", "128":
		return 40, "标准 128k"
	}
	return 0, ""
}

func formatDuration(d time.Duration) string {
	if d <= 0 {
		return "00:00"
	}
	total := int(d.Seconds())
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	_, err := strconv.Atoi(strings.TrimSpace(s))
	return err == nil
}

func (p *Page) loadLibrary(svc ui.Services) {
	p.libraryGen++
	gen := p.libraryGen
	go func() {
		favs, hist, err := p.access.libraryRows()
		p.publish(svc, func(cur *Page) bool { return cur.libraryGen != gen }, func(cur *Page) {
			cur.libraryErr = err
			if err == nil {
				cur.favorites = favs
				cur.history = hist
				cur.collected = make(map[string]bool)
				for _, s := range favs {
					if ref, e := models.MusicRefOf(s); e == nil {
						cur.collected[ref.ID] = true
					}
				}
			}
		})
	}()
}

func (p *Page) toggleCollect(svc ui.Services, song models.Song, was bool) {
	store := p.access.store()
	ref, err := models.MusicRefOf(song)
	if err != nil || store == nil {
		p.note("收藏失败：" + errText(err, "曲目信息不完整，无法收藏"))
		svc.Invalidate()
		return
	}
	go func() {
		var opErr error
		if was {
			opErr = store.Uncollect(context.Background(), ref)
		} else {
			opErr = store.Collect(context.Background(), song)
		}
		p.publish(svc, nil, func(cur *Page) {
			if opErr != nil {
				cur.note("收藏操作失败：" + opErr.Error() + "。请检查数据库可写后重试。")
				return
			}
			if was {
				delete(cur.collected, ref.ID)
				cur.favorites = removeSong(cur.favorites, ref.ID)
				cur.note("已取消收藏「" + song.Title + "」")
			} else {
				cur.collected[ref.ID] = true
				cur.favorites = append([]models.Song{song}, removeSong(cur.favorites, ref.ID)...)
				cur.note("已收藏「" + song.Title + "」")
			}
		})
	}()
}

func errText(err error, fallback string) string {
	if err != nil {
		return err.Error()
	}
	return fallback
}

func removeSong(list []models.Song, id string) []models.Song {
	out := make([]models.Song, 0, len(list))
	for _, s := range list {
		if ref, err := models.MusicRefOf(s); err == nil && ref.ID == id {
			continue
		}
		out = append(out, s)
	}
	return out
}
