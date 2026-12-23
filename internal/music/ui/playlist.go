package musicui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/music/api"
	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

type cloudTrack struct {
	Song   models.Song
	FileID int
}

func (p *Page) loadCachedPlaylists(svc ui.Services) {
	go func() {
		list, err := p.access.cachedPlaylists()
		p.publish(svc, nil, func(cur *Page) {
			if err == nil && len(cur.playlists) == 0 {
				cur.playlists = list
			}
		})
	}()
	if p.identity.HasAccount() {
		p.loadPlaylists(svc)
	}
}

func (p *Page) loadPlaylists(svc ui.Services) {
	p.playlistGen++
	gen := p.playlistGen
	p.playlistErr = nil
	p.playlistLoading = true
	go func() {
		a := p.access.api()
		if a == nil {
			p.publish(svc, func(cur *Page) bool { return cur.playlistGen != gen }, func(cur *Page) {
				cur.playlistLoading = false
				cur.playlistErr = fmt.Errorf("音乐 API 尚未初始化")
			})
			return
		}
		ctx := context.Background()
		res, err := api.FetchUserPlaylist(ctx, a.Session, api.UserPlaylistQuery{Page: 1, PageSize: 100})
		if err == nil {
			if store := p.access.store(); store != nil {
				for _, pl := range res.Page.Items {
					_ = store.CachePlaylist(ctx, pl)
				}
			}
		}
		var out []cachedPlaylist
		for _, pl := range res.Page.Items {
			count := 0
			if pl.SongCount != nil {
				count = *pl.SongCount
			}
			out = append(out, cachedPlaylist{
				CloudListID: derefInt(pl.CloudListID),
				GlobalID:    pl.GlobalID,
				Title:       pl.Title,
				CoverURL:    pl.CoverURL,
				SongCount:   count,
			})
		}
		p.publish(svc, func(cur *Page) bool { return cur.playlistGen != gen }, func(cur *Page) {
			cur.playlistLoading = false
			cur.playlistErr = err
			if err == nil {
				cur.playlists = out
			}
		})
	}()
}

func (p *Page) openPlaylist(pl cachedPlaylist) {
	item := pl
	p.selectedPlaylist = &item
	p.section = secPlaylist
	p.cloudTracks = nil
	p.playlistErr = nil
	p.showAddSongs = false
	p.loadCloudTracks(p.services, item.CloudListID)
}

func (p *Page) loadCloudTracks(svc ui.Services, cloudListID int) {
	p.playlistGen++
	gen := p.playlistGen
	p.playlistLoading = true
	p.playlistErr = nil
	go func() {
		a := p.access.api()
		if a == nil {
			p.publish(svc, func(cur *Page) bool { return cur.playlistGen != gen }, func(cur *Page) {
				cur.playlistLoading = false
				cur.playlistErr = fmt.Errorf("音乐 API 尚未初始化")
			})
			return
		}
		tracks, err := fetchCloudPlaylistTracks(context.Background(), a.Session, cloudListID)
		p.publish(svc, func(cur *Page) bool { return cur.playlistGen != gen }, func(cur *Page) {
			cur.playlistLoading = false
			cur.playlistErr = err
			if err == nil {
				cur.cloudTracks = tracks
			}
		})
	}()
}

// fetchCloudPlaylistTracks reads /v4/get_list_all_file_v3 through the Kugou
// transport. Unlike api.FetchPlaylistTrackAll (public playlists), this endpoint
// returns the cloud fileid required by api.FetchPlaylistTracksDel.
func fetchCloudPlaylistTracks(ctx context.Context, s *api.Session, cloudListID int) ([]cloudTrack, error) {
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return nil, err
	}
	if err := api.RequireAccount(id); err != nil {
		return nil, err
	}
	body, err := api.EncodeJSONBody(map[string]any{
		"listid":      cloudListID,
		"userid":      id.UserID,
		"type":        0,
		"page":        1,
		"pagesize":    100,
		"area_code":   1,
		"allplatform": 1,
		"show_cover":  1,
		"token":       id.Token,
	})
	if err != nil {
		return nil, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/v4/get_list_all_file_v3",
		Router: "cloudlist.service.kugou.com",
		Method: "POST",
		Body:   body,
	}, false, false)
	if err != nil {
		return nil, err
	}
	env, err := api.DecodeEnvelope(resp.Bytes)
	if err != nil {
		return nil, err
	}
	if env.Status != 1 && env.ErrorCode == 20017 {
		return nil, client.NewAPIErrorWithCode(client.KindAuthentication, "账号认证无效，请重新登录", 20017)
	}
	if err := api.EnsureBusinessSuccess(env.Status, env.ErrorCode, "云歌单"); err != nil {
		return nil, err
	}
	root, err := api.RequiredWireMap(env.Data, "云歌单响应 data")
	if err != nil {
		return nil, err
	}
	items, err := api.WireList(root["info"], "info")
	if err != nil {
		return nil, nil
	}
	var out []cloudTrack
	for _, raw := range items {
		wire := api.WireMap(raw)
		if wire == nil {
			continue
		}
		artists := make([]models.ArtistRef, 0)
		if singers, err := api.WireList(wire["singerinfo"], "singerinfo"); err == nil {
			for _, a := range singers {
				if m := api.WireMap(a); m != nil {
					artists = append(artists, models.ArtistRef{ID: api.OptionalInt(m["id"]), Name: api.WireText(m["name"])})
				}
			}
		}
		album := api.WireMap(wire["albuminfo"])
		albumTitle := ""
		if album != nil {
			albumTitle = api.WireText(album["name"])
		}
		out = append(out, cloudTrack{
			Song: models.Song{
				ID:         api.WireText(wire["mixsongid"]),
				Hash:       api.WireText(wire["hash"]),
				Title:      api.WireText(wire["name"]),
				Artists:    artists,
				AlbumID:    api.WireText(wire["album_id"]),
				AlbumTitle: albumTitle,
				DurationMs: api.OptionalInt(wire["timelen"]),
			},
			FileID: derefInt(api.OptionalInt(wire["fileid"])),
		})
	}
	return out, nil
}

func (p *Page) openPlaylistForm(cloudID int) {
	p.showPlaylistForm = true
	p.formCloudID = cloudID
	p.formErr = ""
	if cloudID == 0 {
		p.formTitle = ""
	} else {
		p.formTitle = ""
		for _, pl := range p.playlists {
			if pl.CloudListID == cloudID {
				p.formTitle = pl.Title
			}
		}
	}
}

func (p *Page) playlistForm(c *ui.Context) {
	if !p.showPlaylistForm {
		return
	}
	t := c.Theme()
	label := "新建云歌单"
	if p.formCloudID != 0 {
		label = "修改歌单名称"
	}
	ui.Column(c).Key("playlist-form").FillWidth().Gap(core.Space8).Padding(14, 16).
		MarginBottom(core.Space12).Radius(core.RadiusLG).Background(t.Surface).
		BorderWidth(1).BorderColor(ui.RGBA(t.Border.R, t.Border.G, t.Border.B, 0.5)).
		Transition(core.PanelTransition()).Children(func() {
		core.TitleMediumText(c, label).TextColor(t.Text)
		ui.Column(c).FillWidth().Children(func() {
			field := core.FilledField(c, &p.formTitle).Placeholder("歌单名称")
			if field.Submitted() {
				p.submitPlaylistForm(p.services)
			}
		})
		if p.formErr != "" {
			core.BodySmallText(c, p.formErr).TextColor(t.Danger)
		}
		ui.Row(c).Gap(core.Space8).Children(func() {
			core.FilledButton(c, "保存", func() { p.submitPlaylistForm(p.services) })
			core.TextButton(c, "取消", func() {
				p.showPlaylistForm = false
				p.formErr = ""
			})
		})
	})
}

func (p *Page) submitPlaylistForm(svc ui.Services) {
	title := strings.TrimSpace(p.formTitle)
	if title == "" {
		p.formErr = "请输入歌单名称。"
		svc.Invalidate()
		return
	}
	a := p.access.api()
	if a == nil {
		p.formErr = "音乐 API 尚未初始化。"
		svc.Invalidate()
		return
	}
	cloudID := p.formCloudID
	isEdit := cloudID != 0
	go func() {
		ctx := context.Background()
		var err error
		if isEdit {
			_, err = api.FetchPlaylistUpdate(ctx, a.Session, models.PlaylistUpdateQuery{
				CloudListID:   cloudID,
				Kind:          models.PlaylistKindOwned,
				TotalRevision: 0,
				SortIndex:     0,
				Title:         &title,
			}, "")
		} else {
			_, err = api.FetchPlaylistAdd(ctx, a.Session, models.PlaylistAddQuery{Title: title})
		}
		p.publish(svc, nil, func(cur *Page) {
			if err != nil {
				cur.formErr = actionableError(err)
				return
			}
			cur.showPlaylistForm = false
			cur.formErr = ""
			cur.note("歌单「" + title + "」已保存")
			cur.loadPlaylists(svc)
		})
	}()
}

func (p *Page) playlistView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Padding(core.Space12, core.Space16, core.Space24, core.Space16).Gap(core.Space12).Children(func() {
		p.playlistForm(c)
		if p.playlistWriteErr != "" {
			core.SnackBar(c, p.playlistWriteErr+"。请确认已登录酷狗账号后重试。", "知道了", func() {
				p.playlistWriteErr = ""
				p.services.Invalidate()
			}).Key("playlist-write-err")
		}
		if p.selectedPlaylist == nil {
			ui.Column(c).Key("playlist-list").FillWidth().Gap(core.Space12).
				Transition(core.PanelTransition()).Children(func() {
				p.playlistListView(c)
			})
			return
		}
		pl := p.selectedPlaylist
		ui.Column(c).Key(fmt.Sprintf("playlist-detail-%d", pl.CloudListID)).FillWidth().
			Gap(core.Space12).Transition(core.DrawerTransition()).Children(func() {
			// Flutter _buildHeader: 96 cover r10 + 16 gap, titleLarge title,
			// bodySmall muted count, 8 gap, divider, 4 gap.
			ui.Row(c).FillWidth().Gap(core.Space16).AlignItems(ui.Center).Children(func() {
				p.cover(c, 96, core.RadiusSM, pl.CoverURL, core.IconPlaylist)
				ui.Column(c).Grow(1).Gap(core.Space4).Children(func() {
					core.TitleLargeText(c, fmt.Sprintf("%s（%d 首）", pl.Title, pl.SongCount)).MaxLines(2)
				})
			})
			ui.Row(c).FillWidth().Gap(core.Space8).Wrap().AlignItems(ui.Center).Children(func() {
				core.TextButton(c, "返回列表", func() {
					p.selectedPlaylist = nil
					p.section = secPlaylist
				})
				core.TonalButton(c, "改名", func() { p.openPlaylistForm(pl.CloudListID) })
				core.OutlinedButton(c, "删除歌单", func() {
					p.askConfirm(&confirmRequest{
						kind:        "deletePlaylist",
						title:       "删除云歌单",
						message:     "确定删除歌单「" + pl.Title + "」？此操作不可撤销。",
						cloudListID: pl.CloudListID,
					})
				})
				core.TonalButton(c, "加歌", func() { p.showAddSongs = !p.showAddSongs })
			})
			ui.Divider(c)
			if p.showAddSongs {
				p.addSongsPanel(c, pl.CloudListID)
			}
			if p.playlistErr != nil {
				p.errorState(c, p.playlistErr, func() { p.loadCloudTracks(p.services, pl.CloudListID) })
				return
			}
			if p.playlistLoading {
				ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(core.Space24).Children(func() {
					core.PulseOpacity(core.BodyMediumText(c, "正在加载云歌单曲目…").TextColor(t.TextMuted),
						"playlist-tracks-loading", 0.45, 1)
				})
				return
			}
			if len(p.cloudTracks) == 0 {
				p.emptyState(c, "这个云歌单还没有曲目",
					"点「加歌」搜索曲目并加入；或点「刷新」重新加载云端数据。")
				return
			}
			for i, tr := range p.cloudTracks {
				track := tr
				p.songRow(c, fmt.Sprintf("cloud-track-%d", i), i, track.Song, func() {
					core.TextButton(c, "移出", func() {
						p.askConfirm(&confirmRequest{
							kind:        "removeTrack",
							title:       "移出曲目",
							message:     "确定把「" + track.Song.Title + "」移出歌单「" + pl.Title + "」？",
							cloudListID: pl.CloudListID,
							fileID:      track.FileID,
						})
					})
				})
			}
		})
	})
}

func (p *Page) playlistListView(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(core.Space8).AlignItems(ui.Center).Children(func() {
		core.TitleLargeText(c, "云歌单").Grow(1)
		core.TextButton(c, "刷新", func() { p.loadPlaylists(p.services) })
		core.Fab(c, "新建歌单", func() { p.openPlaylistForm(0) })
	})
	if p.playlistErr != nil {
		p.errorState(c, p.playlistErr, func() { p.loadPlaylists(p.services) })
		return
	}
	if p.playlistLoading && len(p.playlists) == 0 {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(core.Space24).Children(func() {
			core.PulseOpacity(core.BodyMediumText(c, "正在加载云歌单…").TextColor(t.TextMuted),
				"playlists-loading", 0.45, 1)
		})
		return
	}
	if len(p.playlists) == 0 {
		p.emptyState(c, "还没有云歌单",
			"匿名设备不显示云端歌单；请先登录酷狗账号后点「刷新」，或点「新建歌单」创建。")
		return
	}
	for i, pl := range p.playlists {
		item := pl
		// Flutter wide playlist card: r20, padding 12/8, 56 cover r10,
		// title + "N首 · creator" subtitle, trailing privacy chip/menu.
		row := ui.Column(c).Key(fmt.Sprintf("playlist-%d-%d", item.CloudListID, i)).
			FillWidth().Gap(core.Space4).Padding(core.Space8, core.Space12).MarginBottom(core.Space8).
			Radius(core.RadiusLG).Background(t.Surface).
			BorderWidth(1).BorderColor(ui.RGBA(t.Border.R, t.Border.G, t.Border.B, 0.5)).
			Transition(core.RowTransition())
		row.Children(func() {
			ui.Row(c).FillWidth().Gap(core.Space12).AlignItems(ui.Center).Children(func() {
				p.cover(c, 56, core.RadiusSM, item.CoverURL, core.IconPlaylist)
				ui.Column(c).Grow(1).Gap(core.Space2).Children(func() {
					core.BodyMediumText(c, item.Title).MaxLines(1)
					core.BodySmallText(c, fmt.Sprintf("%d 首", item.SongCount)).
						TextColor(t.TextMuted).MaxLines(1)
				})
				core.TextButton(c, "打开", func() { p.openPlaylist(item) })
				core.TextButton(c, "改名", func() { p.openPlaylistForm(item.CloudListID) })
				core.TextButton(c, "删除歌单", func() {
					p.askConfirm(&confirmRequest{
						kind:        "deletePlaylist",
						title:       "删除云歌单",
						message:     "确定删除歌单「" + item.Title + "」？此操作不可撤销。",
						cloudListID: item.CloudListID,
					})
				})
			})
		})
		core.ApplyInteraction(row, row.Hovered(), row.Pressed())
	}
}

func (p *Page) addSongsPanel(c *ui.Context, cloudListID int) {
	t := c.Theme()
	ui.Column(c).Key("add-songs-panel").FillWidth().Gap(core.Space8).
		Padding(12, 14).MarginBottom(core.Space10).
		Radius(core.RadiusLG).Background(t.Surface).
		BorderWidth(1).BorderColor(ui.RGBA(t.Border.R, t.Border.G, t.Border.B, 0.5)).
		Transition(core.PanelTransition()).Children(func() {
		core.TitleSmallText(c, "搜索曲目加入歌单").TextColor(t.Text)
		ui.Row(c).FillWidth().Gap(core.Space8).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Children(func() {
				field := core.FilledField(c, &p.addSongQuery).Placeholder("歌名或歌手").
					Label("加歌搜索输入框")
				if field.Submitted() {
					p.searchAddSongs(p.services)
				}
			})
			core.TonalButton(c, "查找", func() { p.searchAddSongs(p.services) })
		})
		if p.addSongErr != nil {
			core.BodySmallText(c, actionableError(p.addSongErr)).TextColor(t.Danger)
			return
		}
		if p.addSongLoading {
			core.PulseOpacity(core.BodyMediumText(c, "正在查找曲目…").TextColor(t.TextMuted),
				"add-song-loading", 0.45, 1)
			return
		}
		for i, song := range p.addSongResults {
			s := song
			row := ui.Row(c).Key(fmt.Sprintf("add-song-%d", i)).
				FillWidth().Gap(core.Space8).Padding(core.Space4, core.Space2).AlignItems(ui.Center).
				Transition(core.RowTransition())
			row.Children(func() {
				core.BodyMediumText(c, s.Title+" — "+s.ArtistText()).Grow(1).MaxLines(1)
				core.TonalButton(c, "加入此歌单", func() {
					p.addSongToPlaylist(p.services, cloudListID, s)
				})
			})
			core.ApplyInteraction(row, row.Hovered(), row.Pressed())
		}
	})
}

func (p *Page) searchAddSongs(svc ui.Services) {
	keyword := strings.TrimSpace(p.addSongQuery)
	if keyword == "" {
		p.addSongErr = nil
		p.addSongResults = nil
		return
	}
	p.addSongGen++
	gen := p.addSongGen
	p.addSongLoading = true
	p.addSongErr = nil
	go func() {
		a := p.access.api()
		var res models.Page[models.Song]
		var err error
		if a == nil {
			err = fmt.Errorf("音乐 API 尚未初始化")
		} else {
			res, err = a.SearchSongs(context.Background(), api.DefaultSearchQuery(keyword))
		}
		p.publish(svc, func(cur *Page) bool { return cur.addSongGen != gen }, func(cur *Page) {
			cur.addSongLoading = false
			cur.addSongErr = err
			if err == nil {
				cur.addSongResults = res.Items
			}
		})
	}()
}

func (p *Page) addSongToPlaylist(svc ui.Services, cloudListID int, song models.Song) {
	if len(song.Hash) != 32 {
		p.playlistWriteErr = "该曲目没有有效的 32 位 hash，无法加入云歌单。"
		svc.Invalidate()
		return
	}
	a := p.access.api()
	if a == nil {
		p.playlistWriteErr = "音乐 API 尚未初始化。"
		svc.Invalidate()
		return
	}
	albumID, _ := strconv.Atoi(song.AlbumID)
	songID, _ := strconv.Atoi(song.ID)
	go func() {
		_, err := api.FetchPlaylistTracksAdd(context.Background(), a.Session, models.PlaylistTracksAddQuery{
			CloudListID: cloudListID,
			Tracks: []models.PlaylistTrackInput{{
				Title:   song.Title,
				Hash:    song.Hash,
				AlbumID: albumID,
				SongID:  songID,
			}},
		})
		p.publish(svc, nil, func(cur *Page) {
			if err != nil {
				cur.playlistWriteErr = actionableError(err)
				return
			}
			cur.note("已将「" + song.Title + "」加入歌单")
			cur.loadCloudTracks(svc, cloudListID)
		})
	}()
}

func (p *Page) deletePlaylist(svc ui.Services, cloudListID int) {
	a := p.access.api()
	if a == nil {
		return
	}
	go func() {
		_, err := api.FetchPlaylistDel(context.Background(), a.Session, models.PlaylistDelQuery{CloudListID: cloudListID}, "")
		p.publish(svc, nil, func(cur *Page) {
			if err != nil {
				cur.playlistWriteErr = actionableError(err)
				return
			}
			cur.selectedPlaylist = nil
			cur.note("云歌单已删除")
			cur.loadPlaylists(svc)
		})
	}()
}

func (p *Page) removeCloudTrack(svc ui.Services, cloudListID, fileID int) {
	if fileID <= 0 {
		p.playlistWriteErr = "缺少云端文件 ID，无法移出曲目；请先刷新歌单再试。"
		svc.Invalidate()
		return
	}
	a := p.access.api()
	if a == nil {
		return
	}
	go func() {
		_, err := api.FetchPlaylistTracksDel(context.Background(), a.Session, models.PlaylistTracksDelQuery{
			CloudListID: cloudListID,
			FileIDs:     []int{fileID},
		})
		p.publish(svc, nil, func(cur *Page) {
			if err != nil {
				cur.playlistWriteErr = actionableError(err)
				return
			}
			cur.note("已从歌单移出曲目")
			cur.loadCloudTracks(svc, cloudListID)
		})
	}()
}
