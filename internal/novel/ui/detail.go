package novelui

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/models"
)

func (p *Page) openBook(ref models.Ref, title string, svc ui.Services) {
	p.openDetail(ref, title, svc)
}

func (p *Page) openDetail(ref models.Ref, titleHint string, svc ui.Services) {
	p.mu.Lock()
	p.detailRef = ref
	p.detailTitle = titleHint
	p.detail = nil
	p.detailSummary = models.Summary{}
	p.detailCollected = false
	p.detailProgress = nil
	p.detailErr = ""
	p.detailLoading = true
	p.screen = screenDetail
	p.cancelJobGroupLocked("detail")
	p.mu.Unlock()
	svc.Invalidate()

	p.runJob("detail", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobDetail}
		src, _, err := p.sourceFor(ctx, ref.SourceKey)
		if err != nil {
			res.err = err.Error()
			return res
		}
		eng := p.m.engine()
		if eng == nil {
			res.err = "小说引擎尚未初始化：重启应用后再试"
			return res
		}
		detail, err := eng.BookDetail(ctx, src, ref, titleHint, "")
		if err != nil {
			res.err = err.Error()
			return res
		}
		res.detail = &detail
		res.detailSummary = detail.Summary()
		if st := p.m.store(); st != nil {
			_ = st.SaveBook(ctx, res.detailSummary, detail.Chapters)
			if rows, lerr := st.ListShelf(ctx); lerr == nil {
				for _, row := range rows {
					if row.Book.ID == ref.ID && row.Book.SourceKey == ref.SourceKey {
						res.detailCollected = true
						break
					}
				}
			}
			if h, herr := st.History(ctx, ref); herr == nil {
				res.history = h
			}
		}
		return res
	})
}

func (p *Page) collectSummary(summary models.Summary, svc ui.Services) {
	if summary.ID == "" || summary.SourceKey == "" {
		p.setError("加入书架失败：缺少书籍标识（书源可能未正确解析）", svc)
		return
	}
	st := p.m.store()
	p.runJob("collect", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobCollect, status: "已加入书架：《" + summary.Title + "》"}
		if st == nil {
			res.err = "加入书架失败：小说数据库尚未初始化"
			return res
		}
		if err := st.Collect(ctx, summary, "", "", ""); err != nil {
			res.err = "加入书架失败：" + err.Error()
			return res
		}
		res.detailCollected = true
		if rows, err := st.ListShelf(ctx); err == nil {
			res.shelf = rows
		}
		if hist, err := st.ListHistory(ctx, 0); err == nil {
			res.progress = indexHistory(hist)
		}
		return res
	})
}

func (p *Page) detailView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	bentoScroll(c, func(w float32) {
		topCard := core.BentoCard(c, "novel-detail-top", w, 12)
		topCard.Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				c.Key("novel-detail-back")
				ui.Button(c, "← 返回").OnClick(func() { p.backToSection(svc) })
				ui.Spacer(c).FillEqually()
				c.Key("novel-detail-reload")
				ui.Button(c, "刷新").OnClick(func() { p.openDetail(p.detailRef, p.detailTitle, svc) })
			})
		})

		if p.detailLoading {
			loadCard := core.BentoCard(c, "novel-detail-loading-card", w, 12)
			loadCard.Children(func() {
				busyIndicator(c, t, "novel-detail-loading", "正在加载详情与目录…")
			})
			return
		}
		if p.detailErr != "" {
			errCard := core.BentoCard(c, "novel-detail-error", w, 12).BorderColor(t.Danger)
			errCard.Children(func() {
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					ui.Text(c, "加载详情失败："+p.detailErr).TextColor(t.Danger)
					ui.Text(c, "下一步：确认书源已启用且网络可访问；本地书请确认文件仍存在。").TextColor(t.TextMuted)
					ui.Row(c).Wrap().Gap(8).Children(func() {
						c.Key("novel-detail-retry")
						retry := ui.PrimaryButton(c, "重试").OnClick(func() { p.openDetail(p.detailRef, p.detailTitle, svc) })
						core.ApplyInteraction(retry, retry.Hovered(), retry.Pressed())
						c.Key("novel-detail-error-sources")
						sourcesBtn := ui.Button(c, "打开书源管理").OnClick(func() { p.openScreen(screenSources, svc) })
						core.ApplyInteraction(sourcesBtn, sourcesBtn.Hovered(), sourcesBtn.Pressed())
					})
				})
			})
			return
		}

		d := p.detail
		if d == nil {
			p.emptyState(c, t, "novel-detail-empty", w, 8,
				"还没有选择书籍，所以详情页是空的。",
				"回到「发现」搜索并打开一本书，或在「书架」点「阅读」。")
			return
		}

		title := d.Title
		if title == "" {
			title = p.detailTitle
		}
		meta := joinDot(d.Author, d.Kind)
		if d.WordCount != "" {
			meta = joinDot(meta, "字数 "+d.WordCount)
		}
		if d.LatestChapter != "" {
			meta = joinDot(meta, "最新："+d.LatestChapter)
		}
		hero := core.BentoAccentCard(c, "novel-detail-hero", w, 8, t.Accent)
		hero.Children(func() {
			ui.Text(c, title).FontSize(22).Bold()
			if meta != "" {
				ui.Text(c, meta).TextColor(t.TextMuted)
			}
			if d.Intro != "" {
				intro := ui.Column(c).Key("novel-detail-intro").FillWidth().Padding(10, 12).Radius(core.RadiusMD).
					Background(t.Surface).BorderWidth(1).BorderColor(t.Border).
					Transition(core.PanelTransition())
				intro.Children(func() {
					ui.Text(c, d.Intro)
				})
			}
		})

		actions := core.BentoCard(c, "novel-detail-actions", w, 4)
		actions.Children(func() {
			if p.detailProgress != nil {
				c.Key("novel-detail-progress")
				ui.Text(c, "阅读进度："+models.ProgressText(p.detailProgress.ChapterIndex, p.detailProgress.ChapterCount)).
					FontSize(12).TextColor(t.TextMuted).
					ContentTransition(ui.ContentTransition{Numeric: true})
			}
			ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
				readLabel := "开始阅读"
				if p.detailProgress != nil && p.detailProgress.ChapterIndex > 0 && len(d.Chapters) > 0 {
					idx := clampInt(p.detailProgress.ChapterIndex-1, 0, len(d.Chapters)-1)
					readLabel = fmt.Sprintf("继续阅读（第 %d 章）", idx+1)
				}
				c.Key("novel-detail-read")
				readBtn := ui.PrimaryButton(c, readLabel).Disabled(len(d.Chapters) == 0).OnClick(func() {
					if len(d.Chapters) == 0 {
						p.setError("这本书没有可阅读的章节：请刷新详情或检查书源目录规则", svc)
						return
					}
					idx := 0
					if p.detailProgress != nil && p.detailProgress.ChapterIndex > 0 {
						idx = clampInt(p.detailProgress.ChapterIndex-1, 0, len(d.Chapters)-1)
					}
					p.startReading(idx, svc)
				})
				core.ApplyInteraction(readBtn, readBtn.Hovered(), readBtn.Pressed())
				if p.detailCollected {
					c.Key("novel-detail-uncollect")
					uncollectBtn := ui.Button(c, "移出书架").OnClick(func() {
						ref := d.Ref
						bookTitle := d.Title
						p.setConfirm(&confirmState{
							title:  "移出书架？",
							detail: "《" + bookTitle + "》会从书架移除，阅读记录仍保留。",
							action: func() { p.uncollect(ref, svc) },
						}, svc)
					})
					core.ApplyInteraction(uncollectBtn, uncollectBtn.Hovered(), uncollectBtn.Pressed())
				} else {
					c.Key("novel-detail-collect")
					collectBtn := ui.Button(c, "加入书架").OnClick(func() { p.collectSummary(d.Summary(), svc) })
					core.ApplyInteraction(collectBtn, collectBtn.Hovered(), collectBtn.Pressed())
				}
			})
		})

		bentoPlainText(c, w, fmt.Sprintf("目录（%d 章）", len(d.Chapters))).Bold()
		if len(d.Chapters) == 0 {
			p.emptyState(c, t, "novel-detail-empty-toc", w, 8,
				"目录为空，因为书源没有返回章节列表。",
				"点上方「刷新」重试；仍为空时到「我的 → 书源管理」检查该源的目录规则。")
			return
		}
		for i, ch := range d.Chapters {
			idx := i
			chapter := ch
			key := fmt.Sprintf("novel-chapter-%d", idx)
			selected := p.detailProgress != nil && p.detailProgress.ChapterIndex == idx+1
			var chapterCard ui.Element
			if selected {
				chapterCard = core.BentoAccentCard(c, key, w, 6, t.Accent)
			} else {
				chapterCard = core.BentoCard(c, key, w, 6)
			}
			chapterCard = chapterCard.OnClick(func() { p.startReading(idx, svc) })
			chapterCard.Children(func() {
				ui.Text(c, chapter.Title)
			})
			core.ApplyInteraction(chapterCard, chapterCard.Hovered(), chapterCard.Pressed())
		}
	})
}
