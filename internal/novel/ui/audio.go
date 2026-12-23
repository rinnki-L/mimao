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
		p.header(c, t, "听书", "飞鸟听书源 · 搜索、章节与音频播放")
		if len(srcs) == 0 {
			p.emptyState(c, t,
				"听书源没有加载，所以这里空着。",
				"检查小说模块是否初始化成功；听书源随模块一起创建，不需要额外配置。")
			return
		}

		// Search page row: filled r10 field + 10 gap + filled search button.
		c.Key("novel-audio-search-row")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			c.Key("novel-audio-input")
			novelInput(c, &p.audioQuery, "搜索书名", "输入书名或主播").
				FillEqually().OnSubmit(func() { p.runAudioSearch(svc) })
			c.Key("novel-audio-search")
			core.FilledButton(c, "搜索", func() { p.runAudioSearch(svc) })
		})

		if len(srcs) > 1 {
			vSpace(c, 10)
			c.Key("novel-audio-sources")
			ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
				for i, src := range srcs {
					idx := i
					s := src
					selected := p.audioSource == idx
					label := s.Name()
					if selected {
						label = "● " + label
					}
					btn := ui.Button(c, label).BorderWidth(0).Radius(core.RadiusPill).Padding(core.Space8, core.Space16)
					bg := t.SurfacePressed
					if selected {
						bg = t.Accent
					}
					btn = btn.Background(core.AnimatedColor(btn, "novel-audio-source-bg", bg))
					if selected {
						btn = btn.TextColor(t.AccentText)
					}
					btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
					btn.OnClick(func() {
						p.mu.Lock()
						p.audioSource = idx
						p.audioStage = 0
						p.audioErr = ""
						p.mu.Unlock()
						svc.Invalidate()
					})
				}
			})
		}
		vSpace(c, 12)

		if p.audioBusy {
			busyIndicator(c, t, "novel-audio-busy", "正在请求听书源…")
		}
		if p.audioErr != "" {
			novelErrorPanel(c, t, "novel-audio-error", "听书失败："+p.audioErr,
				"下一步：换一个关键词或换一个听书源后重试。", nil)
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
				"在上方输入书名或主播后按回车或点「搜索」。当前内置的是小博听书（博看有声）的公开接口，免费专辑可直接试听。")
		}
		return
	}
	novelText(c, fmt.Sprintf("共 %d 个结果", len(p.audioBooks)), core.TitleSmall).TextColor(t.Text)
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(8).PaddingBottom(core.Space12).Children(func() {
			for i, book := range p.audioBooks {
				b := book
				idx := i
				key := fmt.Sprintf("novel-audio-book-%d", idx)
				// Result row mirrors merged-book row: card padding
				// (12,10,8,10), cover 44x64, 12 gap, titleSmall + tags.
				card := novelCard(c, key).Padding(core.Space10, core.Space8, core.Space10, core.Space12).OnClick(func() {
					p.loadAudioDetail(b, svc)
				})
				card.Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(12).Children(func() {
						novelCoverImg(c, t, b.Title, p.coverSrc(b.CoverURL, svc.Invalidate), 44, 64, core.RadiusMD)
						ui.Column(c).Grow(1).Gap(0).Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
								novelText(c, b.Title, core.TitleSmall).TextColor(t.Text).Grow(1).MaxLines(1)
								if b.SourceName != "" {
									novelTag(c, t, b.SourceName, false)
								}
							})
							vSpace(c, 2)
							sub := b.Author
							if sub == "" {
								sub = "未知主播"
							}
							novelText(c, sub, core.BodySmall).TextColor(t.TextMuted).MaxLines(1)
							if b.ChapterCount > 0 {
								vSpace(c, 4)
								novelTag(c, t, fmt.Sprintf("%d 集", b.ChapterCount), false)
							}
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
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		c.Key("novel-audio-back")
		core.TextButton(c, "← 返回搜索", func() {
			p.mu.Lock()
			p.audioStage = 0
			p.audioErr = ""
			p.mu.Unlock()
			svc.Invalidate()
		})
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			novelText(c, p.audioBook.Title, core.TitleLarge).TextColor(t.Text)
			author := p.audioBook.Author
			if author == "" {
				author = "未知主播"
			}
			if p.audioBook.SourceName != "" {
				author += " · " + p.audioBook.SourceName
			}
			novelText(c, author, core.BodySmall).TextColor(t.TextMuted)
		})
	})
	if p.audioBook.Intro != "" {
		vSpace(c, 6)
		novelText(c, p.audioBook.Intro, core.BodySmall).TextColor(t.TextMuted)
	}
	if len(p.audioChapters) == 0 {
		if !p.audioBusy {
			p.emptyState(c, t, "这个专辑没有可播放章节，所以这里空着。", "返回搜索换一个专辑或主播版本。")
		}
		return
	}
	vSpace(c, 10)
	novelText(c, fmt.Sprintf("共 %d 集", len(p.audioChapters)), core.TitleSmall).TextColor(t.Text)
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(2).PaddingBottom(core.Space12).Children(func() {
			for i, ch := range p.audioChapters {
				chapter := ch
				idx := i
				selected := p.audioSnap.Book.ID == p.audioBook.ID && p.audioSnap.ChapterIndex == idx
				key := fmt.Sprintf("novel-audio-chapter-%d", idx)
				c.Key(key)
				// Catalog-style dense row: h8 v10, r10, selected tint.
				label := fmt.Sprintf("%d. %s", chapter.Index, chapter.Title)
				btn := ui.Button(c, label).FillWidth().BorderWidth(0).Radius(core.RadiusSM).
					Padding(core.Space10, core.Space8).Transition(core.RowTransition())
				if selected {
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
	// Mini-player bar: card r20 padding (12,16), 10 gap.
	bar := novelCard(c, "novel-audio-player").Padding(core.Space12, core.Space16)
	bar.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				novelText(c, "正在播放："+title, core.TitleSmall).TextColor(t.Text).MaxLines(1)
				novelText(c, fmt.Sprintf("%s / %s", formatDuration(snap.Position), formatDuration(snap.Duration)),
					core.BodySmall).TextColor(t.TextMuted)
			})
			c.Key("novel-audio-prev")
			core.TextButton(c, "上一集", func() {
				p.playAudioChapter(p.audioBook, p.audioChapters, p.audioSnap.ChapterIndex-1, svc)
			})
			c.Key("novel-audio-toggle")
			label := "播放"
			if snap.Playing {
				label = "暂停"
			}
			core.FilledButton(c, label, func() {
				go func() {
					if pl := p.m.audioPlayer(); pl != nil {
						_ = pl.Toggle(context.Background())
					}
				}()
			})
			c.Key("novel-audio-next")
			core.TextButton(c, "下一集", func() {
				p.playAudioChapter(p.audioBook, p.audioChapters, p.audioSnap.ChapterIndex+1, svc)
			})
			c.Key("novel-audio-speed")
			speed := ui.Button(c, fmt.Sprintf("%.1fx", p.audioSpeed)).BorderWidth(1).
				BorderColor(t.Border).Radius(core.RadiusPill).Padding(core.Space6, core.Space12).OnClick(func() {
				p.audioSpeed = nextSpeed(p.audioSpeed)
				go func(s float64) {
					if pl := p.m.audioPlayer(); pl != nil {
						_ = pl.SetSpeed(context.Background(), s)
					}
				}(p.audioSpeed)
			})
			core.ApplyInteraction(speed, speed.Hovered(), speed.Pressed())
		})
		if snap.Duration > 0 {
			frac := float64(snap.Position) / float64(snap.Duration)
			if frac < 0 {
				frac = 0
			}
			if frac > 1 {
				frac = 1
			}
			ui.Progress(c, frac).FillWidth()
		}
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
