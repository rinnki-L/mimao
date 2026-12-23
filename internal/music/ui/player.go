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

func (p *Page) miniBar(c *ui.Context, w float32) {
	st := p.access.player()
	if st == nil {
		return
	}
	state := st.State()
	song, hasSong := st.CurrentSong()
	t := c.Theme()
	bar := core.BentoAccentCard(c, "music-minibar", w, 0, core.BentoModuleColor(3, t.Accent)).
		FillWidth().Padding(10, 14)
	bar.Children(func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
			if hasSong {
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, song.Title).Bold()
					ui.Text(c, song.ArtistText()).FontSize(12).TextColor(t.TextMuted)
				})
			} else {
				ui.Text(c, "尚未选择曲目").TextColor(t.TextMuted)
			}
			if !state.CanPlay {
				ui.Badge(c, "音频解码引擎待接入")
			}
			ui.Spacer(c).FillEqually()
			if ui.Button(c, "上一首").Clicked() {
				p.runPlayer(svcOf(c), func(s *player.Store) error { return s.Previous(context.Background()) })
			}
			playBtn := p.playPauseButton(c, "mini", state.Snapshot.Playing)
			if playBtn.Clicked() {
				p.runPlayer(svcOf(c), func(s *player.Store) error { return s.Toggle(context.Background()) })
			}
			if ui.Button(c, "下一首").Clicked() {
				p.runPlayer(svcOf(c), func(s *player.Store) error { return s.Next(context.Background()) })
			}
			ui.Text(c, modeName(state.PlayMode)).FontSize(12).TextColor(t.TextMuted)
			if ui.Button(c, "模式").Clicked() {
				st.CyclePlayMode()
				svcOf(c).Invalidate()
			}
			if ui.Button(c, "打开播放页").Clicked() {
				p.section = secPlayer
			}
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
	btn := ui.Button(c, label).Key(prefix + "-play-pause-" + label).Transition(core.PanelTransition())
	return core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
}

func (p *Page) playerView(c *ui.Context) {
	st := p.access.player()
	w, _ := c.Size()
	if st == nil {
		grid := core.BentoGrid(c, w).FillWidth()
		grid.Children(func() {
			p.emptyState(c, w, 12, "播放状态机尚未初始化", "请检查音乐模块初始化日志后重试。")
		})
		return
	}
	state := st.State()
	song, hasSong := st.CurrentSong()
	t := c.Theme()
	pos := state.Snapshot.Position
	dur := state.Snapshot.Duration
	root := ui.Column(c).Key("player-view").FillWidth().Gap(core.BentoGap)
	progress := core.AnimatedValue(root, "player-progress", float32(fraction(pos, dur)))
	volume := core.AnimatedValue(root, "player-volume", float32(state.Volume))
	root.Children(func() {
		grid := core.BentoGrid(c, w).FillWidth()
		grid.Children(func() {
			hero := core.BentoAccentCard(c, "player-hero", w, 8, t.Accent)
			hero.Children(func() {
				if hasSong {
					ui.Text(c, song.Title).FontSize(22).Bold()
					ui.Text(c, song.ArtistText()+" · "+song.AlbumTitle).TextColor(t.TextMuted)
				} else if state.CanPlay {
					ui.Text(c, "播放页还没有曲目").FontSize(22).Bold()
					ui.Text(c, "在搜索结果、发现或歌单里点「播放」加入队列；解码引擎已就绪，播放即可出声。").
						TextColor(t.TextMuted)
				} else {
					ui.Text(c, "播放页还没有曲目").FontSize(22).Bold()
					ui.Text(c, "在搜索结果、发现或歌单里点「播放」加入队列；播放控制已就绪，但解码引擎待接入。").
						TextColor(t.TextMuted)
				}
				ui.Row(c).FillWidth().Gap(10).Wrap().Children(func() {
					if ui.Button(c, "上一首").Clicked() {
						p.runPlayer(svcOf(c), func(s *player.Store) error { return s.Previous(context.Background()) })
					}
					playBtn := p.playPauseButton(c, "player", state.Snapshot.Playing)
					if playBtn.Clicked() {
						p.runPlayer(svcOf(c), func(s *player.Store) error { return s.Toggle(context.Background()) })
					}
					if ui.Button(c, "下一首").Clicked() {
						p.runPlayer(svcOf(c), func(s *player.Store) error { return s.Next(context.Background()) })
					}
					if ui.Button(c, "重试播放").Clicked() {
						p.runPlayer(svcOf(c), func(s *player.Store) error { return s.Retry(context.Background()) })
					}
					if ui.Button(c, "模式："+modeName(state.PlayMode)).Clicked() {
						st.CyclePlayMode()
						svcOf(c).Invalidate()
					}
					if ui.Button(c, "打开歌词").Clicked() {
						p.openLyrics()
					}
				})
				ui.Text(c, fmt.Sprintf("进度 %s / %s", formatDuration(pos), formatDuration(dur))).
					TextColor(t.TextMuted).
					ContentTransition(ui.ContentTransition{Numeric: true, Animation: playerContentAnimation})
				ui.Progress(c, float64(progress))
				c.Key("player-seek")
				if ui.Slider(c, &p.seekPercent, 0, 100).Changed() {
					if dur > 0 {
						target := time.Duration(p.seekPercent / 100 * float64(dur))
						p.runPlayer(svcOf(c), func(s *player.Store) error { return s.SeekTo(context.Background(), target) })
					}
				}
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, fmt.Sprintf("音量 %d%%", int(volume*100+0.5))).TextColor(t.TextMuted)
					c.Key("player-volume")
					if ui.Slider(c, &p.volumePercent, 0, 100).Changed() {
						vol := p.volumePercent / 100
						p.runPlayer(svcOf(c), func(s *player.Store) error { return s.SetVolume(context.Background(), vol) })
					}
					if ui.Button(c, "静音").Clicked() {
						p.runPlayer(svcOf(c), func(s *player.Store) error { return s.ToggleMute(context.Background()) })
					}
				})
			})
			side := core.BentoAccentCard(c, "player-status", w, 4, core.BentoModuleColor(3, t.Accent))
			side.Children(func() {
				if !state.CanPlay {
					notice := ui.Column(c).Key("player-engine-notice").FillWidth().Gap(4)
					notice.Children(func() {
						ui.Text(c, noEngineNotice).Bold()
						ui.Text(c, "进度、音量、播放模式与切歌按钮已连接 player.Store；接入原生解码引擎后即可出声。").
							TextColor(t.TextMuted)
					})
				}
				ui.Text(c, fmt.Sprintf("队列 %d 首", len(state.Queue))).Bold()
				ui.Text(c, modeName(state.PlayMode)).FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, p.identityStatus()).FontSize(12).TextColor(t.TextMuted)
			})
			if state.Error != "" {
				errCard := core.BentoAccentCard(c, "player-error", w, 12, t.Danger)
				errCard.Children(func() {
					ui.Text(c, state.Error+"。请确认已登录酷狗账号、网络可用，再点「重试播放」。")
				})
			}
			if len(state.Queue) == 0 {
				p.emptyState(c, w, 12, "播放队列为空", "点「播放」添加曲目；队列切到末尾不会自动回绕。")
				return
			}
			head := core.BentoCard(c, "player-queue-head", w, 12)
			head.Children(func() {
				ui.Text(c, "播放队列").Bold()
				ui.Text(c, fmt.Sprintf("共 %d 首", len(state.Queue))).FontSize(12).TextColor(t.TextMuted)
			})
			for i, q := range state.Queue {
				idx := i
				row := q
				item := core.BentoCard(c, fmt.Sprintf("queue-%d", i), w, 4).Padding(10, 12).Gap(6)
				item.Children(func() {
					ui.Text(c, fmt.Sprintf("%d. %s — %s", idx+1, row.Title, row.ArtistText()))
					btn := ui.Button(c, "切到这首")
					btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
					if btn.Clicked() {
						p.runPlayer(svcOf(c), func(s *player.Store) error { return s.PlayAt(context.Background(), idx) })
					}
				})
				core.ApplyInteraction(item, item.Hovered(), item.Pressed())
			}
		})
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
