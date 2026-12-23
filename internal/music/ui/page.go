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
	p.ensureInitialLoads(c.Services())
	t := c.Theme()
	w, _ := c.Size()
	ui.Row(c).Fill().Gap(core.BentoGap).Padding(4).Children(func() {
		p.sidebar(c, w)
		ui.Column(c).Fill().Grow(1).Gap(core.BentoGap).Children(func() {
			p.header(c, w)
			ui.Scroll(c).Fill().Padding(2).Children(func() {
				ui.Column(c).Key(p.contentKey()).FillWidth().Gap(core.BentoGap).
					Transition(core.PageTransition()).Children(func() {
					if p.statusNote != "" {
						note := core.BentoAccentCard(c, "music-status-note", w, 0, t.Accent).
							FillWidth().Padding(10, 14).Transition(core.PanelTransition())
						note.Children(func() {
							ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
								ui.Text(c, p.statusNote).TextColor(t.TextMuted)
								ui.Spacer(c).FillEqually()
								if ui.Button(c, "知道了").Clicked() {
									p.statusNote = ""
								}
							})
						})
					}
					p.content(c)
				})
			})
			p.miniBar(c, w)
		})
	})
	p.confirmations(c)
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

func (p *Page) sidebar(c *ui.Context, w float32) {
	t := c.Theme()
	side := ui.Column(c).Key("music-sidebar").Width(232).FillHeight().Padding(12, 14).Gap(10).
		Radius(core.RadiusLG).Background(t.Surface).BorderWidth(1).BorderColor(t.Border).
		Transition(core.RowTransition())
	side.Children(func() {
		card := core.BentoAccentCard(c, "account-card", w, 0, t.Accent).FillWidth().
			Padding(12, 12).Gap(4)
		card.Children(func() {
			ui.Text(c, "音乐账号").Bold()
			ui.Text(c, p.identityStatus()).FontSize(12).TextColor(t.TextMuted)
			btn := ui.Button(c, "账号与登录").FillWidth()
			btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
			if btn.Clicked() {
				p.selectSection(secAccount)
			}
		})
		ui.Spacer(c).Height(2)
		p.navRow(c, "discover", "发现", secDiscover)
		p.navRow(c, "favorites", "我喜欢", secFavorites)
		p.navRow(c, "history", "播放历史", secHistory)
		ui.Divider(c)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, "云歌单").Bold()
			ui.Spacer(c).FillEqually()
			if ui.Button(c, "刷新").Clicked() {
				p.loadPlaylists(c.Services())
			}
			if ui.Button(c, "新建").Clicked() {
				p.openPlaylistForm(0)
			}
		})
		if len(p.playlists) == 0 {
			ui.Text(c, "登录后点「刷新」同步云歌单，或点「新建」创建。").
				FontSize(12).TextColor(t.TextMuted)
		} else {
			ui.Scroll(c).Fill().Children(func() {
				for _, pl := range p.playlists {
					item := pl
					selected := p.section == secPlaylist && p.selectedPlaylist != nil &&
						p.selectedPlaylist.CloudListID == item.CloudListID
					bg := t.Background
					if selected {
						bg = t.Accent
					}
					btn := ui.Button(c, fmt.Sprintf("%s (%d)", item.Title, item.SongCount)).
						Key(fmt.Sprintf("sidebar-playlist-%d", item.CloudListID)).
						FillWidth().Radius(core.RadiusMD).BorderWidth(1).BorderColor(t.Border).
						Transition(core.RowTransition())
					btn = btn.Background(core.AnimatedColor(btn, "sidebar-playlist-bg", bg))
					btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
					if btn.Clicked() {
						p.openPlaylist(item)
					}
				}
			})
		}
		ui.Spacer(c).FillEqually()
		settingsBg := t.Background
		if p.section == secSettings {
			settingsBg = t.Accent
		}
		settingsBtn := ui.Button(c, "设置").Key("nav-settings").FillWidth()
		settingsBtn = settingsBtn.Background(core.AnimatedColor(settingsBtn, "nav-bg-settings", settingsBg))
		settingsBtn = core.ApplyInteraction(settingsBtn, settingsBtn.Hovered(), settingsBtn.Pressed())
		if settingsBtn.Clicked() {
			p.selectSection(secSettings)
		}
	})
}

func (p *Page) navRow(c *ui.Context, key, label string, target section) {
	bg := c.Theme().Background
	if p.section == target {
		bg = c.Theme().Accent
	}
	btn := ui.Button(c, label).Key("nav-" + key).FillWidth()
	btn = btn.Background(core.AnimatedColor(btn, "nav-bg-"+key, bg))
	btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
	if btn.Clicked() {
		p.selectSection(target)
	}
}

func (p *Page) selectSection(s section) {
	p.section = s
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

func (p *Page) header(c *ui.Context, w float32) {
	bar := core.BentoCard(c, "music-header", w, 0).FillWidth().Padding(10, 14)
	bar.Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Text(c, p.sectionTitle()).FontSize(17).Bold()
			ui.Spacer(c).FillEqually()
			if ui.Button(c, "去搜索").Clicked() {
				p.selectSection(secSearch)
			}
			if ui.Button(c, "播放页").Clicked() {
				p.section = secPlayer
			}
			if ui.Button(c, "歌词").Clicked() {
				p.openLyrics()
			}
			if p.section != secDiscover {
				if ui.Button(c, "返回发现").Clicked() {
					p.selectSection(secDiscover)
				}
			}
			if ui.Button(c, "刷新").Clicked() {
				p.refreshCurrent(svcOf(c))
			}
		})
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

func (p *Page) emptyState(c *ui.Context, w float32, span int, title, next string, extra ...func()) {
	card := core.BentoCard(c, fmt.Sprintf("empty-%d-%s", p.section, title), w, span)
	card.Children(func() {
		ui.Text(c, title).FontSize(17).Bold()
		ui.Text(c, next).TextColor(c.Theme().TextMuted)
		if len(extra) > 0 {
			ui.Row(c).Gap(8).Wrap().Children(func() {
				for _, fn := range extra {
					fn()
				}
			})
		}
	})
}

func (p *Page) loadingState(c *ui.Context, w float32, span int, key, animKey, text string) {
	card := core.BentoCard(c, key, w, span)
	card.Children(func() {
		core.PulseOpacity(ui.Text(c, text).TextColor(c.Theme().TextMuted), animKey, 0.45, 1)
	})
}

func (p *Page) errorState(c *ui.Context, w float32, span int, err error, retry func()) {
	card := core.BentoAccentCard(c, fmt.Sprintf("error-%d", p.section), w, span, c.Theme().Danger)
	card.Children(func() {
		ui.Text(c, "加载失败").FontSize(17).Bold()
		ui.Text(c, actionableError(err))
		ui.Row(c).Gap(8).Wrap().Children(func() {
			if retry != nil {
				btn := ui.Button(c, "重试")
				btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
				if btn.Clicked() {
					retry()
				}
			}
			btn := ui.Button(c, "切换到发现页")
			btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
			if btn.Clicked() {
				p.selectSection(secDiscover)
			}
		})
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

// songRow renders a track as a bento card tile with quality badge and
// per-card actions. span is given on the desktop 12-column scale.
func (p *Page) songRow(c *ui.Context, w float32, span int, key string, song models.Song, extra ...func()) {
	ref, err := models.MusicRefOf(song)
	id := ""
	if err == nil {
		id = ref.ID
	}
	isCollected := id != "" && p.collected[id]
	card := core.BentoCard(c, key, w, span).Padding(12, 14).Gap(6)
	card.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
			ui.Text(c, song.Title).Bold()
			ui.Badge(c, qualityTag(song))
			ui.Spacer(c).FillEqually()
			if song.DurationMs != nil {
				ui.Text(c, formatDuration(time.Duration(*song.DurationMs)*time.Millisecond)).
					TextColor(c.Theme().TextMuted)
			}
		})
		sub := song.ArtistText()
		if song.AlbumTitle != "" {
			sub += " · " + song.AlbumTitle
		}
		if sub != "" {
			ui.Text(c, sub).FontSize(12).TextColor(c.Theme().TextMuted)
		}
		ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
			if ui.Button(c, "播放").Clicked() {
				p.playSong(svcOf(c), song)
			}
			if id != "" {
				label := "收藏"
				if isCollected {
					label = "已收藏"
				}
				if ui.Button(c, label).Clicked() {
					p.toggleCollect(svcOf(c), song, isCollected)
				}
			}
			if isNumeric(song.AlbumID) {
				if ui.Button(c, "专辑").Clicked() {
					p.openAlbum(svcOf(c), song.AlbumID, song.Title)
				}
			}
			for _, a := range song.Artists {
				if a.ID != nil {
					artistID, artistName := *a.ID, a.Name
					if ui.Button(c, "歌手:"+artistName).Clicked() {
						p.openArtist(svcOf(c), artistID, artistName)
					}
					break
				}
			}
			if ui.Button(c, "歌词").Clicked() {
				p.openLyricsFor(svcOf(c), song)
			}
			ui.Spacer(c).FillEqually()
			for _, fn := range extra {
				fn()
			}
		})
	})
	core.ApplyInteraction(card, card.Hovered(), card.Pressed())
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
