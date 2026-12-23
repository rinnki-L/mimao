package comicui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/comic/data"
	"github.com/rinnki-L/mimao/internal/comic/engine"
	"github.com/rinnki-L/mimao/internal/core"
)

func (p *Page) sectionView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Column(c).Fill().Children(func() {
		switch p.section {
		case secFavorites:
			p.favoritesView(c, t, svc)
		case secDiscover:
			p.discoverView(c, t, svc)
		case secCategories:
			p.categoriesView(c, t, svc)
		default:
			p.homeView(c, t, svc)
		}
	})
}

func (p *Page) sourceAction(c *ui.Context, svc ui.Services) {
	c.Key("comic-goto-sources")
	btn := textButton(c, "源管理")
	if btn.Clicked() {
		p.deferAction(func() { p.openScreen(screenSources, svc) })
	}
}

func (p *Page) homeView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	p.pageBar(c, t, "漫画", nil, func() {
		c.Key("comic-refresh")
		refresh := textButton(c, "刷新")
		if refresh.Clicked() {
			p.deferAction(func() { p.loadLibrary(svc) })
		}
		p.sourceAction(c, svc)
	})
	p.statusBar(c, t)
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(core.Space8, core.Space16, core.Space24, core.Space16).Gap(core.Space12).Children(func() {
			p.homeSearchBlock(c, t, svc)
			if p.searched {
				p.searchResultsView(c, t, svc)
			}
			p.homeHistoryCard(c, t, svc)
			p.homeFavoritesCard(c, t, svc)
			p.homeLocalCard(c, t, svc)
			p.homeImageFavoritesCard(c, t, svc)
			p.homeSourceCard(c, t, svc)
		})
	})
}

func (p *Page) homeSearchBlock(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Column(c).FillWidth().Gap(core.Space8).Children(func() {
		core.Text(c, "搜索漫画", core.TitleMedium).TextColor(t.Text)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space8).Children(func() {
			ui.Column(c).Grow(1).Children(func() {
				c.Key("comic-search-input")
				field := core.SearchBar(c, &p.query, "搜索漫画名称").
					Label("搜索关键词").Height(core.SearchBarH)
				if field.Submitted() {
					p.deferAction(func() { p.runSearch(svc) })
				}
			})
			c.Key("comic-search-button")
			search := core.FilledButton(c, "搜索").Height(core.MinTouch)
			if search.Clicked() {
				p.deferAction(func() { p.runSearch(svc) })
			}
		})
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(core.Space8).Children(func() {
			scope := "全部已启用源"
			if !p.searchAll {
				scope = "当前源：" + displaySource(p.currentBrowseKeyLocked(), p.sources)
			}
			p.selectableChip(c, t, "comic-search-scope", scope, !p.searchAll, func() {
				p.mu.Lock()
				p.searchAll = !p.searchAll
				p.status = "搜索范围：" + scope
				p.mu.Unlock()
			})
			if len(p.recentTerms) > 0 {
				core.Text(c, "最近搜索：", core.LabelMedium).TextColor(t.TextMuted)
				for i, term := range p.recentTerms {
					tm := term
					idx := i
					p.selectableChip(c, t, fmt.Sprintf("comic-recent-term-%d", idx), tm, false, func() {
						p.mu.Lock()
						p.query = tm
						p.mu.Unlock()
						p.runSearch(svc)
					})
				}
			}
		})
	})
}

func (p *Page) searchResultsView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Column(c).FillWidth().Gap(core.Space8).Children(func() {
		sectionHeader(c, t, "搜索结果", nil)
		if p.searchErr != "" {
			p.centeredMessage(c, t, core.IconClose, "搜索失败："+p.searchErr,
				"请检查源是否启用、URL 是否可访问，再重试。", "重试",
				func() { p.runSearch(svc) }, true)
			return
		}
		for _, d := range p.searchDiag {
			core.Text(c, "源诊断："+d, core.BodySmall).TextColor(t.TextMuted)
		}
		if len(p.searchHits) == 0 {
			p.centeredMessage(c, t, core.IconSearch, "没有找到匹配的漫画",
				"换个关键词，或切换到其他源；也可以在源管理中导入更多 Venera 源。",
				"打开源管理", func() { p.openScreen(screenSources, svc) }, false)
			return
		}
		cols := contentColumns(c, 190, 12, 32)
		ui.Grid(c).Columns(cols).GapX(core.Space12).GapY(core.Space12).Children(func() {
			for i, hit := range p.searchHits {
				h := hit
				idx := i
				sub := displaySource(h.SourceKey, p.sources)
				if h.Subtitle != "" {
					sub += " · " + h.Subtitle
				}
				actions := []posterAction{
					{label: "打开", fn: func() { p.openDetailFromHit(h, svc) }},
					{label: "加入收藏", fn: func() { p.collectSearchHit(h, svc) }},
				}
				p.posterCard(c, t, fmt.Sprintf("comic-search-hit-%d", idx), h.Title, sub, p.cover(c, svc, h.Cover),
					actions, func() { p.openDetailFromHit(h, svc) }, 0)
			}
		})
	})
}

func (p *Page) homeHistoryCard(c *ui.Context, t *ui.Theme, svc ui.Services) {
	card := ui.Column(c).Key("comic-home-history-card").FillWidth().
		Radius(core.RadiusLG).Background(t.Surface).Clip()
	card.Children(func() {
		cardHeader(c, t, core.IconHistory, "阅读历史", len(p.history), true, func() {
			clear := textButton(c, "清空历史")
			if clear.Clicked() {
				p.confirm = &confirmState{
					title:  "清空阅读历史？",
					detail: "将删除所有阅读进度记录，书架投影会同步更新；收藏不受影响。",
					action: func() { p.clearHistory(svc) },
				}
			}
		}).Padding(core.Space12, core.Space12, core.Space8, core.Space16)
		if len(p.history) == 0 {
			ui.Column(c).FillWidth().Padding(0, 16, 14, 16).Children(func() {
				core.Text(c, "还没有阅读记录", core.BodyMedium).TextColor(t.Text)
				ui.Box(c).Height(core.Space4)
				core.Text(c, "打开任意漫画并开始阅读后，进度会自动写到这里和统一书架。",
					core.BodySmall).TextColor(t.TextMuted)
			})
			return
		}
		shown := p.history
		if len(shown) > 8 {
			shown = shown[:8]
		}
		items := make([]coverRowItem, 0, len(shown))
		for i, h := range shown {
			hist := h
			idx := i
			items = append(items, coverRowItem{
				key:      fmt.Sprintf("comic-home-hist-%d", idx),
				title:    hist.Title,
				coverSrc: p.cover(c, svc, hist.CoverURL),
				subtitle: fmt.Sprintf("%s · 第 %d/%d 页",
					hist.ChapterID, hist.Page, hist.PageCount),
				open: func() { p.openDetailRef(hist.Ref, hist.Title, hist.CoverURL, hist.ChapterID, svc) },
				menu: func(m *ui.Menu) {
					if m.Item("删除记录").Chosen() {
						p.showConfirm("删除「"+hist.Title+"」的阅读记录？",
							"会移除该作品的阅读进度记录并同步统一书架投影，收藏不受影响。",
							func() { p.removeHistory(hist.Ref, svc) }, svc)
					}
				},
			})
		}
		ui.Column(c).FillWidth().Padding(0, core.Space16, core.Space16, core.Space16).Children(func() {
			p.coverRow(c, t, 150, 110, items)
		})
	})
}

func (p *Page) homeFavoritesCard(c *ui.Context, t *ui.Theme, svc ui.Services) {
	card := ui.Column(c).Key("comic-home-favorites-card").FillWidth().
		Radius(core.RadiusLG).Background(t.Surface).Clip()
	card.Children(func() {
		cardHeader(c, t, core.IconStar, "收藏夹", len(p.favs), true, func() {
			c.Key("comic-home-favorites-all")
			all := textButton(c, fmt.Sprintf("查看全部 (%d)", len(p.favs)))
			if all.Clicked() {
				p.deferAction(func() { p.selectSection(secFavorites, svc) })
			}
		}).Padding(core.Space12, core.Space12, core.Space8, core.Space16)
		if len(p.favs) == 0 {
			ui.Column(c).FillWidth().Padding(0, 16, 14, 16).Children(func() {
				core.Text(c, "还没有收藏的漫画", core.BodyMedium).TextColor(t.Text)
				ui.Box(c).Height(core.Space4)
				core.Text(c, "在上面搜索后打开作品，点「收藏」即可把作品加入这里。",
					core.BodySmall).TextColor(t.TextMuted)
			})
			return
		}
		items := make([]coverRowItem, 0, len(p.favs))
		for i, f := range p.favs {
			fav := f
			idx := i
			items = append(items, coverRowItem{
				key:      fmt.Sprintf("comic-home-fav-%d", idx),
				title:    fav.Title,
				coverSrc: p.cover(c, svc, fav.CoverURL),
				open:     func() { p.openDetailRef(fav.Ref, fav.Title, fav.CoverURL, "", svc) },
				menu: func(m *ui.Menu) {
					if m.Item("取消收藏").Chosen() {
						p.showConfirm("取消收藏「"+fav.Title+"」？",
							"会从收藏列表移除，阅读历史与进度仍保留。",
							func() { p.removeFavorite(fav.Ref, svc) }, svc)
					}
				},
			})
		}
		ui.Column(c).FillWidth().Padding(0, core.Space16, core.Space16, core.Space16).Children(func() {
			p.coverRow(c, t, 150, 110, items)
		})
	})
}

func (p *Page) homeLocalCard(c *ui.Context, t *ui.Theme, svc ui.Services) {
	card := ui.Column(c).Key("comic-home-local-card").FillWidth().
		Radius(core.RadiusLG).Background(t.Surface).Clip()
	card.Children(func() {
		cardHeader(c, t, core.IconBook, "本地漫画 · CBZ 导入", len(p.locals), true, nil).
			Padding(core.Space12, core.Space12, core.Space8, core.Space16)
		ui.Column(c).FillWidth().Padding(0, core.Space16, core.Space16, core.Space16).Gap(core.Space8).Children(func() {
			core.Text(c, "输入 .cbz 文件路径并导入，解析后写入本地漫画库并投影到统一书架。",
				core.BodySmall).TextColor(t.TextMuted)
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space8).Children(func() {
				ui.Column(c).Grow(1).Children(func() {
					c.Key("comic-cbz-path")
					field := core.FilledField(c, &p.cbzPath).Label("CBZ 文件路径").
						Placeholder("例如 /path/to/books.cbz")
					if field.Submitted() {
						p.deferAction(func() { p.importCBZ(svc) })
					}
				})
				c.Key("comic-cbz-import")
				importBtn := core.FilledButton(c, "导入 CBZ")
				if importBtn.Clicked() {
					p.deferAction(func() { p.importCBZ(svc) })
				}
			})
			if p.cbzErr != "" {
				core.Text(c, "导入失败："+p.cbzErr+"。请确认路径存在且为有效的 .cbz 压缩包。",
					core.BodySmall).TextColor(t.Danger)
			}
			if len(p.locals) == 0 {
				core.Text(c, "还没有本地漫画；导入 CBZ 后会显示在这里。",
					core.BodySmall).TextColor(t.TextMuted)
				return
			}
			items := make([]coverRowItem, 0, len(p.locals))
			for i, l := range p.locals {
				loc := l
				idx := i
				items = append(items, coverRowItem{
					key:      fmt.Sprintf("comic-local-%d", idx),
					title:    loc.Title,
					coverSrc: p.cover(c, svc, loc.CoverPath),
					subtitle: fmt.Sprintf("本地 · %d 页", loc.PageCount),
					open:     func() { p.openLocalDetail(loc, svc) },
					menu: func(m *ui.Menu) {
						if m.Item("取消收藏").Chosen() {
							p.showConfirm("取消收藏「"+loc.Title+"」？",
								"会从收藏列表移除，阅读历史与进度仍保留。",
								func() { p.removeFavorite(loc.Ref, svc) }, svc)
						}
					},
				})
			}
			p.coverRow(c, t, 150, 110, items)
		})
	})
}

func (p *Page) homeImageFavoritesCard(c *ui.Context, t *ui.Theme, svc ui.Services) {
	card := ui.Button(c, "").Key("comic-home-image-favorites-card").FillWidth().
		BorderWidth(0).Radius(core.RadiusLG).Background(t.Surface).Padding(0).Clip().
		AlignItems(ui.Stretch).Justify(ui.Start)
	card = card.Children(func() {
		ui.Column(c).FillWidth().Padding(core.Space12, core.Space12, core.Space12, core.Space16).Children(func() {
			cardHeader(c, t, core.IconImage, "图片收藏", 0, false, func() {
				ui.Icon(c, core.IconChevron).FontSize(core.IconMD).TextColor(t.TextMuted)
			})
			ui.Box(c).Height(core.Space4)
			core.Text(c, "阅读时收藏的单张图片", core.BodySmall).TextColor(t.TextMuted)
		})
	})
	if card.Clicked() {
		p.deferAction(func() { p.openScreen(screenImageFavorites, svc) })
	}
}

func (p *Page) homeSourceCard(c *ui.Context, t *ui.Theme, svc ui.Services) {
	enabledCount := 0
	var shown []engine.SourceScript
	for _, s := range p.sources {
		if s.Enabled {
			enabledCount++
		}
	}
	for _, s := range p.sources {
		if s.Enabled && len(shown) < 5 {
			shown = append(shown, s)
		}
	}
	for _, s := range p.sources {
		if !s.Enabled && len(shown) < 5 {
			shown = append(shown, s)
		}
	}
	subtitle := "还没有导入来源，点击导入"
	if len(p.sources) > 0 {
		subtitle = fmt.Sprintf("已启用 %d / 共 %d 个源", enabledCount, len(p.sources))
	}
	card := ui.Button(c, "").Key("comic-home-source-card").FillWidth().
		BorderWidth(0).Radius(core.RadiusLG).Background(t.Surface).Padding(0).Clip().
		AlignItems(ui.Stretch).Justify(ui.Start)
	card = card.Children(func() {
		ui.Column(c).FillWidth().Padding(core.Space12, core.Space16).Children(func() {
			cardHeader(c, t, core.IconCloud, "源管理", 0, false, func() {
				ui.Icon(c, core.IconChevron).FontSize(core.IconMD).TextColor(t.TextMuted)
			})
			ui.Box(c).Height(core.Space4)
			core.Text(c, subtitle, core.BodySmall).TextColor(t.TextMuted)
			if len(shown) > 0 {
				ui.Box(c).Height(core.Space10)
				ui.Row(c).FillWidth().Wrap().Gap(core.Space8).Children(func() {
					for _, s := range shown {
						src := s
						name := src.Name
						if name == "" {
							name = src.Key
						}
						dot := t.Border
						if src.Enabled {
							dot = t.Accent
						}
						ui.Row(c).Key("comic-home-source-"+src.Key).
							AlignItems(ui.Center).Gap(core.Space6).
							Radius(core.RadiusSM).Background(t.SurfacePressed).
							Padding(core.Space6, core.Space10).Children(func() {
							ui.Box(c).Size(8, 8).Radius(core.RadiusPill).Background(dot)
							core.Text(c, name, core.LabelMedium).TextColor(t.Text).
								MaxLines(1).MaxWidth(120)
						})
					}
				})
			}
		})
	})
	if card.Clicked() {
		p.deferAction(func() { p.openScreen(screenSources, svc) })
	}
}

func (p *Page) favoritesView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	p.pageBar(c, t, "收藏", nil, nil)
	p.statusBar(c, t)
	if len(p.favs) == 0 {
		ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			p.centeredMessage(c, t, core.IconStar, "收藏还是空的",
				"去主页搜索并点「收藏」，作品就会列在这里。",
				"回到主页搜索", func() { p.selectSection(secHome, svc) }, false)
		})
		return
	}
	ui.Column(c).Fill().Children(func() {
		core.Text(c, fmt.Sprintf("共 %d 部", len(p.favs)), core.LabelLarge).
			TextColor(t.TextMuted).Padding(core.Space8, core.Space16, core.Space8, core.Space16)
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Padding(0, core.Space16, core.Space16, core.Space16).Children(func() {
				cols := contentColumns(c, 190, 12, 32)
				ui.Grid(c).Columns(cols).GapX(core.Space12).GapY(core.Space12).Children(func() {
					for i, f := range p.favs {
						fav := f
						idx := i
						actions := []posterAction{
							{label: "打开", fn: func() { p.openDetailRef(fav.Ref, fav.Title, fav.CoverURL, "", svc) }},
							{label: "取消收藏", danger: true, fn: p.confirmUnfavorite(fav.Ref, fav.Title, svc)},
						}
						p.posterCard(c, t, fmt.Sprintf("comic-fav-row-%d", idx), fav.Title,
							displaySource(fav.Ref.SourceName, p.sources), p.cover(c, svc, fav.CoverURL), actions,
							func() { p.openDetailRef(fav.Ref, fav.Title, fav.CoverURL, "", svc) }, 0)
					}
				})
			})
		})
	})
}

func (p *Page) sourceChips(c *ui.Context, t *ui.Theme, svc ui.Services) {
	scroll := ui.ScrollHorizontal(c).FillWidth().Height(48).AlignItems(ui.Center).
		Padding(core.Space8, core.Space16, 0, core.Space16)
	scroll.Children(func() {
		first := true
		for _, s := range enabledSources(p.sources) {
			src := s
			if !first {
				ui.Box(c).Width(core.Space8)
			}
			first = false
			name := src.Name
			if name == "" {
				name = src.Key
			}
			selected := p.currentBrowseKeyLocked() == src.Key
			p.selectableChip(c, t, "comic-source-chip-"+src.Key, name, selected, func() {
				p.setBrowseSource(src.Key, svc)
			})
		}
	})
}

func (p *Page) discoverView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	p.pageBar(c, t, "发现", nil, func() { p.sourceAction(c, svc) })
	p.statusBar(c, t)
	if p.currentBrowseKeyLocked() == "" {
		ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			p.centeredMessage(c, t, core.IconExplore, "还没有可用的漫画源",
				"发现页的内容来自源脚本的 explore 定义；先在源管理中导入并启用一个源。",
				"打开源管理", func() { p.openScreen(screenSources, svc) }, false)
		})
		return
	}
	ui.Column(c).Fill().Children(func() {
		p.sourceChips(c, t, svc)
		if p.exploreErr != "" {
			ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				p.centeredMessage(c, t, core.IconClose, "发现加载失败："+p.exploreErr,
					"可重试或切换其他源。", "重试", func() { p.loadExplore(svc) }, true)
			})
			return
		}
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Padding(core.Space8, core.Space16, core.Space24, core.Space16).Gap(core.Space12).Children(func() {
				for _, d := range p.searchDiag {
					core.Text(c, "分区诊断："+d, core.BodySmall).TextColor(t.TextMuted)
				}
				if len(p.exploreGroups) == 0 {
					p.centeredMessage(c, t, core.IconExplore, "当前源没有探索内容",
						"该源未提供 explore 分栏或返回为空；换一个源重试，或到主页搜索。",
						"切换源", func() { p.cycleBrowseSource(svc) }, false)
					return
				}
				for gi, g := range p.exploreGroups {
					group := g
					gIdx := gi
					ui.Column(c).Key(fmt.Sprintf("comic-explore-group-%d", gIdx)).FillWidth().
						Children(func() {
							sectionHeader(c, t, group.Title, nil)
							if len(group.Diagnostics) > 0 {
								core.Text(c, "分区诊断："+strings.Join(group.Diagnostics, "；"),
									core.BodySmall).TextColor(t.TextMuted)
							}
							if len(group.Comics) == 0 {
								p.centeredMessage(c, t, core.IconExplore, "分区「"+group.Title+"」暂时没有漫画",
									"可切换源，或稍后重试。", "切换源",
									func() { p.cycleBrowseSource(svc) }, false)
								return
							}
							p.posterRow(c, t, fmt.Sprintf("comic-explore-%d", gIdx), group.Comics, svc)
						})
				}
			})
		})
	})
}

func (p *Page) posterRow(c *ui.Context, t *ui.Theme, keyPrefix string, comics []engine.Summary, svc ui.Services) {
	scroll := ui.ScrollHorizontal(c).FillWidth().Height(296)
	scroll.Children(func() {
		for i, item := range comics {
			it := item
			idx := i
			if i > 0 {
				ui.Box(c).Width(core.Space12)
			}
			key := fmt.Sprintf("%s-%d", keyPrefix, idx)
			p.posterCard(c, t, key, it.Title, it.Subtitle, p.cover(c, svc, it.Cover), nil, func() {
				hit := searchHit{Summary: it, SourceKey: p.currentBrowseKeyLocked()}
				p.openDetailFromHit(hit, svc)
			}, 150)
		}
	})
}

func (p *Page) categoriesView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	p.pageBar(c, t, "分类", nil, func() { p.sourceAction(c, svc) })
	p.statusBar(c, t)
	if p.currentBrowseKeyLocked() == "" {
		ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			p.centeredMessage(c, t, core.IconGrid, "还没有可用的漫画源",
				"分类树来自源脚本的 category 定义；先在源管理中导入并启用一个源。",
				"打开源管理", func() { p.openScreen(screenSources, svc) }, false)
		})
		return
	}
	ui.Column(c).Fill().Children(func() {
		p.sourceChips(c, t, svc)
		if p.catErr != "" {
			ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				p.centeredMessage(c, t, core.IconClose, "分类加载失败："+p.catErr,
					"可重试或切换源。", "重试", func() { p.loadCategories(svc) }, true)
			})
			return
		}
		if p.category == nil {
			ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				p.centeredMessage(c, t, core.IconGrid, "当前源没有分类树",
					"可以切换到其他源看看，或到发现页浏览探索分栏。",
					"切换源", func() { p.cycleBrowseSource(svc) }, false)
			})
			return
		}
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Padding(core.Space8, core.Space16, core.Space24, core.Space16).Gap(core.Space8).Children(func() {
				for pi, part := range p.category.Parts {
					pt := part
					pIdx := pi
					ui.Column(c).Key(fmt.Sprintf("comic-cat-part-%d", pIdx)).FillWidth().
						Children(func() {
							if pt.Name != "" {
								sectionHeader(c, t, pt.Name, nil)
							}
							ui.Row(c).FillWidth().Wrap().Gap(core.Space8).Children(func() {
								for ii, item := range pt.Items {
									it := item
									key := fmt.Sprintf("comic-cat-%d-%d", pIdx, ii)
									selected := p.catSelected != nil && sameCategoryItem(*p.catSelected, it)
									p.selectableChip(c, t, key, it.Name, selected, func() {
										itemCopy := it
										p.selectCategoryItem(itemCopy, svc)
									})
								}
							})
						})
				}
				if p.catSelected != nil {
					sectionHeader(c, t, "分类结果："+p.catSelected.Name, nil)
					if len(p.catComics) == 0 {
						p.centeredMessage(c, t, core.IconSearch, "这个分类下没有漫画",
							"换一个分类，或切换源重试。", "", nil, false)
						return
					}
					cols := contentColumns(c, 190, 12, 32)
					ui.Grid(c).Columns(cols).GapX(core.Space12).GapY(core.Space12).Children(func() {
						for ci, item := range p.catComics {
							it := item
							idx := ci
							key := fmt.Sprintf("comic-cat-hit-%d", idx)
							p.posterCard(c, t, key, it.Title, it.Subtitle, p.cover(c, svc, it.Cover), nil, func() {
								hit := searchHit{Summary: it, SourceKey: p.currentBrowseKeyLocked()}
								p.openDetailFromHit(hit, svc)
							}, 0)
						}
					})
				}
			})
		})
	})
}

func sameCategoryItem(a, b engine.CategoryItem) bool {
	if a.Name != b.Name {
		return false
	}
	if a.Param == nil || b.Param == nil {
		return a.Param == nil && b.Param == nil
	}
	return *a.Param == *b.Param
}

func (p *Page) detailView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	p.pageBar(c, t, "漫画详情", func() { p.back(svc) }, func() {
		c.Key("comic-detail-refresh")
		refresh := textButton(c, "刷新详情")
		if refresh.Clicked() {
			p.deferAction(func() { p.reloadDetail(svc) })
		}
	})
	p.statusBar(c, t)
	if p.detailErr != "" {
		ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			p.centeredMessage(c, t, core.IconClose, "详情加载失败",
				p.detailErr+"。请检查源是否可用后重试。", "重试",
				func() { p.reloadDetail(svc) }, true)
		})
		return
	}
	if p.detail == nil {
		p.loadingState(c, t, "comic-detail-loading", "正在加载作品详情…")
		return
	}
	det := p.detail
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(core.Space8, core.Space16, core.Space24, core.Space16).Children(func() {
			// Header: cover 128x184 r20 + headlineSmall title + source line.
			ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(core.Space16).Children(func() {
				if p.detailCoverSrc != nil {
					ui.Image(c, p.detailCoverSrc).Key("comic-detail-cover").Width(128).Height(184).
						Fit(ui.Cover).Radius(core.RadiusLG).ContentTransition(ui.ContentTransition{})
				} else {
					comicCover(c, t, det.Title, nil, 128, 184, core.RadiusLG, false).
						Key("comic-detail-cover")
				}
				ui.Column(c).Grow(1).Children(func() {
					core.Text(c, det.Title, core.HeadlineSmall).TextColor(t.Text).MaxLines(3)
					sourceName := p.detailSourceKey
					if p.detailLocal {
						sourceName = data.LocalSource
					}
					if sourceName != "" {
						ui.Box(c).Height(core.Space6)
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space4).Children(func() {
							ui.Icon(c, core.IconCloud).FontSize(core.IconSM).TextColor(t.TextMuted)
							core.Text(c, "来源："+displaySource(sourceName, p.sources),
								core.LabelMedium).TextColor(t.TextMuted).MaxLines(1)
						})
					}
				})
			})
			ui.Box(c).Height(core.Space16)
			// Action row: favorite toggle + image favorites entry.
			ui.Row(c).FillWidth().Wrap().Gap(core.Space8).Children(func() {
				c.Key("comic-detail-fav")
				var favBtn ui.Element
				if p.detailFav {
					favBtn = core.TonalButton(c, "已收藏")
				} else {
					favBtn = outlinedButton(c, "收藏")
				}
				if favBtn.Clicked() {
					p.deferAction(func() { p.toggleDetailFavorite(svc) })
				}
				c.Key("comic-detail-image-favs")
				imgBtn := outlinedButton(c, "图片收藏")
				if imgBtn.Clicked() {
					p.deferAction(func() { p.openScreen(screenImageFavorites, svc) })
				}
			})
			ui.Box(c).Height(core.Space12)
			// Button row: start / continue reading, full-width 48 high.
			c.Key("comic-detail-read")
			readLabel := "开始阅读"
			if p.detailProgress != nil {
				readLabel = "继续阅读"
			}
			readBtn := core.FilledButton(c, readLabel).FillWidth().Height(core.MinTouch)
			if readBtn.Clicked() {
				p.deferAction(func() { p.openReader(-1, svc) })
			}
			if p.detailProgress != nil {
				ui.Box(c).Height(core.Space12)
				ui.Row(c).FillWidth().Children(func() {
					ui.Row(c).Radius(core.RadiusMD).Background(t.SurfacePressed).
						Padding(core.Space8, core.Space12).AlignItems(ui.Center).Gap(core.Space8).Children(func() {
						ui.Icon(c, core.IconHistory).FontSize(core.IconSM).TextColor(t.TextMuted)
						core.Text(c, fmt.Sprintf("上次阅读：%s 第 %d/%d 页",
							p.detailProgress.ChapterID, p.detailProgress.Page, p.detailProgress.PageCount),
							core.BodySmall).TextColor(t.TextMuted).MaxLines(1)
					})
					ui.Spacer(c).FillEqually()
				})
			}
			ui.Box(c).Height(core.Space20)
			ui.Divider(c).BorderColor(t.Border)
			ui.Box(c).Height(core.Space16)
			core.Text(c, "简介", core.TitleMedium).TextColor(t.Text)
			ui.Box(c).Height(core.Space8)
			desc := det.Description
			if desc == "" {
				desc = "暂无简介"
			}
			core.Text(c, desc, core.BodyMedium).TextColor(t.TextMuted).LineHeight(1.6)

			sourceName := p.detailSourceKey
			if p.detailLocal {
				sourceName = data.LocalSource
			}
			if sourceName != "" || len(det.Tags) > 0 {
				ui.Box(c).Height(core.Space20)
				ui.Divider(c).BorderColor(t.Border)
				ui.Box(c).Height(core.Space16)
				ui.Column(c).FillWidth().Gap(core.Space10).Children(func() {
					if sourceName != "" {
						ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(core.Space8).Children(func() {
							infoLabelChip(c, t, "来源")
							infoValueChip(c, t, displaySource(sourceName, p.sources))
						})
					}
					if len(det.Tags) > 0 {
						keys := make([]string, 0, len(det.Tags))
						for k := range det.Tags {
							keys = append(keys, k)
						}
						sort.Strings(keys)
						ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(core.Space8).Children(func() {
							infoLabelChip(c, t, "标签")
							for _, k := range keys {
								for _, v := range det.Tags[k] {
									infoValueChip(c, t, k+"："+v)
								}
							}
						})
					}
				})
			}
			ui.Box(c).Height(core.Space20)
			ui.Divider(c).BorderColor(t.Border)
			ui.Box(c).Height(core.Space16)

			// Chapter section header + ascending/descending segmented control.
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space8).Children(func() {
				core.Text(c, "章节", core.TitleMedium).TextColor(t.Text)
				core.Text(c, fmt.Sprintf("共 %d 章", len(det.Chapters)), core.LabelMedium).
					TextColor(t.TextMuted)
				ui.Spacer(c).FillEqually()
				ui.Segmented(c, &p.detailOrder, "升序", "降序")
			})
			ui.Box(c).Height(core.Space8)
			if len(det.Chapters) == 0 {
				ui.Column(c).Padding(core.Space16, 0).Children(func() {
					core.Text(c, "暂无章节", core.BodyMedium).TextColor(t.TextMuted)
				})
				return
			}
			order := make([]int, 0, len(det.Chapters))
			for i := range det.Chapters {
				order = append(order, i)
			}
			if p.detailOrder == 1 {
				for i, j := 0, len(order)-1; i < j; i, j = i+1, j-1 {
					order[i], order[j] = order[j], order[i]
				}
			}
			cols := contentColumns(c, 220, 12, 32)
			ui.Grid(c).Columns(cols).GapX(core.Space12).GapY(core.Space10).Children(func() {
				for _, origIdx := range order {
					idx := origIdx
					ch := det.Chapters[idx]
					c.Key(fmt.Sprintf("comic-chapter-%d", idx))
					cell := ui.Button(c, "").FillWidth().Height(48).BorderWidth(0).
						Radius(core.RadiusMD).Background(t.SurfacePressed).Padding(0, core.Space12).
						AlignItems(ui.Center).Justify(ui.Center)
					cell = cell.Children(func() {
						core.Text(c, ch.Title, core.BodyMedium).TextColor(t.Text).
							MaxLines(1).TextAlign(ui.Center).Grow(1)
					})
					if cell.Clicked() {
						p.deferAction(func() { p.openReader(idx, svc) })
					}
				}
			})
		})
	})
}

func (p *Page) readerView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	r := p.reader
	if r == nil {
		ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			p.centeredMessage(c, t, core.IconBook, "阅读器没有可显示的章节", "", "返回详情",
				func() { p.backToDetail(svc) }, false)
		})
		return
	}
	ch, _ := r.currentChapter()
	ui.Column(c).Fill().Background(t.Background).Children(func() {
		// Top bar mirrors ImmersiveReaderPage's chrome: back, title, page badge
		// and quick image favorite, on a surface panel with a media hairline.
		ui.Row(c).FillWidth().Height(56).PaddingX(core.Space8).AlignItems(ui.Center).Gap(core.Space8).
			Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			c.Key("comic-reader-back")
			back := textButton(c, "返回")
			if back.Clicked() {
				p.deferAction(func() { p.backToDetail(svc) })
			}
			scale := p.readerFontScale()
			ui.Text(c, r.title+" · "+ch.Title).
				FontSize(core.TitleMedium.Size * scale).Bold().TextColor(t.Text).
				Grow(1).MaxLines(1)
			ui.Text(c, fmt.Sprintf("第 %d / %d 页", r.pageIndex+1, len(r.pages))).
				FontSize(core.LabelMedium.Size * scale).TextColor(t.TextMuted).
				ContentTransition(ui.ContentTransition{Numeric: true})
			c.Key("comic-reader-settings")
			gear := ui.Button(c, "").BorderWidth(0).Radius(core.RadiusPill).Padding(core.Space8).
				Background(ui.Transparent).Tooltip("阅读设置").Label("阅读设置")
			gear = gear.Children(func() {
				ui.Icon(c, core.IconSettings).FontSize(core.IconMD).TextColor(t.TextMuted)
			})
			if gear.Clicked() {
				p.readerSettingsOpen = true
			}
			c.Key("comic-reader-image-fav")
			label := "收藏本页"
			if p.imageFavored {
				label = "已收藏本页"
			}
			favBtn := outlinedButton(c, label).Disabled(len(r.pages) == 0)
			if favBtn.Clicked() {
				p.deferAction(func() { p.toggleImageFavorite(svc) })
			}
		})
		p.statusBar(c, t)
		if len(r.pages) > 0 {
			ui.Column(c).FillWidth().Padding(0, core.Space12, 0, core.Space12).Children(func() {
				ui.Row(c).Key("comic-reader-progress-track").FillWidth().Height(4).Radius(core.RadiusPill).
					Background(t.SurfacePressed).Children(func() {
					bar := ui.Box(c).Key("comic-reader-progress-bar").Height(4)
					pct := core.AnimatedValue(bar, "comic-reader-progress",
						float32(r.pageIndex+1)/float32(len(r.pages))*100)
					bar.WidthPercent(pct).Radius(core.RadiusPill).Background(t.Accent)
				})
			})
		}
		if p.progressErr != "" {
			ui.Row(c).FillWidth().Padding(core.Space2, core.Space16).Children(func() {
				core.Text(c, "进度写入失败："+p.progressErr+"。请检查存储目录是否可写。",
					core.BodySmall).TextColor(t.Danger)
			})
		}
		if p.imageErr != "" {
			ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				p.errorBanner(c, t, "图片加载失败："+p.imageErr+"。可重试或切换章节。",
					func() { p.startReaderPage(svc) })
			})
		} else if p.imageSrc != nil {
			bg := p.readerBackground(t)
			ui.Column(c).Fill().Background(bg).Children(func() {
				ui.Column(c).Fill().Center().Padding(0, core.Space16).Children(func() {
					ui.Image(c, p.imageSrc).Key("comic-reader-image").MaxWidth(960).
						Fit(ui.Contain).ContentTransition(ui.ContentTransition{})
				})
				if p.readerCfg.turn == 1 {
					// Tap-to-turn: left third goes back, right third goes forward.
					p.readerTapZone(c, "comic-reader-tap-prev", 0, 0, -1, svc)
					p.readerTapZone(c, "comic-reader-tap-next", 1, 0, 1, svc)
				}
			})
		} else if len(r.pages) == 0 && !p.active {
			ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				p.centeredMessage(c, t, core.IconImage, "这一章没有图片",
					"换一章试试，或到源管理查看该源诊断；本地漫画请确认文件仍在目录内。",
					"重试", func() { p.startReaderPage(svc) }, false)
			})
		} else {
			p.loadingState(c, t, "comic-reader-loading",
				"正在加载第 "+fmt.Sprint(r.pageIndex+1)+" 页…")
		}
		// Bottom navigation bar: four TextButtons evenly spaced, like the
		// Flutter reader's _NavBar (上一章 / 上一页 / 下一页 / 下一章).
		ui.Row(c).FillWidth().Height(56).PaddingX(core.Space8).AlignItems(ui.Center).
			Justify(ui.SpaceEvenly).Background(t.Surface).
			BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
			c.Key("comic-reader-prev-chapter")
			prevCh := textButton(c, "上一章").Disabled(r.chapterIndex <= 0)
			if prevCh.Clicked() {
				p.deferAction(func() { p.stepChapter(-1, svc) })
			}
			c.Key("comic-reader-prev-page")
			prevPage := textButton(c, "上一页").Disabled(r.pageIndex <= 0)
			if prevPage.Clicked() {
				p.deferAction(func() { p.stepPage(-1, svc) })
			}
			c.Key("comic-reader-next-page")
			nextPage := textButton(c, "下一页").Disabled(r.pageIndex+1 >= len(r.pages))
			if nextPage.Clicked() {
				p.deferAction(func() { p.stepPage(1, svc) })
			}
			c.Key("comic-reader-next-chapter")
			nextCh := textButton(c, "下一章").Disabled(r.chapterIndex+1 >= len(r.chapters))
			if nextCh.Clicked() {
				p.deferAction(func() { p.stepChapter(1, svc) })
			}
		})
	})
}

func (p *Page) sourcesView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	p.pageBar(c, t, "源管理", func() { p.back(svc) }, func() {
		c.Key("comic-sources-sync")
		syncBtn := textButton(c, "重新对账")
		if syncBtn.Clicked() {
			p.deferAction(func() { p.syncPool(svc) })
		}
		c.Key("comic-sources-refresh")
		refresh := textButton(c, "刷新")
		if refresh.Clicked() {
			p.deferAction(func() { p.loadSources(svc) })
		}
	})
	p.statusBar(c, t)
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(core.Space8, core.Space16, core.Space24, core.Space16).Gap(core.Space12).Children(func() {
			if len(p.loadFailures) > 0 {
				ui.Column(c).Key("comic-source-load-failures").FillWidth().
					Gap(core.Space4).Padding(core.Space12).Radius(core.RadiusMD).
					Background(t.Danger.Mix(t.Surface, 0.88)).
					Transition(core.PanelTransition()).Children(func() {
					core.Text(c, "启动时加载失败的源：", core.BodyMedium).TextColor(t.Danger)
					for _, f := range p.loadFailures {
						core.Text(c, "• "+f, core.BodySmall).TextColor(t.Danger)
					}
					core.Text(c, "下一步：点「重新对账」重试，或删除坏源后重新导入脚本。",
						core.BodySmall).TextColor(t.TextMuted)
				})
			}
			// Import entry: secondaryContainer r20 card, 12 padding.
			ui.Column(c).FillWidth().Padding(core.Space12).Radius(core.RadiusLG).
				Background(t.Accent.Mix(t.Background, 0.80)).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space8).Children(func() {
					ui.Icon(c, core.IconAdd).FontSize(core.IconMD).TextColor(t.Text)
					core.Text(c, "从 URL 导入 Venera 源", core.TitleSmall).TextColor(t.Text)
				})
				ui.Box(c).Height(core.Space10)
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space8).Children(func() {
					ui.Column(c).Grow(1).Children(func() {
						c.Key("comic-source-url")
						field := core.FilledField(c, &p.sourceURL).Label("源脚本 URL").
							Placeholder("https://example.com/source.json")
						if field.Submitted() {
							p.deferAction(func() { p.importSource(svc) })
						}
					})
					c.Key("comic-source-import")
					importBtn := core.FilledButton(c, "从 URL 导入")
					if importBtn.Clicked() {
						p.deferAction(func() { p.importSource(svc) })
					}
				})
				if p.sourceErr != "" {
					ui.Box(c).Height(core.Space8)
					core.Text(c, "导入失败："+p.sourceErr+"。请确认 URL 可访问且内容为 extends ComicSource 的脚本。",
						core.BodySmall).TextColor(t.Danger)
				}
			})
			if len(p.sources) == 0 {
				p.centeredMessage(c, t, core.IconCloud, "还没有导入漫画源",
					"在上方填入 Venera 源脚本 URL 点「从 URL 导入」；也可以到设置页导入本地 CBZ。",
					"打开设置", func() { p.openScreen(screenSettings, svc) }, false)
				return
			}
			ui.Box(c).Height(core.Space4)
			core.Text(c, fmt.Sprintf("已导入 %d 个来源", len(p.sources)), core.LabelLarge).
				TextColor(t.TextMuted).Padding(0, core.Space4)
			for i, s := range p.sources {
				src := s
				idx := i
				tile := ui.Column(c).Key(fmt.Sprintf("comic-source-row-%d", idx)).FillWidth().
					Radius(core.RadiusLG).Background(t.Surface).Clip()
				tile.Children(func() {
					ui.Column(c).FillWidth().Padding(core.Space8, core.Space4, core.Space8, core.Space12).Gap(core.Space6).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space12).Children(func() {
							avatar := ui.Column(c).Size(40, 40).Radius(core.RadiusPill).
								Background(t.Accent.Mix(t.Background, 0.80)).Center()
							avatar.Children(func() {
								ui.Icon(c, core.IconCloud).FontSize(core.IconMD).TextColor(t.Text)
							})
							ui.Column(c).Grow(1).Children(func() {
								name := src.Name
								if name == "" {
									name = src.Key
								}
								core.Text(c, name+" ("+src.Key+")", core.TitleSmall).
									TextColor(t.Text).MaxLines(1)
								ui.Box(c).Height(core.Space2)
								core.Text(c, fmt.Sprintf("版本 %s · %s", src.Version, src.URL),
									core.BodySmall).TextColor(t.TextMuted).MaxLines(1)
							})
							label := "禁用"
							if !src.Enabled {
								label = "启用"
							}
							p.pillButton(c, t, fmt.Sprintf("comic-source-toggle-%d", idx), label, false, func() {
								p.toggleSourceEnabled(src.Key, !src.Enabled, svc)
							})
							c.Key(fmt.Sprintf("comic-source-delete-%d", idx))
							deleteBtn := ui.Button(c, "删除").BorderWidth(1).BorderColor(t.Border).
								Radius(core.RadiusPill).Padding(core.Space6, core.Space12).
								FontSize(core.LabelLarge.Size).TextColor(t.Danger).
								Background(ui.Transparent)
							if deleteBtn.Clicked() {
								name := src.Name
								if name == "" {
									name = src.Key
								}
								p.confirm = &confirmState{
									title:  "删除源「" + name + "」？",
									detail: "会从源仓库与运行时移除该脚本；已收藏与阅读进度仍保留。",
									action: func() { p.deleteSource(src.Key, svc) },
								}
							}
						})
						for _, d := range p.sourceDiag[src.Key] {
							core.Text(c, "诊断："+d, core.BodySmall).TextColor(t.TextMuted)
						}
					})
				})
			}
		})
	})
}

func (p *Page) settingsView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	p.pageBar(c, t, "漫画设置", func() { p.back(svc) }, nil)
	p.statusBar(c, t)
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(core.Space8, core.Space16, core.Space24, core.Space16).Gap(core.Space8).Children(func() {
			c.Key("comic-settings-sources")
			sourcesBtn := outlinedButton(c, "源管理（导入 / 启用 / 诊断）").FillWidth()
			if sourcesBtn.Clicked() {
				p.deferAction(func() { p.openScreen(screenSources, svc) })
			}
			c.Key("comic-settings-image-favs")
			imgFavsBtn := outlinedButton(c, fmt.Sprintf("图片收藏 (%d)", len(p.imageFavs))).FillWidth()
			if imgFavsBtn.Clicked() {
				p.deferAction(func() { p.openScreen(screenImageFavorites, svc) })
			}
			c.Key("comic-settings-home")
			homeBtn := outlinedButton(c, "CBZ 导入与本地漫画").FillWidth()
			if homeBtn.Clicked() {
				p.deferAction(func() { p.selectSection(secHome, svc) })
			}
			c.Key("comic-settings-clear-terms")
			clearBtn := outlinedButton(c, "清空搜索历史").FillWidth()
			if clearBtn.Clicked() {
				p.confirm = &confirmState{
					title:  "清空搜索历史？",
					detail: "仅删除内部搜索词记录，不影响收藏、进度和书架。",
					action: func() { p.clearSearchHistory(svc) },
				}
			}
			ui.Box(c).Height(core.Space8)
			core.Text(c, "存储说明：漫画内部 SQLite 表为权威，统一书架 media_entries 只是进度与收藏的投影。",
				core.BodySmall).TextColor(t.TextMuted)
		})
	})
}

func (p *Page) imageFavoritesView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	p.pageBar(c, t, fmt.Sprintf("图片收藏 (%d)", len(p.imageFavs)), func() { p.back(svc) }, func() {
		refresh := textButton(c, "刷新")
		if refresh.Clicked() {
			p.deferAction(func() { p.loadLibrary(svc) })
		}
	})
	p.statusBar(c, t)
	if len(p.imageFavs) == 0 {
		ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			p.centeredMessage(c, t, core.IconImage, "还没有收藏的图片",
				"打开漫画进入阅读器，翻到喜欢的那页后点「收藏本页」。",
				"回到主页", func() { p.selectSection(secHome, svc) }, false)
		})
		return
	}
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(core.Space16).Children(func() {
			cols := contentColumns(c, 200, 12, 32)
			avail := contentWidth(c, 32)
			itemW := (avail - float32(cols-1)*core.Space12) / float32(cols)
			if itemW <= 0 {
				itemW = 180
			}
			cardH := itemW / core.CoverAspect
			coverH := cardH - 6 - 16 - 16 - 26
			if coverH < 80 {
				coverH = 80
			}
			ui.Grid(c).Columns(cols).GapX(core.Space12).GapY(core.Space12).Children(func() {
				for i, f := range p.imageFavs {
					fav := f
					idx := i
					ui.Column(c).Key(fmt.Sprintf("comic-image-fav-%d", idx)).FillWidth().Children(func() {
						ui.Column(c).FillWidth().Height(cardH).Children(func() {
							comicCover(c, t, fav.ComicTitle, p.cover(c, svc, fav.CoverURL), 0, coverH, core.RadiusMD, false)
							ui.Box(c).Height(core.Space6)
							core.Text(c, fav.ComicTitle, core.BodySmall).TextColor(t.Text).MaxLines(1)
							chapter := fav.ChapterTitle
							if chapter == "" {
								chapter = fmt.Sprintf("第 %d 章", fav.ChapterNumber)
							}
							core.Text(c, fmt.Sprintf("%s · 第 %d 页", chapter, fav.Page),
								core.LabelSmall).TextColor(t.TextMuted).MaxLines(1)
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space4).Children(func() {
								p.compactButton(c, t, fmt.Sprintf("comic-image-fav-open-%d", idx), "打开来源", false, func() {
									p.openDetailRef(data.Ref{ID: fav.ComicID, SourceName: fav.SourceName},
										fav.ComicTitle, fav.CoverURL, "", svc)
								})
								p.compactButton(c, t, fmt.Sprintf("comic-image-fav-delete-%d", idx), "删除", true, func() {
									p.showConfirm("取消收藏这张图片？",
										fav.ComicTitle+" · "+fav.ChapterTitle,
										func() { p.removeImageFavorite(fav, svc) }, svc)
								})
							})
						})
					})
				}
			})
		})
	})
}
