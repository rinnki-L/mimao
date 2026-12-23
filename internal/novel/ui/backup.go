package novelui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/backup"
	"github.com/rinnki-L/mimao/internal/novel/models"
)

// localBackupDocument assembles the local snapshot from the authoritative
// novel tables. It is the same shape as an exported full backup so
// backup.PlanRestore can diff it against a pasted remote document.
func (p *Page) localBackupDocument(ctx context.Context) (backup.Document, error) {
	doc := backup.NewDocument()
	st := p.m.store()
	if st == nil {
		return doc, fmt.Errorf("小说数据库尚未初始化")
	}
	shelf, err := st.ListShelf(ctx)
	if err != nil {
		return doc, fmt.Errorf("读取书架失败：%w", err)
	}
	for _, row := range shelf {
		doc.Collects = append(doc.Collects, backup.Collect{
			Book: row.Book, GroupName: row.GroupName, Note: row.Note, SeriesName: row.SeriesName,
		})
	}
	hist, err := st.ListHistory(ctx, 0)
	if err != nil {
		return doc, fmt.Errorf("读取阅读记录失败：%w", err)
	}
	for _, h := range hist {
		summary := models.Summary{
			ID: h.BookID, Title: h.Title, CoverURL: h.CoverURL, SourceKey: h.SourceKey,
		}
		opened := h.OpenedAt
		doc.Histories = append(doc.Histories, backup.History{
			Book: summary, ChapterIndex: h.ChapterIndex, ChapterCount: h.ChapterCount,
			ReadCount: h.ReadCount, OpenedAt: &opened,
		})
		doc.Progress = append(doc.Progress, backup.Progress{
			BookID: h.BookID, SourceKey: h.SourceKey, ChapterIndex: h.ChapterIndex,
			ChapterCount: h.ChapterCount, ReadCount: h.ReadCount,
			Locator: h.Locator, UpdatedAt: &opened,
		})
	}
	if srcs, err := p.m.sourceList(ctx); err == nil {
		doc.Sources = srcs
	}
	if kws, err := st.SearchKeywords(ctx); err == nil {
		doc.SearchKeywords = kws
	}
	prefs := map[string]string{}
	for _, key := range []string{
		settingReaderFontSize, settingReaderBackground, settingReaderPageTurn,
		settingReaderBook, settingShelfView,
	} {
		if v, ok, err := st.GetSetting(key); err == nil && ok {
			prefs[key] = v
		}
	}
	doc.Prefs = prefs
	return doc, nil
}

func (p *Page) loadBackup(svc ui.Services) {
	p.runJob("backup", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobBackup, status: "已读取本地备份快照；粘贴远端备份 JSON 后点「预览合并」"}
		local, err := p.localBackupDocument(ctx)
		if err != nil {
			res.err = "生成本地备份快照失败：" + err.Error()
			return res
		}
		res.backupLocal = local
		return res
	})
}

func (p *Page) previewBackup(svc ui.Services) {
	text := strings.TrimSpace(p.backupRemoteJSON)
	if text == "" {
		p.setStatus("请先粘贴远端备份 JSON，再点「预览合并」", svc)
		return
	}
	p.runJob("backup", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobBackup}
		local, err := p.localBackupDocument(ctx)
		if err != nil {
			res.err = "生成本地备份快照失败：" + err.Error()
			return res
		}
		remote, err := backup.Decode(text)
		if err != nil {
			res.err = "远端备份无法解析：" + err.Error()
			return res
		}
		plan := backup.PlanRestore(local, remote, "local", time.Now())
		counts := plan.Counts()
		res.backupLocal = local
		res.backupRemote = remote
		res.backupPlan = &plan
		res.status = fmt.Sprintf("合并预览已生成：新增 %d · 更新 %d · 删除 %d · 冲突 %d · 未变 %d · 跳过 %d",
			counts.Added, counts.Updated, counts.Removed, counts.Conflicts, counts.Unchanged, counts.Skipped)
		return res
	})
}

func (p *Page) exportBackup(svc ui.Services) {
	p.runJob("backup", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobBackupExport}
		local, err := p.localBackupDocument(ctx)
		if err != nil {
			res.err = "导出本地备份失败：" + err.Error()
			return res
		}
		text, err := local.Encode()
		if err != nil {
			res.err = "导出本地备份失败：" + err.Error()
			return res
		}
		res.backupExport = text
		res.status = "已生成完整备份 JSON（书架、阅读进度、书源与阅读偏好），可复制保存"
		return res
	})
}

func (p *Page) executeBackup(svc ui.Services) {
	plan := p.backupPlan
	if plan == nil {
		p.setStatus("还没有合并预览，先点「预览合并」生成计划", svc)
		return
	}
	st := p.m.store()
	if st == nil {
		p.setStatus("小说数据库尚未初始化，无法执行恢复", svc)
		return
	}
	useRemote := make(map[string]bool, len(p.backupChoices))
	for _, ch := range p.backupChoices {
		useRemote[ch.id] = ch.useRemote
	}
	resolved := plan.ResolveConflicts(useRemote)
	if len(resolved.Ops) == 0 {
		p.setStatus("没有需要写入的条目（全部未变或被跳过），未修改任何数据", svc)
		return
	}
	p.runJob("backup-execute", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobBackupExecute}
		journal, err := backup.Apply(ctx, st, resolved)
		if err != nil {
			res.err = "执行恢复失败：" + err.Error()
			return res
		}
		res.backupJournal = journal
		res.status = fmt.Sprintf("已执行恢复：写入 %d 条，可点「撤销」回滚本次写入", len(resolved.Ops))
		return res
	})
}

func (p *Page) undoBackup(svc ui.Services) {
	journal := p.backupJournal
	if journal == nil {
		p.setStatus("没有可撤销的写入：先执行一次恢复", svc)
		return
	}
	st := p.m.store()
	if st == nil {
		p.setStatus("小说数据库尚未初始化，无法撤销", svc)
		return
	}
	p.runJob("backup-undo", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobBackupExecute}
		if err := backup.Undo(ctx, st, journal); err != nil {
			res.err = "撤销失败：" + err.Error()
			return res
		}
		res.clearBackupJournal = true
		res.status = "已撤销本次恢复的写入（恢复后又被外部改动的行保持不变）"
		return res
	})
}

func orEmptyText(s string) string {
	if strings.TrimSpace(s) == "" {
		return "（空）"
	}
	return s
}

func backupErrorCard(c *ui.Context, t *ui.Theme, key, text string, dismiss func()) {
	card := ui.Column(c).FillWidth().Gap(0).Padding(core.Space12, core.Space16).Radius(core.RadiusMD).
		Background(t.Danger.Mix(t.Surface, 0.88)).Key(key)
	card.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			novelText(c, text, core.BodySmall).TextColor(t.Danger).Grow(1)
			core.TextButton(c, "知道了", dismiss)
		})
	})
}

func (p *Page) backupView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Column(c).FillWidth().FillHeight().Gap(0).Children(func() {
		c.Key("novel-backup-top")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).PaddingBottom(core.Space6).Children(func() {
			c.Key("novel-backup-back")
			core.TextButton(c, "← 返回", func() { p.backToSection(svc) })
			novelText(c, "备份与同步", core.TitleLarge).TextColor(t.Text).Grow(1).MaxLines(1)
			c.Key("novel-backup-reload")
			core.TextButton(c, "刷新本地快照", func() { p.loadBackup(svc) })
		})
		ui.Column(c).FillWidth().PaddingBottom(core.Space12).Children(func() {
			novelText(c, "本地快照来自当前书架、阅读进度、书源与阅读偏好；远端 JSON 来自其他设备导出的完整备份。",
				core.BodySmall).TextColor(t.TextMuted)
		})

		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Gap(12).PaddingBottom(core.Space32).Children(func() {
				// Export card.
				exportBox := novelCard(c, "novel-backup-export-box")
				exportBox.Children(func() {
					novelSectionHeader(c, t, core.IconDownload, "", "导出本地完整备份", nil)
					vSpace(c, 10)
					ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
						c.Key("novel-backup-export-btn")
						core.FilledButton(c, "生成完整备份 JSON", func() { p.exportBackup(svc) })
						if p.backupExportText != "" {
							c.Key("novel-backup-export-copy")
							core.TonalButton(c, "复制到剪贴板", func() {
								svc.WriteClipboard(p.backupExportText)
								p.setStatus("备份 JSON 已复制到剪贴板", svc)
							})
						}
					})
					if p.backupExportText != "" {
						vSpace(c, 10)
						c.Key("novel-backup-export-text")
						novelTextArea(c, t, &p.backupExportText, "本地备份 JSON", "", 160).
							FillWidth().ReadOnly(true)
					}
				})

				// Remote merge preview card.
				remoteBox := novelCard(c, "novel-backup-remote-box")
				remoteBox.Children(func() {
					novelSectionHeader(c, t, core.IconCloud, "", "远端备份合并预览", nil)
					vSpace(c, 10)
					c.Key("novel-backup-remote")
					novelTextArea(c, t, &p.backupRemoteJSON, "远端备份 JSON",
						"粘贴其他设备导出的 mimao 小说备份 JSON", 140).FillWidth()
					vSpace(c, 10)
					ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
						c.Key("novel-backup-preview-btn")
						core.FilledButton(c, "预览合并", func() { p.previewBackup(svc) })
						c.Key("novel-backup-clear-btn")
						core.TextButton(c, "清空", func() {
							p.mu.Lock()
							p.backupRemoteJSON = ""
							p.backupPlan = nil
							p.backupChoices = nil
							p.backupErr = ""
							p.mu.Unlock()
							svc.Invalidate()
						})
					})
					vSpace(c, 8)
					novelText(c, "当前支持本地导出与粘贴远端 JSON 预览合并；WebDAV 传输与加密包已在 backup 包实现，账号接线属后续批次。",
						core.BodySmall).TextColor(t.TextMuted)
				})

				if p.backupErr != "" {
					backupErrorCard(c, t, "novel-backup-error",
						"备份预览失败："+p.backupErr+"。下一步：确认粘贴的是完整 mimao 备份 JSON（未加密），或重新导出远端备份。",
						func() {
							p.mu.Lock()
							p.backupErr = ""
							p.mu.Unlock()
							svc.Invalidate()
						})
				}

				// Execute / undo card.
				execBox := novelCard(c, "novel-backup-exec-box")
				execBox.Children(func() {
					novelSectionHeader(c, t, core.IconCheck, "", "备份执行", nil)
					vSpace(c, 8)
					if p.backupJournal == nil {
						novelText(c, "预览与冲突选择已就绪；执行会把计划写入数据库并记录 journal，可撤销回滚。",
							core.BodySmall).TextColor(t.TextMuted)
					} else {
						novelText(c, "已执行一次恢复；可点「撤销」回滚本次写入。",
							core.BodySmall).TextColor(t.Success)
					}
					vSpace(c, 12)
					ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
						c.Key("novel-backup-execute")
						core.TonalButton(c, "执行恢复", func() {
							p.setConfirm(&confirmState{
								title:  "执行恢复？",
								detail: "将按当前合并计划写入小说数据库；写前会记录快照，执行后可撤销回滚本次写入。",
								action: func() {
									p.executeBackup(svc)
								},
							}, svc)
						})
						c.Key("novel-backup-undo")
						undo := ui.Button(c, "撤销（回滚）").BorderWidth(1).BorderColor(t.Border).
							Radius(core.RadiusPill).Padding(core.Space10, core.Space20).
							Disabled(p.backupJournal == nil).OnClick(func() {
							p.setConfirm(&confirmState{
								title:  "撤销本次恢复？",
								detail: "只回滚本次恢复写入且当前值仍未被外部改动的行。",
								action: func() {
									p.undoBackup(svc)
								},
							}, svc)
						})
						core.ApplyInteraction(undo, undo.Hovered(), undo.Pressed())
					})
				})

				if p.backupStatus != "" {
					row := ui.Column(c).FillWidth().Key("novel-backup-status").
						Transition(core.PanelTransition())
					row.Children(func() {
						novelText(c, p.backupStatus, core.BodySmall).TextColor(t.TextMuted)
					})
				}

				plan := p.backupPlan
				if plan == nil {
					p.emptyState(c, t,
						"还没有合并预览，所以这里没有差异可看。",
						"粘贴远端备份 JSON 后点「预览合并」；也可以先点「生成完整备份 JSON」保存本地快照。")
					return
				}

				counts := plan.Counts()
				c.Key("novel-backup-counts")
				ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
					stat := func(idx int, key, label string, n int) {
						pill := ui.Row(c).AlignItems(ui.Center).Gap(4).Radius(core.RadiusPill).
							Background(t.SurfacePressed).Padding(core.Space6, core.Space12).Key(key)
						pill.Children(func() {
							novelText(c, label, core.BodySmall).TextColor(t.TextMuted)
							c.Key(key + "-value")
							novelText(c, fmt.Sprintf("%d", n), core.LabelLarge).TextColor(t.Text).
								ContentTransition(ui.ContentTransition{Numeric: true})
						})
						_ = idx
					}
					stat(0, "novel-backup-added", "新增", counts.Added)
					stat(1, "novel-backup-updated", "更新", counts.Updated)
					stat(2, "novel-backup-removed", "删除", counts.Removed)
					stat(3, "novel-backup-conflicts", "冲突", counts.Conflicts)
					stat(4, "novel-backup-unchanged", "未变", counts.Unchanged)
					stat(5, "novel-backup-skipped", "跳过", counts.Skipped)
				})
				vSpace(c, 12)

				if len(p.backupChoices) == 0 {
					novelText(c, "没有冲突：所有远端条目都能直接合并。", core.BodySmall).TextColor(t.Success)
				} else {
					novelText(c, fmt.Sprintf("冲突（%d 条）· 逐条选择保留本地或使用远端", len(p.backupChoices)),
						core.TitleSmall).TextColor(t.Text)
					vSpace(c, 8)
					for i := range p.backupChoices {
						idx := i
						ch := p.backupChoices[idx]
						key := fmt.Sprintf("novel-conflict-%d", idx)
						// Restore preview conflict card: Card padding
						// (12,10,10,10), titleSmall title, bodySmall detail,
						// local/remote bodySmall, segmented bool toggle.
						card := novelCard(c, key).Padding(core.Space10, core.Space10, core.Space10, core.Space12)
						card.Children(func() {
							novelText(c, ch.title, core.TitleSmall).TextColor(t.Text)
							vSpace(c, 2)
							novelText(c, ch.detail, core.BodySmall).TextColor(t.Warning)
							vSpace(c, 4)
							novelText(c, "本地："+orEmptyText(ch.localText), core.BodySmall).TextColor(t.TextMuted)
							novelText(c, "远端："+orEmptyText(ch.remoteText), core.BodySmall).TextColor(t.TextMuted)
							vSpace(c, 6)
							ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
								c.Key(fmt.Sprintf("novel-conflict-%d-local", idx))
								localBtn := ui.Button(c, "保留本地").BorderWidth(1).BorderColor(t.Border).
									Radius(core.RadiusPill).Padding(core.Space8, core.Space16)
								localTarget := t.Surface
								if !ch.useRemote {
									localTarget = t.Accent
								}
								localBtn = localBtn.Background(core.AnimatedColor(localBtn, "novel-conflict-local-bg", localTarget))
								if !ch.useRemote {
									localBtn = localBtn.TextColor(t.AccentText)
								} else {
									localBtn = localBtn.TextColor(t.Text)
								}
								localBtn = localBtn.OnClick(func() {
									p.mu.Lock()
									p.backupChoices[idx].useRemote = false
									p.mu.Unlock()
									svc.Invalidate()
								})
								core.ApplyInteraction(localBtn, localBtn.Hovered(), localBtn.Pressed())
								c.Key(fmt.Sprintf("novel-conflict-%d-remote", idx))
								remoteBtn := ui.Button(c, "使用远端").BorderWidth(1).BorderColor(t.Border).
									Radius(core.RadiusPill).Padding(core.Space8, core.Space16)
								remoteTarget := t.Surface
								if ch.useRemote {
									remoteTarget = t.Accent
								}
								remoteBtn = remoteBtn.Background(core.AnimatedColor(remoteBtn, "novel-conflict-remote-bg", remoteTarget))
								if ch.useRemote {
									remoteBtn = remoteBtn.TextColor(t.AccentText)
								} else {
									remoteBtn = remoteBtn.TextColor(t.Text)
								}
								remoteBtn = remoteBtn.OnClick(func() {
									p.mu.Lock()
									p.backupChoices[idx].useRemote = true
									p.mu.Unlock()
									svc.Invalidate()
								})
								core.ApplyInteraction(remoteBtn, remoteBtn.Hovered(), remoteBtn.Pressed())
							})
						})
					}
				}
			})
		})
	})
}
