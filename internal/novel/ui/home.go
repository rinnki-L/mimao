package novelui

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/search"
)

func (p *Page) loadHome(svc ui.Services) {
	st := p.m.store()
	p.runJob("home", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobHome}
		if st == nil {
			res.err = "小说模块尚未初始化：请检查共享数据库是否可写"
			return res
		}
		var err error
		if res.recent, err = st.ListHistory(ctx, 8); err != nil {
			res.err = "读取阅读记录失败：" + err.Error()
			return res
		}
		if res.shelf, err = st.ListShelf(ctx); err != nil {
			res.err = "读取书架失败：" + err.Error()
			return res
		}
		if res.sources, err = p.m.sourceList(ctx); err != nil {
			res.err = "读取书源列表失败：" + err.Error()
			return res
		}
		if loc := p.m.local(); loc != nil {
			res.locals, _ = loc.List(ctx)
		}
		res.counts = [3]int{len(res.shelf), len(res.sources), len(res.locals)}
		return res
	})
}

func (p *Page) homeView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	bentoScroll(c, func(w float32) {
		hero := core.BentoAccentCard(c, "novel-home-hero", w, 8, t.Accent).MinHeight(200)
		hero.Children(func() {
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Text(c, "小说").FontSize(22).Bold()
				ui.Text(c, "最近阅读 · 书架统计 · 快捷入口").TextColor(t.TextMuted)
			})
		})

		stats := core.BentoCard(c, "novel-home-stats", w, 4).MinHeight(200)
		stats.Children(func() {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				stat := func(key, label, value string) {
					c.Key(key)
					card := ui.Column(c).FillEqually().Padding(12).Gap(4).Radius(core.RadiusMD).
						Background(t.Background).BorderWidth(1).BorderColor(t.Border).
						Transition(core.RowTransition())
					card.Children(func() {
						c.Key(key + "-value")
						ui.Text(c, value).FontSize(22).Bold().
							ContentTransition(ui.ContentTransition{Numeric: true})
						ui.Text(c, label).FontSize(12).TextColor(t.TextMuted)
					})
				}
				stat("novel-stat-shelf", "书架藏书", fmt.Sprintf("%d", p.shelfCount))
				stat("novel-stat-sources", "已导入书源", fmt.Sprintf("%d", p.srcCount))
				stat("novel-stat-local", "本地书", fmt.Sprintf("%d", p.localCount))
			})
		})

		quick := core.BentoCard(c, "novel-home-quick", w, 4).MinHeight(220)
		quick.Children(func() {
			ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
				quickBtn := func(key, label string, id sectionID) {
					c.Key(key)
					btn := ui.Button(c, label).OnClick(func() { p.selectSection(id, svc) })
					core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
				}
				quickBtn("novel-quick-shelf", "打开书架", secShelf)
				quickBtn("novel-quick-discover", "跨源搜索", secDiscover)
				c.Key("novel-quick-local")
				localBtn := ui.Button(c, "导入本地书").OnClick(func() { p.openScreen(screenLocal, svc) })
				core.ApplyInteraction(localBtn, localBtn.Hovered(), localBtn.Pressed())
				c.Key("novel-quick-backup")
				backupBtn := ui.Button(c, "备份中心").OnClick(func() { p.openScreen(screenBackup, svc) })
				core.ApplyInteraction(backupBtn, backupBtn.Hovered(), backupBtn.Pressed())
			})
		})

		recent := core.BentoCard(c, "novel-home-recent", w, 8).MinHeight(220)
		recent.Children(func() {
			ui.Text(c, "最近阅读").FontSize(18).Bold()
			if len(p.recent) == 0 {
				ui.Text(c, "还没有阅读记录，所以这里空着。").Bold()
				ui.Text(c, "下一步：去「书架」选一本书开始阅读，或在「发现」里搜索并加入书架；阅读进度会自动出现在这里。").
					TextColor(t.TextMuted)
				return
			}
			for i, h := range p.recent {
				row := h
				idx := i
				bentoListTile(c, t, fmt.Sprintf("novel-recent-%d", idx), row.Title,
					fmt.Sprintf("%s · 第 %d/%d 章", models.ProgressText(row.ChapterIndex, row.ChapterCount), row.ChapterIndex, row.ChapterCount),
					func() {
						p.openBook(models.Ref{ID: row.BookID, SourceKey: row.SourceKey}, row.Title, svc)
					})
			}
		})
	})
}

// subscribeView groups imported sources by their Legado group labels, giving
// the "订阅" entry a concrete purpose without inventing a separate backend.
func (p *Page) subscribeView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	bentoScroll(c, func(w float32) {
		p.header(c, t, "novel-header-subscribe", "订阅", "按书源分组快速定位 · 分组来自书源 JSON 的 bookSourceGroup")
		groups := map[string][]string{}
		for _, src := range p.sources {
			if !src.Enabled {
				continue
			}
			groups[src.GroupLabel()] = append(groups[src.GroupLabel()], src.Name)
		}
		if len(groups) == 0 {
			p.emptyState(c, t, "novel-sub-empty", w, 8,
				"还没有可用的书源分组，订阅页因此没有内容。",
				"先到「我的 → 书源管理」导入书源并填写分组，再回到「发现」按分组筛选搜索范围。")
			return
		}
		var groupNames []string
		for g := range groups {
			groupNames = append(groupNames, g)
		}
		sortStrings(groupNames)
		for idx, g := range groupNames {
			group := g
			list := groups[group]
			bentoActionCard(c, t, "novel-sub-"+group, w, 4,
				core.BentoModuleColor(idx+1, t.Accent), true, group,
				fmt.Sprintf("%d 个源：%s", len(list), joinLimited(list, 5)),
				func() {
					p.mu.Lock()
					p.scope = search.DefaultScope().WithMode(search.ScopeGroup).ToggleGroup(group)
					p.section = secDiscover
					p.screen = screenSection
					p.status = "已选中分组「" + group + "」，输入书名开始搜索"
					p.mu.Unlock()
					svc.Invalidate()
				})
		}
	})
}

func joinLimited(items []string, max int) string {
	if len(items) <= max {
		return joinStrings(items)
	}
	return joinStrings(items[:max]) + "…"
}

func joinStrings(items []string) string {
	out := ""
	for i, s := range items {
		if i > 0 {
			out += " · "
		}
		out += s
	}
	return out
}

func (p *Page) profileView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	bentoScroll(c, func(w float32) {
		p.header(c, t, "novel-header-profile", "我的", "书源、本地书与备份同步")
		entries := []struct {
			key      string
			title    string
			subtitle string
			action   func()
		}{
			{"novel-profile-sources", "书源管理", "导入 Legado 原始 JSON，启用/禁用、校验与导出", func() {
				p.openScreen(screenSources, svc)
			}},
			{"novel-profile-local", "本地书导入", "导入 TXT / EPUB / Markdown 并自动分章", func() {
				p.openScreen(screenLocal, svc)
			}},
			{"novel-profile-backup", "备份与同步", "预览备份合并计划、逐条冲突选择与本地导出", func() {
				p.openScreen(screenBackup, svc)
			}},
			{"novel-profile-shelf", "书架设置", "五种书架布局（网格 / 列表 / 瀑布 / 文件夹分组 / 平板双列）", func() {
				p.selectSection(secShelf, svc)
			}},
		}
		for i, e := range entries {
			entry := e
			bentoActionCard(c, t, entry.key, w, 6,
				core.BentoModuleColor(i+1, t.Accent), true, entry.title, entry.subtitle, entry.action)
		}
		note := core.BentoCard(c, "novel-profile-note", w, 12)
		note.Children(func() {
			ui.Text(c, "阅读器字号、背景与翻页方式在阅读页底部「设置」中调整，并按书保存差异项。").
				FontSize(12).TextColor(t.TextMuted)
		})
	})
}

// saveSetting persists a setting without blocking the UI.
func (p *Page) saveSetting(svc ui.Services, key, value, status string) {
	p.saveSettings(svc, status, key, value)
}

// saveSettings writes several key/value pairs in one background job so the
// reader's global setting and per-book override table commit together.
func (p *Page) saveSettings(svc ui.Services, status string, pairs ...string) {
	st := p.m.store()
	p.runJob("settings", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobSettings, status: status}
		if st == nil {
			res.err = "设置未保存：小说数据库尚未初始化"
			return res
		}
		for i := 0; i+1 < len(pairs); i += 2 {
			if err := st.SetSetting(pairs[i], pairs[i+1]); err != nil {
				res.err = "设置未保存：" + err.Error()
				return res
			}
		}
		return res
	})
}
