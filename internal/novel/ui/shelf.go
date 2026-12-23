package novelui

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/data"
	"github.com/rinnki-L/mimao/internal/novel/models"
)

func (p *Page) loadShelf(svc ui.Services) {
	st := p.m.store()
	p.runJob("shelf", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobShelf}
		if st == nil {
			res.err = "小说模块尚未初始化：请检查共享数据库是否可写"
			return res
		}
		rows, err := st.ListShelf(ctx)
		if err != nil {
			res.err = "读取书架失败：" + err.Error()
			return res
		}
		res.shelf = rows
		res.counts[0] = len(rows)
		if hist, err := st.ListHistory(ctx, 0); err == nil {
			res.progress = indexHistory(hist)
		}
		return res
	})
}

func (p *Page) filteredShelf() []data.ShelfRow {
	kw := strings.ToLower(strings.TrimSpace(p.shelfQuery))
	var out []data.ShelfRow
	for _, row := range p.shelf {
		if p.shelfGroup != "" && p.shelfGroup != "全部" {
			g := row.GroupName
			if g == "" {
				g = "未分组"
			}
			if g != p.shelfGroup {
				continue
			}
		}
		if kw != "" && !strings.Contains(strings.ToLower(row.Book.Title), kw) &&
			!strings.Contains(strings.ToLower(row.Book.Author), kw) {
			continue
		}
		out = append(out, row)
	}
	return out
}

func (p *Page) shelfGroups() []string {
	set := map[string]bool{}
	for _, row := range p.shelf {
		g := row.GroupName
		if g == "" {
			g = "未分组"
		}
		set[g] = true
	}
	out := []string{"全部"}
	for g := range set {
		out = append(out, g)
	}
	sortStrings(out[1:])
	return out
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func shelfAutoColumns(width float32) int {
	if width <= 0 {
		width = 142
	}
	cols := int(width / 142)
	if cols < 3 {
		cols = 3
	}
	if cols > 10 {
		cols = 10
	}
	return cols
}

func (p *Page) shelfContentWidth(c *ui.Context) float32 {
	return novelContentWidth(c, 1240)
}

func (p *Page) shelfView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Column(c).FillWidth().FillHeight().Gap(0).Children(func() {
		p.header(c, t, "书架",
			fmt.Sprintf("共 %d 本 · 网格 / 列表 / 瀑布 / 文件夹分组 / 平板双列", p.shelfCount))

		// Filter chips row: NovelFilterChip padding (8,16), pill, labelLarge.
		c.Key("novel-shelf-layout")
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			for i, name := range shelfLayoutNames {
				idx := shelfLayout(i)
				label := name
				key := shelfLayoutKeys[i]
				c.Key(fmt.Sprintf("novel-layout-%d", i))
				btn := ui.Button(c, label).BorderWidth(0).Radius(core.RadiusPill).Padding(core.Space8, core.Space16).
					OnClick(func() {
						p.mu.Lock()
						p.shelfLayout = idx
						p.mu.Unlock()
						p.saveSetting(svc, settingShelfView, key,
							"书架布局已切换为「"+label+"」并保存")
						svc.Invalidate()
					})
				bg := t.SurfacePressed.Mix(t.Background, 0.40)
				if p.shelfLayout == idx {
					bg = t.Accent
				}
				btn = btn.Background(core.AnimatedColor(btn, "novel-layout-bg", bg))
				if p.shelfLayout == idx {
					btn = btn.TextColor(t.AccentText)
				} else {
					btn = btn.TextColor(t.TextMuted)
				}
				core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
			}
		})
		vSpace(c, 10)
		// Tools row: search field width 300 on wide, group popup, local import.
		w, _ := c.Size()
		wide := w >= 900
		c.Key("novel-shelf-tools")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			c.Key("novel-shelf-search")
			search := novelInput(c, &p.shelfQuery, "筛选书架", "搜索书名 / 作者 / 备注")
			if wide {
				search = search.Width(300)
			} else {
				search = search.FillEqually()
			}
			_ = search
			groups := p.shelfGroups()
			if p.shelfGroup == "" {
				p.shelfGroup = "全部"
			}
			c.Key("novel-shelf-group")
			ui.Select(c, &p.shelfGroup, groups)
			c.Key("novel-shelf-local-import")
			core.TonalButton(c, "导入本地书", func() {
				p.openScreen(screenLocal, svc)
			})
		})
		vSpace(c, 12)

		rows := p.filteredShelf()
		if len(rows) == 0 {
			if p.shelfQuery != "" || (p.shelfGroup != "" && p.shelfGroup != "全部") {
				p.emptyState(c, t,
					"当前筛选条件下没有匹配的书。",
					"清空搜索词或把分组切回「全部」；也可以到「发现」搜索新书加入书架。")
			} else {
				p.emptyState(c, t,
					"书架还是空的，因为还没有收藏任何小说。",
					"到「发现」输入书名跨源搜索并点「加入书架」，或点上方「导入本地书」导入 TXT / EPUB / Markdown。")
			}
			return
		}

		ui.Scroll(c).Fill().Children(func() {
			switch p.shelfLayout {
			case layoutList:
				p.shelfList(c, t, rows, svc)
			case layoutWaterfall:
				p.shelfWaterfall(c, t, rows, svc)
			case layoutFolder:
				p.shelfFolders(c, t, rows, svc)
			case layoutTablet:
				p.shelfTablet(c, t, rows, svc)
			default:
				p.shelfGrid(c, t, rows, svc)
			}
		})
	})
}

func miniTextButton(c *ui.Context, label string, fg ui.Color, key string, action func()) {
	if key != "" {
		c.Key(key)
	}
	btn := ui.Button(c, label).BorderWidth(0).Radius(core.RadiusPill).Padding(core.Space4, core.Space10).
		TextColor(fg).OnClick(action)
	core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
}

func (p *Page) shelfSubtitle(row data.ShelfRow) string {
	progKey := row.Book.ID + "|" + row.Book.SourceKey
	if h, ok := p.progress[progKey]; ok {
		return models.ProgressText(h.ChapterIndex, h.ChapterCount)
	}
	if row.Book.Author != "" {
		return row.Book.Author
	}
	return models.UnreadText
}

// shelfBookCard mirrors ShelfGridCard / ShelfWaterfallCard: cover (2:3,
// r14), 8 gap, bodyMedium title, 2 gap, bodySmall subtitle, optional group
// tag; action buttons stay for the existing shelf actions.
func (p *Page) shelfBookCard(c *ui.Context, t *ui.Theme, key string, row data.ShelfRow, svc ui.Services, coverH float32, cardBg bool) {
	var card ui.Element
	if cardBg {
		card = novelCard(c, key).Radius(core.RadiusMD).Padding(core.Space8, core.Space10, core.Space10, core.Space10).Gap(0)
	} else {
		card = ui.Column(c).FillWidth().Gap(0).Key(key)
	}
	card.Children(func() {
		cover := novelCoverImg(c, t, row.Book.Title, p.coverSrc(row.Book.CoverURL, svc.Invalidate), 0, coverH, core.RadiusMD).FillWidth()
		_ = cover
		vSpace(c, 8)
		novelText(c, row.Book.Title, core.BodyMedium).TextColor(t.Text).MaxLines(2)
		vSpace(c, 2)
		novelText(c, p.shelfSubtitle(row), core.BodySmall).TextColor(t.TextMuted).MaxLines(1)
		if row.GroupName != "" {
			vSpace(c, 6)
			novelTag(c, t, row.GroupName, false)
		}
		vSpace(c, 6)
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			miniTextButton(c, "阅读", t.Accent, key+"-read", func() {
				p.openBook(row.Book.Ref(), row.Book.Title, svc)
			})
			miniTextButton(c, "移出书架", t.TextMuted, key+"-uncollect", func() {
				book := row.Book
				p.setConfirm(&confirmState{
					title:  "移出书架？",
					detail: "《" + book.Title + "》会从书架移除，阅读记录仍保留。",
					action: func() { p.uncollect(book.Ref(), svc) },
				}, svc)
			})
		})
	})
}

func (p *Page) shelfGrid(c *ui.Context, t *ui.Theme, rows []data.ShelfRow, svc ui.Services) {
	width := p.shelfContentWidth(c)
	cols := shelfAutoColumns(width)
	itemW := (width - 16*float32(cols-1)) / float32(cols)
	coverH := itemW * 1.5
	ui.Grid(c).Columns(cols).Gap(16).Children(func() {
		for i, row := range rows {
			p.shelfBookCard(c, t, fmt.Sprintf("novel-grid-%d", i), row, svc, coverH, false)
		}
	})
}

func (p *Page) shelfList(c *ui.Context, t *ui.Theme, rows []data.ShelfRow, svc ui.Services) {
	ui.Column(c).FillWidth().Gap(8).PaddingBottom(core.Space24).Children(func() {
		for i, row := range rows {
			key := fmt.Sprintf("novel-list-%d", i)
			// ShelfListRow: r14 card, padding 10, cover 56x81, 14 gap.
			card := novelCard(c, key).Radius(core.RadiusMD).Padding(core.Space10).Gap(0)
			card.Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(14).Children(func() {
					novelCoverImg(c, t, row.Book.Title, p.coverSrc(row.Book.CoverURL, svc.Invalidate), 56, 81, core.RadiusMD)
					ui.Column(c).Grow(1).Gap(0).Children(func() {
						novelText(c, row.Book.Title, core.TitleSmall).TextColor(t.Text).MaxLines(1)
						vSpace(c, 4)
						author := row.Book.Author
						if author == "" {
							author = "作者未知"
						}
						novelText(c, author, core.BodySmall).TextColor(t.TextMuted).MaxLines(1)
						vSpace(c, 6)
						novelText(c, p.shelfSubtitle(row), core.BodySmall).TextColor(t.Text).MaxLines(1)
						if row.GroupName != "" {
							vSpace(c, 6)
							novelTag(c, t, row.GroupName, false)
						}
						vSpace(c, 6)
						ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
							miniTextButton(c, "阅读", t.Accent, key+"-read", func() {
								p.openBook(row.Book.Ref(), row.Book.Title, svc)
							})
							miniTextButton(c, "移出书架", t.TextMuted, key+"-uncollect", func() {
								book := row.Book
								p.setConfirm(&confirmState{
									title:  "移出书架？",
									detail: "《" + book.Title + "》会从书架移除，阅读记录仍保留。",
									action: func() { p.uncollect(book.Ref(), svc) },
								}, svc)
							})
						})
					})
					ui.Icon(c, core.IconChevron).FontSize(core.IconSM).TextColor(t.TextMuted)
				})
			})
		}
	})
}

func (p *Page) shelfWaterfall(c *ui.Context, t *ui.Theme, rows []data.ShelfRow, svc ui.Services) {
	width := p.shelfContentWidth(c)
	cols := shelfAutoColumns(width)
	itemW := (width - 16*float32(cols-1)) / float32(cols)
	buckets := make([][]int, cols)
	heights := make([]float32, cols)
	for i := range rows {
		target := 0
		for col := 1; col < cols; col++ {
			if heights[col] < heights[target] {
				target = col
			}
		}
		variance := float32(1.2 + float64((i*37)%8)*0.05)
		coverH := itemW * variance
		buckets[target] = append(buckets[target], i)
		heights[target] += coverH + 96 + 16
	}
	ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(16).Children(func() {
		for col := 0; col < cols; col++ {
			cc := col
			ui.Column(c).FillEqually().Gap(16).Children(func() {
				for pos, idx := range buckets[cc] {
					variance := float32(1.2 + float64((idx*37)%8)*0.05)
					coverH := itemW * variance
					p.shelfBookCard(c, t, fmt.Sprintf("novel-waterfall-%d-%d", cc, pos),
						rows[idx], svc, coverH, true)
				}
			})
		}
	})
}

func (p *Page) shelfFolders(c *ui.Context, t *ui.Theme, rows []data.ShelfRow, svc ui.Services) {
	folders := map[string][]data.ShelfRow{}
	var folderOrder []string
	for _, row := range rows {
		g := row.GroupName
		if g == "" {
			g = "未分组"
		}
		if _, ok := folders[g]; !ok {
			folderOrder = append(folderOrder, g)
		}
		folders[g] = append(folders[g], row)
	}
	// Ordered groups first, 未分组 last (groupShelfByFolder).
	sortStrings(folderOrder)
	for i, name := range folderOrder {
		if name == "未分组" && i != len(folderOrder)-1 {
			folderOrder = append(append(folderOrder[:i], folderOrder[i+1:]...), name)
			break
		}
	}
	width := p.shelfContentWidth(c)
	cols := shelfAutoColumns(width)
	itemW := (width - 16*float32(cols-1)) / float32(cols)
	coverH := itemW * 1.5
	ui.Column(c).FillWidth().Gap(0).PaddingBottom(core.Space24).Children(func() {
		for _, name := range folderOrder {
			folder := name
			items := folders[folder]
			// ShelfSectionHeader: folder icon 18, titleSmall, count, chevron.
			header := ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Padding(core.Space6, core.Space2)
			header.Children(func() {
				ui.Icon(c, core.IconFolder).FontSize(core.IconSM).TextColor(t.TextMuted)
				novelText(c, fmt.Sprintf("%s（%d）", folder, len(items)), core.TitleSmall).
					TextColor(t.Text)
			})
			vSpace(c, 8)
			ui.Grid(c).Columns(cols).Gap(16).Children(func() {
				for i, row := range items {
					p.shelfBookCard(c, t, "novel-folder-"+folder+fmt.Sprint(i), row, svc, coverH, false)
				}
			})
			vSpace(c, 16)
		}
	})
}

func (p *Page) shelfTablet(c *ui.Context, t *ui.Theme, rows []data.ShelfRow, svc ui.Services) {
	half := (len(rows) + 1) / 2
	width := p.shelfContentWidth(c)
	paneW := (width - 20) / 2
	paneCols := shelfAutoColumns(paneW)
	if paneCols < 2 {
		paneCols = 2
	}
	if paneCols > 4 {
		paneCols = 4
	}
	itemW := (paneW - 16*float32(paneCols-1)) / float32(paneCols)
	coverH := itemW * 1.5
	ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(20).Children(func() {
		for col, part := range [][]data.ShelfRow{rows[:half], rows[half:]} {
			cc := col
			ui.Column(c).FillEqually().Gap(0).Children(func() {
				ui.Grid(c).Columns(paneCols).Gap(16).Children(func() {
					for i, row := range part {
						idx := i
						if cc == 1 {
							idx = half + i
						}
						p.shelfBookCard(c, t, fmt.Sprintf("novel-tablet-%d-%d", cc, idx),
							row, svc, coverH, false)
					}
				})
			})
		}
	})
}

func (p *Page) uncollect(ref models.Ref, svc ui.Services) {
	st := p.m.store()
	p.runJob("shelf", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobCollect, status: "已移出书架"}
		if st == nil {
			res.err = "移出书架失败：小说数据库尚未初始化"
			return res
		}
		if err := st.Uncollect(ctx, ref); err != nil {
			res.err = "移出书架失败：" + err.Error()
			return res
		}
		if rows, err := st.ListShelf(ctx); err == nil {
			res.shelf = rows
			res.counts[0] = len(rows)
			res.detailCollected = false
		}
		if hist, err := st.ListHistory(ctx, 0); err == nil {
			res.progress = indexHistory(hist)
		}
		return res
	})
}
