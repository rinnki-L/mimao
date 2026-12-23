package musicui

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/music/models"
	"github.com/rinnki-L/mimao/internal/music/player"
)

const noEngineNotice = "音频解码引擎待接入：播放状态机已接线，但没有真实解码器，不会出声。"

func (p *Page) runPlayer(svc ui.Services, fn func(*player.Store) error) {
	st := p.access.player()
	if st == nil {
		p.note("播放状态机尚未初始化")
		svc.Invalidate()
		return
	}
	go func() {
		err := fn(st)
		msg := ""
		if err != nil {
			msg = "播放操作失败：" + err.Error() + "。请检查登录状态与网络后重试。"
		} else if !st.State().CanPlay {
			msg = noEngineNotice
		}
		p.publish(svc, nil, func(cur *Page) {
			if msg != "" {
				cur.note(msg)
			}
		})
	}()
}

func (p *Page) playSong(svc ui.Services, song models.Song) {
	key := ""
	if ref, err := models.MusicRefOf(song); err == nil {
		key = ref.ID
	}
	p.lyricSongKey = key
	p.lyricTitle = song.Title
	p.lyricLines = nil
	p.lyricErr = ""
	p.runPlayer(svc, func(st *player.Store) error {
		return st.PlaySong(context.Background(), song, 0)
	})
}

// miniBar mirrors Flutter MusicMiniPlayer: outer padding 6/4/6/8, glass panel
// r14, 12/8/8/0 padding, 40 cover thumb, 108-wide centered transport buttons,
// right-aligned mode / queue / favorite, and a 16-high progress strip with
// 6 top padding. Hidden when no song is current (Flutter returns shrink).
func (p *Page) miniBar(c *ui.Context) {
	st := p.access.player()
	if st == nil {
		return
	}
	state := st.State()
	song, hasSong := st.CurrentSong()
	if !hasSong {
		return
	}
	t := c.Theme()
	outer := ui.Column(c).FillWidth().Padding(core.Space4, core.Space6, core.Space8, core.Space6)
	prog := core.AnimatedValue(outer, "mini-progress", float32(fraction(state.Snapshot.Position, state.Snapshot.Duration)))
	outer.Children(func() {
		panel := ui.Column(c).FillWidth().Radius(core.RadiusMD).Background(t.Surface).
			BorderWidth(1).BorderColor(ui.RGBA(t.Border.R, t.Border.G, t.Border.B, 0.5)).
			Shadow(0, 2, 6, 0, ui.RGBA(0, 0, 0, 0.12)).
			Padding(8, 8, 0, 12).Gap(core.Space6)
		panel.Children(func() {
			ui.Row(c).FillWidth().Gap(core.Space8).AlignItems(ui.Center).Children(func() {
				// Left: 40 cover + title/artist, equal share of spare width.
				left := ui.Row(c).Grow(1).Gap(core.Space8).AlignItems(ui.Center)
				left.Children(func() {
					p.cover(c, 40, core.RadiusSM, song.CoverURL, core.IconMusic)
					ui.Column(c).Grow(1).Gap(core.Space2).Children(func() {
						core.BodyMediumText(c, song.Title).MaxLines(1)
						core.BodySmallText(c, song.ArtistText()).TextColor(t.TextMuted).MaxLines(1)
					})
				})
				left = left.OnClick(func() { p.section = secPlayer })
				// Center: previous / play-pause / next.
				ui.Row(c).AlignItems(ui.Center).Gap(core.Space4).Children(func() {
					core.TextButton(c, "上一首", func() {
						p.runPlayer(p.services, func(s *player.Store) error { return s.Previous(context.Background()) })
					})
					playBtn := p.playPauseButton(c, "mini", state.Snapshot.Playing)
					if playBtn.Clicked() {
						p.runPlayer(p.services, func(s *player.Store) error { return s.Toggle(context.Background()) })
					}
					core.TextButton(c, "下一首", func() {
						p.runPlayer(p.services, func(s *player.Store) error { return s.Next(context.Background()) })
					})
				})
				// Right: mode + open player page (fixed-width editable slot in
				// Flutter is an Expanded alignEnd row).
				right := ui.Row(c).Grow(1).AlignItems(ui.Center).Gap(core.Space4)
				right.Children(func() {
					ui.Spacer(c).FillEqually()
					core.BodySmallText(c, modeName(state.PlayMode)).TextColor(t.TextMuted)
					core.TextButton(c, "模式", func() {
						st.CyclePlayMode()
						p.services.Invalidate()
					})
					core.TextButton(c, "队列", func() {
						p.queueOpen = true
						p.services.Invalidate()
					})
					if !state.CanPlay {
						ui.Badge(c, "音频解码引擎待接入")
					}
					core.TextButton(c, "打开播放页", func() { p.section = secPlayer })
				})
			})
			// Bottom: 6 top gap + 16-high visual strip inside the 28 hit zone.
			ui.Column(c).FillWidth().PaddingTop(core.Space6).Children(func() {
				ui.Row(c).FillWidth().Height(16).AlignItems(ui.Center).Children(func() {
					ui.Progress(c, float64(prog)).FillWidth()
				})
			})
		})
	})
}

func modeName(m player.PlayMode) string {
	switch m {
	case player.PlayModeRepeatOne:
		return "单曲循环"
	case player.PlayModeShuffle:
		return "随机播放"
	default:
		return "列表循环"
	}
}

// playerContentAnimation keeps progress time text rolling with the shared
// motion tokens.
var playerContentAnimation = &ui.Animation{Duration: core.MotionBase, Ease: core.CurveStandard}

// playPauseButton swaps the play/pause label with a panel transition.
func (p *Page) playPauseButton(c *ui.Context, prefix string, playing bool) ui.Element {
	label := "播放"
	if playing {
		label = "暂停"
	}
	var btn ui.Element
	c.Key(prefix + "-play-pause-" + label)
	btn = core.FilledButton(c, label).Transition(core.PanelTransition())
	return core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
}

// playerView mirrors Flutter MusicPlayerPage structure: dark-stage layout
// (left 200 circular disc + title/artist, right lyric strip), transport row
// (tonal previous/next + filled play), progress + timestamps, error/retry,
// and queue rows.
func (p *Page) playerView(c *ui.Context) {
	st := p.access.player()
	if st == nil {
		p.emptyState(c, "播放状态机尚未初始化", "请检查音乐模块初始化日志后重试。")
		return
	}
	state := st.State()
	song, hasSong := st.CurrentSong()
	t := c.Theme()
	pos := state.Snapshot.Position
	dur := state.Snapshot.Duration
	root := ui.Column(c).Key("player-view").FillWidth().Gap(core.Space16).
		Padding(16, 24, 24, 24).Radius(core.RadiusLG).Background(t.Surface)
	progress := core.AnimatedValue(root, "player-progress", float32(fraction(pos, dur)))
	volume := core.AnimatedValue(root, "player-volume", float32(state.Volume))
	root.Children(func() {
		if !state.CanPlay {
			ui.Column(c).Key("player-engine-notice").FillWidth().Gap(core.Space4).
				Padding(12, 14).Radius(core.RadiusMD).Background(t.SurfacePressed).
				Transition(core.PanelTransition()).Children(func() {
				core.TitleSmallText(c, noEngineNotice).TextColor(t.Text)
				core.BodySmallText(c, "进度、音量、播放模式与切歌按钮已连接 player.Store；接入原生解码引擎后即可出声。").
					TextColor(t.TextMuted)
			})
		}
		if state.Error != "" {
			ui.Row(c).Key("player-error").FillWidth().Padding(10, 14).Radius(core.RadiusSM).
				Background(t.SurfacePressed).Transition(core.PanelTransition()).Children(func() {
				core.BodySmallText(c, state.Error+"。请确认已登录酷狗账号、网络可用，再点「重试播放」。").
					TextColor(t.Danger)
			})
		}
		if hasSong {
			// Expanded top region: left disc column + 20 gap + lyric column.
			ui.Row(c).FillWidth().Gap(core.Space20).AlignItems(ui.Center).Children(func() {
				ui.Column(c).AlignItems(ui.Center).Gap(core.Space12).Children(func() {
					p.cover(c, 200, core.RadiusPill, song.CoverURL, core.IconMusic)
					ui.Column(c).Width(200).AlignItems(ui.Center).Gap(core.Space6).Children(func() {
						core.TitleLargeText(c, song.Title).TextAlign(ui.Center).MaxLines(2)
						sub := song.ArtistText()
						if song.AlbumTitle != "" {
							sub += " · " + song.AlbumTitle
						}
						core.BodyMediumText(c, sub).TextColor(t.TextMuted).TextAlign(ui.Center).MaxLines(1)
					})
				})
				ui.Column(c).Grow(1).AlignItems(ui.Center).Padding(core.Space16).Children(func() {
					if len(p.lyricLines) == 0 {
						core.BodyMediumText(c, "暂无歌词").TextColor(t.TextMuted)
						return
					}
					active := -1
					for i, line := range p.lyricLines {
						if line.At <= pos {
							active = i
						}
					}
					for i, line := range p.lyricLines {
						role := lyricRole()
						color := t.TextMuted
						if i == active {
							role.Bold = true
							color = t.Accent
						}
						core.Text(c, line.Text, role).TextColor(color).
							TextAlign(ui.Center).Padding(core.Space8)
					}
				})
			})
		} else if state.CanPlay {
			p.emptyState(c, "播放页还没有曲目",
				"在搜索结果、发现或歌单里点「播放」加入队列；解码引擎已就绪，播放即可出声。")
		} else {
			p.emptyState(c, "播放页还没有曲目",
				"在搜索结果、发现或歌单里点「播放」加入队列；播放控制已就绪，但解码引擎待接入。")
		}
		// Transport row: tonal previous/next + filled play/pause.
		ui.Row(c).FillWidth().Gap(core.Space12).Wrap().AlignItems(ui.Center).Children(func() {
			core.TonalButton(c, "上一首", func() {
				p.runPlayer(p.services, func(s *player.Store) error { return s.Previous(context.Background()) })
			})
			playBtn := p.playPauseButton(c, "player", state.Snapshot.Playing)
			if playBtn.Clicked() {
				p.runPlayer(p.services, func(s *player.Store) error { return s.Toggle(context.Background()) })
			}
			core.TonalButton(c, "下一首", func() {
				p.runPlayer(p.services, func(s *player.Store) error { return s.Next(context.Background()) })
			})
			core.OutlinedButton(c, "重试播放", func() {
				p.runPlayer(p.services, func(s *player.Store) error { return s.Retry(context.Background()) })
			})
			core.TextButton(c, "模式："+modeName(state.PlayMode), func() {
				st.CyclePlayMode()
				p.services.Invalidate()
			})
			core.TextButton(c, "打开歌词", func() { p.openLyrics() })
		})
		core.BodyMediumText(c, fmt.Sprintf("进度 %s / %s", formatDuration(pos), formatDuration(dur))).
			TextColor(t.TextMuted).
			ContentTransition(ui.ContentTransition{Numeric: true, Animation: playerContentAnimation})
		ui.Progress(c, float64(progress)).FillWidth()
		c.Key("player-seek")
		if ui.Slider(c, &p.seekPercent, 0, 100).Changed() {
			if dur > 0 {
				target := time.Duration(p.seekPercent / 100 * float64(dur))
				p.runPlayer(p.services, func(s *player.Store) error { return s.SeekTo(context.Background(), target) })
			}
		}
		ui.Row(c).FillWidth().Gap(core.Space10).AlignItems(ui.Center).Children(func() {
			core.BodyMediumText(c, fmt.Sprintf("音量 %d%%", int(volume*100+0.5))).TextColor(t.TextMuted)
			ui.Column(c).Grow(1).Children(func() {
				c.Key("player-volume")
				if ui.Slider(c, &p.volumePercent, 0, 100).Changed() {
					vol := p.volumePercent / 100
					p.runPlayer(p.services, func(s *player.Store) error { return s.SetVolume(context.Background(), vol) })
				}
			})
			core.TextButton(c, "静音", func() {
				p.runPlayer(p.services, func(s *player.Store) error { return s.ToggleMute(context.Background()) })
			})
		})
		if len(state.Queue) == 0 {
			core.BodySmallText(c, "播放队列为空：点「播放」添加曲目；队列切到末尾不会自动回绕。").TextColor(t.TextMuted)
		} else {
			core.OutlinedButton(c, "打开播放队列（"+itoa(len(state.Queue))+" 首）", func() {
				p.queueOpen = true
				p.services.Invalidate()
			})
		}
	})
}

func fraction(pos, dur time.Duration) float64 {
	if dur <= 0 {
		return 0
	}
	f := float64(pos) / float64(dur)
	if f < 0 {
		return 0
	}
	if f > 1 {
		return 1
	}
	return f
}

// queueDrawer renders the play queue as a right-side drawer over the player
// content (Flutter showMusicQueueSheet): a dimmed backdrop closes it, the
// drawer lists every queued track with real covers, highlights the current
// track, and clicking a row plays it and closes the drawer.
func (p *Page) queueDrawer(c *ui.Context) {
	st := p.access.player()
	if st == nil || !p.queueOpen {
		return
	}
	state := st.State()
	t := c.Theme()
	ui.DialogBase(c, &p.queueOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.5))
		panel.Fill().Children(func() {
			ui.Row(c).Fill().Children(func() {
				// Transparent scrim: clicking outside the drawer closes it.
				ui.Box(c).FillEqually().OnClick(func() {
					p.queueOpen = false
					p.services.Invalidate()
				})
				drawer := ui.Column(c).Width(360).FillHeight().Background(t.Surface).
					BorderWidth(1).BorderColor(t.Border).Transition(core.DrawerTransition())
				drawer.Children(func() {
					ui.Row(c).FillWidth().Padding(core.Space12, core.Space20, core.Space8, core.Space16).AlignItems(ui.Center).Children(func() {
						core.TitleMediumText(c, "播放队列").Grow(1)
						closeBtn := ui.Row(c).Size(36, 36).Radius(core.RadiusPill).Center().
							Background(t.SurfacePressed).Children(func() {
							ui.Icon(c, core.IconClose).FontSize(core.IconMD).TextColor(t.Text)
						})
						closeBtn.OnClick(func() {
							p.queueOpen = false
							p.services.Invalidate()
						})
					})
					ui.Divider(c)
					if len(state.Queue) == 0 {
						ui.Column(c).FillWidth().Padding(core.Space24).Gap(core.Space4).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, core.IconMusic).FontSize(core.IconLG).TextColor(t.TextMuted)
							core.BodyMediumText(c, "播放队列为空").TextColor(t.TextMuted)
							core.BodySmallText(c, "点「播放」添加曲目；队列切到末尾不会自动回绕。").TextColor(t.TextMuted).TextAlign(ui.Center)
						})
						return
					}
					ui.Scroll(c).Fill().Children(func() {
						ui.Column(c).FillWidth().Padding(core.Space4, core.Space12, core.Space8, core.Space12).Gap(core.Space2).Children(func() {
							for i, q := range state.Queue {
								idx := i
								row := q
								current := i == state.Index
								item := ui.Row(c).Key(fmt.Sprintf("queue-%d", i)).FillWidth().
									Gap(core.Space10).Padding(core.Space8, core.Space20).AlignItems(ui.Center).
									Radius(core.RadiusSM).Background(t.Surface).Transition(core.RowTransition())
								if current {
									item = item.Background(secondaryContainer(t))
								}
								item.Children(func() {
									p.cover(c, 40, core.RadiusSM, row.CoverURL, core.IconMusic)
									titleColor := t.Text
									if current {
										titleColor = t.Accent
									}
									ui.Column(c).Grow(1).Gap(core.Space2).Children(func() {
										core.BodyMediumText(c, row.Title).TextColor(titleColor).MaxLines(1)
										core.BodySmallText(c, row.ArtistText()).TextColor(t.TextMuted).MaxLines(1)
									})
									if current {
										ui.Icon(c, core.IconMusic).FontSize(core.IconSM).TextColor(t.Accent)
									}
								})
								item.OnClick(func() {
									p.runPlayer(p.services, func(s *player.Store) error { return s.PlayAt(context.Background(), idx) })
									p.queueOpen = false
									p.services.Invalidate()
								})
							}
						})
					})
				})
			})
		})
	})
}

func (p *Page) openLyrics() {
	st := p.access.player()
	if st == nil {
		p.section = secLyrics
		p.lyricErr = "播放状态机尚未初始化"
		return
	}
	song, ok := st.CurrentSong()
	if !ok {
		p.section = secLyrics
		p.lyricErr = ""
		return
	}
	p.openLyricsFor(p.services, song)
}

func (p *Page) openLyricsFor(svc ui.Services, song models.Song) {
	key := ""
	if ref, err := models.MusicRefOf(song); err == nil {
		key = ref.ID
	}
	p.section = secLyrics
	p.lyricSongKey = key
	p.lyricTitle = song.Title
	p.lyricLines = nil
	p.lyricErr = ""
	p.loadLyrics(svc, key, song.Title)
}
