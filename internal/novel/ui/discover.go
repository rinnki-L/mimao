package novelui

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/search"
)

func stateViewsOf(states []*search.SourceState) []sourceStateView {
	out := make([]sourceStateView, 0, len(states))
	for _, st := range states {
		if st == nil {
			continue
		}
		out = append(out, sourceStateView{
			Key: st.Source.Key, Name: st.Source.Name, Err: st.Error,
			Books: len(st.Books), Page: st.Page, Loading: st.Loading,
		})
	}
	return out
}

func truncateRunes(s string, max int) string {
	runes := []rune(strings.TrimSpace(strings.ReplaceAll(s, "\n", " ")))
	if len(runes) <= max {
		return string(runes)
	}
	return string(runes[:max]) + "…"
}

func (p *Page) discoverView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Column(c).FillWidth().FillHeight().Gap(0).Children(func() {
		p.header(c, t, "发现", "跨源搜索 · 结果合并排序")

		// Search row: Expanded filled field (r10) + 10 gap + filled button.
		c.Key("novel-discover-search-row")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			c.Key("novel-discover-input")
			novelInput(c, &p.discoverQuery, "搜索书名", "搜索书名 / 作者 / 书源").
				FillEqually().OnSubmit(func() { p.runSearch(svc) })
			c.Key("novel-discover-search")
			core.FilledButton(c, "搜索", func() { p.runSearch(svc) })
		})
		vSpace(c, 12)

		// Scope bar mirrors _ScopeBar: surfaceContainerHighest-ish r14,
		// padding (14,12,12,12), filter glyph + scope text + sort chips.
		scopeBar := ui.Column(c).FillWidth().Gap(0).Padding(core.Space12, 14).
			Radius(core.RadiusMD).Background(t.SurfacePressed.Mix(t.Background, 0.35))
		scopeBar.Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Icon(c, core.IconSearch).FontSize(core.IconSM).TextColor(t.Accent)
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					novelText(c, "搜索范围："+p.scope.Describe(len(p.sources)), core.BodyMedium).
						TextColor(t.Text)
					novelText(c, "全部启用源 / 指定分组 / 手选源；范围会记住到下次搜索。",
						core.BodySmall).TextColor(t.TextMuted)
				})
				if p.scope.IsNarrowed() {
					c.Key("novel-discover-scope-reset")
					core.TextButton(c, "重置为全部源", func() {
						p.mu.Lock()
						p.scope = search.DefaultScope()
						p.mu.Unlock()
						svc.Invalidate()
					})
				}
			})
			vSpace(c, 8)
			c.Key("novel-discover-scope-row")
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
				c.Key("novel-discover-sort")
				ui.Segmented(c, &p.sortChoice, "相关度", "源权重", "字数").OnChange(func() {
					p.mu.Lock()
					if s := p.m.search(); s != nil && p.discoverRan {
						p.merged = s.Merged(search.SortMode(p.sortChoice))
					}
					p.mu.Unlock()
					svc.Invalidate()
				})
			})
		})
		vSpace(c, 12)

		if p.discoverBusy {
			busyIndicator(c, t, "novel-discover-busy", "正在跨源搜索…")
		}

		if p.discoverErr != "" {
			novelErrorPanel(c, t, "novel-discover-error", "搜索失败："+p.discoverErr,
				"下一步：检查关键词与书源设置，然后重试。", func() {
					c.Key("novel-discover-retry")
					core.TonalButton(c, "重试", func() { p.runSearch(svc) })
				})
			vSpace(c, 12)
		}

		var failed []string
		for _, st := range p.stateViews {
			if st.Err != "" {
				failed = append(failed, st.Name+"："+st.Err)
			}
		}
		if len(p.stateViews) > 0 && len(failed) > 0 {
			novelText(c, fmt.Sprintf("源状态：%d 个失败 / 共 %d 个（%s）", len(failed), len(p.stateViews), joinLimited(failed, 2)),
				core.BodySmall).TextColor(t.Warning)
			vSpace(c, 8)
		}

		if !p.discoverRan {
			if !p.discoverBusy {
				p.emptyState(c, t, "还没有开始搜索，所以这里空着。",
					"在上方输入书名或作者后按回车或点「搜索」；若没有可搜书源，到「我的 → 书源管理」导入并启用书源。")
			}
			return
		}
		if len(p.merged) == 0 {
			if !p.discoverBusy {
				p.emptyState(c, t, "没有找到匹配的书，因为启用的书源都没有返回结果。",
					"换一个更短的关键词，或到「我的 → 书源管理」检查书源是否启用、搜索地址是否有效，再点「搜索」重试。")
			}
			return
		}

		novelText(c, fmt.Sprintf("共 %d 本合并结果（来自 %d 个源）", len(p.merged), len(p.stateViews)),
			core.TitleSmall).TextColor(t.Text)
		vSpace(c, 10)
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Gap(8).PaddingBottom(core.Space24).Children(func() {
				for i, mb := range p.merged {
					idx := i
					book := mb.DisplayBook()
					key := fmt.Sprintf("novel-merged-%d", idx)
					srcInfo := joinStrings(mb.SourceNames())
					if mb.SourceCount() > 1 {
						srcInfo = fmt.Sprintf("%d 个源：%s", mb.SourceCount(), joinLimited(mb.SourceNames(), 3))
					}
					sub := joinDot(book.Author, srcInfo)
					if book.WordCount != "" {
						sub = joinDot(sub, book.WordCount)
					}
					if book.Intro != "" {
						sub = joinDot(sub, truncateRunes(book.Intro, 40))
					}
					// _MergedBookRow: card padding (12,10,8,10); cover 44x64,
					// 12 gap, titleSmall title, bodySmall author, tag wrap.
					card := novelCard(c, key).Padding(core.Space10, core.Space8, core.Space10, core.Space12)
					card.Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(12).Children(func() {
							novelCoverImg(c, t, book.Title, p.coverSrc(book.CoverURL, svc.Invalidate), 44, 64, core.RadiusMD)
							ui.Column(c).Grow(1).Gap(0).Children(func() {
								novelText(c, book.Title, core.TitleSmall).TextColor(t.Text).MaxLines(1)
								vSpace(c, 2)
								author := book.Author
								if author == "" {
									author = "作者未知"
								}
								novelText(c, author, core.BodySmall).TextColor(t.TextMuted).MaxLines(1)
								vSpace(c, 4)
								ui.Row(c).Wrap().Gap(6).Children(func() {
									label := fmt.Sprintf("%d 个源", mb.SourceCount())
									if mb.SourceCount() > 1 {
										label = fmt.Sprintf("%d 个源：%s", mb.SourceCount(), joinLimited(mb.SourceNames(), 3))
									}
									novelTag(c, t, label, mb.SourceCount() > 1)
									if book.Kind != "" {
										novelTag(c, t, strings.Split(book.Kind, ",")[0], false)
									}
									if book.WordCount != "" {
										novelTag(c, t, "字数 "+book.WordCount, false)
									}
								})
								if book.Intro != "" {
									vSpace(c, 4)
									novelText(c, truncateRunes(book.Intro, 40), core.BodySmall).
										TextColor(t.TextMuted).MaxLines(2)
								}
							})
						})
						vSpace(c, 8)
						ui.Row(c).Wrap().Gap(8).Children(func() {
							c.Key(fmt.Sprintf("novel-merged-detail-%d", idx))
							core.TonalButton(c, "查看详情", func() { p.openDetail(book.Ref(), book.Title, svc) })
							c.Key(fmt.Sprintf("novel-merged-collect-%d", idx))
							core.OutlinedButton(c, "加入书架", func() { p.collectSummary(book, svc) })
						})
					})
					_ = sub
					core.ApplyInteraction(card, card.Hovered(), card.Pressed())
				}
				if p.canLoadMore && !p.discoverBusy {
					vSpace(c, 8)
					ui.Row(c).FillWidth().Center().Children(func() {
						c.Key("novel-discover-more")
						core.OutlinedButton(c, "加载更多", func() { p.runSearchMore(svc) })
					})
				}
			})
		})
	})
}

func (p *Page) runSearch(svc ui.Services) {
	keyword := strings.TrimSpace(p.discoverQuery)
	if keyword == "" {
		p.setStatus("请先输入书名或作者再搜索", svc)
		return
	}
	p.mu.Lock()
	p.discoverBusy = true
	p.discoverErr = ""
	p.discoverRan = false
	p.merged = nil
	p.stateViews = nil
	p.canLoadMore = false
	scope := p.scope
	mode := search.SortMode(p.sortChoice)
	p.mu.Unlock()
	svc.Invalidate()

	p.runJob("search", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobSearch, searchRan: true}
		s := p.m.search()
		if s == nil || s.Engine == nil {
			res.err = "搜索会话尚未初始化：重启应用后再试"
			res.searchRan = false
			return res
		}
		all, err := p.m.sourceList(ctx)
		if err != nil {
			res.err = "读取书源失败：" + err.Error()
			res.searchRan = false
			return res
		}
		sources := scope.Select(all)
		if len(sources) == 0 {
			res.err = "没有可搜索的书源：请到「我的 → 书源管理」导入并启用书源（需要搜索地址且类型为文本）"
			res.searchRan = false
			return res
		}
		if err := s.Start(sources, keyword); err != nil {
			res.err = "搜索失败：" + err.Error()
			res.searchRan = false
			return res
		}
		res.merged = s.Merged(mode)
		res.stateViews = stateViewsOf(s.States())
		res.canLoadMore = s.CanLoadMore()
		if st := p.m.store(); st != nil {
			_ = st.AddSearchKeyword(ctx, keyword)
		}
		return res
	})
}

func (p *Page) runSearchMore(svc ui.Services) {
	p.mu.Lock()
	p.discoverBusy = true
	mode := search.SortMode(p.sortChoice)
	p.mu.Unlock()
	svc.Invalidate()

	p.runJob("search", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobSearch, searchRan: true}
		s := p.m.search()
		if s == nil {
			res.err = "搜索会话尚未初始化：重启应用后再试"
			res.searchRan = false
			return res
		}
		_ = s.LoadMore()
		res.merged = s.Merged(mode)
		res.stateViews = stateViewsOf(s.States())
		res.canLoadMore = s.CanLoadMore()
		return res
	})
}
