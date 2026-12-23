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
	bentoScroll(c, func(w float32) {
		p.header(c, t, "novel-header-discover", "发现", "跨源搜索 · 结果合并排序")

		searchCard := core.BentoCard(c, "novel-discover-search-row", w, 12)
		searchCard.Children(func() {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				c.Key("novel-discover-input")
				ui.TextInput(c, &p.discoverQuery).Label("搜索书名").Placeholder("输入书名或作者").
					FillEqually().OnSubmit(func() { p.runSearch(svc) })
				c.Key("novel-discover-search")
				ui.PrimaryButton(c, "搜索").OnClick(func() { p.runSearch(svc) })
			})
		})

		scopeCard := core.BentoCard(c, "novel-discover-scope-row", w, 12)
		scopeCard.Children(func() {
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, "搜索范围："+p.scope.Describe(len(p.sources))).TextColor(t.TextMuted)
				if p.scope.IsNarrowed() {
					c.Key("novel-discover-scope-reset")
					ui.Button(c, "重置为全部源").OnClick(func() {
						p.mu.Lock()
						p.scope = search.DefaultScope()
						p.mu.Unlock()
						svc.Invalidate()
					})
				}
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

		if p.discoverBusy {
			busyCard := core.BentoCard(c, "novel-discover-busy-card", w, 12)
			busyCard.Children(func() {
				busyIndicator(c, t, "novel-discover-busy", "正在跨源搜索…")
			})
		}

		if p.discoverErr != "" {
			errCard := core.BentoCard(c, "novel-discover-error", w, 12).BorderColor(t.Danger)
			errCard.Children(func() {
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, "搜索失败："+p.discoverErr).TextColor(t.Danger)
					ui.Text(c, "下一步：检查关键词与书源设置，然后重试。").TextColor(t.TextMuted)
					c.Key("novel-discover-retry")
					retry := ui.Button(c, "重试").OnClick(func() { p.runSearch(svc) })
					core.ApplyInteraction(retry, retry.Hovered(), retry.Pressed())
				})
			})
		}

		var failed []string
		for _, st := range p.stateViews {
			if st.Err != "" {
				failed = append(failed, st.Name+"："+st.Err)
			}
		}
		if len(p.stateViews) > 0 && len(failed) > 0 {
			statusCard := core.BentoCard(c, "novel-discover-source-status", w, 12)
			statusCard.Children(func() {
				ui.Text(c, fmt.Sprintf("源状态：%d 个失败 / 共 %d 个（%s）", len(failed), len(p.stateViews), joinLimited(failed, 2))).
					FontSize(12).TextColor(t.Warning)
			})
		}

		if !p.discoverRan {
			if !p.discoverBusy {
				p.emptyState(c, t, "novel-discover-empty", w, 8, "还没有开始搜索，所以这里空着。",
					"在上方输入书名或作者后按回车或点「搜索」；若没有可搜书源，到「我的 → 书源管理」导入并启用书源。")
			}
			return
		}
		if len(p.merged) == 0 {
			if !p.discoverBusy {
				p.emptyState(c, t, "novel-discover-no-result", w, 8,
					"没有找到匹配的书，因为启用的书源都没有返回结果。",
					"换一个更短的关键词，或到「我的 → 书源管理」检查书源是否启用、搜索地址是否有效，再点「搜索」重试。")
			}
			return
		}

		bentoPlainText(c, w, fmt.Sprintf("共 %d 本合并结果（来自 %d 个源）", len(p.merged), len(p.stateViews))).TextColor(t.TextMuted)
		for i, mb := range p.merged {
			idx := i
			book := mb.DisplayBook()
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
			card := core.BentoAccentCard(c, fmt.Sprintf("novel-merged-%d", idx), w, 6,
				core.BentoModuleColor(idx+1, t.Accent))
			card.Children(func() {
				ui.Text(c, book.Title).Bold()
				if sub != "" {
					ui.Text(c, sub).FontSize(12).TextColor(t.TextMuted)
				}
				ui.Row(c).Wrap().Gap(8).Children(func() {
					c.Key(fmt.Sprintf("novel-merged-detail-%d", idx))
					detailBtn := ui.PrimaryButton(c, "查看详情").OnClick(func() { p.openDetail(book.Ref(), book.Title, svc) })
					core.ApplyInteraction(detailBtn, detailBtn.Hovered(), detailBtn.Pressed())
					c.Key(fmt.Sprintf("novel-merged-collect-%d", idx))
					collectBtn := ui.Button(c, "加入书架").OnClick(func() { p.collectSummary(book, svc) })
					core.ApplyInteraction(collectBtn, collectBtn.Hovered(), collectBtn.Pressed())
				})
			})
			core.ApplyInteraction(card, card.Hovered(), card.Pressed())
		}
		if p.canLoadMore && !p.discoverBusy {
			moreCard := core.BentoCard(c, "novel-discover-more-card", w, 12)
			moreCard.Children(func() {
				c.Key("novel-discover-more")
				more := ui.Button(c, "加载更多").OnClick(func() { p.runSearchMore(svc) })
				core.ApplyInteraction(more, more.Hovered(), more.Pressed())
			})
		}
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
