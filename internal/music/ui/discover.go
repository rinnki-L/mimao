package musicui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/music/api"
	"github.com/rinnki-L/mimao/internal/music/models"
)

func (p *Page) searchView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Children(func() {
		// Flutter MusicDiscoverySearchPage: SearchBar with r28, 16/12/16/8
		// outer padding and a trailing search action.
		ui.Column(c).FillWidth().Padding(core.Space12, core.Space16, core.Space8, core.Space16).Children(func() {
			ui.Row(c).FillWidth().Gap(core.Space8).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).Children(func() {
					field := core.SearchBar(c, &p.searchInput, "搜索歌曲 / 歌手 / 专辑").
						Label("搜索输入框")
					if field.Submitted() {
						p.startSearch(p.services, p.searchInput)
					}
				})
				core.TextButton(c, "搜索", func() { p.startSearch(p.services, p.searchInput) })
			})
		})
		ui.Column(c).FillWidth().Padding(core.Space4, core.Space16, core.Space24, core.Space16).Gap(core.Space4).Children(func() {
			if p.searchKeyword == "" {
				p.emptyState(c, "还没有搜索关键词",
					"在上方输入歌名、歌手或专辑后按回车或点「搜索」；匿名设备也能搜索。")
				return
			}
			core.BodySmallText(c, "关键词："+p.searchKeyword).TextColor(t.TextMuted)
			if p.searchErr != nil {
				p.errorState(c, p.searchErr, func() { p.startSearch(p.services, p.searchKeyword) })
				return
			}
			if p.searchLoading {
				ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(core.Space24).Children(func() {
					core.PulseOpacity(core.BodyMediumText(c, "正在搜索…").TextColor(t.TextMuted),
						"search-loading", 0.45, 1)
				})
				return
			}
			if len(p.searchResults) == 0 {
				p.emptyState(c, "没有找到与「"+p.searchKeyword+"」匹配的曲目",
					"换一个更短的关键词，或检查歌手名拼写后再搜索。")
				return
			}
			core.BodySmallText(c, fmt.Sprintf("共 %d 首", len(p.searchResults))).TextColor(t.TextMuted)
			for i, song := range p.searchResults {
				s := song
				p.songRow(c, fmt.Sprintf("search-%s-%d", p.searchKeyword, i), i, s)
			}
		})
	})
}

func (p *Page) startSearch(svc ui.Services, keyword string) {
	p.section = secSearch
	p.searchKeyword = keyword
	p.searchResults = nil
	p.searchErr = nil
	p.searchGen++
	gen := p.searchGen
	if keyword == "" {
		p.searchLoading = false
		return
	}
	p.searchLoading = true
	go func() {
		a := p.access.api()
		if a == nil {
			p.publish(svc, func(cur *Page) bool { return cur.searchGen != gen }, func(cur *Page) {
				cur.searchLoading = false
				cur.searchErr = fmt.Errorf("音乐 API 尚未初始化")
			})
			return
		}
		res, err := a.SearchSongs(context.Background(), api.DefaultSearchQuery(keyword))
		if store := p.access.store(); store != nil {
			_ = store.RecordSearchTerm(context.Background(), keyword)
		}
		p.publish(svc, func(cur *Page) bool { return cur.searchGen != gen }, func(cur *Page) {
			cur.searchLoading = false
			cur.searchErr = err
			if err == nil {
				cur.searchResults = res.Items
			}
		})
	}()
}

func (p *Page) discoverView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(core.Space8, core.Space16, core.Space8, core.Space16).Children(func() {
			ui.Segmented(c, &p.discoverTab, "推荐", "榜单", "每日推荐")
		})
		ui.Column(c).FillWidth().Padding(core.Space4, core.Space16, core.Space24, core.Space16).Gap(core.Space12).Children(func() {
			if p.discoverErr != nil {
				p.errorState(c, p.discoverErr, func() { p.selectSection(secDiscover) })
				return
			}
			if p.discoverLoading {
				ui.Column(c).FillWidth().Gap(core.Space8).Children(func() {
					core.PulseOpacity(core.BodyMediumText(c, "正在加载发现内容…").TextColor(t.TextMuted),
						"discover-loading", 0.45, 1)
					// Flutter _ListPlaceholder: 3 skeleton blocks, 72 high,
					// r10, 8 gap, surfaceContainerHighest.
					for i := 0; i < 3; i++ {
						ui.Row(c).FillWidth().Height(72).Radius(core.RadiusSM).
							Background(t.SurfacePressed).MarginBottom(core.Space2)
					}
				})
				return
			}
			switch p.discoverTab {
			case 0:
				ui.Column(c).FillWidth().Gap(core.Space8).Children(func() {
					core.TitleMediumText(c, "推荐")
					if len(p.discoverSongs) == 0 {
						p.emptyState(c, "推荐列表为空",
							"点「刷新」重新请求发现推荐；若网络不可用，也可以在上方搜索框直接找歌。")
						return
					}
					for i, song := range p.discoverSongs {
						p.songRow(c, fmt.Sprintf("discover-%d", i), i, song)
					}
				})
			case 1:
				ui.Column(c).FillWidth().Gap(core.Space8).Children(func() {
					core.TitleMediumText(c, "榜单")
					if len(p.discoverRanks) == 0 {
						p.emptyState(c, "榜单列表为空",
							"点「刷新」重新加载榜单；或切换到「推荐」查看歌曲。")
						return
					}
					for i, rank := range p.discoverRanks {
						r := rank
						// Flutter _RankCard: r20 card, 12 padding, 64 cover,
						// 12 gap, titleSmall + bodySmall frequency/description.
						row := ui.Column(c).Key(fmt.Sprintf("rank-%s-%d", r.ID, i)).
							FillWidth().Gap(core.Space4).Padding(core.Space12).MarginBottom(core.Space8).
							Radius(core.RadiusLG).Background(t.Surface).
							BorderWidth(1).BorderColor(ui.RGBA(t.Border.R, t.Border.G, t.Border.B, 0.5)).
							Transition(core.RowTransition())
						row.Children(func() {
							ui.Row(c).FillWidth().Gap(core.Space12).AlignItems(ui.Center).Children(func() {
								p.cover(c, 64, core.RadiusMD, r.CoverURL, core.IconSparkle)
								ui.Column(c).Grow(1).Gap(core.Space2).Children(func() {
									core.TitleSmallText(c, r.Title).MaxLines(1)
									sub := r.Subtitle
									if r.TopSongName != "" {
										if sub != "" {
											sub += " · "
										}
										sub += r.TopSongName
									}
									if sub != "" {
										core.BodySmallText(c, sub).TextColor(t.TextMuted).MaxLines(2)
									}
								})
								core.TextButton(c, "查看榜单", func() { p.openRank(p.services, r) })
							})
						})
						core.ApplyInteraction(row, row.Hovered(), row.Pressed())
					}
				})
			default:
				ui.Column(c).FillWidth().Gap(core.Space8).Children(func() {
					core.TitleMediumText(c, "每日推荐")
					if len(p.discoverSongs) == 0 {
						p.emptyState(c, "每日推荐为空",
							"点「刷新」重新加载每日推荐；或切到「推荐」/「榜单」浏览。")
						return
					}
					for i, song := range p.discoverSongs {
						p.songRow(c, fmt.Sprintf("daily-%d", i), i, song)
					}
				})
			}
		})
	})
}

func (p *Page) loadDiscover(svc ui.Services) {
	p.discoverGen++
	gen := p.discoverGen
	p.discoverLoaded = true
	p.discoverErr = nil
	p.discoverLoading = true
	p.discoverSongs = nil
	p.discoverRanks = nil
	tab := p.discoverTab
	go func() {
		a := p.access.api()
		if a == nil {
			p.publish(svc, func(cur *Page) bool { return cur.discoverGen != gen }, func(cur *Page) {
				cur.discoverLoading = false
				cur.discoverErr = fmt.Errorf("音乐 API 尚未初始化")
			})
			return
		}
		var songs []models.Song
		var ranks []models.Rank
		var err error
		ctx := context.Background()
		switch tab {
		case 0:
			var rec models.DiscoverRecommendations
			rec, err = api.FetchHomeDiscover(ctx, a.Session, api.HomeDiscoverQuery{PageSize: 20})
			for _, item := range rec.Items {
				if item.Song != nil {
					songs = append(songs, *item.Song)
				}
			}
		case 1:
			ranks, err = api.FetchRankList(ctx, a.Session)
		default:
			var daily models.DailyRecommendations
			daily, err = api.FetchEverydayRecommend(ctx, a.Session)
			songs = daily.Songs
			if err == nil && len(songs) == 0 {
				var top models.RankNewSongs
				top, err = api.FetchTopSongs(ctx, a.Session)
				songs = top.Songs
			}
		}
		p.publish(svc, func(cur *Page) bool { return cur.discoverGen != gen }, func(cur *Page) {
			cur.discoverLoading = false
			cur.discoverErr = err
			cur.discoverSongs = songs
			cur.discoverRanks = ranks
		})
	}()
}

func (p *Page) openRank(svc ui.Services, rank models.Rank) {
	p.section = secRank
	p.activeRank = &rank
	p.rankSongs = nil
	p.discoverErr = nil
	id, err := strconv.Atoi(rank.ID)
	if err != nil || id <= 0 {
		p.discoverErr = fmt.Errorf("榜单标识 %q 无效，请返回刷新榜单", rank.ID)
		return
	}
	p.discoverGen++
	gen := p.discoverGen
	p.discoverLoading = true
	go func() {
		a := p.access.api()
		var res models.RankSongs
		var loadErr error
		if a == nil {
			loadErr = fmt.Errorf("音乐 API 尚未初始化")
		} else {
			res, loadErr = api.FetchRankAudio(context.Background(), a.Session, api.RankAudioQuery{RankID: id})
		}
		p.publish(svc, func(cur *Page) bool { return cur.discoverGen != gen }, func(cur *Page) {
			cur.discoverLoading = false
			cur.discoverErr = loadErr
			cur.rankSongs = res.Songs
		})
	}()
}

func (p *Page) rankView(c *ui.Context) {
	t := c.Theme()
	title := "排行榜"
	if p.activeRank != nil {
		title = p.activeRank.Title
	}
	ui.Column(c).FillWidth().Children(func() {
		// Flutter _RankHeader: padding 16/12/16/4, titleLarge title from
		// AppBar, facts bodySmall primary, description bodySmall muted.
		ui.Column(c).FillWidth().Padding(core.Space12, core.Space16, core.Space4, core.Space16).Gap(core.Space4).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				core.TitleLargeText(c, title).Grow(1)
				core.TextButton(c, "返回榜单列表", func() {
					p.discoverTab = 1
					p.selectSection(secDiscover)
				})
			})
			if p.activeRank != nil {
				facts := strings.TrimSpace(p.activeRank.Subtitle + " " + p.activeRank.TopSongName)
				if facts != "" {
					core.BodySmallText(c, facts).TextColor(t.Accent).MaxLines(3)
				}
			}
		})
		ui.Column(c).FillWidth().Padding(core.Space4, core.Space8, core.Space24, core.Space8).Children(func() {
			if p.discoverErr != nil {
				p.errorState(c, p.discoverErr, func() {
					if p.activeRank != nil {
						p.openRank(p.services, *p.activeRank)
					}
				})
				return
			}
			if p.discoverLoading {
				ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(core.Space24).Children(func() {
					core.PulseOpacity(core.BodyMediumText(c, "正在加载榜单曲目…").TextColor(t.TextMuted),
						"rank-loading", 0.45, 1)
				})
				return
			}
			if len(p.rankSongs) == 0 {
				p.emptyState(c, "榜单曲目为空", "点「返回榜单列表」换一个榜单，或点「重试」。")
				return
			}
			for i, row := range p.rankSongs {
				p.songRow(c, fmt.Sprintf("rank-song-%d", i), i, row.Song)
			}
		})
	})
}

func (p *Page) openAlbum(svc ui.Services, albumIDStr, fallbackTitle string) {
	id, err := strconv.Atoi(strings.TrimSpace(albumIDStr))
	if err != nil || id <= 0 {
		p.note("专辑标识无效：" + albumIDStr)
		p.section = p.returnSection
		svc.Invalidate()
		return
	}
	p.section = secAlbum
	p.album = nil
	p.albumTracks = nil
	p.catalogErr = nil
	p.catalogGen++
	gen := p.catalogGen
	p.catalogLoading = true
	go func() {
		a := p.access.api()
		var detail *models.AlbumDetail
		var tracks models.AlbumTracks
		var loadErr error
		ctx := context.Background()
		if a == nil {
			loadErr = fmt.Errorf("音乐 API 尚未初始化")
		} else {
			detail, loadErr = api.FetchAlbumDetail(ctx, a.Session, id)
			if loadErr == nil {
				tracks, loadErr = api.FetchAlbumSongs(ctx, a.Session, api.AlbumSongsQuery{ID: id})
			}
		}
		p.publish(svc, func(cur *Page) bool { return cur.catalogGen != gen }, func(cur *Page) {
			cur.catalogLoading = false
			cur.catalogErr = loadErr
			cur.album = detail
			cur.albumTracks = tracks.Page.Items
			if cur.album == nil {
				cur.album = &models.AlbumDetail{ID: &id, Title: fallbackTitle}
			}
		})
	}()
}

func (p *Page) albumView(c *ui.Context) {
	t := c.Theme()
	title := "专辑"
	if p.album != nil {
		title = p.album.Title
	}
	ui.Column(c).FillWidth().Children(func() {
		// Flutter narrow layout: padding 16/12/16/24, 112 cover r20 + 16
		// gap, titleLarge title, artist chips, meta rows, desc, tracks.
		ui.Column(c).FillWidth().Padding(core.Space12, core.Space16, core.Space24, core.Space16).Gap(core.Space12).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				core.TitleLargeText(c, title).Grow(1)
				core.TextButton(c, "返回", func() { p.section = p.returnSection })
			})
			if p.album != nil {
				ui.Row(c).FillWidth().Gap(core.Space16).AlignItems(ui.Center).Children(func() {
					p.cover(c, 112, core.RadiusLG, p.album.CoverURL, core.IconMusic)
					ui.Column(c).Grow(1).Gap(core.Space4).Children(func() {
						if len(p.album.Artists) > 0 {
							core.BodySmallText(c, artistNames(p.album.Artists)).TextColor(t.TextMuted).MaxLines(1)
						}
						if p.album.PublishedAt != "" {
							core.BodySmallText(c, "发行："+p.album.PublishedAt).TextColor(t.TextMuted)
						}
					})
				})
			}
			if p.catalogErr != nil {
				p.errorState(c, p.catalogErr, func() {
					if p.album != nil && p.album.ID != nil {
						p.openAlbum(p.services, strconv.Itoa(*p.album.ID), p.album.Title)
					}
				})
				return
			}
			core.TitleMediumText(c, fmt.Sprintf("曲目（%d）", len(p.albumTracks)))
			if p.catalogLoading {
				ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(core.Space24).Children(func() {
					core.PulseOpacity(core.BodyMediumText(c, "正在加载专辑…").TextColor(t.TextMuted),
						"album-loading", 0.45, 1)
				})
				return
			}
			if len(p.albumTracks) == 0 {
				p.emptyState(c, "专辑曲目为空", "点「返回」换一张专辑，或点「重试」重新加载。")
				return
			}
			for i, track := range p.albumTracks {
				p.songRow(c, fmt.Sprintf("album-track-%d", i), i, track.Song)
			}
		})
	})
}

func (p *Page) openArtist(svc ui.Services, id int, name string) {
	p.section = secArtist
	p.artist = nil
	p.artistSongs = nil
	p.catalogErr = nil
	p.catalogGen++
	gen := p.catalogGen
	p.catalogLoading = true
	go func() {
		a := p.access.api()
		var detail *models.ArtistDetail
		var songs models.Page[models.ArtistSong]
		var loadErr error
		ctx := context.Background()
		if a == nil {
			loadErr = fmt.Errorf("音乐 API 尚未初始化")
		} else {
			detail, loadErr = api.FetchArtistDetail(ctx, a.Session, id)
			if loadErr == nil {
				songs, loadErr = api.FetchArtistAudiosNew(ctx, a.Session, api.ArtistAudiosQuery{ID: id})
			}
		}
		p.publish(svc, func(cur *Page) bool { return cur.catalogGen != gen }, func(cur *Page) {
			cur.catalogLoading = false
			cur.catalogErr = loadErr
			cur.artist = detail
			cur.artistSongs = songs.Items
			if cur.artist == nil {
				cur.artist = &models.ArtistDetail{ID: &id, Name: name}
			}
		})
	}()
}

func (p *Page) artistView(c *ui.Context) {
	t := c.Theme()
	name := "歌手"
	if p.artist != nil {
		name = p.artist.Name
	}
	ui.Column(c).FillWidth().Children(func() {
		// Flutter narrow layout: padding 16/12/16/24, 96 round avatar + 16
		// gap, titleLarge name, description bodyMedium muted, songs section.
		ui.Column(c).FillWidth().Padding(core.Space12, core.Space16, core.Space24, core.Space16).Gap(core.Space12).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				core.TitleLargeText(c, name).Grow(1)
				core.TextButton(c, "返回", func() { p.section = p.returnSection })
			})
			if p.artist != nil {
				ui.Row(c).FillWidth().Gap(core.Space16).AlignItems(ui.Center).Children(func() {
					p.cover(c, 96, core.RadiusPill, p.artist.AvatarURL, core.IconAccount)
					ui.Column(c).Grow(1).Children(func() {
						core.TitleMediumText(c, p.artist.Name)
					})
				})
				if p.artist.Description != "" {
					core.BodyMediumText(c, p.artist.Description).TextColor(t.TextMuted).MaxLines(4)
				}
			}
			if p.catalogErr != nil {
				p.errorState(c, p.catalogErr, func() {
					if p.artist != nil && p.artist.ID != nil {
						p.openArtist(p.services, *p.artist.ID, p.artist.Name)
					}
				})
				return
			}
			core.TitleMediumText(c, "歌曲")
			if p.catalogLoading {
				ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(core.Space24).Children(func() {
					core.PulseOpacity(core.BodyMediumText(c, "正在加载歌手…").TextColor(t.TextMuted),
						"artist-loading", 0.45, 1)
				})
				return
			}
			if len(p.artistSongs) == 0 {
				p.emptyState(c, "歌手曲目为空", "点「返回」换一位歌手，或点「重试」重新加载。")
				return
			}
			for i, row := range p.artistSongs {
				p.songRow(c, fmt.Sprintf("artist-song-%d", i), i, row.Song)
			}
		})
	})
}

func (p *Page) libraryView(c *ui.Context, favorites bool) {
	t := c.Theme()
	songs := p.history
	emptyTitle := "播放历史还是空的"
	emptyNext := "播放过曲目后会自动记录在这里；也可以先搜索并收藏喜欢的歌曲。"
	if favorites {
		songs = p.favorites
		emptyTitle = "「我喜欢」还是空的"
		emptyNext = "在搜索结果、榜单或专辑里点「收藏」，曲目会出现在这里并同步到统一书架。"
	}
	ui.Column(c).FillWidth().Children(func() {
		// Flutter library header: padding 16/12/8/4, titleMedium title.
		ui.Column(c).FillWidth().Padding(core.Space12, core.Space16, core.Space4, core.Space8).Children(func() {
			core.TitleMediumText(c, fmt.Sprintf("%s（%d 首）", p.sectionTitle(), len(songs))).TextColor(t.Text)
		})
		ui.Column(c).FillWidth().Padding(core.Space4, core.Space16, core.Space24, core.Space16).Children(func() {
			if p.libraryErr != nil {
				p.errorState(c, p.libraryErr, func() { p.loadLibrary(p.services) })
				return
			}
			if len(songs) == 0 {
				ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
					p.emptyState(c, emptyTitle, emptyNext)
					core.TonalButton(c, "去搜索", func() { p.selectSection(secSearch) })
				})
				return
			}
			for i, song := range songs {
				prefix := "history"
				if favorites {
					prefix = "fav"
				}
				p.songRow(c, fmt.Sprintf("%s-%d", prefix, i), i, song)
			}
		})
	})
}

func artistNames(refs []models.ArtistRef) string {
	out := ""
	for i, r := range refs {
		if i > 0 {
			out += " / "
		}
		out += r.Name
	}
	return out
}
