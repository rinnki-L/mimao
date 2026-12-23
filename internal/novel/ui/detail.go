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
	ui.Column(c).FillWidth().FillHeight().Gap(0).Children(func() {
		// AppBar-like top row (back + 刷新).
		c.Key("novel-detail-top")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).PaddingBottom(core.Space8).Children(func() {
			c.Key("novel-detail-back")
			core.TextButton(c, "← 返回", func() { p.backToSection(svc) })
			ui.Spacer(c).FillEqually()
			c.Key("novel-detail-reload")
			core.TextButton(c, "刷新", func() { p.openDetail(p.detailRef, p.detailTitle, svc) })
		})

		if p.detailLoading {
			busyIndicator(c, t, "novel-detail-loading", "正在加载详情与目录…")
			return
		}
		if p.detailErr != "" {
			novelErrorPanel(c, t, "novel-detail-error", "加载详情失败："+p.detailErr,
				"下一步：确认书源已启用且网络可访问；本地书请确认文件仍存在。", func() {
					c.Key("novel-detail-retry")
					core.FilledButton(c, "重试", func() { p.openDetail(p.detailRef, p.detailTitle, svc) })
					c.Key("novel-detail-error-sources")
					core.OutlinedButton(c, "打开书源管理", func() { p.openScreen(screenSources, svc) })
				})
			return
		}

		d := p.detail
		if d == nil {
			p.emptyState(c, t, "还没有选择书籍，所以详情页是空的。",
				"回到「发现」搜索并打开一本书，或在「书架」点「阅读」。")
			return
		}

		title := d.Title
		if title == "" {
			title = p.detailTitle
		}
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Gap(0).PaddingBottom(core.Space16).Children(func() {
				// _DetailHero: 168px cover (2:3 = 252px), 24 gap, title
				// headlineSmall, 6 gap author, 10 gap tags, 18 gap progress,
				// 20 gap action buttons.
				author := d.Author
				if author == "" {
					author = "作者未知"
				}
				percent := 0
				hasProgress := p.detailProgress != nil
				if hasProgress && p.detailProgress.ChapterCount > 0 {
					percent = clampInt((p.detailProgress.ChapterIndex*100)/p.detailProgress.ChapterCount, 0, 100)
				}
				buildInfo := func(expand bool) {
					info := ui.Column(c).Gap(0)
					if expand {
						info = info.Grow(1)
					}
					info.Children(func() {
						novelText(c, title, core.HeadlineSmall).TextColor(t.Text)
						vSpace(c, 6)
						novelText(c, author, core.BodyMedium).TextColor(t.TextMuted)
						vSpace(c, 10)
						ui.Row(c).Wrap().Gap(8).Children(func() {
							status := "未收藏"
							if p.detailCollected {
								status = "已收藏"
							}
							novelTag(c, t, status, p.detailCollected)
							if d.Kind != "" {
								novelTag(c, t, d.Kind, false)
							}
							if d.WordCount != "" {
								novelTag(c, t, "字数 "+d.WordCount, false)
							}
						})
						vSpace(c, 18)
						if p.detailProgress != nil {
							novelText(c, "阅读进度："+models.ProgressText(p.detailProgress.ChapterIndex, p.detailProgress.ChapterCount),
								core.BodyMedium).TextColor(t.Text).
								ContentTransition(ui.ContentTransition{Numeric: true}).
								Key("novel-detail-progress")
							vSpace(c, 8)
							ui.Progress(c, float64(percent)/100).FillWidth()
						} else {
							novelText(c, "还没有阅读进度", core.BodySmall).TextColor(t.TextMuted)
						}
						if d.LatestChapter != "" {
							vSpace(c, 10)
							novelText(c, "最新："+d.LatestChapter, core.BodySmall).TextColor(t.TextMuted)
						}
						vSpace(c, 20)
						c.Key("novel-detail-actions")
						ui.Row(c).FillWidth().Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
							readLabel := "开始阅读"
							if p.detailProgress != nil && p.detailProgress.ChapterIndex > 0 && len(d.Chapters) > 0 {
								idx := clampInt(p.detailProgress.ChapterIndex-1, 0, len(d.Chapters)-1)
								readLabel = fmt.Sprintf("继续阅读（第 %d 章）", idx+1)
							}
							c.Key("novel-detail-read")
							readBtn := core.FilledButton(c, readLabel, func() {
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
							readBtn.Disabled(len(d.Chapters) == 0)
							if p.detailCollected {
								c.Key("novel-detail-uncollect")
								core.TonalButton(c, "移出书架", func() {
									ref := d.Ref
									bookTitle := d.Title
									p.setConfirm(&confirmState{
										title:  "移出书架？",
										detail: "《" + bookTitle + "》会从书架移除，阅读记录仍保留。",
										action: func() { p.uncollect(ref, svc) },
									}, svc)
								})
							} else {
								c.Key("novel-detail-collect")
								core.TonalButton(c, "加入书架", func() { p.collectSummary(d.Summary(), svc) })
							}
						})
					})
				}
				contentW := novelContentWidth(c, 980)
				if contentW < 640 {
					ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(0).Children(func() {
						novelCoverImg(c, t, title, p.coverSrc(d.CoverURL, svc.Invalidate), 168, 252, core.RadiusMD)
						vSpace(c, 18)
						buildInfo(false)
					})
				} else {
					ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(24).Children(func() {
						novelCoverImg(c, t, title, p.coverSrc(d.CoverURL, svc.Invalidate), 168, 252, core.RadiusMD)
						buildInfo(true)
					})
				}

				if d.Intro != "" {
					vSpace(c, 16)
					intro := novelCard(c, "novel-detail-intro")
					intro.Children(func() {
						novelSectionHeader(c, t, core.IconBook, "", "简介", nil)
						vSpace(c, 10)
						novelText(c, d.Intro, core.BodyMedium).TextColor(t.Text)
					})
				}

				vSpace(c, 20)
				progressCard := novelCard(c, "novel-detail-history")
				progressCard.Children(func() {
					novelSectionHeader(c, t, core.IconHistory, "", "本地阅读记录", nil)
					vSpace(c, 12)
					if p.detailProgress == nil {
						novelText(c, "这本书还没有阅读记录。开始阅读后，章节进度会出现在这里。",
							core.BodySmall).TextColor(t.TextMuted)
					} else {
						ui.Row(c).Wrap().Gap(28).Children(func() {
							stat := func(label, value string) {
								ui.Column(c).Gap(2).Children(func() {
									novelText(c, label, core.LabelSmall).TextColor(t.TextMuted)
									novelText(c, value, core.BodyMedium).TextColor(t.Text)
								})
							}
							ch := "未知"
							if p.detailProgress.ChapterCount > 0 {
								ch = fmt.Sprintf("%d / %d", p.detailProgress.ChapterIndex, p.detailProgress.ChapterCount)
							}
							stat("章节", ch)
							stat("进度", models.ProgressText(p.detailProgress.ChapterIndex, p.detailProgress.ChapterCount))
						})
					}
				})

				vSpace(c, 16)
				// _TocCard: section header "目录 · N 章" (copy keeps
				// "目录（N 章）"), dense rows h8 v10, 46px index column.
				toc := novelCard(c, "novel-detail-toc")
				toc.Children(func() {
					novelSectionHeader(c, t, core.IconPlaylist, "",
						fmt.Sprintf("目录（%d 章）", len(d.Chapters)), nil)
					vSpace(c, 8)
					if len(d.Chapters) == 0 {
						novelText(c, "目录为空，因为书源没有返回章节列表。", core.BodySmall).TextColor(t.TextMuted)
						novelText(c, "下一步：点上方「刷新」重试；仍为空时到「我的 → 书源管理」检查该源的目录规则。",
							core.BodySmall).TextColor(t.TextMuted)
					} else {
						ui.Column(c).FillWidth().Gap(0).Children(func() {
							for i, ch := range d.Chapters {
								idx := i
								chapter := ch
								c.Key(fmt.Sprintf("novel-chapter-%d", idx))
								selected := p.detailProgress != nil && p.detailProgress.ChapterIndex == idx+1
								row := ui.Button(c, "").FillWidth().BorderWidth(0).Radius(core.RadiusSM).
									Padding(core.Space10, core.Space8).Transition(core.RowTransition()).OnClick(func() { p.startReading(idx, svc) })
								bg := ui.Transparent
								if selected {
									bg = t.Accent.Mix(t.Surface, 0.86)
								}
								row = row.Background(core.AnimatedColor(row, "novel-chapter-bg", bg))
								row = row.Children(func() {
									ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(0).Children(func() {
										ui.Column(c).Width(46).Children(func() {
											color := t.TextMuted
											if selected {
												color = t.Accent
											}
											novelText(c, fmt.Sprintf("%d", idx+1), core.BodySmall).TextColor(color)
										})
										titleColor := t.Text
										if selected {
											titleColor = t.Accent
										}
										e := novelText(c, chapter.Title, core.BodyMedium).TextColor(titleColor).Grow(1)
										if chapter.IsVolume {
											e = e.Bold()
										}
										if chapter.IsVip {
											core.Text(c, "VIP", core.LabelSmall).TextColor(t.TextMuted)
										}
									})
								})
								core.ApplyInteraction(row, row.Hovered(), row.Pressed())
							}
						})
					}
				})
			})
		})
	})
}
