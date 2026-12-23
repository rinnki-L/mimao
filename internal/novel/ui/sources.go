package novelui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

func (p *Page) loadSources(svc ui.Services) {
	p.runJob("sources", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobSources}
		if p.m.store() == nil {
			res.err = "小说模块尚未初始化：请检查共享数据库是否可写"
			return res
		}
		srcs, err := p.m.sourceList(ctx)
		if err != nil {
			res.err = "读取书源失败：" + err.Error()
			return res
		}
		res.sources = srcs
		return res
	})
}

func (p *Page) editSource(src source.BookSource, svc ui.Services) {
	raw := make(map[string]any, len(src.Raw)+1)
	for k, v := range src.Raw {
		raw[k] = v
	}
	raw["enabled"] = src.Enabled
	b, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		p.setError("无法打开书源 JSON："+err.Error(), svc)
		return
	}
	p.mu.Lock()
	p.sourceEditKey = src.Key
	p.sourceEditName = src.Name
	p.sourceEditJSON = string(b)
	p.sourceIssues = nil
	p.mu.Unlock()
	svc.Invalidate()
}

func (p *Page) closeSourceEditor(svc ui.Services) {
	p.mu.Lock()
	p.sourceEditKey = ""
	p.sourceEditName = ""
	p.sourceEditJSON = ""
	p.sourceIssues = nil
	p.mu.Unlock()
	svc.Invalidate()
}

func (p *Page) validateSourceEdit(svc ui.Services) {
	text := strings.TrimSpace(p.sourceEditJSON)
	if text == "" {
		p.setError("书源 JSON 为空：请先填写或点「编辑 JSON」打开一个已有书源", svc)
		return
	}
	raws, err := source.ParseLegadoSources(text)
	if err != nil {
		p.mu.Lock()
		p.sourceIssues = []source.Issue{{Field: "json", Message: err.Error(), Severity: source.SeverityError}}
		p.mu.Unlock()
		svc.Invalidate()
		return
	}
	if len(raws) == 0 {
		p.mu.Lock()
		p.sourceIssues = []source.Issue{{Field: "json", Message: "JSON 里没有书源对象", Severity: source.SeverityError}}
		p.mu.Unlock()
		svc.Invalidate()
		return
	}
	issues := source.Validate(raws[0])
	p.mu.Lock()
	p.sourceIssues = issues
	if len(issues) == 0 {
		p.status = "校验通过：书源 JSON 没有发现问题"
	} else {
		p.status = fmt.Sprintf("校验完成：%d 条问题（错误必须先修正才能保存）", len(issues))
	}
	p.mu.Unlock()
	svc.Invalidate()
}

func (p *Page) saveSourceEdit(svc ui.Services) {
	text := strings.TrimSpace(p.sourceEditJSON)
	if text == "" {
		p.setError("书源 JSON 为空：没有可保存的内容", svc)
		return
	}
	raws, err := source.ParseLegadoSources(text)
	if err != nil {
		p.setError("书源 JSON 解析失败："+err.Error(), svc)
		return
	}
	if len(raws) == 0 {
		p.setError("书源 JSON 里没有书源对象：请粘贴数组或单个对象", svc)
		return
	}
	raw := raws[0]
	issues := source.Validate(raw)
	blocking := false
	for _, is := range issues {
		if is.IsError() {
			blocking = true
			break
		}
	}
	p.mu.Lock()
	p.sourceIssues = issues
	p.mu.Unlock()
	if blocking {
		p.setError("书源校验未通过：请先修正校验结果里标红的错误再保存", svc)
		return
	}
	src := source.FromLegado(raw)
	st := p.m.store()
	p.runJob("sources", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobSourceSave, status: "已保存书源：" + src.Name}
		if st == nil {
			res.err = "保存书源失败：小说数据库尚未初始化"
			return res
		}
		if err := st.UpsertSource(ctx, src); err != nil {
			res.err = "保存书源失败：" + err.Error()
			return res
		}
		if srcs, err := p.m.sourceList(ctx); err == nil {
			res.sources = srcs
		}
		return res
	})
}

func (p *Page) setSourceEnabled(src source.BookSource, enabled bool, svc ui.Services) {
	st := p.m.store()
	status := "已启用书源：" + src.Name
	if !enabled {
		status = "已禁用书源：" + src.Name
	}
	p.runJob("sources", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobSourceSave, status: status}
		if st == nil {
			res.err = "更新书源状态失败：小说数据库尚未初始化"
			return res
		}
		if err := st.SetSourceEnabled(ctx, src.Key, enabled); err != nil {
			res.err = "更新书源状态失败：" + err.Error()
			return res
		}
		if srcs, err := p.m.sourceList(ctx); err == nil {
			res.sources = srcs
		}
		return res
	})
}

func (p *Page) deleteSource(src source.BookSource, svc ui.Services) {
	st := p.m.store()
	p.runJob("sources", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobSourceImport, imported: "已删除书源：" + src.Name}
		if st == nil {
			res.err = "删除书源失败：小说数据库尚未初始化"
			return res
		}
		if err := st.DeleteSource(ctx, src.Key); err != nil {
			res.err = "删除书源失败：" + err.Error()
			return res
		}
		if srcs, err := p.m.sourceList(ctx); err == nil {
			res.sources = srcs
		}
		return res
	})
}

func (p *Page) importSources(svc ui.Services) {
	text := strings.TrimSpace(p.sourceImportText)
	if text == "" {
		p.setStatus("请先粘贴 Legado 书源 JSON（数组或单个对象）再点「导入书源」", svc)
		return
	}
	st := p.m.store()
	p.runJob("sources", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobSourceImport}
		if st == nil {
			res.err = "导入书源失败：小说数据库尚未初始化"
			return res
		}
		raws, err := source.ParseLegadoSources(text)
		if err != nil {
			res.err = err.Error()
			return res
		}
		if len(raws) == 0 {
			res.err = "JSON 里没有可导入的书源对象（需要对象数组或单个对象）"
			return res
		}
		var imported []string
		var issues []source.Issue
		skipped := 0
		for _, raw := range raws {
			rawIssues := source.Validate(raw)
			blocking := false
			for _, is := range rawIssues {
				issues = append(issues, is)
				if is.IsError() {
					blocking = true
				}
			}
			if blocking {
				skipped++
				continue
			}
			src := source.FromLegado(raw)
			if err := st.UpsertSource(ctx, src); err != nil {
				res.err = "保存书源失败：" + err.Error()
				return res
			}
			imported = append(imported, src.Name)
		}
		res.sources, _ = p.m.sourceList(ctx)
		res.issues = issues
		if len(imported) > 0 {
			res.imported = fmt.Sprintf("已导入 %d 个书源：%s", len(imported), joinLimited(imported, 3))
			if skipped > 0 {
				res.imported += fmt.Sprintf("（跳过 %d 个校验未通过的书源，见下方校验结果）", skipped)
			}
		} else if res.err == "" {
			res.err = "没有导入任何书源：JSON 校验未通过，请查看下方校验结果并修正后重试"
		}
		return res
	})
}

func (p *Page) exportSources(svc ui.Services) {
	p.runJob("sources", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobSourceExport}
		srcs, err := p.m.sourceList(ctx)
		if err != nil {
			res.err = "导出书源失败：读取书源出错：" + err.Error()
			return res
		}
		res.sources = srcs
		text, err := source.ExportText(srcs, true)
		if err != nil {
			res.err = "导出书源失败：" + err.Error()
			return res
		}
		res.exportText = text
		res.status = fmt.Sprintf("已导出 %d 个书源 JSON，可复制到剪贴板保存", len(srcs))
		return res
	})
}

func (p *Page) sourcesView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Scroll(c).Fill().Padding(4, 2).Gap(12).Children(func() {
		c.Key("novel-sources-top")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			c.Key("novel-sources-back")
			back := ui.Button(c, "← 返回").OnClick(func() { p.backToSection(svc) })
			core.ApplyInteraction(back, back.Hovered(), back.Pressed())
			ui.Text(c, fmt.Sprintf("书源管理（%d）", len(p.sources))).FontSize(20).Bold()
			ui.Spacer(c).FillEqually()
			c.Key("novel-sources-reload")
			reload := ui.Button(c, "刷新").OnClick(func() { p.loadSources(svc) })
			core.ApplyInteraction(reload, reload.Hovered(), reload.Pressed())
			c.Key("novel-sources-export")
			export := ui.Button(c, "导出 JSON").OnClick(func() { p.exportSources(svc) })
			core.ApplyInteraction(export, export.Hovered(), export.Pressed())
		})

		c.Key("novel-sources-import-box")
		ui.Column(c).FillWidth().Gap(8).Padding(12, 14).Radius(12).
			Background(t.Surface).BorderWidth(1).BorderColor(t.Border).
			Transition(core.PanelTransition()).Children(func() {
			ui.Text(c, "导入 Legado 书源 JSON（数组或单个对象）").Bold()
			c.Key("novel-sources-import-input")
			ui.TextArea(c, &p.sourceImportText).Label("书源 JSON").Height(120).FillWidth()
			c.Key("novel-sources-import-btn")
			importBtn := ui.PrimaryButton(c, "导入书源").OnClick(func() { p.importSources(svc) })
			core.ApplyInteraction(importBtn, importBtn.Hovered(), importBtn.Pressed())
		})

		if p.sourceErr != "" {
			c.Key("novel-sources-error")
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(10, 12).Radius(10).
				Background(t.Surface).BorderWidth(1).BorderColor(t.Danger).
				Transition(core.PanelTransition()).Children(func() {
				ui.Text(c, "书源操作失败："+p.sourceErr+"。下一步：修正 JSON 后重试，或检查下方校验结果。").TextColor(t.Danger).Grow(1)
				c.Key("novel-sources-error-dismiss")
				dismiss := ui.Button(c, "知道了").OnClick(func() {
					p.mu.Lock()
					p.sourceErr = ""
					p.mu.Unlock()
					svc.Invalidate()
				})
				core.ApplyInteraction(dismiss, dismiss.Hovered(), dismiss.Pressed())
			})
		}

		if len(p.sourceIssues) > 0 {
			c.Key("novel-source-issues")
			ui.Column(c).FillWidth().Gap(4).Padding(12).Radius(12).
				Background(t.Surface).BorderWidth(1).BorderColor(t.Border).
				Transition(core.PanelTransition()).Children(func() {
				ui.Text(c, fmt.Sprintf("校验结果（%d 条）", len(p.sourceIssues))).Bold()
				for i, is := range p.sourceIssues {
					iss := is
					color := t.Warning
					if iss.IsError() {
						color = t.Danger
					}
					ui.Text(c, fmt.Sprintf("%d. %s", i+1, iss.String())).FontSize(12).TextColor(color)
				}
			})
		}

		if len(p.sources) == 0 {
			p.emptyState(c, t,
				"还没有导入任何书源，所以书源列表是空的。",
				"在上方粘贴 Legado 书源 JSON 并点「导入书源」；导入并启用后，「发现」页才能跨源搜索。")
		} else {
			for i, src := range p.sources {
				idx := i
				s := src
				c.Key(fmt.Sprintf("novel-source-%d", idx))
				card := ui.Column(c).FillWidth().Gap(6).Padding(12).Radius(12).
					Background(t.Surface).BorderWidth(1).BorderColor(t.Border).
					Transition(core.RowTransition(idx))
				card = card.Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, s.Name).Bold()
							ui.Text(c, joinDot(s.URL, s.GroupLabel())).FontSize(12).TextColor(t.TextMuted)
						})
						status := "已启用"
						if !s.Enabled {
							status = "已禁用"
						}
						ui.Text(c, status).FontSize(12).TextColor(t.TextMuted)
					})
					ui.Row(c).Wrap().Gap(8).Children(func() {
						c.Key(fmt.Sprintf("novel-source-%d-edit", idx))
						editBtn := ui.Button(c, "编辑 JSON").OnClick(func() { p.editSource(s, svc) })
						core.ApplyInteraction(editBtn, editBtn.Hovered(), editBtn.Pressed())
						toggleLabel := "禁用"
						if !s.Enabled {
							toggleLabel = "启用"
						}
						c.Key(fmt.Sprintf("novel-source-%d-toggle", idx))
						toggleBtn := ui.Button(c, toggleLabel).OnClick(func() {
							p.setSourceEnabled(s, !s.Enabled, svc)
						})
						core.ApplyInteraction(toggleBtn, toggleBtn.Hovered(), toggleBtn.Pressed())
						c.Key(fmt.Sprintf("novel-source-%d-delete", idx))
						deleteBtn := ui.Button(c, "删除").OnClick(func() {
							p.setConfirm(&confirmState{
								title:  "删除书源？",
								detail: "将删除书源「" + s.Name + "」及其解析规则；已收藏的书仍保留在书架。",
								action: func() { p.deleteSource(s, svc) },
							}, svc)
						})
						core.ApplyInteraction(deleteBtn, deleteBtn.Hovered(), deleteBtn.Pressed())
					})
				})
				core.ApplyInteraction(card, card.Hovered(), card.Pressed())
			}
		}

		if p.sourceEditKey != "" {
			c.Key("novel-source-editor")
			ui.Column(c).FillWidth().Gap(8).Padding(12, 14).Radius(12).
				Background(t.Surface).BorderWidth(1).BorderColor(t.Border).
				Transition(core.PanelTransition()).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					title := "编辑书源原始 JSON"
					if p.sourceEditName != "" {
						title += "：" + p.sourceEditName
					}
					ui.Text(c, title).Bold().Grow(1)
					c.Key("novel-source-editor-close")
					closeBtn := ui.Button(c, "关闭编辑").OnClick(func() { p.closeSourceEditor(svc) })
					core.ApplyInteraction(closeBtn, closeBtn.Hovered(), closeBtn.Pressed())
				})
				ui.Text(c, "直接编辑 Legado 原始 JSON；修改 bookSourceUrl 会生成新的书源 key。保存前建议先点「校验」。").FontSize(12).TextColor(t.TextMuted)
				c.Key("novel-source-editor-json")
				ui.TextArea(c, &p.sourceEditJSON).Label("书源原始 JSON").Height(260).FillWidth()
				ui.Row(c).Wrap().Gap(8).Children(func() {
					c.Key("novel-source-editor-validate")
					validateBtn := ui.Button(c, "校验").OnClick(func() { p.validateSourceEdit(svc) })
					core.ApplyInteraction(validateBtn, validateBtn.Hovered(), validateBtn.Pressed())
					c.Key("novel-source-editor-save")
					saveBtn := ui.PrimaryButton(c, "保存").OnClick(func() { p.saveSourceEdit(svc) })
					core.ApplyInteraction(saveBtn, saveBtn.Hovered(), saveBtn.Pressed())
				})
			})
		}

		if p.sourceExportText != "" {
			c.Key("novel-source-export-box")
			ui.Column(c).FillWidth().Gap(8).Padding(12, 14).Radius(12).
				Background(t.Surface).BorderWidth(1).BorderColor(t.Border).
				Transition(core.PanelTransition()).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, "导出结果（可复制保存）").Bold().Grow(1)
					c.Key("novel-source-export-copy")
					copyBtn := ui.Button(c, "复制到剪贴板").OnClick(func() {
						svc.WriteClipboard(p.sourceExportText)
						p.setStatus("书源 JSON 已复制到剪贴板", svc)
					})
					core.ApplyInteraction(copyBtn, copyBtn.Hovered(), copyBtn.Pressed())
					c.Key("novel-source-export-clear")
					clearBtn := ui.Button(c, "清空").OnClick(func() {
						p.mu.Lock()
						p.sourceExportText = ""
						p.mu.Unlock()
						svc.Invalidate()
					})
					core.ApplyInteraction(clearBtn, clearBtn.Hovered(), clearBtn.Pressed())
				})
				c.Key("novel-source-export-text")
				ui.TextArea(c, &p.sourceExportText).Label("导出 JSON").Height(180).FillWidth().ReadOnly(true)
			})
		}
	})
}
