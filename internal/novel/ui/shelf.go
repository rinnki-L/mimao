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

func (p *Page) shelfView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	p.header(c, t, "书架", fmt.Sprintf("共 %d 本 · 网格 / 列表 / 瀑布 / 文件夹分组 / 平板双列", p.shelfCount))

	c.Key("novel-shelf-layout")
	ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
		for i, name := range shelfLayoutNames {
			idx := shelfLayout(i)
			label := name
			key := shelfLayoutKeys[i]
			c.Key(fmt.Sprintf("novel-layout-%d", i))
			btn := ui.Button(c, label).OnClick(func() {
				p.mu.Lock()
				p.shelfLayout = idx
				p.mu.Unlock()
				p.saveSetting(svc, settingShelfView, key,
					"书架布局已切换为「"+label+"」并保存")
				svc.Invalidate()
			})
			bg := ui.Transparent
			if p.shelfLayout == idx {
				bg = t.Accent
			}
			btn = btn.Background(core.AnimatedColor(btn, "novel-layout-bg", bg))
			if p.shelfLayout == idx {
				btn = btn.TextColor(t.AccentText)
			}
			core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
		}
	})

	c.Key("novel-shelf-tools")
	ui.Row(c).FillWidth().Gap(8).Children(func() {
		c.Key("novel-shelf-search")
		ui.SearchField(c, &p.shelfQuery).Label("筛选书架").Placeholder("按书名或作者筛选").FillEqually()
		groups := p.shelfGroups()
		if p.shelfGroup == "" {
			p.shelfGroup = "全部"
		}
		c.Key("novel-shelf-group")
		ui.Select(c, &p.shelfGroup, groups)
		c.Key("novel-shelf-local-import")
		ui.Button(c, "导入本地书").OnClick(func() {
			p.openScreen(screenLocal, svc)
		})
	})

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
}

func (p *Page) shelfCard(c *ui.Context, t *ui.Theme, key string, idx int, row data.ShelfRow, svc ui.Services, compact bool) {
	c.Key(key)
	card := ui.Column(c).FillWidth().Gap(4).Padding(12).Radius(14).
		Background(t.Surface).BorderWidth(1).BorderColor(t.Border).
		Transition(core.RowTransition(idx))
	card = card.Children(func() {
		ui.Text(c, row.Book.Title).Bold()
		meta := row.Book.Author
		if row.Book.Kind != "" {
			meta = joinDot(meta, row.Book.Kind)
		}
		if meta != "" {
			ui.Text(c, meta).FontSize(12).TextColor(t.TextMuted)
		}
		if !compact {
			text := models.UnreadText
			progKey := row.Book.ID + "|" + row.Book.SourceKey
			if h, ok := p.progress[progKey]; ok {
				text = models.ProgressText(h.ChapterIndex, h.ChapterCount)
			}
			ui.Text(c, text).FontSize(12).TextColor(t.TextMuted)
		}
		if row.GroupName != "" {
			ui.Text(c, "分组："+row.GroupName).FontSize(11).TextColor(t.TextMuted)
		}
		c.Key(key + "-read")
		readBtn := ui.Button(c, "阅读").OnClick(func() {
			p.openBook(row.Book.Ref(), row.Book.Title, svc)
		})
		core.ApplyInteraction(readBtn, readBtn.Hovered(), readBtn.Pressed())
		c.Key(key + "-uncollect")
		uncollectBtn := ui.Button(c, "移出书架").OnClick(func() {
			book := row.Book
			p.setConfirm(&confirmState{
				title:  "移出书架？",
				detail: "《" + book.Title + "》会从书架移除，阅读记录仍保留。",
				action: func() { p.uncollect(book.Ref(), svc) },
			}, svc)
		})
		core.ApplyInteraction(uncollectBtn, uncollectBtn.Hovered(), uncollectBtn.Pressed())
	})
	core.ApplyInteraction(card, card.Hovered(), card.Pressed())
}

func (p *Page) shelfGrid(c *ui.Context, t *ui.Theme, rows []data.ShelfRow, svc ui.Services) {
	cols := 3
	w, _ := c.Size()
	if w < 560 {
		cols = 1
	} else if w < 960 {
		cols = 2
	}
	ui.Grid(c).Columns(cols).Gap(10).Children(func() {
		for i, row := range rows {
			p.shelfCard(c, t, fmt.Sprintf("novel-grid-%d", i), i, row, svc, false)
		}
	})
}

func (p *Page) shelfList(c *ui.Context, t *ui.Theme, rows []data.ShelfRow, svc ui.Services) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		for i, row := range rows {
			p.shelfCard(c, t, fmt.Sprintf("novel-list-%d", i), i, row, svc, false)
		}
	})
}

func (p *Page) shelfWaterfall(c *ui.Context, t *ui.Theme, rows []data.ShelfRow, svc ui.Services) {
	cols := 3
	w, _ := c.Size()
	if w < 560 {
		cols = 1
	} else if w < 960 {
		cols = 2
	}
	ui.Row(c).FillWidth().Gap(10).Children(func() {
		buckets := make([][]data.ShelfRow, cols)
		for i, row := range rows {
			buckets[i%cols] = append(buckets[i%cols], row)
		}
		for col := 0; col < cols; col++ {
			cc := col
			ui.Column(c).FillEqually().Gap(10).Children(func() {
				for i, row := range buckets[cc] {
					p.shelfCard(c, t, fmt.Sprintf("novel-waterfall-%d-%d", cc, i), i*cols+cc, row, svc, (cc+i)%3 != 0)
				}
			})
		}
	})
}

func (p *Page) shelfFolders(c *ui.Context, t *ui.Theme, rows []data.ShelfRow, svc ui.Services) {
	folders := map[string][]data.ShelfRow{}
	for _, row := range rows {
		g := row.GroupName
		if g == "" {
			g = "未分组"
		}
		folders[g] = append(folders[g], row)
	}
	var names []string
	for name := range folders {
		names = append(names, name)
	}
	sortStrings(names)
	ui.Column(c).FillWidth().Gap(14).Children(func() {
		idx := 0
		for _, name := range names {
			folder := name
			items := folders[folder]
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				ui.Text(c, fmt.Sprintf("%s（%d）", folder, len(items))).Bold()
				ui.Grid(c).Columns(2).Gap(8).Children(func() {
					for i, row := range items {
						p.shelfCard(c, t, "novel-folder-"+folder+fmt.Sprint(i), idx, row, svc, true)
						idx++
					}
				})
			})
		}
	})
}

func (p *Page) shelfTablet(c *ui.Context, t *ui.Theme, rows []data.ShelfRow, svc ui.Services) {
	half := (len(rows) + 1) / 2
	ui.Row(c).FillWidth().Gap(16).Children(func() {
		for col, part := range [][]data.ShelfRow{rows[:half], rows[half:]} {
			cc := col
			ui.Column(c).FillEqually().Gap(10).Children(func() {
				for i, row := range part {
					idx := i
					if cc == 1 {
						idx = half + i
					}
					p.shelfCard(c, t, fmt.Sprintf("novel-tablet-%d-%d", cc, i), idx, row, svc, false)
				}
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
