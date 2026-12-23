package comicui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/comic/cbz"
	"github.com/rinnki-L/mimao/internal/comic/data"
	"github.com/rinnki-L/mimao/internal/comic/engine"
	"github.com/rinnki-L/mimao/internal/comic/request"
	"github.com/rinnki-L/mimao/internal/core"
)

func (p *Page) sectionView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Column(c).Fill().Padding(16, 20).Gap(12).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, sectionLabel(p.section)).FontSize(20).Bold()
			ui.Spacer(c).FillEqually()
			if p.section == secDiscover || p.section == secCategories {
				c.Key("comic-cycle-source")
				if ui.Button(c, "切换源："+displaySource(p.currentBrowseKeyLocked(), p.sources)).Clicked() {
					p.deferAction(func() { p.cycleBrowseSource(svc) })
				}
			} else {
				c.Key("comic-refresh")
				if ui.Button(c, "刷新").Clicked() {
					p.deferAction(func() { p.loadLibrary(svc) })
				}
			}
			c.Key("comic-goto-sources")
			if ui.Button(c, "源管理").Clicked() {
				p.deferAction(func() { p.openScreen(screenSources, svc) })
			}
		})
		p.statusLine(c, t)
		switch p.section {
		case secHome:
			p.homeView(c, t, svc)
		case secFavorites:
			p.favoritesView(c, t, svc)
		case secDiscover:
			p.discoverView(c, t, svc)
		case secCategories:
			p.categoriesView(c, t, svc)
		}
	})
}

func (p *Page) homeView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Scroll(c).Fill().Padding(4, 2).Gap(16).Children(func() {
		// Search
		ui.Column(c).FillWidth().Gap(8).Padding(14).Radius(14).Background(t.Surface).Children(func() {
			ui.Text(c, "搜索漫画").Bold()
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				c.Key("comic-search-input")
				ui.TextInput(c, &p.query).FillEqually().Label("搜索关键词").OnSubmit(func() {
					p.deferAction(func() { p.runSearch(svc) })
				})
				c.Key("comic-search-button")
				if ui.PrimaryButton(c, "搜索").Clicked() {
					p.deferAction(func() { p.runSearch(svc) })
				}
				c.Key("comic-search-scope")
				scope := "全部已启用源"
				if !p.searchAll {
					scope = "当前源：" + displaySource(p.currentBrowseKeyLocked(), p.sources)
				}
				if ui.Button(c, scope).Clicked() {
					p.searchAll = !p.searchAll
					p.status = "搜索范围：" + scope
				}
			})
			if len(p.recentTerms) > 0 {
				ui.Text(c, "最近搜索："+strings.Join(p.recentTerms, "、")).TextColor(t.TextMuted)
			}
		})
		if p.searched {
			p.searchResultsView(c, t, svc)
		}

		// Favorites
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, "收藏夹").FontSize(17).Bold()
				ui.Spacer(c).FillEqually()
				c.Key("comic-home-favorites-all")
				if ui.Button(c, fmt.Sprintf("查看全部 (%d)", len(p.favs))).Clicked() {
					p.deferAction(func() { p.selectSection(secFavorites, svc) })
				}
			})
			if len(p.favs) == 0 {
				p.emptyState(c, t, "还没有收藏的漫画",
					"在上面搜索后打开作品，点「收藏」即可把作品加入这里。", "", nil)
			} else {
				for i, f := range p.favs {
					fav := f
					p.libraryRow(c, t, svc, fmt.Sprintf("comic-home-fav-%d", i), i,
						f.Ref, f.Title, "收藏于 "+f.CollectedAt.Local().Format("2006-01-02"),
						"取消收藏", p.confirmUnfavorite(fav.Ref, fav.Title, svc),
						func() { p.openDetailRef(fav.Ref, fav.Title, fav.CoverURL, "", svc) })
				}
			}
		})

		// History
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, "阅读历史").FontSize(17).Bold()
				ui.Spacer(c).FillEqually()
				if len(p.history) > 0 {
					c.Key("comic-clear-history")
					if ui.Button(c, "清空历史").Clicked() {
						p.confirm = &confirmState{
							title:  "清空阅读历史？",
							detail: "将删除所有阅读进度记录，书架投影会同步更新；收藏不受影响。",
							action: func() { p.clearHistory(svc) },
						}
					}
				}
			})
			if len(p.history) == 0 {
				p.emptyState(c, t, "还没有阅读记录",
					"打开任意漫画并开始阅读后，进度会自动写到这里和统一书架。", "", nil)
			} else {
				for i, h := range p.history {
					hist := h
					sub := fmt.Sprintf("%s · 第 %d/%d 页", hist.ChapterID, hist.Page, hist.PageCount)
					p.libraryRow(c, t, svc, fmt.Sprintf("comic-home-hist-%d", i), i,
						hist.Ref, hist.Title, sub,
						"删除记录", p.confirmRemoveHistory(hist.Ref, hist.Title, svc),
						func() {
							p.openDetailRef(hist.Ref, hist.Title, hist.CoverURL, hist.ChapterID, svc)
						})
				}
			}
		})

		// Local comics / CBZ import
		p.cbzSection(c, t, svc)
	})
}

func (p *Page) searchResultsView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Text(c, "搜索结果").FontSize(17).Bold()
		if p.searchErr != "" {
			p.errorBanner(c, t, "搜索失败："+p.searchErr+"。请检查源是否启用、URL 是否可访问，再重试。", func() { p.runSearch(svc) })
			return
		}
		for _, d := range p.searchDiag {
			ui.Text(c, "源诊断："+d).TextColor(t.TextMuted)
		}
		if len(p.searchHits) == 0 {
			p.emptyState(c, t, "没有找到匹配的漫画",
				"换个关键词，或切换到其他源；也可以在源管理中导入更多 Venera 源。",
				"打开源管理", func() { p.openScreen(screenSources, svc) })
			return
		}
		for i, hit := range p.searchHits {
			h := hit
			p.libraryRow(c, t, svc, fmt.Sprintf("comic-search-hit-%d", i), i,
				data.Ref{ID: h.ID, SourceName: h.SourceKey}, h.Title,
				displaySource(h.SourceKey, p.sources)+" · "+h.Subtitle,
				"加入收藏", func() { p.collectSearchHit(h, svc) },
				func() { p.openDetailFromHit(h, svc) })
		}
	})
}

func (p *Page) libraryRow(c *ui.Context, t *ui.Theme, svc ui.Services, key string, idx int,
	ref data.Ref, title, sub string, favLabel string, favFn func(), open func()) {
	c.Key(key)
	row := ui.Row(c).FillWidth().Gap(10).Padding(10, 12).Radius(12).
		Background(t.Surface).AlignItems(ui.Center).Transition(core.RowTransition(idx)).Children(func() {
		ui.Column(c).Gap(3).Children(func() {
			ui.Text(c, title).Bold()
			if sub != "" {
				ui.Text(c, sub).TextColor(t.TextMuted)
			}
		})
		ui.Spacer(c).FillEqually()
		c.Key(key + "-open")
		if ui.Button(c, "打开").Clicked() {
			fn := open
			p.deferAction(fn)
		}
		if favLabel != "" && favFn != nil {
			c.Key(key + "-fav")
			if ui.Button(c, favLabel).Clicked() {
				fn := favFn
				p.deferAction(fn)
			}
		}
	})
	core.ApplyInteraction(row, row.Hovered(), row.Pressed())
}

func (p *Page) confirmUnfavorite(ref data.Ref, title string, svc ui.Services) func() {
	return func() {
		p.mu.Lock()
		p.confirm = &confirmState{
			title:  "取消收藏「" + title + "」？",
			detail: "会从收藏列表移除，阅读历史与进度仍保留。",
			action: func() { p.removeFavorite(ref, svc) },
		}
		p.mu.Unlock()
	}
}

func (p *Page) confirmRemoveHistory(ref data.Ref, title string, svc ui.Services) func() {
	return func() {
		p.mu.Lock()
		p.confirm = &confirmState{
			title:  "删除「" + title + "」的阅读记录？",
			detail: "会移除该作品的阅读进度记录并同步统一书架投影，收藏不受影响。",
			action: func() { p.removeHistory(ref, svc) },
		}
		p.mu.Unlock()
	}
}

func (p *Page) favoritesView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Scroll(c).Fill().Padding(4, 2).Children(func() {
		if len(p.favs) == 0 {
			p.emptyState(c, t, "收藏还是空的",
				"去主页搜索并点「收藏」，作品就会列在这里。",
				"回到主页搜索", func() { p.selectSection(secHome, svc) })
			return
		}
		for i, f := range p.favs {
			fav := f
			p.libraryRow(c, t, svc, fmt.Sprintf("comic-fav-row-%d", i), i,
				fav.Ref, fav.Title, displaySource(fav.Ref.SourceName, p.sources),
				"取消收藏", p.confirmUnfavorite(fav.Ref, fav.Title, svc),
				func() { p.openDetailRef(fav.Ref, fav.Title, fav.CoverURL, "", svc) })
		}
	})
}

func (p *Page) discoverView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Scroll(c).Fill().Padding(4, 2).Gap(14).Children(func() {
		if p.currentBrowseKeyLocked() == "" {
			p.emptyState(c, t, "还没有可用的漫画源",
				"发现页的内容来自源脚本的 explore 定义；先在源管理中导入并启用一个源。",
				"打开源管理", func() { p.openScreen(screenSources, svc) })
			return
		}
		if p.exploreErr != "" {
			p.errorBanner(c, t, "发现加载失败："+p.exploreErr+"。可重试或切换其他源。", func() { p.loadExplore(svc) })
			return
		}
		for _, d := range p.searchDiag {
			ui.Text(c, "分区诊断："+d).TextColor(t.TextMuted)
		}
		if len(p.exploreGroups) == 0 {
			p.emptyState(c, t, "当前源没有探索内容",
				"该源未提供 explore 分栏或返回为空；换一个源重试，或到主页搜索。",
				"切换源", func() { p.cycleBrowseSource(svc) })
			return
		}
		for gi, g := range p.exploreGroups {
			group := g
			ui.Column(c).Key(fmt.Sprintf("comic-explore-group-%d", gi)).FillWidth().Gap(8).
				Transition(core.RowTransition(gi)).Children(func() {
				ui.Text(c, group.Title).FontSize(17).Bold()
				if len(group.Diagnostics) > 0 {
					ui.Text(c, "分区诊断："+strings.Join(group.Diagnostics, "；")).TextColor(t.TextMuted)
				}
				if len(group.Comics) == 0 {
					p.emptyState(c, t, "分区「"+group.Title+"」暂时没有漫画",
						"可切换源，或稍后重试。", "切换源", func() { p.cycleBrowseSource(svc) })
					return
				}
				for ci, item := range group.Comics {
					it := item
					key := fmt.Sprintf("comic-explore-%d-%d", gi, ci)
					c.Key(key)
					btn := ui.Button(c, it.Title).FillWidth().Transition(core.RowTransition(ci))
					btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
					if btn.Clicked() {
						hit := searchHit{Summary: it, SourceKey: p.currentBrowseKeyLocked()}
						p.deferAction(func() { p.openDetailFromHit(hit, svc) })
					}
				}
			})
		}
	})
}

func (p *Page) categoriesView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Scroll(c).Fill().Padding(4, 2).Gap(14).Children(func() {
		if p.currentBrowseKeyLocked() == "" {
			p.emptyState(c, t, "还没有可用的漫画源",
				"分类树来自源脚本的 category 定义；先在源管理中导入并启用一个源。",
				"打开源管理", func() { p.openScreen(screenSources, svc) })
			return
		}
		if p.catErr != "" {
			p.errorBanner(c, t, "分类加载失败："+p.catErr+"。可重试或切换源。", func() { p.loadCategories(svc) })
			return
		}
		if p.category == nil {
			p.emptyState(c, t, "当前源没有分类树",
				"可以切换到其他源看看，或到发现页浏览探索分栏。",
				"切换源", func() { p.cycleBrowseSource(svc) })
			return
		}
		for pi, part := range p.category.Parts {
			pt := part
			ui.Column(c).Key(fmt.Sprintf("comic-cat-part-%d", pi)).FillWidth().Gap(6).
				Transition(core.RowTransition(pi)).Children(func() {
				if pt.Name != "" {
					ui.Text(c, pt.Name).Bold()
				}
				for ii, item := range pt.Items {
					it := item
					c.Key(fmt.Sprintf("comic-cat-%d-%d", pi, ii))
					btn := ui.Button(c, it.Name).Transition(core.RowTransition(ii))
					btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
					if btn.Clicked() {
						item := it
						p.deferAction(func() { p.selectCategoryItem(item, svc) })
					}
				}
			})
		}
		if p.catSelected != nil {
			ui.Text(c, "分类结果："+p.catSelected.Name).FontSize(17).Bold()
			if len(p.catComics) == 0 {
				p.emptyState(c, t, "这个分类下没有漫画",
					"换一个分类，或切换源重试。", "", nil)
			} else {
				for ci, item := range p.catComics {
					it := item
					c.Key(fmt.Sprintf("comic-cat-hit-%d", ci))
					btn := ui.Button(c, it.Title).FillWidth().Transition(core.RowTransition(ci))
					btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
					if btn.Clicked() {
						hit := searchHit{Summary: it, SourceKey: p.currentBrowseKeyLocked()}
						p.deferAction(func() { p.openDetailFromHit(hit, svc) })
					}
				}
			}
		}
	})
}

func (p *Page) cbzSection(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Column(c).FillWidth().Gap(8).Padding(14).Radius(14).Background(t.Surface).Children(func() {
		ui.Text(c, "本地漫画 · CBZ 导入").FontSize(17).Bold()
		ui.Text(c, "输入 .cbz 文件路径并导入，解析后写入本地漫画库并投影到统一书架。").TextColor(t.TextMuted)
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			c.Key("comic-cbz-path")
			ui.TextInput(c, &p.cbzPath).FillEqually().Label("CBZ 文件路径")
			c.Key("comic-cbz-import")
			if ui.PrimaryButton(c, "导入 CBZ").Clicked() {
				p.deferAction(func() { p.importCBZ(svc) })
			}
		})
		if p.cbzErr != "" {
			ui.Text(c, "导入失败："+p.cbzErr+"。请确认路径存在且为有效的 .cbz 压缩包。").TextColor(t.Danger)
		}
		if len(p.locals) == 0 {
			ui.Text(c, "还没有本地漫画；导入 CBZ 后会显示在这里。").TextColor(t.TextMuted)
		} else {
			for i, l := range p.locals {
				loc := l
				p.libraryRow(c, t, svc, fmt.Sprintf("comic-local-%d", i), i,
					loc.Ref, loc.Title, fmt.Sprintf("本地 · %d 页", loc.PageCount),
					"取消收藏", p.confirmUnfavorite(loc.Ref, loc.Title, svc),
					func() { p.openLocalDetail(loc, svc) })
			}
		}
	})
}

func (p *Page) detailView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Scroll(c).Fill().Padding(16, 20).Gap(12).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			c.Key("comic-detail-back")
			if ui.Button(c, "返回").Clicked() {
				p.deferAction(func() { p.back(svc) })
			}
			ui.Text(c, p.detailTitle).FontSize(20).Bold()
			ui.Spacer(c).FillEqually()
			c.Key("comic-detail-refresh")
			if ui.Button(c, "刷新详情").Clicked() {
				p.deferAction(func() { p.reloadDetail(svc) })
			}
		})
		p.statusLine(c, t)
		if p.detailErr != "" {
			p.errorBanner(c, t, "详情加载失败："+p.detailErr+"。请检查源是否可用后重试。", func() { p.reloadDetail(svc) })
			return
		}
		if p.detail == nil {
			loading := ui.Text(c, "正在加载作品详情…").TextColor(t.TextMuted)
			core.PulseOpacity(loading, "comic-detail-loading", 0.45, 1)
			return
		}
		ui.Row(c).FillWidth().Gap(16).Children(func() {
			if p.detailCoverSrc != nil {
				ui.Image(c, p.detailCoverSrc).Key("comic-detail-cover").Width(120).Height(160).
					Fit(ui.Cover).Radius(10).ContentTransition(ui.ContentTransition{})
			} else {
				ui.Column(c).Width(120).Height(160).Center().Radius(10).Background(t.Surface).Children(func() {
					ui.Text(c, "无封面").TextColor(t.TextMuted)
				})
			}
			ui.Column(c).Gap(8).Children(func() {
				ui.Text(c, p.detail.Title).FontSize(18).Bold()
				if p.detail.Subtitle != "" {
					ui.Text(c, p.detail.Subtitle).TextColor(t.TextMuted)
				}
				if len(p.detail.Tags) > 0 {
					keys := make([]string, 0, len(p.detail.Tags))
					for k := range p.detail.Tags {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					for _, k := range keys {
						ui.Text(c, k+"："+strings.Join(p.detail.Tags[k], "、")).TextColor(t.TextMuted)
					}
				}
				if p.detailProgress != nil {
					ui.Text(c, fmt.Sprintf("上次阅读：%s 第 %d/%d 页",
						p.detailProgress.ChapterID, p.detailProgress.Page, p.detailProgress.PageCount)).
						TextColor(t.TextMuted).ContentTransition(ui.ContentTransition{Numeric: true})
				}
				ui.Row(c).Gap(8).Children(func() {
					c.Key("comic-detail-fav")
					favLabel := "收藏作品"
					if p.detailFav {
						favLabel = "已收藏作品"
					}
					if ui.Button(c, favLabel).Clicked() {
						p.deferAction(func() { p.toggleDetailFavorite(svc) })
					}
					c.Key("comic-detail-read")
					readLabel := "开始阅读"
					if p.detailProgress != nil {
						readLabel = "继续阅读"
					}
					if ui.PrimaryButton(c, readLabel).Clicked() {
						p.deferAction(func() { p.openReader(-1, svc) })
					}
					c.Key("comic-detail-image-favs")
					if ui.Button(c, "图片收藏").Clicked() {
						p.deferAction(func() { p.openScreen(screenImageFavorites, svc) })
					}
				})
			})
		})
		if p.detail.Description != "" {
			ui.Text(c, p.detail.Description)
		}
		ui.Text(c, fmt.Sprintf("章节 (%d)", len(p.detail.Chapters))).FontSize(17).Bold()
		if len(p.detail.Chapters) == 0 {
			p.emptyState(c, t, "没有可用的章节列表",
				"可能是源规则暂未返回章节；点「刷新详情」重试，或到源管理查看该源诊断。",
				"刷新详情", func() { p.reloadDetail(svc) })
			return
		}
		for i, ch := range p.detail.Chapters {
			chIdx := i
			c.Key(fmt.Sprintf("comic-chapter-%d", i))
			btn := ui.Button(c, fmt.Sprintf("%s · %s", ch.ID, ch.Title)).FillWidth().
				Transition(core.RowTransition(i))
			btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
			if btn.Clicked() {
				idx := chIdx
				p.deferAction(func() { p.openReader(idx, svc) })
			}
		}
	})
}

func (p *Page) readerView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	r := p.reader
	if r == nil {
		ui.Column(c).Fill().Padding(24).Gap(12).Children(func() {
			ui.Text(c, "阅读器没有可显示的章节").Bold()
			c.Key("comic-reader-back-empty")
			if ui.Button(c, "返回详情").Clicked() {
				p.deferAction(func() { p.backToDetail(svc) })
			}
		})
		return
	}
	ch, _ := r.currentChapter()
	ui.Column(c).Fill().Padding(12, 16).Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			c.Key("comic-reader-back")
			if ui.Button(c, "返回").Clicked() {
				p.deferAction(func() { p.backToDetail(svc) })
			}
			ui.Text(c, r.title+" · "+ch.Title).Bold()
			ui.Spacer(c).FillEqually()
			ui.Text(c, fmt.Sprintf("第 %d / %d 页", r.pageIndex+1, len(r.pages))).
				TextColor(t.TextMuted).ContentTransition(ui.ContentTransition{Numeric: true})
			c.Key("comic-reader-image-fav")
			label := "收藏本页"
			if p.imageFavored {
				label = "已收藏本页"
			}
			if ui.Button(c, label).Disabled(len(r.pages) == 0).Clicked() {
				p.deferAction(func() { p.toggleImageFavorite(svc) })
			}
		})
		p.statusLine(c, t)
		if len(r.pages) > 0 {
			ui.Row(c).Key("comic-reader-progress-track").FillWidth().Height(4).Radius(2).
				Background(t.Surface).Children(func() {
				bar := ui.Box(c).Key("comic-reader-progress-bar").Height(4)
				pct := core.AnimatedValue(bar, "comic-reader-progress",
					float32(r.pageIndex+1)/float32(len(r.pages))*100)
				bar.WidthPercent(pct).Radius(2).Background(t.Accent)
			})
		}
		if p.progressErr != "" {
			ui.Text(c, "进度写入失败："+p.progressErr+"。请检查存储目录是否可写。").TextColor(t.Danger)
		}
		if p.imageErr != "" {
			p.errorBanner(c, t, "图片加载失败："+p.imageErr+"。可重试或切换章节。", func() { p.startReaderPage(svc) })
		} else if p.imageSrc != nil {
			ui.Column(c).Fill().Center().Children(func() {
				ui.Image(c, p.imageSrc).Key("comic-reader-image").MaxWidth(960).Fit(ui.Contain).
					ContentTransition(ui.ContentTransition{})
			})
		} else if len(r.pages) == 0 && !p.active {
			p.emptyState(c, t, "这一章没有图片",
				"换一章试试，或到源管理查看该源诊断；本地漫画请确认文件仍在目录内。",
				"重试", func() { p.startReaderPage(svc) })
		} else {
			loading := ui.Text(c, "正在加载第 "+fmt.Sprint(r.pageIndex+1)+" 页…").TextColor(t.TextMuted)
			core.PulseOpacity(loading, "comic-reader-loading", 0.45, 1)
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			c.Key("comic-reader-prev-page")
			if ui.Button(c, "上一页").Disabled(r.pageIndex <= 0).Clicked() {
				p.deferAction(func() { p.stepPage(-1, svc) })
			}
			c.Key("comic-reader-next-page")
			if ui.Button(c, "下一页").Disabled(r.pageIndex+1 >= len(r.pages)).Clicked() {
				p.deferAction(func() { p.stepPage(1, svc) })
			}
			ui.Spacer(c).FillEqually()
			c.Key("comic-reader-prev-chapter")
			if ui.Button(c, "上一章").Disabled(r.chapterIndex <= 0).Clicked() {
				p.deferAction(func() { p.stepChapter(-1, svc) })
			}
			c.Key("comic-reader-next-chapter")
			if ui.Button(c, "下一章").Disabled(r.chapterIndex+1 >= len(r.chapters)).Clicked() {
				p.deferAction(func() { p.stepChapter(1, svc) })
			}
		})
	})
}

func (p *Page) sourcesView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Scroll(c).Fill().Padding(16, 20).Gap(12).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			c.Key("comic-sources-back")
			if ui.Button(c, "返回").Clicked() {
				p.deferAction(func() { p.back(svc) })
			}
			ui.Text(c, "源管理").FontSize(20).Bold()
			ui.Spacer(c).FillEqually()
			c.Key("comic-sources-sync")
			if ui.Button(c, "重新对账").Clicked() {
				p.deferAction(func() { p.syncPool(svc) })
			}
			c.Key("comic-sources-refresh")
			if ui.Button(c, "刷新").Clicked() {
				p.deferAction(func() { p.loadSources(svc) })
			}
		})
		p.statusLine(c, t)
		if len(p.loadFailures) > 0 {
			ui.Column(c).Key("comic-source-load-failures").FillWidth().Gap(4).Padding(12).Radius(12).
				Background(t.Surface).Transition(core.PanelTransition()).Children(func() {
				ui.Text(c, "启动时加载失败的源：").Bold().TextColor(t.Danger)
				for _, f := range p.loadFailures {
					ui.Text(c, "• "+f).TextColor(t.Danger)
				}
				ui.Text(c, "下一步：点「重新对账」重试，或删除坏源后重新导入脚本。").TextColor(t.TextMuted)
			})
		}
		ui.Column(c).FillWidth().Gap(8).Padding(14).Radius(14).Background(t.Surface).Children(func() {
			ui.Text(c, "从 URL 导入 Venera 源").Bold()
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				c.Key("comic-source-url")
				ui.TextInput(c, &p.sourceURL).FillEqually().Label("源脚本 URL")
				c.Key("comic-source-import")
				if ui.PrimaryButton(c, "从 URL 导入").Clicked() {
					p.deferAction(func() { p.importSource(svc) })
				}
			})
			if p.sourceErr != "" {
				ui.Text(c, "导入失败："+p.sourceErr+"。请确认 URL 可访问且内容为 extends ComicSource 的脚本。").TextColor(t.Danger)
			}
		})
		if len(p.sources) == 0 {
			p.emptyState(c, t, "还没有导入漫画源",
				"在上方填入 Venera 源脚本 URL 点「从 URL 导入」；也可以到设置页导入本地 CBZ。",
				"打开设置", func() { p.openScreen(screenSettings, svc) })
			return
		}
		ui.Text(c, fmt.Sprintf("已导入源 (%d)", len(p.sources))).FontSize(17).Bold()
		for i, s := range p.sources {
			src := s
			c.Key(fmt.Sprintf("comic-source-row-%d", i))
			row := ui.Column(c).FillWidth().Gap(6).Padding(12).Radius(12).Background(t.Surface).
				Transition(core.RowTransition(i)).Children(func() {
				name := src.Name
				if name == "" {
					name = src.Key
				}
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Column(c).Gap(2).Children(func() {
						ui.Text(c, name+" ("+src.Key+")").Bold()
						ui.Text(c, fmt.Sprintf("版本 %s · %s", src.Version, src.URL)).TextColor(t.TextMuted)
					})
					ui.Spacer(c).FillEqually()
					c.Key(fmt.Sprintf("comic-source-toggle-%d", i))
					label := "禁用"
					if !src.Enabled {
						label = "启用"
					}
					if ui.Button(c, label).Clicked() {
						p.deferAction(func() { p.toggleSourceEnabled(src.Key, !src.Enabled, svc) })
					}
					c.Key(fmt.Sprintf("comic-source-delete-%d", i))
					if ui.Button(c, "删除").Clicked() {
						p.confirm = &confirmState{
							title:  "删除源「" + name + "」？",
							detail: "会从源仓库与运行时移除该脚本；已收藏与阅读进度仍保留。",
							action: func() { p.deleteSource(src.Key, svc) },
						}
					}
				})
				if lines := p.sourceDiag[src.Key]; len(lines) > 0 {
					for _, d := range lines {
						ui.Text(c, "诊断："+d).TextColor(t.TextMuted)
					}
				}
			})
			core.ApplyInteraction(row, row.Hovered(), row.Pressed())
		}
	})
}

func (p *Page) settingsView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Scroll(c).Fill().Padding(16, 20).Gap(12).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			c.Key("comic-settings-back")
			if ui.Button(c, "返回").Clicked() {
				p.deferAction(func() { p.back(svc) })
			}
			ui.Spacer(c).Width(10)
			ui.Text(c, "漫画设置").FontSize(20).Bold()
		})
		p.statusLine(c, t)
		c.Key("comic-settings-sources")
		if ui.Button(c, "源管理（导入 / 启用 / 诊断）").FillWidth().Clicked() {
			p.deferAction(func() { p.openScreen(screenSources, svc) })
		}
		c.Key("comic-settings-image-favs")
		if ui.Button(c, fmt.Sprintf("图片收藏 (%d)", len(p.imageFavs))).FillWidth().Clicked() {
			p.deferAction(func() { p.openScreen(screenImageFavorites, svc) })
		}
		c.Key("comic-settings-home")
		if ui.Button(c, "CBZ 导入与本地漫画").FillWidth().Clicked() {
			p.deferAction(func() { p.selectSection(secHome, svc) })
		}
		c.Key("comic-settings-clear-terms")
		if ui.Button(c, "清空搜索历史").FillWidth().Clicked() {
			p.confirm = &confirmState{
				title:  "清空搜索历史？",
				detail: "仅删除内部搜索词记录，不影响收藏、进度和书架。",
				action: func() { p.clearSearchHistory(svc) },
			}
		}
		ui.Text(c, "存储说明：漫画内部 SQLite 表为权威，统一书架 media_entries 只是进度与收藏的投影。").
			TextColor(t.TextMuted)
	})
}

func (p *Page) imageFavoritesView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Scroll(c).Fill().Padding(16, 20).Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			c.Key("comic-image-favs-back")
			if ui.Button(c, "返回").Clicked() {
				p.deferAction(func() { p.back(svc) })
			}
			ui.Spacer(c).Width(10)
			ui.Text(c, fmt.Sprintf("图片收藏 (%d)", len(p.imageFavs))).FontSize(20).Bold()
		})
		p.statusLine(c, t)
		if len(p.imageFavs) == 0 {
			p.emptyState(c, t, "还没有收藏的图片",
				"打开漫画进入阅读器，翻到喜欢的那页后点「收藏本页」。",
				"回到主页", func() { p.selectSection(secHome, svc) })
			return
		}
		for i, f := range p.imageFavs {
			fav := f
			c.Key(fmt.Sprintf("comic-image-fav-%d", i))
			row := ui.Row(c).FillWidth().Gap(10).Padding(10, 12).Radius(12).Background(t.Surface).
				AlignItems(ui.Center).Transition(core.RowTransition(i)).Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, fav.ComicTitle+" · "+fav.ChapterTitle+" 第"+fmt.Sprint(fav.Page)+"页").Bold()
					ui.Text(c, fav.ImageURL).TextColor(t.TextMuted)
				})
				ui.Spacer(c).FillEqually()
				c.Key(fmt.Sprintf("comic-image-fav-open-%d", i))
				if ui.Button(c, "打开来源").Clicked() {
					p.deferAction(func() {
						p.openDetailRef(data.Ref{ID: fav.ComicID, SourceName: fav.SourceName},
							fav.ComicTitle, fav.CoverURL, "", svc)
					})
				}
				c.Key(fmt.Sprintf("comic-image-fav-delete-%d", i))
				if ui.Button(c, "删除").Clicked() {
					p.confirm = &confirmState{
						title:  "取消收藏这张图片？",
						detail: fav.ComicTitle + " · " + fav.ChapterTitle,
						action: func() { p.removeImageFavorite(fav, svc) },
					}
				}
			})
			core.ApplyInteraction(row, row.Hovered(), row.Pressed())
		}
	})
}

// --- Actions ---------------------------------------------------------------

func (p *Page) openDetailFromHit(hit searchHit, svc ui.Services) {
	p.openDetail(data.Ref{ID: hit.ID, SourceName: hit.SourceKey},
		hit.SourceKey, hit.ID, hit.Title, hit.Cover, false, svc)
}

func (p *Page) openDetailRef(ref data.Ref, title, cover, chapterID string, svc ui.Services) {
	p.openDetail(ref, ref.SourceName, ref.ID, title, cover, false, svc)
}

func (p *Page) openLocalDetail(loc data.LocalComic, svc ui.Services) {
	p.openDetail(loc.Ref, data.LocalSource, loc.Ref.ID, loc.Title, loc.CoverPath, true, svc)
}

func (p *Page) openDetail(ref data.Ref, sourceKey, comicID, title, cover string, isLocal bool, svc ui.Services) {
	m := p.m
	p.mu.Lock()
	p.detailRef = ref
	p.detailSourceKey = sourceKey
	p.detailComicID = comicID
	p.detailTitle = title
	p.detailCover = cover
	p.detailLocal = isLocal
	p.detail = nil
	p.detailErr = ""
	p.detailFav = false
	p.detailProgress = nil
	p.detailCoverSrc = nil
	p.detailManifest = nil
	p.screen = screenDetail
	p.confirm = nil
	p.status = "正在加载「" + title + "」详情…"
	p.bumpJobLocked()
	p.deferAction(func() {
		p.runJob(svc, func(ctx context.Context) jobResult {
			_ = m.openCorrectsProjection(ctx, ref)
			fav, _ := m.collect().IsCollected(ctx, ref)
			prog, _ := m.history().Latest(ctx, ref)
			res := jobResult{kind: jobDetail, detailFav: fav, progress: prog}
			if isLocal {
				manifest, err := loadLocalManifest(ref.ID, m.dataDir())
				if err != nil {
					res.err = "读取本地漫画清单失败：" + err.Error()
					return res
				}
				res.manifest = manifest
				detail := &engine.Detail{Title: title, Cover: cover, Description: manifest.Description}
				for _, ch := range manifest.Chapters {
					detail.Chapters = append(detail.Chapters, engine.Chapter{ID: ch.ID, Title: ch.Title})
				}
				res.detail = detail
				res.coverSrc = decodeLocalImage(manifest, cover)
				return res
			}
			dr := m.engine().Detail(ctx, sourceKey, comicID)
			if len(dr.Items) > 0 {
				res.detail = &dr.Items[0]
			}
			if len(dr.Diagnostics) > 0 {
				res.err = strings.Join(dr.Diagnostics, "；")
			}
			res.coverSrc = decodeRemoteImage(ctx, m, cover, nil)
			return res
		})
	})
	p.mu.Unlock()
}

func (p *Page) reloadDetail(svc ui.Services) {
	p.mu.Lock()
	ref, src, id, title, cover := p.detailRef, p.detailSourceKey, p.detailComicID, p.detailTitle, p.detailCover
	isLocal := p.detailLocal
	p.detail = nil
	p.detailErr = ""
	p.mu.Unlock()
	p.openDetail(ref, src, id, title, cover, isLocal, svc)
}

func (p *Page) backToDetail(svc ui.Services) {
	p.mu.Lock()
	p.screen = screenDetail
	p.reader = nil
	p.imageSrc = nil
	p.confirm = nil
	p.status = "已返回详情"
	p.bumpJobLocked()
	p.mu.Unlock()
}

func (p *Page) collectSearchHit(hit searchHit, svc ui.Services) {
	m := p.m
	ref := data.Ref{ID: hit.ID, SourceName: hit.SourceKey}
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.collect().Collect(ctx, ref, hit.Title, hit.Cover, "{}", time.Time{})
		res := p.librarySnapshot(ctx)
		if err != nil {
			res.status = "收藏失败：" + err.Error()
		} else {
			res.status = "已收藏：" + hit.Title
		}
		return res
	})
}

func (p *Page) toggleDetailFavorite(svc ui.Services) {
	m := p.m
	p.mu.Lock()
	ref, title, cover, fav := p.detailRef, p.detailTitle, p.detailCover, p.detailFav
	p.mu.Unlock()
	p.runJob(svc, func(ctx context.Context) jobResult {
		var err error
		if fav {
			err = m.collect().Remove(ctx, ref)
		} else {
			err = m.collect().Collect(ctx, ref, title, cover, "{}", time.Time{})
		}
		out := jobResult{kind: jobDetailFavorite, detailFav: !fav}
		if now, ferr := m.collect().IsCollected(ctx, ref); ferr == nil {
			out.detailFav = now
		}
		if h, herr := m.history().Latest(ctx, ref); herr == nil {
			out.progress = h
		}
		if err != nil {
			out.status = "收藏操作失败：" + err.Error()
		} else if fav {
			out.status = "已取消收藏"
		} else {
			out.status = "已收藏"
		}
		return out
	})
}

func (p *Page) openReader(chapterIndex int, svc ui.Services) {
	m := p.m
	p.mu.Lock()
	det := p.detail
	ref := p.detailRef
	title := p.detailTitle
	cover := p.detailCover
	src := p.detailSourceKey
	comicID := p.detailComicID
	isLocal := p.detailLocal
	if det == nil || len(det.Chapters) == 0 {
		p.status = "详情还没有章节，无法开始阅读"
		p.mu.Unlock()
		return
	}
	if chapterIndex < 0 {
		chapterIndex = 0
		// Resume from authoritative history when its chapter matches.
		if h := p.detailProgress; h != nil {
			for i, ch := range det.Chapters {
				if ch.ID == h.ChapterID {
					chapterIndex = i
					break
				}
			}
		}
	}
	chapters := append([]engine.Chapter(nil), det.Chapters...)
	rec := m.newRecorder(ref, title, cover)
	startPage := 0
	if h := p.detailProgress; h != nil && h.ChapterID == chapters[chapterIndex].ID && h.Page > 0 {
		startPage = h.Page - 1
	}
	p.reader = &readerState{
		ref:          ref,
		sourceKey:    src,
		comicID:      comicID,
		title:        title,
		cover:        cover,
		chapters:     chapters,
		chapterIndex: chapterIndex,
		pageIndex:    startPage,
		recorder:     rec,
		isLocal:      isLocal,
	}
	p.screen = screenReader
	p.imageSrc = nil
	p.imageErr = ""
	p.progressErr = ""
	p.status = "正在加载章节…"
	p.bumpJobLocked()
	p.deferAction(func() { p.startReaderPage(svc) })
	p.mu.Unlock()
}

func (p *Page) startReaderPage(svc ui.Services) {
	m := p.m
	p.mu.Lock()
	if p.screen != screenReader || p.reader == nil {
		p.mu.Unlock()
		return
	}
	r := *p.reader // immutable copy for the goroutine
	ch, ok := r.currentChapter()
	if !ok {
		p.mu.Unlock()
		return
	}
	manifest := p.detailManifest
	p.imageSrc = nil
	p.imageErr = ""
	p.status = fmt.Sprintf("正在加载 %s · 第 %d 页…", ch.Title, r.pageIndex+1)
	p.mu.Unlock()

	p.runJob(svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobReaderPage}
		_ = m.openCorrectsProjection(ctx, r.ref)
		var pages []engine.ImageRef
		var diag []string
		if r.isLocal {
			pages = localChapterPages(manifest, ch, m.dataDir())
			if len(pages) == 0 {
				diag = append(diag, "本地章节目录中没有图片")
			}
		} else {
			loaded := m.engine().ImagesWithHeaders(ctx, r.sourceKey, r.comicID, ch.ID)
			pages = loaded.Items
			diag = loaded.Diagnostics
		}
		res.readerPages = pages
		if len(diag) > 0 {
			res.imageErr = strings.Join(diag, "；")
		}
		pageNum := r.pageIndex + 1
		if pageNum < 1 {
			pageNum = 1
		}
		if pageNum > len(pages) {
			pageNum = len(pages)
		}
		if r.recorder != nil && len(pages) > 0 {
			p.readerMu.Lock()
			err := r.recorder.Persist(ctx, data.Progress{
				ChapterID: ch.ID,
				Page:      pageNum,
				PageCount: len(pages),
			})
			p.readerMu.Unlock()
			if err != nil {
				res.progressErr = err.Error()
			}
		}
		if len(pages) > 0 {
			idx := r.pageIndex
			if idx < 0 {
				idx = 0
			}
			if idx >= len(pages) {
				idx = len(pages) - 1
			}
			img := pages[idx]
			src, err := fetchPageImage(ctx, m, img)
			if err != nil {
				res.imageErr = err.Error()
			} else {
				res.imageSrc = src
			}
		}
		favs, err := m.imageFavs().All(ctx)
		if err == nil && len(pages) > 0 && r.pageIndex >= 0 && r.pageIndex < len(pages) {
			url := pages[r.pageIndex].URL
			for _, f := range favs {
				if f.SourceName == r.ref.SourceName && f.ComicID == r.ref.ID &&
					f.ChapterID == ch.ID && f.Page == pageNum && f.ImageURL == url {
					res.imageFavored = true
					break
				}
			}
		}
		return res
	})
}

func (p *Page) stepPage(delta int, svc ui.Services) {
	p.mu.Lock()
	if p.reader == nil {
		p.mu.Unlock()
		return
	}
	next := p.reader.pageIndex + delta
	if next < 0 || next >= len(p.reader.pages) {
		p.mu.Unlock()
		return
	}
	p.reader.pageIndex = next
	p.bumpJobLocked()
	p.deferAction(func() { p.startReaderPage(svc) })
	p.mu.Unlock()
}

func (p *Page) stepChapter(delta int, svc ui.Services) {
	p.mu.Lock()
	if p.reader == nil {
		p.mu.Unlock()
		return
	}
	next := p.reader.chapterIndex + delta
	if next < 0 || next >= len(p.reader.chapters) {
		p.mu.Unlock()
		return
	}
	p.reader.chapterIndex = next
	p.reader.pageIndex = 0
	p.reader.pages = nil
	p.imageSrc = nil
	p.imageErr = ""
	p.bumpJobLocked()
	p.deferAction(func() { p.startReaderPage(svc) })
	p.mu.Unlock()
}

func (p *Page) toggleImageFavorite(svc ui.Services) {
	m := p.m
	p.mu.Lock()
	r := p.reader
	favored := p.imageFavored
	if r == nil {
		p.mu.Unlock()
		return
	}
	ch, ok := r.currentChapter()
	img, hasImg := r.currentPage()
	if !ok || !hasImg {
		p.status = "当前页没有图片可收藏"
		p.mu.Unlock()
		return
	}
	page := r.pageIndex + 1
	comicTitle, chapterTitle, cover, sourceKey, comicID, chapterID := r.title, ch.Title, r.cover, r.ref.SourceName, r.ref.ID, ch.ID
	p.mu.Unlock()
	p.runJob(svc, func(ctx context.Context) jobResult {
		var err error
		if favored {
			err = m.imageFavs().Remove(sourceKey, comicID, chapterID, page)
		} else {
			err = m.imageFavs().Save(data.ImageFavorite{
				SourceName:   sourceKey,
				ComicID:      comicID,
				ChapterID:    chapterID,
				Page:         page,
				ComicTitle:   comicTitle,
				ChapterTitle: chapterTitle,
				ImageURL:     img.URL,
				CoverURL:     cover,
				PageCount:    page,
			})
		}
		out := jobResult{kind: jobImageFavorite, imageFavored: favored}
		if err != nil {
			out.status = "图片收藏失败：" + err.Error()
		} else {
			out.imageFavored = !favored
			if favored {
				out.status = "已取消收藏本页图片"
			} else {
				out.status = "已收藏本页图片"
			}
		}
		return out
	})
}

func (p *Page) removeImageFavorite(fav data.ImageFavorite, svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.imageFavs().Remove(fav.SourceName, fav.ComicID, fav.ChapterID, fav.Page)
		res := p.librarySnapshot(ctx)
		if err != nil {
			res.status = "删除图片收藏失败：" + err.Error()
		} else {
			res.status = "已删除图片收藏"
		}
		return res
	})
}

func (p *Page) selectCategoryItem(item engine.CategoryItem, svc ui.Services) {
	m := p.m
	p.mu.Lock()
	p.catSelected = &item
	p.catComics = nil
	p.catErr = ""
	key := p.currentBrowseKeyLocked()
	p.bumpJobLocked()
	p.deferAction(func() {
		p.runJob(svc, func(ctx context.Context) jobResult {
			res := m.engine().CategoryComics(ctx, key, item, 1)
			out := jobResult{kind: jobCategoryComics}
			for _, g := range res.Items {
				out.catComics = append(out.catComics, g.Comics...)
			}
			if len(res.Diagnostics) > 0 {
				out.err = strings.Join(res.Diagnostics, "；")
			}
			return out
		})
	})
	p.mu.Unlock()
}

func (p *Page) importSource(svc ui.Services) {
	m := p.m
	p.mu.Lock()
	rawURL := strings.TrimSpace(p.sourceURL)
	if rawURL == "" {
		p.sourceErr = "请先填入源脚本 URL"
		p.status = "源 URL 不能为空"
		p.mu.Unlock()
		return
	}
	p.sourceErr = ""
	p.status = "正在导入源脚本…"
	p.mu.Unlock()
	p.runJob(svc, func(ctx context.Context) jobResult {
		src, err := m.sourceManager().ImportSource(ctx, rawURL)
		sources, lerr := m.sources().List()
		diag := sourceDiagnostics(m, sources)
		out := jobResult{kind: jobSourceImport, sources: sources, sourceDiag: diag}
		if err != nil {
			out.err = err.Error()
			out.status = "源导入失败"
			return out
		}
		out.status = "已导入源：" + src.Key
		_ = lerr
		return out
	})
}

func (p *Page) toggleSourceEnabled(key string, enabled bool, svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.sources().SetEnabled(key, enabled)
		if err == nil {
			err = m.sourceManager().SyncPool()
		}
		sources, lerr := m.sources().List()
		out := jobResult{kind: jobSources, sources: sources, sourceDiag: sourceDiagnostics(m, sources)}
		if lerr != nil {
			out.err = lerr.Error()
		}
		if err != nil {
			out.status = "切换源状态失败：" + err.Error()
		} else if enabled {
			out.status = "已启用源：" + key
		} else {
			out.status = "已禁用源：" + key
		}
		return out
	})
}

func (p *Page) deleteSource(key string, svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.sources().Delete(key)
		if err == nil {
			err = m.sourceManager().SyncPool()
		}
		sources, lerr := m.sources().List()
		out := jobResult{kind: jobSources, sources: sources, sourceDiag: sourceDiagnostics(m, sources)}
		if lerr != nil {
			out.err = lerr.Error()
		}
		if err != nil {
			out.status = "删除源失败：" + err.Error()
		} else {
			out.status = "已删除源：" + key
		}
		return out
	})
}

func (p *Page) syncPool(svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.sourceManager().SyncPool()
		sources, lerr := m.sources().List()
		out := jobResult{kind: jobSources, sources: sources}
		if lerr != nil {
			out.err = lerr.Error()
		}
		if err != nil {
			out.err = "重新对账失败：" + err.Error()
		} else {
			out.status = "源运行时已对账"
		}
		out.sourceDiag = sourceDiagnostics(m, sources)
		return out
	})
}

func (p *Page) importCBZ(svc ui.Services) {
	m := p.m
	p.mu.Lock()
	path := strings.TrimSpace(p.cbzPath)
	if path == "" {
		p.cbzErr = "请填写 .cbz 文件路径"
		p.mu.Unlock()
		return
	}
	p.cbzErr = ""
	p.status = "正在导入 CBZ…"
	p.mu.Unlock()
	p.runJob(svc, func(ctx context.Context) jobResult {
		fail := func(msg string) jobResult {
			res := p.librarySnapshot(ctx)
			res.kind = jobCBZImport
			res.hasSnapshot = true
			res.err = msg
			res.status = "CBZ 导入失败"
			return res
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return fail(err.Error())
		}
		root := filepath.Join(m.dataDir(), "comic_local")
		imported, err := cbz.ImportFile(filepath.Base(path), raw, root)
		if err != nil {
			return fail(err.Error())
		}
		loc := data.LocalComic{
			Ref:        data.Ref{ID: imported.ID, SourceName: data.LocalSource},
			Title:      imported.Title,
			FolderPath: imported.FolderPath,
			CoverPath:  imported.CoverPath,
			PageCount:  imported.PageCount,
			Payload:    imported.ManifestJSON,
		}
		if err := m.local().Import(ctx, loc); err != nil {
			return fail(err.Error())
		}
		res := p.librarySnapshot(ctx)
		res.kind = jobCBZImport
		res.hasSnapshot = true
		res.imported = &loc
		res.status = "CBZ 已导入：" + loc.Title
		return res
	})
}

func (p *Page) removeFavorite(ref data.Ref, svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.collect().Remove(ctx, ref)
		res := p.librarySnapshot(ctx)
		if err != nil {
			res.status = "取消收藏失败：" + err.Error()
		} else {
			res.status = "已取消收藏"
		}
		return res
	})
}

func (p *Page) removeHistory(ref data.Ref, svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.history().Remove(ctx, ref)
		res := p.librarySnapshot(ctx)
		if err != nil {
			res.status = "删除阅读记录失败：" + err.Error()
		} else {
			res.status = "已删除阅读记录"
		}
		return res
	})
}

func (p *Page) clearHistory(svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.history().Clear(ctx)
		res := p.librarySnapshot(ctx)
		if err != nil {
			res.status = "清空历史失败：" + err.Error()
		} else {
			res.status = "已清空阅读历史"
		}
		return res
	})
}

func (p *Page) clearSearchHistory(svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		_, err := m.db().DB().ExecContext(ctx, `DELETE FROM comic_search_term`)
		res := p.librarySnapshot(ctx)
		if err != nil {
			res.status = "清空搜索历史失败：" + err.Error()
		} else {
			res.status = "已清空搜索历史"
		}
		return res
	})
}

// --- Helpers ---------------------------------------------------------------

func sourceDiagnostics(m moduleAccess, sources []engine.SourceScript) map[string][]string {
	diag := make(map[string][]string)
	for _, s := range sources {
		var lines []string
		if initErr := m.pool().TakeInitError(s.Key); initErr != "" {
			lines = append(lines, "初始化错误："+initErr)
		}
		lines = append(lines, m.pool().Diagnostics(s.Key)...)
		if len(lines) > 0 {
			diag[s.Key] = lines
		}
	}
	return diag
}

func loadLocalManifest(comicID, dataDir string) (*cbz.Manifest, error) {
	path := filepath.Join(dataDir, "comic_local", comicID, "manifest.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var manifest cbz.Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, err
	}
	return &manifest, nil
}

func localChapterPages(manifest *cbz.Manifest, ch engine.Chapter, dataDir string) []engine.ImageRef {
	if manifest == nil {
		return nil
	}
	for _, mc := range manifest.Chapters {
		if mc.ID != ch.ID {
			continue
		}
		dir := mc.Dir
		if dir == "" {
			dir = mc.ID
		}
		entries, err := os.ReadDir(filepath.Join(dataDir, "comic_local", mc.ID, dir))
		if err != nil {
			return nil
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() && cbz.AllowedExtensions[strings.ToLower(filepath.Ext(e.Name()))] {
				names = append(names, e.Name())
			}
		}
		sort.Slice(names, func(i, j int) bool { return cbz.CompareNatural(names[i], names[j]) < 0 })
		var out []engine.ImageRef
		for _, n := range names {
			out = append(out, engine.ImageRef{URL: filepath.Join(dataDir, "comic_local", mc.ID, dir, n)})
		}
		return out
	}
	return nil
}

func decodeLocalImage(manifest *cbz.Manifest, coverPath string) ui.ImageSource {
	if manifest == nil || coverPath == "" {
		return nil
	}
	raw, err := os.ReadFile(coverPath)
	if err != nil {
		return nil
	}
	bmp, err := ui.DecodeBitmapScaled(raw, 480)
	if err != nil {
		return nil
	}
	return bmp
}

func decodeRemoteImage(ctx context.Context, m moduleAccess, rawURL string, headers map[string]string) ui.ImageSource {
	img := engine.ImageRef{URL: rawURL, Headers: headers}
	src, _ := fetchPageImage(ctx, m, img)
	return src
}

func fetchPageImage(ctx context.Context, m moduleAccess, img engine.ImageRef) (ui.ImageSource, error) {
	var raw []byte
	var err error
	if strings.HasPrefix(img.URL, "http://") || strings.HasPrefix(img.URL, "https://") {
		resp, ferr := m.client().Fetch(ctx, img.URL, request.Options{Headers: img.Headers})
		if ferr != nil {
			return nil, ferr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		raw = resp.Body
	} else {
		raw, err = os.ReadFile(img.URL)
		if err != nil {
			return nil, err
		}
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("图片内容为空")
	}
	return ui.DecodeBitmapScaled(raw, 2048)
}
