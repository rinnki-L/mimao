package novelui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/audio"
)

// audioSource returns the currently selected audiobook source, or nil when the
// module has no source (for example a UI test double).
func (p *Page) selectedAudioSource() audio.Source {
	srcs := p.m.audioSources()
	if len(srcs) == 0 {
		return nil
	}
	idx := p.audioSource
	if idx < 0 || idx >= len(srcs) {
		idx = 0
	}
	return srcs[idx]
}

func audioSourceByID(srcs []audio.Source, id string) audio.Source {
	for _, src := range srcs {
		if src.ID() == id {
			return src
		}
	}
	return nil
}

func (p *Page) audioView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	srcs := p.m.audioSources()
	ui.Column(c).FillWidth().FillHeight().Gap(0).Children(func() {
		p.header(c, t, "听书", "飞鸟听书源 · 搜索专辑、选择章节并播放音频")
		if len(srcs) == 0 {
			p.emptyState(c, t,
				"听书源没有加载，所以这里空着。",
				"检查小说模块是否初始化成功；听书源随模块一起创建，不需要额外配置。")
			return
		}

		// Search row: filled r10 field + 10 gap + filled search button,
		// matching 发现's search row.
		c.Key("novel-audio-search-row")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			c.Key("novel-audio-input")
			novelInput(c, &p.audioQuery, "搜索书名", "输入书名或主播").
				FillEqually().OnSubmit(func() { p.runAudioSearch(svc) })
			c.Key("novel-audio-search")
			core.FilledButton(c, "搜索", func() { p.runAudioSearch(svc) })
		})

		if len(srcs) > 1 {
			vSpace(c, 12)
			// Scope bar mirrors 发现's scope bar: tonal surface, leading
			// icon, current line summary, and pill source chips beneath.
			selected := p.selectedAudioSource()
			selectedName := "未选择"
			if selected != nil {
				selectedName = selected.Name()
			}
			scope := ui.Column(c).FillWidth().Gap(0).Padding(core.Space12, 14).
				Radius(core.RadiusMD).Background(t.SurfacePressed.Mix(t.Background, 0.35)).
				Key("novel-audio-sources")
			scope.Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Icon(c, core.IconMusic).FontSize(core.IconSM).TextColor(t.Accent)
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						novelText(c, "听书线路："+selectedName, core.BodyMedium).TextColor(t.Text)
						novelText(c, fmt.Sprintf("共 %d 条飞鸟线路 · 点选切换后重新搜索", len(srcs)),
							core.BodySmall).TextColor(t.TextMuted)
					})
				})
				vSpace(c, 8)
				ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
					for i, src := range srcs {
						idx := i
						s := src
						selected := p.audioSource == idx
						c.Key(fmt.Sprintf("novel-audio-source-%d", idx))
						btn := ui.Button(c, s.Name()).BorderWidth(0).Radius(core.RadiusPill).
							Padding(core.Space8, core.Space16)
						bg := t.SurfacePressed
						fg := t.TextMuted
						if selected {
							bg = t.Accent
							fg = t.AccentText
						}
						btn = btn.Background(core.AnimatedColor(btn, "novel-audio-source-bg", bg)).
							TextColor(fg)
						btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
						btn.OnClick(func() {
							p.mu.Lock()
							p.audioSource = idx
							p.audioStage = 0
							p.audioErr = ""
							p.audioBooks = nil
							p.audioBook = audio.Book{}
							p.audioChapters = nil
							p.mu.Unlock()
							svc.Invalidate()
						})
					}
				})
			})
		}
		vSpace(c, 12)

		if p.audioBusy {
			busyIndicator(c, t, "novel-audio-busy", "正在请求听书源…")
		}
		if p.audioErr != "" {
			novelErrorPanel(c, t, "novel-audio-error", "听书失败："+p.audioErr,
				"下一步：换一个关键词或换一个听书源后重试。", func() {
					c.Key("novel-audio-retry")
					core.TonalButton(c, "重试", func() { p.runAudioSearch(svc) })
				})
			vSpace(c, 12)
		}

		if p.audioStage == 0 {
			p.audioResults(c, t, svc)
		} else {
			p.audioChaptersView(c, t, svc)
		}

		p.audioPlayerBar(c, t, svc)
	})
}

func (p *Page) audioResults(c *ui.Context, t *ui.Theme, svc ui.Services) {
	if len(p.audioBooks) == 0 {
		if !p.audioBusy && p.audioErr == "" {
			p.emptyState(c, t,
				"还没有搜索结果，所以这里空着。",
				"在上方输入书名或主播后按回车或点「搜索」，再在上方切换飞鸟听书的各条线路。")
		}
		return
	}
	novelSectionHeader(c, t, core.IconSearch, "novel-audio-results-header", "搜索结果", func() {
		novelTag(c, t, fmt.Sprintf("%d 条", len(p.audioBooks)), false)
	})
	vSpace(c, 10)
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(8).PaddingBottom(core.Space16).Children(func() {
			for i, book := range p.audioBooks {
				b := book
				idx := i
				key := fmt.Sprintf("novel-audio-book-%d", idx)
				// Result row mirrors 发现's merged-book row: cover 44x64,
				// 12 gap, titleSmall, muted author, pill tags.
				card := novelCard(c, key).Padding(core.Space10, core.Space8, core.Space10, core.Space12).OnClick(func() {
					p.loadAudioDetail(b, svc)
				})
				card.Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(12).Children(func() {
						novelCoverImg(c, t, b.Title, p.coverSrc(b.CoverURL, svc.Invalidate), 44, 64, core.RadiusMD)
						ui.Column(c).Grow(1).Gap(0).Children(func() {
							novelText(c, b.Title, core.TitleSmall).TextColor(t.Text).MaxLines(1)
							vSpace(c, 2)
							sub := b.Author
							if sub == "" {
								sub = "未知主播"
							}
							novelText(c, sub, core.BodySmall).TextColor(t.TextMuted).MaxLines(1)
							vSpace(c, 6)
							ui.Row(c).Wrap().Gap(6).Children(func() {
								if b.SourceName != "" {
									novelTag(c, t, b.SourceName, true)
								}
								if b.ChapterCount > 0 {
									novelTag(c, t, fmt.Sprintf("%d 集", b.ChapterCount), false)
								}
							})
						})
					})
				})
				core.ApplyInteraction(card, card.Hovered(), card.Pressed())
			}
		})
	})
}

func (p *Page) audioChaptersView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	if p.audioBook.ID == "" {
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).PaddingBottom(core.Space8).Children(func() {
		c.Key("novel-audio-back")
		core.TextButton(c, "← 返回搜索", func() {
			p.mu.Lock()
			p.audioStage = 0
			p.audioErr = ""
			p.mu.Unlock()
			svc.Invalidate()
		})
	})

	// Album hero card mirrors 首页 recent row and 详情 hero:
	// toast cover 2:3 + title + author + tags + intro.
	album := novelCard(c, "novel-audio-album").Padding(core.Space16)
	album.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(16).Children(func() {
			novelCoverImg(c, t, p.audioBook.Title, p.coverSrc(p.audioBook.CoverURL, svc.Invalidate), 88, 132, core.RadiusMD)
			ui.Column(c).Grow(1).Gap(0).Children(func() {
				novelText(c, p.audioBook.Title, core.TitleLarge).TextColor(t.Text).MaxLines(2)
				vSpace(c, 4)
				author := p.audioBook.Author
				if author == "" {
					author = "未知主播"
				}
				novelText(c, author, core.BodyMedium).TextColor(t.TextMuted).MaxLines(1)
				vSpace(c, 10)
				ui.Row(c).Wrap().Gap(8).Children(func() {
					if p.audioBook.SourceName != "" {
						novelTag(c, t, p.audioBook.SourceName, true)
					}
					novelTag(c, t, fmt.Sprintf("%d 集", len(p.audioChapters)), false)
				})
				if p.audioBook.Intro != "" {
					vSpace(c, 10)
					novelText(c, p.audioBook.Intro, core.BodySmall).TextColor(t.TextMuted).MaxLines(4)
				}
			})
		})
	})
	if len(p.audioChapters) == 0 {
		if !p.audioBusy {
			p.emptyState(c, t, "这个专辑没有可播放章节，所以这里空着。", "返回搜索换一个专辑或主播版本。")
		}
		return
	}
	vSpace(c, 16)
	novelSectionHeader(c, t, core.IconBookmark, "novel-audio-chapters-header", "章节列表", func() {
		novelTag(c, t, fmt.Sprintf("%d 集", len(p.audioChapters)), false)
	})
	vSpace(c, 8)
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(2).PaddingBottom(core.Space16).Children(func() {
			for i, ch := range p.audioChapters {
				chapter := ch
				idx := i
				playing := p.audioSnap.Book.ID == p.audioBook.ID && p.audioSnap.ChapterIndex == idx
				key := fmt.Sprintf("novel-audio-chapter-%d", idx)
				c.Key(key)
				// Catalog-style dense row: h8 v10, r10, selected tint.
				label := fmt.Sprintf("%d. %s", chapter.Index, chapter.Title)
				if chapter.Duration > 0 {
					label += "  ·  " + formatDuration(chapter.Duration)
				}
				btn := ui.Button(c, label).FillWidth().BorderWidth(0).Radius(core.RadiusSM).
					Padding(core.Space10, core.Space8).Transition(core.RowTransition())
				if playing {
					btn = btn.Background(t.Accent.Mix(t.Surface, 0.86)).TextColor(t.Accent)
				} else {
					btn = btn.TextColor(t.Text)
				}
				btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
				btn.OnClick(func() {
					p.mu.Lock()
					book, chapters := p.audioBook, p.audioChapters
					p.mu.Unlock()
					p.playAudioChapter(book, chapters, idx, svc)
				})
			}
		})
	})
}

func (p *Page) audioPlayerBar(c *ui.Context, t *ui.Theme, svc ui.Services) {
	snap := p.audioSnap
	if snap.Chapter.Title == "" && snap.Book.ID == "" {
		return
	}
	title := snap.Chapter.Title
	if title == "" {
		title = snap.Book.Title
	}
	sub := snap.Book.Title
	if sub == "" {
		sub = "已选择章节"
	}
	if snap.Book.Author != "" {
		sub += " · " + snap.Book.Author
	}
	// Mini-player bar: card r20 padding (12,16), matching the tonal cards
	// above. Title/sub on the left, transport controls on the right, then a
	// full-width progress track with elapsed/total time.
	bar := novelCard(c, "novel-audio-player").Padding(core.Space12, core.Space16)
	bar.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			tile := ui.Column(c).Size(40, 40).Radius(core.RadiusMD).
				Background(t.Accent.Mix(t.Background, 0.80)).Center()
			tile.Children(func() {
				c.Key("novel-audio-player-icon")
				ui.Icon(c, core.IconMusic).FontSize(core.IconSM).TextColor(t.Accent)
			})
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				novelText(c, "正在播放："+title, core.TitleSmall).TextColor(t.Text).MaxLines(1)
				novelText(c, sub, core.BodySmall).TextColor(t.TextMuted).MaxLines(1)
			})
			novelText(c, fmt.Sprintf("%s / %s", formatDuration(snap.Position), formatDuration(snap.Duration)),
				core.BodySmall).TextColor(t.TextMuted)
		})
		if snap.Duration > 0 {
			vSpace(c, 10)
			frac := float64(snap.Position) / float64(snap.Duration)
			if frac < 0 {
				frac = 0
			}
			if frac > 1 {
				frac = 1
			}
			c.Key("novel-audio-progress")
			ui.Progress(c, frac).FillWidth()
		}
		vSpace(c, 10)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
			label := "播放"
			if snap.Playing {
				label = "暂停"
			}
			c.Key("novel-audio-prev")
			core.TonalButton(c, "上一集", func() {
				p.playAudioChapter(p.audioBook, p.audioChapters, p.audioSnap.ChapterIndex-1, svc)
			})
			c.Key("novel-audio-toggle")
			core.FilledButton(c, label, func() {
				go func() {
					if pl := p.m.audioPlayer(); pl != nil {
						_ = pl.Toggle(context.Background())
					}
				}()
			})
			c.Key("novel-audio-next")
			core.TonalButton(c, "下一集", func() {
				p.playAudioChapter(p.audioBook, p.audioChapters, p.audioSnap.ChapterIndex+1, svc)
			})
			c.Key("novel-audio-speed")
			speed := ui.Button(c, fmt.Sprintf("倍速 %.1fx", p.audioSpeed)).BorderWidth(1).
				BorderColor(t.Border).Radius(core.RadiusPill).Padding(core.Space8, core.Space12).OnClick(func() {
				p.audioSpeed = nextSpeed(p.audioSpeed)
				go func(s float64) {
					if pl := p.m.audioPlayer(); pl != nil {
						_ = pl.SetSpeed(context.Background(), s)
					}
				}(p.audioSpeed)
			})
			core.ApplyInteraction(speed, speed.Hovered(), speed.Pressed())
		})
	})
}

func (p *Page) runAudioSearch(svc ui.Services) {
	keyword := strings.TrimSpace(p.audioQuery)
	if keyword == "" {
		p.setError("请先输入书名或主播", svc)
		return
	}
	src := p.selectedAudioSource()
	if src == nil {
		p.setError("没有可用的听书源", svc)
		return
	}
	p.mu.Lock()
	p.audioBusy = true
	p.audioErr = ""
	p.mu.Unlock()
	svc.Invalidate()
	p.runJob("audio-search", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobAudioSearch}
		books, err := src.Search(ctx, keyword)
		if err != nil {
			res.audioErr = err.Error()
		}
		res.audioBooks = books
		return res
	})
}

func (p *Page) loadAudioDetail(book audio.Book, svc ui.Services) {
	src := audioSourceByID(p.m.audioSources(), book.SourceID)
	if src == nil {
		src = p.selectedAudioSource()
	}
	if src == nil {
		p.setError("没有可用的听书源", svc)
		return
	}
	p.mu.Lock()
	p.audioBusy = true
	p.audioErr = ""
	p.mu.Unlock()
	svc.Invalidate()
	p.runJob("audio-detail", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobAudioDetail, audioBook: book}
		chapters, err := src.Detail(ctx, book)
		if err != nil {
			res.audioErr = err.Error()
		}
		res.audioChapters = chapters
		return res
	})
}

func (p *Page) playAudioChapter(book audio.Book, chapters []audio.Chapter, index int, svc ui.Services) {
	if index < 0 || index >= len(chapters) {
		return
	}
	src := audioSourceByID(p.m.audioSources(), book.SourceID)
	if src == nil {
		src = p.selectedAudioSource()
	}
	pl := p.m.audioPlayer()
	if pl == nil || src == nil {
		p.setError("音频播放器不可用", svc)
		return
	}
	p.mu.Lock()
	p.audioBook = book
	p.audioChapters = chapters
	p.mu.Unlock()
	go func() {
		if err := pl.PlayChapter(context.Background(), src, book, chapters, index, 0); err != nil {
			p.setError("播放失败："+err.Error(), svc)
			return
		}
		svc.Invalidate()
	}()
}

func nextSpeed(current float64) float64 {
	if current <= 0 {
		current = 1
	}
	next := current + 0.25
	if next > 2.0 {
		return 1.0
	}
	return next
}

func formatDuration(d time.Duration) string {
	if d <= 0 {
		return "00:00"
	}
	total := int(d.Seconds())
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}
