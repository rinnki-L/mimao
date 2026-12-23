package novelui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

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

func orEmptyText(s string) string {
	if strings.TrimSpace(s) == "" {
		return "（空）"
	}
	return s
}

func (p *Page) backupView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	ui.Scroll(c).Fill().Padding(4, 2).Gap(12).Children(func() {
		c.Key("novel-backup-top")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			c.Key("novel-backup-back")
			ui.Button(c, "← 返回").OnClick(func() { p.backToSection(svc) })
			ui.Text(c, "备份与同步").FontSize(20).Bold()
			ui.Spacer(c).FillEqually()
			c.Key("novel-backup-reload")
			ui.Button(c, "刷新本地快照").OnClick(func() { p.loadBackup(svc) })
		})
		ui.Text(c, "本地快照来自当前书架、阅读进度、书源与阅读偏好；远端 JSON 来自其他设备导出的完整备份。").
			FontSize(12).TextColor(t.TextMuted)

		c.Key("novel-backup-export-box")
		ui.Column(c).FillWidth().Gap(8).Padding(12, 14).Radius(12).
			Background(t.Surface).BorderWidth(1).BorderColor(t.Border).Children(func() {
			ui.Text(c, "导出本地完整备份").Bold()
			ui.Row(c).Wrap().Gap(8).Children(func() {
				c.Key("novel-backup-export-btn")
				ui.PrimaryButton(c, "生成完整备份 JSON").OnClick(func() { p.exportBackup(svc) })
				if p.backupExportText != "" {
					c.Key("novel-backup-export-copy")
					ui.Button(c, "复制到剪贴板").OnClick(func() {
						svc.WriteClipboard(p.backupExportText)
						p.setStatus("备份 JSON 已复制到剪贴板", svc)
					})
				}
			})
			if p.backupExportText != "" {
				c.Key("novel-backup-export-text")
				ui.TextArea(c, &p.backupExportText).Label("本地备份 JSON").Height(160).FillWidth().ReadOnly(true)
			}
		})

		c.Key("novel-backup-remote-box")
		ui.Column(c).FillWidth().Gap(8).Padding(12, 14).Radius(12).
			Background(t.Surface).BorderWidth(1).BorderColor(t.Border).Children(func() {
			ui.Text(c, "远端备份合并预览").Bold()
			c.Key("novel-backup-remote")
			ui.TextArea(c, &p.backupRemoteJSON).Label("远端备份 JSON").
				Placeholder("粘贴其他设备导出的 mimao 小说备份 JSON").Height(140).FillWidth()
			ui.Row(c).Wrap().Gap(8).Children(func() {
				c.Key("novel-backup-preview-btn")
				ui.PrimaryButton(c, "预览合并").OnClick(func() { p.previewBackup(svc) })
				c.Key("novel-backup-clear-btn")
				ui.Button(c, "清空").OnClick(func() {
					p.mu.Lock()
					p.backupRemoteJSON = ""
					p.backupPlan = nil
					p.backupChoices = nil
					p.backupErr = ""
					p.mu.Unlock()
					svc.Invalidate()
				})
			})
			ui.Text(c, "真 WebDAV 上传/下载与加密包尚未接入；当前支持本地导出与粘贴远端 JSON 做合并预览。").
				FontSize(12).TextColor(t.TextMuted)
		})

		if p.backupErr != "" {
			c.Key("novel-backup-error")
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(10, 12).Radius(10).
				Background(t.Surface).BorderWidth(1).BorderColor(t.Danger).Children(func() {
				ui.Text(c, "备份预览失败："+p.backupErr+"。下一步：确认粘贴的是完整 mimao 备份 JSON（未加密），或重新导出远端备份。").
					TextColor(t.Danger).Grow(1)
				c.Key("novel-backup-error-dismiss")
				ui.Button(c, "知道了").OnClick(func() {
					p.mu.Lock()
					p.backupErr = ""
					p.mu.Unlock()
					svc.Invalidate()
				})
			})
		}

		c.Key("novel-backup-exec-box")
		ui.Column(c).FillWidth().Gap(8).Padding(12, 14).Radius(12).
			Background(t.Surface).BorderWidth(1).BorderColor(t.Border).Children(func() {
			ui.Text(c, "备份执行层待接入").Bold().TextColor(t.Warning)
			ui.Text(c, "预览与冲突选择已就绪；把计划写入数据库、以及执行后的撤销回滚尚未实现，因此下面的按钮只会给出说明，不会假装成功。").
				FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Wrap().Gap(8).Children(func() {
				c.Key("novel-backup-execute")
				ui.Button(c, "执行恢复").OnClick(func() {
					p.setConfirm(&confirmState{
						title:  "执行恢复？",
						detail: "执行层尚未实现：确认后只会显示「备份执行层待接入」，不会修改任何数据。",
						action: func() {
							p.setStatus("备份执行层待接入：恢复执行器尚未实现，未修改任何数据", svc)
						},
					}, svc)
				})
				c.Key("novel-backup-undo")
				ui.Button(c, "撤销（回滚）").OnClick(func() {
					p.setStatus("备份执行层待接入：没有可撤销的写入（恢复执行器尚未实现）", svc)
				})
			})
		})

		plan := p.backupPlan
		if plan == nil {
			p.emptyState(c, t,
				"还没有合并预览，所以这里没有差异可看。",
				"粘贴远端备份 JSON 后点「预览合并」；也可以先点「生成完整备份 JSON」保存本地快照。")
			return
		}

		counts := plan.Counts()
		c.Key("novel-backup-counts")
		ui.Row(c).FillWidth().Wrap().Gap(10).Children(func() {
			stat := func(key, label string, n int) {
				c.Key(key)
				ui.Column(c).Padding(12, 14).Gap(2).Radius(12).
					Background(t.Surface).BorderWidth(1).BorderColor(t.Border).Children(func() {
					ui.Text(c, fmt.Sprintf("%d", n)).FontSize(20).Bold()
					ui.Text(c, label).FontSize(12).TextColor(t.TextMuted)
				})
			}
			stat("novel-backup-added", "新增", counts.Added)
			stat("novel-backup-updated", "更新", counts.Updated)
			stat("novel-backup-removed", "删除", counts.Removed)
			stat("novel-backup-conflicts", "冲突", counts.Conflicts)
			stat("novel-backup-unchanged", "未变", counts.Unchanged)
			stat("novel-backup-skipped", "跳过", counts.Skipped)
		})

		if len(p.backupChoices) == 0 {
			ui.Text(c, "没有冲突：所有远端条目都能直接合并。").FontSize(12).TextColor(t.Success)
		} else {
			ui.Text(c, fmt.Sprintf("冲突（%d 条）· 逐条选择保留本地或使用远端", len(p.backupChoices))).Bold()
			for i := range p.backupChoices {
				idx := i
				ch := p.backupChoices[idx]
				c.Key(fmt.Sprintf("novel-conflict-%d", idx))
				ui.Column(c).FillWidth().Gap(4).Padding(12).Radius(12).
					Background(t.Surface).BorderWidth(1).BorderColor(t.Border).Children(func() {
					ui.Text(c, ch.title).Bold()
					ui.Text(c, ch.detail).FontSize(12).TextColor(t.Warning)
					ui.Text(c, "本地："+orEmptyText(ch.localText)).FontSize(12).TextColor(t.TextMuted)
					ui.Text(c, "远端："+orEmptyText(ch.remoteText)).FontSize(12).TextColor(t.TextMuted)
					ui.Row(c).Wrap().Gap(8).Children(func() {
						c.Key(fmt.Sprintf("novel-conflict-%d-local", idx))
						localBtn := ui.Button(c, "保留本地")
						if !ch.useRemote {
							localBtn = localBtn.Background(t.Accent).TextColor(t.AccentText)
						}
						localBtn.OnClick(func() {
							p.mu.Lock()
							p.backupChoices[idx].useRemote = false
							p.mu.Unlock()
							svc.Invalidate()
						})
						c.Key(fmt.Sprintf("novel-conflict-%d-remote", idx))
						remoteBtn := ui.Button(c, "使用远端")
						if ch.useRemote {
							remoteBtn = remoteBtn.Background(t.Accent).TextColor(t.AccentText)
						}
						remoteBtn.OnClick(func() {
							p.mu.Lock()
							p.backupChoices[idx].useRemote = true
							p.mu.Unlock()
							svc.Invalidate()
						})
					})
				})
			}
		}
	})
}
