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
	ui.Column(c).FillWidth().FillHeight().Gap(0).Children(func() {
		c.Key("novel-local-top")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).PaddingBottom(core.Space12).Children(func() {
			c.Key("novel-local-back")
			core.TextButton(c, "← 返回", func() { p.backToSection(svc) })
			novelText(c, fmt.Sprintf("本地书导入（%d）", len(p.locals)), core.TitleLarge).
				TextColor(t.Text).Grow(1).MaxLines(1)
			c.Key("novel-local-reload")
			core.TextButton(c, "刷新", func() { p.loadLocal(svc) })
		})

		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Gap(12).PaddingBottom(core.Space24).Children(func() {
				// Import card: NovelCard padding 20, wrap pick buttons 8,
				// filled path field + filled import button (10 gap).
				importBox := novelCard(c, "novel-local-import-box")
				importBox.Children(func() {
					novelSectionHeader(c, t, core.IconBook, "", "导入本地书（TXT / EPUB / Markdown）", nil)
					vSpace(c, 6)
					novelText(c, "导入时会自动嗅探编码并按内置 TXT 规则分章；同一个路径重复导入会更新目录并保留阅读进度。",
						core.BodySmall).TextColor(t.TextMuted)
					vSpace(c, 12)
					ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
						pick := func(format, label string) {
							f := format
							c.Key("novel-local-pick-" + f)
							core.TonalButton(c, label, func() {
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
						}
						pick("txt", "选择 TXT…")
						pick("epub", "选择 EPUB…")
						pick("md", "选择 Markdown…")
					})
					vSpace(c, 12)
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
						c.Key("novel-local-path")
						novelInput(c, &p.localPath, "本地文件路径",
							"例如 /home/me/books/example.txt").FillEqually()
						c.Key("novel-local-import-btn")
						core.FilledButton(c, "导入", func() {
							p.importLocalPaths([]string{p.localPath}, svc)
						})
					})
				})

				if p.localErr != "" {
					card := ui.Column(c).FillWidth().Gap(0).Padding(core.Space12, core.Space16).Radius(core.RadiusMD).
						Background(t.Danger.Mix(t.Surface, 0.88)).Key("novel-local-error")
					card.Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							novelText(c, "导入失败："+p.localErr, core.BodySmall).
								TextColor(t.Danger).Grow(1)
							c.Key("novel-local-error-dismiss")
							b := ui.Button(c, "知道了").BorderWidth(0).Radius(core.RadiusPill).
								Padding(core.Space6, core.Space12).TextColor(t.Text)
							b = core.ApplyInteraction(b, b.Hovered(), b.Pressed()).OnClick(func() {
								p.mu.Lock()
								p.localErr = ""
								p.mu.Unlock()
								svc.Invalidate()
							})
							_ = b
						})
					})
				}
				if p.localStatus != "" {
					row := ui.Column(c).FillWidth().Key("novel-local-status").
						Transition(core.PanelTransition())
					row.Children(func() {
						novelText(c, p.localStatus, core.BodySmall).TextColor(t.TextMuted)
					})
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
					key := fmt.Sprintf("novel-local-%d", idx)
					// _FileSummaryCard: section header + tag wrap + path.
					card := novelCard(c, key)
					card.Children(func() {
						novelSectionHeader(c, t, core.IconBook, "", b.Title, nil)
						vSpace(c, 10)
						ui.Row(c).Wrap().Gap(8).Children(func() {
							novelTag(c, t, b.Format.Label(), true)
							if b.Author != "" {
								novelTag(c, t, b.Author, false)
							}
							novelTag(c, t, fmt.Sprintf("%d 章", b.ChapterCount), false)
						})
						vSpace(c, 10)
						novelText(c, b.Path, core.BodySmall).TextColor(t.TextMuted).MaxLines(1)
						vSpace(c, 12)
						ui.Row(c).Wrap().Gap(8).Children(func() {
							c.Key(fmt.Sprintf("novel-local-%d-read", idx))
							core.TonalButton(c, "阅读", func() {
								p.openBook(engine.LocalRefOf(&b), b.Title, svc)
							})
							c.Key(fmt.Sprintf("novel-local-%d-delete", idx))
							del := ui.Button(c, "删除记录").BorderWidth(0).Radius(core.RadiusPill).
								Padding(core.Space10, core.Space16).TextColor(t.Danger).OnClick(func() {
								p.setConfirm(&confirmState{
									title:  "删除本地书记录？",
									detail: "只会从 mimao 移除《" + b.Title + "》的导入记录与书架条目，磁盘上的原文件不会被删除。",
									action: func() { p.deleteLocalBook(b, svc) },
								}, svc)
							})
							core.ApplyInteraction(del, del.Hovered(), del.Pressed())
						})
					})
				}
			})
		})
	})
}
