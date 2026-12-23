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
	bentoScroll(c, func(w float32) {
		p.header(c, t, "novel-header-audio", "听书", "飞鸟听书源 · 搜索、章节与音频播放")

		srcs := p.m.audioSources()
		if len(srcs) == 0 {
			p.emptyState(c, t, "novel-audio-empty-source", w, 8,
				"听书源没有加载，所以这里空着。",
				"检查小说模块是否初始化成功；听书源随模块一起创建，不需要额外配置。")
			return
		}

		searchCard := core.BentoCard(c, "novel-audio-search-row", w, 12)
		searchCard.Children(func() {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				c.Key("novel-audio-input")
				ui.TextInput(c, &p.audioQuery).Label("搜索书名").Placeholder("输入书名或主播").
					FillEqually().OnSubmit(func() { p.runAudioSearch(svc) })
				c.Key("novel-audio-search")
				btn := ui.PrimaryButton(c, "搜索").OnClick(func() { p.runAudioSearch(svc) })
				core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
			})
		})

		if len(srcs) > 1 {
			sourceCard := core.BentoCard(c, "novel-audio-sources", w, 12)
			sourceCard.Children(func() {
				ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
					for i, src := range srcs {
						idx := i
						s := src
						selected := p.audioSource == idx
						label := s.Name()
						if selected {
							label = "● " + label
						}
						b := ui.Button(c, label)
						if selected {
							b = b.Background(t.Accent).TextColor(t.AccentText)
						}
						b = core.ApplyInteraction(b, b.Hovered(), b.Pressed())
						b.OnClick(func() {
							p.mu.Lock()
							p.audioSource = idx
							p.audioStage = 0
							p.audioErr = ""
							p.mu.Unlock()
							svc.Invalidate()
						})
					}
				})
			})
		}

		if p.audioBusy {
			busyCard := core.BentoCard(c, "novel-audio-busy-card", w, 12)
			busyCard.Children(func() {
				busyIndicator(c, t, "novel-audio-busy", "正在请求听书源…")
			})
		}
		if p.audioErr != "" {
			errCard := core.BentoCard(c, "novel-audio-error", w, 12).BorderColor(t.Danger)
			errCard.Children(func() {
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, "听书失败："+p.audioErr).TextColor(t.Danger)
					ui.Text(c, "下一步：换一个关键词或换一个听书源后重试。").TextColor(t.TextMuted)
				})
			})
		}

		if p.audioStage == 0 {
			p.audioResults(c, t, w, svc)
		} else {
			p.audioChaptersView(c, t, w, svc)
		}

		p.audioPlayerBar(c, t, w, svc)
	})
}

func (p *Page) audioResults(c *ui.Context, t *ui.Theme, w float32, svc ui.Services) {
	if len(p.audioBooks) == 0 {
		if !p.audioBusy && p.audioErr == "" {
			p.emptyState(c, t, "novel-audio-empty", w, 8,
				"还没有搜索结果，所以这里空着。",
				"在上方输入书名或主播后按回车或点「搜索」。当前内置的是小博听书（博看有声）的公开接口，免费专辑可直接试听。")
		}
		return
	}
	bentoPlainText(c, w, fmt.Sprintf("共 %d 个结果", len(p.audioBooks))).TextColor(t.TextMuted)
	for i, book := range p.audioBooks {
		b := book
		idx := i
		key := fmt.Sprintf("novel-audio-book-%d", idx)
		card := core.BentoAccentCard(c, key, w, 6, core.BentoModuleColor(idx+1, t.Accent)).OnClick(func() {
			p.loadAudioDetail(b, svc)
		})
		card.Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, b.Title).Bold().Grow(1)
				if b.SourceName != "" {
					ui.Badge(c, b.SourceName)
				}
			})
			sub := b.Author
			if sub == "" {
				sub = "未知主播"
			}
			if b.ChapterCount > 0 {
				sub = fmt.Sprintf("%s · %d 集", sub, b.ChapterCount)
			}
			ui.Text(c, sub).FontSize(12).TextColor(t.TextMuted)
		})
		core.ApplyInteraction(card, card.Hovered(), card.Pressed())
	}
}

func (p *Page) audioChaptersView(c *ui.Context, t *ui.Theme, w float32, svc ui.Services) {
	if p.audioBook.ID == "" {
		return
	}
	head := core.BentoAccentCard(c, "novel-audio-book-head", w, 12, t.Accent)
	head.Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			c.Key("novel-audio-back")
			b := ui.Button(c, "← 返回搜索").OnClick(func() {
				p.mu.Lock()
				p.audioStage = 0
				p.audioErr = ""
				p.mu.Unlock()
				svc.Invalidate()
			})
			core.ApplyInteraction(b, b.Hovered(), b.Pressed())
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Text(c, p.audioBook.Title).FontSize(18).Bold()
				author := p.audioBook.Author
				if author == "" {
					author = "未知主播"
				}
				if p.audioBook.SourceName != "" {
					author += " · " + p.audioBook.SourceName
				}
				ui.Text(c, author).FontSize(12).TextColor(t.TextMuted)
			})
		})
		if p.audioBook.Intro != "" {
			ui.Text(c, p.audioBook.Intro).FontSize(12).TextColor(t.TextMuted)
		}
	})
	if len(p.audioChapters) == 0 {
		if !p.audioBusy {
			p.emptyState(c, t, "novel-audio-empty-chapters", w, 8,
				"这个专辑没有可播放章节，所以这里空着。", "返回搜索换一个专辑或主播版本。")
		}
		return
	}
	bentoPlainText(c, w, fmt.Sprintf("共 %d 集", len(p.audioChapters))).TextColor(t.TextMuted)
	for i, ch := range p.audioChapters {
		chapter := ch
		idx := i
		selected := p.audioSnap.Book.ID == p.audioBook.ID && p.audioSnap.ChapterIndex == idx
		key := fmt.Sprintf("novel-audio-chapter-%d", idx)
		var card ui.Element
		if selected {
			card = core.BentoAccentCard(c, key, w, 6, t.Accent)
		} else {
			card = core.BentoCard(c, key, w, 6)
		}
		card = card.OnClick(func() {
			p.mu.Lock()
			book, chapters := p.audioBook, p.audioChapters
			p.mu.Unlock()
			p.playAudioChapter(book, chapters, idx, svc)
		})
		card.Children(func() {
			ui.Text(c, fmt.Sprintf("%d. %s", chapter.Index, chapter.Title))
		})
		core.ApplyInteraction(card, card.Hovered(), card.Pressed())
	}
}

func (p *Page) audioPlayerBar(c *ui.Context, t *ui.Theme, w float32, svc ui.Services) {
	snap := p.audioSnap
	if snap.Chapter.Title == "" && snap.Book.ID == "" {
		return
	}
	title := snap.Chapter.Title
	if title == "" {
		title = snap.Book.Title
	}
	card := core.BentoAccentCard(c, "novel-audio-player", w, 12, t.Accent)
	card.Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Text(c, "正在播放："+title).Bold()
				ui.Text(c, fmt.Sprintf("%s / %s", formatDuration(snap.Position), formatDuration(snap.Duration))).
					FontSize(12).TextColor(t.TextMuted)
			})
			c.Key("novel-audio-prev")
			prev := ui.Button(c, "上一集").OnClick(func() {
				p.playAudioChapter(p.audioBook, p.audioChapters, p.audioSnap.ChapterIndex-1, svc)
			})
			core.ApplyInteraction(prev, prev.Hovered(), prev.Pressed())
			c.Key("novel-audio-toggle")
			label := "播放"
			if snap.Playing {
				label = "暂停"
			}
			toggle := ui.PrimaryButton(c, label).OnClick(func() {
				go func() {
					if pl := p.m.audioPlayer(); pl != nil {
						_ = pl.Toggle(context.Background())
					}
				}()
			})
			core.ApplyInteraction(toggle, toggle.Hovered(), toggle.Pressed())
			c.Key("novel-audio-next")
			next := ui.Button(c, "下一集").OnClick(func() {
				p.playAudioChapter(p.audioBook, p.audioChapters, p.audioSnap.ChapterIndex+1, svc)
			})
			core.ApplyInteraction(next, next.Hovered(), next.Pressed())
			c.Key("novel-audio-speed")
			speed := ui.Button(c, fmt.Sprintf("%.1fx", p.audioSpeed)).OnClick(func() {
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
			ui.Progress(c, frac)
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
