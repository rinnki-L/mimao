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
	ui.Column(c).FillWidth().FillHeight().Gap(0).Children(func() {
		p.header(c, t, "小说", "最近阅读 · 书架统计 · 快捷入口")

		// _StatsRow: two-per-row cards with 16 gap, icon tile 42x42 r14,
		// label bodySmall, value titleLarge + unit bodySmall.
		c.Key("novel-home-stats")
		ui.Row(c).FillWidth().Gap(16).Children(func() {
			stat := func(idx int, key string, icon *ui.SVG, label, value, unit string) {
				card := novelCard(c, key).Padding(core.Space16, 18).FillEqually()
				card.Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(14).Children(func() {
						tile := ui.Column(c).Size(42, 42).Radius(core.RadiusMD).
							Background(t.Accent.Mix(t.Background, 0.80)).Center()
						tile.Children(func() {
							ui.Icon(c, icon).FontSize(core.IconMD).TextColor(t.Text)
						})
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							novelText(c, label, core.BodySmall).TextColor(t.TextMuted).MaxLines(1)
							ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
								c.Key(key + "-value")
								novelText(c, value, core.TitleLarge).TextColor(t.Text).
									ContentTransition(ui.ContentTransition{Numeric: true})
								novelText(c, unit, core.BodySmall).TextColor(t.TextMuted)
							})
						})
					})
				})
			}
			stat(0, "novel-stat-shelf", core.IconBook, "书架藏书", fmt.Sprintf("%d", p.shelfCount), "本")
			stat(1, "novel-stat-sources", core.IconExplore, "已导入书源", fmt.Sprintf("%d", p.srcCount), "个")
			stat(2, "novel-stat-local", core.IconFolder, "本地书", fmt.Sprintf("%d", p.localCount), "本")
		})

		// Quick entry row: Flutter tonal/outlined pill actions (wrap 8/8).
		c.Key("novel-home-quick")
		ui.Row(c).FillWidth().Wrap().Gap(8).PaddingTop(core.Space12).Children(func() {
			c.Key("novel-quick-shelf")
			core.TonalButton(c, "打开书架", func() { p.selectSection(secShelf, svc) })
			c.Key("novel-quick-discover")
			core.TonalButton(c, "跨源搜索", func() { p.selectSection(secDiscover, svc) })
			c.Key("novel-quick-local")
			core.OutlinedButton(c, "导入本地书", func() { p.openScreen(screenLocal, svc) })
			c.Key("novel-quick-backup")
			core.OutlinedButton(c, "备份中心", func() { p.openScreen(screenBackup, svc) })
		})

		vSpace(c, 16)
		novelSectionHeader(c, t, core.IconBookmark, "", "最近阅读", nil)
		vSpace(c, 12)

		if len(p.recent) == 0 {
			p.emptyState(c, t,
				"还没有阅读记录，所以这里空着。",
				"去「书架」选一本书开始阅读，或在「发现」里搜索并加入书架；阅读进度会自动出现在这里。")
			return
		}
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Gap(12).PaddingBottom(core.Space24).Children(func() {
				for i, h := range p.recent {
					row := h
					idx := i
					key := fmt.Sprintf("novel-recent-%d", idx)
					sub := fmt.Sprintf("%s · 第 %d/%d 章",
						models.ProgressText(row.ChapterIndex, row.ChapterCount),
						row.ChapterIndex, row.ChapterCount)
					card := novelCard(c, key).Padding(core.Space20).OnClick(func() {
						p.openBook(models.Ref{ID: row.BookID, SourceKey: row.SourceKey}, row.Title, svc)
					})
					card.Children(func() {
						// _RecentBody: 92px cover 2:3 + 18 gap + title/progress.
						ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(18).Children(func() {
							novelCoverImg(c, t, row.Title, p.coverSrc(row.CoverURL, svc.Invalidate), 92, 138, core.RadiusMD)
							ui.Column(c).Grow(1).Gap(0).Children(func() {
								novelText(c, row.Title, core.TitleLarge).TextColor(t.Text).MaxLines(1)
								vSpace(c, 4)
								novelText(c, sub, core.BodyMedium).TextColor(t.TextMuted).MaxLines(2)
								vSpace(c, 10)
								frac := float64(row.ChapterIndex) / float64(maxInt(row.ChapterCount, 1))
								if frac < 0 {
									frac = 0
								}
								if frac > 1 {
									frac = 1
								}
								ui.Progress(c, frac).FillWidth()
							})
						})
					})
					core.ApplyInteraction(card, card.Hovered(), card.Pressed())
				}
			})
		})
	})
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// subscribeView groups imported sources by their Legado group labels, giving
// the "订阅" entry a concrete purpose without inventing a separate backend.
func (p *Page) subscribeView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	groups := map[string][]string{}
	enabledCount := 0
	for _, src := range p.sources {
		if !src.Enabled {
			continue
		}
		enabledCount++
		groups[src.GroupLabel()] = append(groups[src.GroupLabel()], src.Name)
	}
	subtitle := "按书源分组快速定位 · 分组来自书源 JSON 的 bookSourceGroup"
	ui.Column(c).FillWidth().FillHeight().Gap(0).Children(func() {
		p.headerWith(c, t, "订阅", subtitle, func() {
			c.Key("novel-subscribe-refresh")
			core.TextButton(c, "刷新", func() { p.loadHome(svc) })
		}, func() {
			// Actions row mirrors FilledButton.tonalIcon + OutlinedButton.icon.
			ui.Row(c).Wrap().Gap(10).Children(func() {
				c.Key("novel-subscribe-import-rule")
				core.TonalButton(c, "导入规则", func() { p.openScreen(screenSources, svc) })
				c.Key("novel-subscribe-manage-rules")
				core.OutlinedButton(c, "规则管理", func() { p.openScreen(screenSources, svc) })
			})
		})
		_ = enabledCount

		if len(groups) == 0 {
			p.emptyState(c, t,
				"还没有可用的书源分组，订阅页因此没有内容。",
				"先到「我的 → 书源管理」导入书源并填写分组，再回到「发现」按分组筛选搜索范围。")
			return
		}
		ui.Scroll(c).Fill().Children(func() {
			var groupNames []string
			for g := range groups {
				groupNames = append(groupNames, g)
			}
			sortStrings(groupNames)
			ui.Column(c).FillWidth().Gap(12).PaddingBottom(core.Space24).Children(func() {
				for idx, g := range groupNames {
					group := g
					list := groups[group]
					key := "novel-sub-" + group
					// _SubscriptionCard: padding (16,14,12,16), badge 44,
					// titleMedium title, bodySmall subtitle, chevron right.
					card := novelCard(c, key).Padding(14, core.Space12, core.Space16, core.Space16).OnClick(func() {
						p.mu.Lock()
						p.scope = search.DefaultScope().WithMode(search.ScopeGroup).ToggleGroup(group)
						p.section = secDiscover
						p.screen = screenSection
						p.status = "已选中分组「" + group + "」，输入书名开始搜索"
						p.mu.Unlock()
						svc.Invalidate()
					})
					card.Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(14).Children(func() {
							novelSourceBadge(c, t, group, 44)
							ui.Column(c).Grow(1).Gap(4).Children(func() {
								novelText(c, group, core.TitleMedium).TextColor(t.Text).MaxLines(1)
								novelText(c, fmt.Sprintf("%d 个源 · %s", len(list), joinLimited(list, 5)),
									core.BodySmall).TextColor(t.TextMuted).MaxLines(1)
							})
							ui.Icon(c, core.IconChevron).FontSize(core.IconSM).TextColor(t.TextMuted)
						})
					})
					core.ApplyInteraction(card, card.Hovered(), card.Pressed())
					_ = idx
				}
			})
		})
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
	enabled := 0
	for _, src := range p.sources {
		if src.Enabled {
			enabled++
		}
	}
	ui.Column(c).FillWidth().FillHeight().Gap(0).Children(func() {
		p.header(c, t, "我的", "书源、本地书与备份同步")
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Gap(0).PaddingBottom(core.Space24).Children(func() {
				// _ProfileHero: primaryContainer r28, padding (24,22,24,22).
				hero := ui.Column(c).FillWidth().Gap(0).Padding(22, core.Space24).
					Radius(core.RadiusXL).Background(t.Accent.Mix(t.Background, 0.80))
				hero.Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(14).Children(func() {
						tile := ui.Column(c).Size(52, 52).Radius(core.RadiusMD).
							Background(t.Accent.Mix(t.Background, 0.72)).Center()
						tile.Children(func() {
							ui.Icon(c, core.IconBook).FontSize(core.IconMD).TextColor(t.Text)
						})
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							novelText(c, "mimao · 小说", core.TitleLarge).TextColor(t.Text)
							novelText(c, fmt.Sprintf("书源 %d 个（%d 启用）", len(p.sources), enabled),
								core.BodySmall).TextColor(t.TextMuted)
						})
					})
					vSpace(c, 20)
					ui.Row(c).Wrap().Gap(32).Children(func() {
						heroStat := func(value, unit string) {
							ui.Column(c).Gap(0).Children(func() {
								novelText(c, value, core.HeadlineSmall).TextColor(t.Text)
								novelText(c, unit, core.BodySmall).TextColor(t.TextMuted)
							})
						}
						heroStat(fmt.Sprintf("%d", p.shelfCount), "本收藏")
						heroStat(fmt.Sprintf("%d", p.localCount), "本本地")
						heroStat(fmt.Sprintf("%d", p.srcCount), "个书源")
					})
				})
				vSpace(c, 24)

				// _SectionLabel: labelLarge primary, padding (4,0,4,8).
				ui.Row(c).Padding(0, core.Space4).PaddingBottom(core.Space8).Children(func() {
					novelText(c, "规则", core.LabelLarge).TextColor(t.Accent)
				})
				section := novelCard(c, "novel-profile-section-rules").Padding(core.Space4, core.Space6).Gap(0)
				section.Children(func() {
					row := func(key string, icon *ui.SVG, title, subtitle string, action func()) {
						item := ui.Row(c).FillWidth().Padding(11, core.Space10).Gap(14).AlignItems(ui.Center).
							Radius(core.RadiusMD).OnClick(action).Key(key)
						item.Children(func() {
							ui.Icon(c, icon).FontSize(core.IconSM).TextColor(t.TextMuted)
							ui.Column(c).Grow(1).Gap(0).Children(func() {
								novelText(c, title, core.BodyLarge).TextColor(t.Text).MaxLines(1)
								if subtitle != "" {
									novelText(c, subtitle, core.BodySmall).TextColor(t.TextMuted).MaxLines(1)
								}
							})
							ui.Icon(c, core.IconChevron).FontSize(core.IconSM).TextColor(t.TextMuted)
						})
						core.ApplyInteraction(item, item.Hovered(), item.Pressed())
					}
					row("novel-profile-sources", core.IconExplore, "书源管理",
						"导入 Legado 原始 JSON，启用/禁用、校验与导出", func() { p.openScreen(screenSources, svc) })
					row("novel-profile-local", core.IconFolder, "本地书导入",
						"导入 TXT / EPUB / Markdown 并自动分章", func() { p.openScreen(screenLocal, svc) })
					row("novel-profile-backup", core.IconCloud, "备份与同步",
						"预览备份合并计划、逐条冲突选择与本地导出", func() { p.openScreen(screenBackup, svc) })
					row("novel-profile-shelf", core.IconGrid, "书架设置",
						"五种书架布局（网格 / 列表 / 瀑布 / 文件夹分组 / 平板双列）", func() { p.selectSection(secShelf, svc) })
				})
				vSpace(c, 22)
				ui.Row(c).Padding(0, core.Space4).PaddingBottom(core.Space8).Children(func() {
					novelText(c, "其它", core.LabelLarge).TextColor(t.Accent)
				})
				info := novelCard(c, "novel-profile-section-other").Padding(core.Space4, core.Space6).Gap(0)
				info.Children(func() {
					novelText(c, "阅读器字号、背景与翻页方式在阅读页底部「设置」中调整，并按书保存差异项。",
						core.BodySmall).TextColor(t.TextMuted).Padding(11, core.Space10)
				})
			})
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
