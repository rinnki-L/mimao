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

func (p *Page) playlistForm(c *ui.Context, w float32) {
	if !p.showPlaylistForm {
		return
	}
	label := "新建云歌单"
	if p.formCloudID != 0 {
		label = "修改歌单名称"
	}
	card := core.BentoAccentCard(c, "playlist-form", w, 12, core.BentoModuleColor(2, c.Theme().Accent)).
		Padding(14, 16).Transition(core.PanelTransition())
	card.Children(func() {
		ui.Text(c, label).Bold()
		ui.TextInput(c, &p.formTitle).Placeholder("歌单名称")
		if p.formErr != "" {
			ui.Text(c, p.formErr)
		}
		ui.Row(c).Gap(8).Wrap().Children(func() {
			if ui.Button(c, "保存").Clicked() {
				p.submitPlaylistForm(svcOf(c))
			}
			if ui.Button(c, "取消").Clicked() {
				p.showPlaylistForm = false
				p.formErr = ""
			}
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
	w, _ := c.Size()
	grid := core.BentoGrid(c, w).FillWidth()
	grid.Children(func() {
		p.playlistForm(c, w)
		if p.playlistWriteErr != "" {
			card := core.BentoAccentCard(c, "playlist-write-err", w, 12, t.Danger)
			card.Children(func() {
				ui.Text(c, p.playlistWriteErr+"。请确认已登录酷狗账号后重试。")
				ui.Row(c).Gap(8).Children(func() {
					btn := ui.Button(c, "知道了")
					btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
					if btn.Clicked() {
						p.playlistWriteErr = ""
					}
				})
			})
		}
		if p.selectedPlaylist == nil {
			wrap := ui.Column(c).Key("playlist-list").FillWidth().Gap(core.BentoGap).
				Transition(core.PanelTransition())
			wrap.ColumnSpan(core.BentoSpan(w, 12))
			wrap.Children(func() {
				p.playlistListView(c, w)
			})
			return
		}
		pl := p.selectedPlaylist
		wrap := ui.Column(c).Key(fmt.Sprintf("playlist-detail-%d", pl.CloudListID)).
			FillWidth().Gap(core.BentoGap).Transition(core.DrawerTransition())
		wrap.ColumnSpan(core.BentoSpan(w, 12))
		wrap.Children(func() {
			detail := core.BentoGrid(c, w).FillWidth()
			detail.Children(func() {
				hero := core.BentoAccentCard(c, "playlist-detail-hero", w, 8, t.Accent)
				hero.Children(func() {
					ui.Text(c, fmt.Sprintf("%s（%d 首）", pl.Title, pl.SongCount)).FontSize(22).Bold()
					ui.Row(c).Gap(8).Wrap().Children(func() {
						if ui.Button(c, "返回列表").Clicked() {
							p.selectedPlaylist = nil
							p.section = secPlaylist
						}
						if ui.Button(c, "改名").Clicked() {
							p.openPlaylistForm(pl.CloudListID)
						}
						if ui.Button(c, "删除歌单").Clicked() {
							p.askConfirm(&confirmRequest{
								kind:        "deletePlaylist",
								title:       "删除云歌单",
								message:     "确定删除歌单「" + pl.Title + "」？此操作不可撤销。",
								cloudListID: pl.CloudListID,
							})
						}
						if ui.Button(c, "加歌").Clicked() {
							p.showAddSongs = !p.showAddSongs
						}
					})
				})
				side := core.BentoCard(c, "playlist-detail-summary", w, 4)
				side.Children(func() {
					ui.Text(c, p.identityStatus()).FontSize(12).TextColor(t.TextMuted)
					if !p.playlistLoading && p.playlistErr == nil && len(p.cloudTracks) > 0 {
						ui.Text(c, fmt.Sprintf("共 %d 首", len(p.cloudTracks))).Bold()
					}
				})
				if p.showAddSongs {
					p.addSongsPanel(c, w, pl.CloudListID)
				}
				if p.playlistErr != nil {
					p.errorState(c, w, 12, p.playlistErr, func() { p.loadCloudTracks(svcOf(c), pl.CloudListID) })
					return
				}
				if p.playlistLoading {
					p.loadingState(c, w, 12, "playlist-tracks-loading-card",
						"playlist-tracks-loading", "正在加载云歌单曲目…")
					return
				}
				if len(p.cloudTracks) == 0 {
					p.emptyState(c, w, 12, "这个云歌单还没有曲目",
						"点「加歌」搜索曲目并加入；或点「刷新」重新加载云端数据。")
					return
				}
				for i, tr := range p.cloudTracks {
					track := tr
					p.songRow(c, w, 6, fmt.Sprintf("cloud-track-%d", i), track.Song, func() {
						if ui.Button(c, "移出").Clicked() {
							p.askConfirm(&confirmRequest{
								kind:        "removeTrack",
								title:       "移出曲目",
								message:     "确定把「" + track.Song.Title + "」移出歌单「" + pl.Title + "」？",
								cloudListID: pl.CloudListID,
								fileID:      track.FileID,
							})
						}
					})
				}
			})
		})
	})
}

func (p *Page) playlistListView(c *ui.Context, w float32) {
	t := c.Theme()
	grid := core.BentoGrid(c, w).FillWidth()
	grid.Children(func() {
		hero := core.BentoAccentCard(c, "playlist-hero", w, 8, t.Accent)
		hero.Children(func() {
			ui.Text(c, "云歌单").FontSize(22).Bold()
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if ui.Button(c, "刷新").Clicked() {
					p.loadPlaylists(svcOf(c))
				}
				if ui.Button(c, "新建歌单").Clicked() {
					p.openPlaylistForm(0)
				}
			})
		})
		side := core.BentoCard(c, "playlist-summary", w, 4)
		side.Children(func() {
			ui.Text(c, p.identityStatus()).FontSize(12).TextColor(t.TextMuted)
			if len(p.playlists) > 0 {
				ui.Text(c, fmt.Sprintf("共 %d 个云歌单", len(p.playlists))).Bold()
			}
		})
		if p.playlistErr != nil {
			p.errorState(c, w, 12, p.playlistErr, func() { p.loadPlaylists(svcOf(c)) })
			return
		}
		if p.playlistLoading && len(p.playlists) == 0 {
			p.loadingState(c, w, 12, "playlists-loading-card", "playlists-loading", "正在加载云歌单…")
			return
		}
		if len(p.playlists) == 0 {
			p.emptyState(c, w, 12, "还没有云歌单",
				"匿名设备不显示云端歌单；请先登录酷狗账号后点「刷新」，或点「新建歌单」创建。")
			return
		}
		for i, pl := range p.playlists {
			item := pl
			card := core.BentoAccentCard(c, fmt.Sprintf("playlist-%d-%d", item.CloudListID, i), w, 4,
				core.BentoModuleColor(i+1, t.Accent))
			card.Children(func() {
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, item.Title).Bold()
					ui.Text(c, fmt.Sprintf("%d 首", item.SongCount)).
						FontSize(12).TextColor(t.TextMuted)
				})
				ui.Row(c).Gap(8).Wrap().Children(func() {
					if ui.Button(c, "打开").Clicked() {
						p.openPlaylist(item)
					}
					if ui.Button(c, "改名").Clicked() {
						p.openPlaylistForm(item.CloudListID)
					}
					if ui.Button(c, "删除歌单").Clicked() {
						p.askConfirm(&confirmRequest{
							kind:        "deletePlaylist",
							title:       "删除云歌单",
							message:     "确定删除歌单「" + item.Title + "」？此操作不可撤销。",
							cloudListID: item.CloudListID,
						})
					}
				})
			})
			core.ApplyInteraction(card, card.Hovered(), card.Pressed())
		}
	})
}

func (p *Page) addSongsPanel(c *ui.Context, w float32, cloudListID int) {
	t := c.Theme()
	panel := core.BentoAccentCard(c, "add-songs-panel", w, 12, core.BentoModuleColor(2, t.Accent)).
		Padding(14, 16).Transition(core.PanelTransition())
	panel.Children(func() {
		ui.Text(c, "搜索曲目加入歌单").Bold()
		ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
			if ui.TextInput(c, &p.addSongQuery).Placeholder("歌名或歌手").Label("加歌搜索输入框").Submitted() {
				p.searchAddSongs(svcOf(c))
			}
			if ui.Button(c, "查找").Clicked() {
				p.searchAddSongs(svcOf(c))
			}
		})
		if p.addSongErr != nil {
			ui.Text(c, actionableError(p.addSongErr))
			return
		}
		if p.addSongLoading {
			core.PulseOpacity(ui.Text(c, "正在查找曲目…").TextColor(t.TextMuted), "add-song-loading", 0.45, 1)
			return
		}
		for i, song := range p.addSongResults {
			s := song
			row := core.BentoCard(c, fmt.Sprintf("add-song-%d", i), w, 0).
				FillWidth().Padding(10, 12).Gap(6)
			row.Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, s.Title+" — "+s.ArtistText())
					ui.Spacer(c).FillEqually()
					btn := ui.Button(c, "加入此歌单")
					btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
					if btn.Clicked() {
						p.addSongToPlaylist(svcOf(c), cloudListID, s)
					}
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
