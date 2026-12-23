package novelui

import (
	"context"
	"fmt"
	"strings"

	mygo "github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/engine"
	"github.com/rinnki-L/mimao/internal/novel/local"
)

// defaultPickFiles opens the native file dialog. It recovers from a missing
// application loop so the page can show a clear "picker unavailable" hint and
// fall back to the manual path input.
func defaultPickFiles(format string) (paths []string, err error) {
	defer func() {
		if r := recover(); r != nil {
			paths = nil
			err = fmt.Errorf("文件选择器不可用（%v）", r)
		}
	}()
	exts := []string{"txt", "epub", "md", "markdown"}
	title := "选择本地书（TXT / EPUB / Markdown）"
	switch format {
	case "txt":
		exts = []string{"txt"}
		title = "选择 TXT 文件"
	case "epub":
		exts = []string{"epub"}
		title = "选择 EPUB 文件"
	case "md":
		exts = []string{"md", "markdown"}
		title = "选择 Markdown 文件"
	}
	return mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:    title,
		Filters:  []mygo.FileFilter{{Name: "本地书", Extensions: exts}},
		Multiple: true,
	})
}

func (p *Page) setLocalErr(msg string, svc ui.Services) {
	p.mu.Lock()
	p.localErr = msg
	p.mu.Unlock()
	svc.Invalidate()
}

func (p *Page) loadLocal(svc ui.Services) {
	loc := p.m.local()
	st := p.m.store()
	p.runJob("local", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobLocalLoad}
		if loc == nil || st == nil {
			res.err = "本地书服务尚未初始化：请检查共享数据库后重启应用"
			return res
		}
		books, err := loc.List(ctx)
		if err != nil {
			res.err = "读取本地书列表失败：" + err.Error()
			return res
		}
		res.locals = books
		if shelf, err := st.ListShelf(ctx); err == nil {
			res.shelf = shelf
		}
		if hist, err := st.ListHistory(ctx, 0); err == nil {
			res.progress = indexHistory(hist)
		}
		return res
	})
}

func (p *Page) importLocalPaths(paths []string, svc ui.Services) {
	var clean []string
	for _, path := range paths {
		if trimmed := strings.TrimSpace(path); trimmed != "" {
			clean = append(clean, trimmed)
		}
	}
	if len(clean) == 0 {
		p.setStatus("请先输入或选择要导入的文件路径", svc)
		return
	}
	loc := p.m.local()
	st := p.m.store()
	p.runJob("local", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobLocalImport}
		if loc == nil || st == nil {
			res.err = "本地书服务尚未初始化：请检查共享数据库后重启应用"
			return res
		}
		var imported, failures []string
		for _, path := range clean {
			book, err := loc.ImportBook(ctx, local.NewFile(path), "", nil)
			if err != nil {
				failures = append(failures, path+"："+err.Error())
				continue
			}
			// Project into the shelf so the local book appears in 书架 and the
			// unified media library, then reading progress travels the same path.
			summary := engine.LocalSummaryOf(&book)
			if err := st.Collect(ctx, summary, "", "", ""); err != nil {
				failures = append(failures, book.Title+"：加入书架失败："+err.Error())
			}
			imported = append(imported, book.Title)
		}
		if books, err := loc.List(ctx); err == nil {
			res.locals = books
		}
		if shelf, err := st.ListShelf(ctx); err == nil {
			res.shelf = shelf
		}
		if hist, err := st.ListHistory(ctx, 0); err == nil {
			res.progress = indexHistory(hist)
		}
		if len(imported) > 0 {
			res.imported = fmt.Sprintf("已导入 %d 本本地书并加入书架：%s", len(imported), joinLimited(imported, 3))
		}
		if len(failures) > 0 {
			res.err = "部分文件导入失败：" + joinLimited(failures, 2)
		}
		return res
	})
}

func (p *Page) deleteLocalBook(book local.Book, svc ui.Services) {
	loc := p.m.local()
	st := p.m.store()
	p.runJob("local", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobLocalImport}
		if loc == nil || st == nil {
			res.err = "本地书服务尚未初始化：请检查共享数据库后重启应用"
			return res
		}
		if err := loc.Delete(ctx, book.ID); err != nil {
			res.err = "删除本地书记录失败：" + err.Error()
			return res
		}
		_ = st.Uncollect(ctx, engine.LocalRefOf(&book))
		if books, err := loc.List(ctx); err == nil {
			res.locals = books
		}
		if shelf, err := st.ListShelf(ctx); err == nil {
			res.shelf = shelf
		}
		if hist, err := st.ListHistory(ctx, 0); err == nil {
			res.progress = indexHistory(hist)
		}
		res.status = "已删除本地书记录：" + book.Title + "（磁盘上的原文件未被删除）"
		return res
	})
}

func (p *Page) localView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Scroll(c).Fill().Padding(4, 2).Gap(12).Children(func() {
		c.Key("novel-local-top")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			c.Key("novel-local-back")
			back := ui.Button(c, "← 返回").OnClick(func() { p.backToSection(svc) })
			core.ApplyInteraction(back, back.Hovered(), back.Pressed())
			ui.Text(c, fmt.Sprintf("本地书导入（%d）", len(p.locals))).FontSize(20).Bold()
			ui.Spacer(c).FillEqually()
			c.Key("novel-local-reload")
			reload := ui.Button(c, "刷新").OnClick(func() { p.loadLocal(svc) })
			core.ApplyInteraction(reload, reload.Hovered(), reload.Pressed())
		})

		c.Key("novel-local-import-box")
		ui.Column(c).FillWidth().Gap(8).Padding(12, 14).Radius(12).
			Background(t.Surface).BorderWidth(1).BorderColor(t.Border).
			Transition(core.PanelTransition()).Children(func() {
			ui.Text(c, "导入本地书（TXT / EPUB / Markdown）").Bold()
			ui.Text(c, "导入时会自动嗅探编码并按内置 TXT 规则分章；同一个路径重复导入会更新目录并保留阅读进度。").FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
				pick := func(format, label string) {
					f := format
					c.Key("novel-local-pick-" + f)
					btn := ui.Button(c, label).OnClick(func() {
						fn := p.openFiles
						if fn == nil {
							fn = defaultPickFiles
						}
						paths, err := fn(f)
						if err != nil {
							p.setLocalErr("文件选择器不可用："+err.Error()+"。请在下方路径输入框填写完整路径后点「导入」。", svc)
							return
						}
						if len(paths) == 0 {
							p.setStatus("未选择文件", svc)
							return
						}
						p.importLocalPaths(paths, svc)
					})
					core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
				}
				pick("txt", "选择 TXT…")
				pick("epub", "选择 EPUB…")
				pick("md", "选择 Markdown…")
			})
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				c.Key("novel-local-path")
				ui.TextInput(c, &p.localPath).Label("本地文件路径").Placeholder("例如 /home/me/books/example.txt").FillEqually()
				c.Key("novel-local-import-btn")
				importBtn := ui.PrimaryButton(c, "导入").OnClick(func() { p.importLocalPaths([]string{p.localPath}, svc) })
				core.ApplyInteraction(importBtn, importBtn.Hovered(), importBtn.Pressed())
			})
		})

		if p.localErr != "" {
			c.Key("novel-local-error")
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(10, 12).Radius(10).
				Background(t.Surface).BorderWidth(1).BorderColor(t.Danger).
				Transition(core.PanelTransition()).Children(func() {
				ui.Text(c, "导入失败："+p.localErr).TextColor(t.Danger).Grow(1)
				c.Key("novel-local-error-dismiss")
				dismiss := ui.Button(c, "知道了").OnClick(func() {
					p.mu.Lock()
					p.localErr = ""
					p.mu.Unlock()
					svc.Invalidate()
				})
				core.ApplyInteraction(dismiss, dismiss.Hovered(), dismiss.Pressed())
			})
		}
		if p.localStatus != "" {
			c.Key("novel-local-status")
			ui.Text(c, p.localStatus).FontSize(12).TextColor(t.TextMuted).
				Transition(core.PanelTransition())
		}

		if len(p.locals) == 0 {
			p.emptyState(c, t,
				"还没有导入本地书，所以这里空着。",
				"点上方 TXT / EPUB / Markdown 按钮选择文件；若文件选择器不可用，在路径输入框里填完整路径后点「导入」。")
			return
		}
		for i, book := range p.locals {
			idx := i
			b := book
			c.Key(fmt.Sprintf("novel-local-%d", idx))
			card := ui.Column(c).FillWidth().Gap(6).Padding(12).Radius(12).
				Background(t.Surface).BorderWidth(1).BorderColor(t.Border).
				Transition(core.RowTransition(idx))
			card = card.Children(func() {
				ui.Text(c, b.Title).Bold()
				meta := joinDot(b.Author, b.Format.Label())
				meta = joinDot(meta, fmt.Sprintf("%d 章", b.ChapterCount))
				ui.Text(c, meta).FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, b.Path).FontSize(11).TextColor(t.TextMuted)
				ui.Row(c).Wrap().Gap(8).Children(func() {
					c.Key(fmt.Sprintf("novel-local-%d-read", idx))
					readBtn := ui.Button(c, "阅读").OnClick(func() {
						p.openBook(engine.LocalRefOf(&b), b.Title, svc)
					})
					core.ApplyInteraction(readBtn, readBtn.Hovered(), readBtn.Pressed())
					c.Key(fmt.Sprintf("novel-local-%d-delete", idx))
					deleteBtn := ui.Button(c, "删除记录").OnClick(func() {
						p.setConfirm(&confirmState{
							title:  "删除本地书记录？",
							detail: "只会从 mimao 移除《" + b.Title + "》的导入记录与书架条目，磁盘上的原文件不会被删除。",
							action: func() { p.deleteLocalBook(b, svc) },
						}, svc)
					})
					core.ApplyInteraction(deleteBtn, deleteBtn.Hovered(), deleteBtn.Pressed())
				})
			})
			core.ApplyInteraction(card, card.Hovered(), card.Pressed())
		}
	})
}
