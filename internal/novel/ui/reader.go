package novelui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/local"
	"github.com/rinnki-L/mimao/internal/novel/models"
)

var readerBackgrounds = []struct {
	label string
	bg    ui.Color
	fg    ui.Color
}{
	{"米白", ui.Hex("#FBF7EF"), ui.Hex("#2B2B2B")},
	{"羊皮", ui.Hex("#F2E6C9"), ui.Hex("#3A2F1B")},
	{"护眼", ui.Hex("#DCEBD8"), ui.Hex("#1F3320")},
	{"夜间", ui.Hex("#15171C"), ui.Hex("#D6D8DD")},
	{"灰", ui.Hex("#E8E8E8"), ui.Hex("#222222")},
}

// readerMenuActions is the single registry of reader menu buttons: the top
// menu bar reads from this table instead of repeating hard-coded button lists.
type readerMenuAction struct {
	id        string
	label     string
	available func(*Page, *readerState) bool
	run       func(*Page, ui.Services)
}

var readerMenuActions = []readerMenuAction{
	{
		id: "toc", label: "目录",
		available: func(_ *Page, r *readerState) bool { return r != nil },
		run:       func(p *Page, svc ui.Services) { p.toggleReaderFlag("toc", svc) },
	},
	{
		id: "settings", label: "设置",
		available: func(_ *Page, r *readerState) bool { return r != nil },
		run:       func(p *Page, svc ui.Services) { p.toggleReaderFlag("settings", svc) },
	},
	{
		id: "prev", label: "上一章",
		available: func(_ *Page, r *readerState) bool { return r != nil && r.chapterIdx > 0 },
		run:       func(p *Page, svc ui.Services) { p.stepChapter(-1, svc) },
	},
	{
		id: "next", label: "下一章",
		available: func(_ *Page, r *readerState) bool { return r != nil && r.chapterIdx+1 < len(r.chapters) },
		run:       func(p *Page, svc ui.Services) { p.stepChapter(1, svc) },
	},
	{
		id: "detail", label: "返回详情",
		available: func(_ *Page, r *readerState) bool { return r != nil },
		run:       func(p *Page, svc ui.Services) { p.closeReader(svc) },
	},
}

func bookKey(ref models.Ref) string {
	if ref.SourceKey == "" {
		return ref.ID
	}
	return ref.SourceKey + "|" + ref.ID
}

func (p *Page) effectiveReaderPrefs(ref models.Ref) readerPrefs {
	out := p.prefs
	if ov, ok := p.overrides[bookKey(ref)]; ok {
		if ov.FontSize != nil {
			out.fontSize = *ov.FontSize
		}
		if ov.Background != nil {
			out.background = *ov.Background
		}
		if ov.PageTurn != nil {
			out.pageTurn = *ov.PageTurn
		}
	}
	return out
}

func (p *Page) setOverrideLocked(key string, ov perBookOverride) {
	if key == "" {
		return
	}
	if ov.FontSize == nil && ov.Background == nil && ov.PageTurn == nil {
		delete(p.overrides, key)
		return
	}
	p.overrides[key] = ov
}

func (p *Page) startReading(idx int, svc ui.Services) {
	p.mu.Lock()
	d := p.detail
	if d == nil || len(d.Chapters) == 0 {
		p.mu.Unlock()
		p.setError("还没有可阅读的章节：请先打开一本书并加载目录", svc)
		return
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= len(d.Chapters) {
		idx = len(d.Chapters) - 1
	}
	ref := d.Ref
	title := d.Title
	if title == "" {
		title = p.detailTitle
	}
	r := &readerState{
		ref:        ref,
		title:      title,
		sourceKey:  ref.SourceKey,
		chapters:   append([]models.Chapter(nil), d.Chapters...),
		chapterIdx: idx,
	}
	p.cancelJobGroupLocked("content")
	p.reader = r
	p.screen = screenReader
	p.mu.Unlock()
	svc.Invalidate()
	p.loadChapter(idx, svc)
}

func (p *Page) loadChapter(idx int, svc ui.Services) {
	p.mu.Lock()
	r := p.reader
	if r == nil || len(r.chapters) == 0 {
		p.mu.Unlock()
		return
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= len(r.chapters) {
		idx = len(r.chapters) - 1
	}
	r.chapterIdx = idx
	r.loading = true
	r.err = ""
	r.missingPath = ""
	r.content = nil
	r.pages = nil
	r.pageIdx = 0
	ref, title, chapter := r.ref, r.title, r.chapters[idx]
	total := len(r.chapters)
	p.mu.Unlock()

	p.runJob("content", svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobContent}
		src, _, err := p.sourceFor(ctx, ref.SourceKey)
		if err != nil {
			res.err = err.Error()
			return res
		}
		eng := p.m.engine()
		if eng == nil {
			res.err = "小说引擎尚未初始化：重启应用后再试"
			return res
		}
		content, err := eng.ContentFor(ctx, src, ref, chapter)
		if err != nil {
			var missing *local.FileMissing
			if errors.As(err, &missing) {
				res.missingPath = missing.Path
				res.err = "本地文件已缺失或无法读取：" + missing.Path
			} else {
				res.err = err.Error()
			}
			return res
		}
		res.content = &content
		if st := p.m.store(); st != nil {
			_ = st.SaveProgress(ctx, ref, title, "", idx+1, total, &models.Locator{ChapterIndex: idx})
			if h, herr := st.History(ctx, ref); herr == nil {
				res.history = h
			}
			if rows, lerr := st.ListShelf(ctx); lerr == nil {
				res.shelf = rows
			}
			if hist, lerr := st.ListHistory(ctx, 0); lerr == nil {
				res.progress = indexHistory(hist)
			}
		}
		return res
	})
}

func (p *Page) toggleReaderFlag(which string, svc ui.Services) {
	p.mu.Lock()
	if p.reader != nil {
		if which == "toc" {
			p.reader.tocOpen = !p.reader.tocOpen
			p.reader.settingsOpen = false
		} else {
			p.reader.settingsOpen = !p.reader.settingsOpen
			p.reader.tocOpen = false
		}
	}
	p.mu.Unlock()
	svc.Invalidate()
}

func (p *Page) stepChapter(delta int, svc ui.Services) {
	p.mu.Lock()
	if p.reader == nil {
		p.mu.Unlock()
		return
	}
	idx := p.reader.chapterIdx + delta
	p.mu.Unlock()
	p.loadChapter(idx, svc)
}

func (p *Page) closeReader(svc ui.Services) {
	p.cancelJobGroup("content")
	p.mu.Lock()
	p.screen = screenDetail
	p.mu.Unlock()
	svc.Invalidate()
}

func (p *Page) setReaderPage(idx, total int, svc ui.Services) {
	p.mu.Lock()
	if p.reader != nil {
		if idx < 0 {
			idx = 0
		}
		if total > 0 && idx >= total {
			idx = total - 1
		}
		p.reader.pageIdx = idx
	}
	p.mu.Unlock()
	svc.Invalidate()
}

func (p *Page) updateReaderPref(field string, value int, svc ui.Services) {
	p.mu.Lock()
	var ref models.Ref
	if p.reader != nil {
		ref = p.reader.ref
	}
	key := bookKey(ref)
	bookOnly := p.readerBookOnly
	statusGlobal, statusBook := "", ""
	ov := p.overrides[key]
	switch field {
	case "fontSize":
		v := float32(clampInt(value, 12, 36))
		if bookOnly {
			if v == p.prefs.fontSize {
				ov.FontSize = nil
			} else {
				vv := v
				ov.FontSize = &vv
			}
			p.setOverrideLocked(key, ov)
			statusBook = fmt.Sprintf("本书字号已设为 %d", int(v))
		} else {
			p.prefs.fontSize = v
			ov.FontSize = nil
			p.setOverrideLocked(key, ov)
			statusGlobal = fmt.Sprintf("全局字号已设为 %d", int(v))
		}
	case "background":
		bg := clampInt(value, 0, len(readerBackgrounds)-1)
		if bookOnly {
			if bg == p.prefs.background {
				ov.Background = nil
			} else {
				vv := bg
				ov.Background = &vv
			}
			p.setOverrideLocked(key, ov)
			statusBook = "本书背景已设为「" + readerBackgrounds[bg].label + "」"
		} else {
			p.prefs.background = bg
			ov.Background = nil
			p.setOverrideLocked(key, ov)
			statusGlobal = "全局背景已设为「" + readerBackgrounds[bg].label + "」"
		}
	case "pageTurn":
		pt := clampInt(value, 0, 1)
		if bookOnly {
			if pt == p.prefs.pageTurn {
				ov.PageTurn = nil
			} else {
				vv := pt
				ov.PageTurn = &vv
			}
			p.setOverrideLocked(key, ov)
			statusBook = "本书翻页方式已更新"
		} else {
			p.prefs.pageTurn = pt
			ov.PageTurn = nil
			p.setOverrideLocked(key, ov)
			statusGlobal = "全局翻页方式已更新"
		}
	}
	overridesJSON, _ := json.Marshal(p.overrides)
	globalKey, globalVal := "", ""
	switch field {
	case "fontSize":
		globalKey, globalVal = settingReaderFontSize, fmt.Sprintf("%d", int(p.prefs.fontSize))
	case "background":
		globalKey, globalVal = settingReaderBackground, fmt.Sprintf("%d", p.prefs.background)
	case "pageTurn":
		globalKey, globalVal = settingReaderPageTurn, fmt.Sprintf("%d", p.prefs.pageTurn)
	}
	p.mu.Unlock()

	if statusBook != "" {
		p.saveSettings(svc, statusBook, settingReaderBook, string(overridesJSON))
	} else {
		p.saveSettings(svc, statusGlobal,
			globalKey, globalVal,
			settingReaderBook, string(overridesJSON))
	}
	svc.Invalidate()
}

func (p *Page) resetBookReaderPrefs(svc ui.Services) {
	p.mu.Lock()
	if p.reader != nil {
		delete(p.overrides, bookKey(p.reader.ref))
	}
	overridesJSON, _ := json.Marshal(p.overrides)
	p.mu.Unlock()
	p.saveSettings(svc, "已清除本书单独设置，恢复全局默认", settingReaderBook, string(overridesJSON))
	svc.Invalidate()
}

func colorLuminance(c ui.Color) float32 {
	return (0.299*float32(c.R) + 0.587*float32(c.G) + 0.114*float32(c.B)) / 255
}

// readerPanelColor mirrors novelReaderPanelColor: dark backgrounds darken by
// 0.34, light backgrounds lighten toward white by 0.55.
func readerPanelColor(bg ui.Color) ui.Color {
	if colorLuminance(bg) < 0.5 {
		return bg.Mix(ui.RGB(0, 0, 0), 0.34)
	}
	return bg.Mix(ui.RGB(255, 255, 255), 0.55)
}

type readerBg struct {
	label string
	bg    ui.Color
	fg    ui.Color
}

func (p *Page) readerView(c *ui.Context, t *ui.Theme, svc ui.Services) {
	r := p.reader
	if r == nil {
		p.emptyState(c, t, "还没有打开任何章节，所以阅读页是空的。",
			"回到详情页点「开始阅读」，或在书架点一本书的「阅读」。")
		return
	}
	eff := p.effectiveReaderPrefs(r.ref)
	bgIdx := clampInt(eff.background, 0, len(readerBackgrounds)-1)
	bgEntry := readerBg(readerBackgrounds[bgIdx])
	bg := bgEntry.bg
	fg := bgEntry.fg
	secondary := fg.Mix(bg, 0.35)
	panel := readerPanelColor(bg)
	borderColor := ui.RGBA(fg.R, fg.G, fg.B, 0.14)

	// Flutter reader Scaffold uses the reading background for the full page.
	ui.Column(c).Fill().Background(bg).Gap(0).Children(func() {
		// NovelReaderTopBar: 48px action row + title/chapter padding
		// (20,0,20,10), derived glass-panel tint, border-bottom hairline.
		top := ui.Column(c).FillWidth().Gap(0).Background(panel).
			BorderWidth(0, 0, 1, 0).BorderColor(borderColor).Key("novel-reader-menubar")
		top.Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Padding(core.Space4, core.Space8).Children(func() {
				novelText(c, r.title, core.TitleMedium).TextColor(fg).Grow(1).MaxLines(1)
				for _, act := range readerMenuActions {
					if act.available != nil && !act.available(p, r) {
						continue
					}
					action := act
					c.Key("novel-reader-action-" + action.id)
					btn := ui.Button(c, action.label).BorderWidth(0).Radius(core.RadiusPill).
						Padding(core.Space6, core.Space10).TextColor(fg).OnClick(func() { action.run(p, svc) })
					core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
				}
			})
			ch, _ := r.chapter()
			chTitle := ch.Title
			if r.content != nil && r.content.Title != "" {
				chTitle = r.content.Title
			}
			if chTitle == "" {
				chTitle = fmt.Sprintf("第 %d 章", r.chapterIdx+1)
			}
			ui.Row(c).FillWidth().AlignItems(ui.End).Padding(0, core.Space20, core.Space10, core.Space20).Children(func() {
				e := novelText(c, fmt.Sprintf("第 %d/%d 章 · %s", r.chapterIdx+1, len(r.chapters), chTitle),
					core.BodySmall).TextColor(secondary).
					ContentTransition(ui.ContentTransition{Numeric: true}).Grow(1)
				e.Key("novel-reader-chapter-label")
			})
		})

		ui.Column(c).Fill().Gap(0).Children(func() {
			p.readerBody(c, t, r, eff, bgEntry, panel, secondary, svc)
		})
	})

	// Catalog and settings are bottom sheets drawn above the page (Flutter
	// uses showModalBottomSheet), replacing the old inline side drawer and
	// above-body settings strip. Same toggles/actions and copy as before.
	if r.tocOpen {
		p.readerTOCSheet(c, t, r, svc)
	}
	if r.settingsOpen {
		p.readerSettingsSheet(c, t, r, eff, svc)
	}
}

// readerSheet builds the shared bottom-sheet chrome (dimmed scrim + grab
// handle + title/close header) and calls build for the sheet body. height<=0
// lets the panel size to its content; a positive height gives scroll bodies a
// bounded box. It is an approximation of Flutter's modal bottom sheet using
// the Overlay/Absolute primitives.
func (p *Page) readerSheet(c *ui.Context, t *ui.Theme, key, title string, height float32, close func(), build func()) {
	ui.Overlay(c, func() {
		ui.Box(c).Key(key + "-scrim").Absolute().Left(0).Top(0).Right(0).Bottom(0).
			Background(ui.RGBA(0, 0, 0, 0.42)).IgnoreInput(true)
		panel := ui.Column(c).Key(key).Absolute().Left(0).Right(0).Bottom(0).
			Radius(core.RadiusXL, core.RadiusXL, 0, 0).Background(t.Surface).
			Shadow(0, -6, 24, 0, ui.RGBA(0, 0, 0, 0.22)).Transition(core.PanelTransition())
		if height > 0 {
			panel = panel.Height(height)
		}
		panel.Children(func() {
			ui.Row(c).FillWidth().Center().PaddingTop(core.Space10).Children(func() {
				ui.Box(c).Width(40).Height(4).Radius(core.RadiusPill).Background(t.Border)
			})
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space8).
				Padding(core.Space8, core.Space20).Children(func() {
				novelText(c, title, core.TitleLarge).TextColor(t.Text).Grow(1).MaxLines(1)
				c.Key(key + "-close")
				btn := ui.Button(c, "").BorderWidth(0).Radius(core.RadiusPill).
					Padding(core.Space6, core.Space6).OnClick(close)
				btn = btn.Children(func() {
					ui.Icon(c, core.IconClose).FontSize(core.IconSM).TextColor(t.TextMuted)
				})
				core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
			})
			build()
			ui.Box(c).Height(core.Space16)
		})
	})
}

func (p *Page) readerTOCSheet(c *ui.Context, t *ui.Theme, r *readerState, svc ui.Services) {
	_, h := c.Size()
	close := func() {
		p.mu.Lock()
		if p.reader != nil {
			p.reader.tocOpen = false
		}
		p.mu.Unlock()
		svc.Invalidate()
	}
	p.readerSheet(c, t, "novel-reader-toc",
		fmt.Sprintf("目录（%d 章）", len(r.chapters)), h*0.7, close, func() {
			ui.Scroll(c).Fill().Children(func() {
				ui.Column(c).FillWidth().Gap(core.Space2).Padding(0, core.Space8, core.Space8, core.Space8).Children(func() {
					for i, ch := range r.chapters {
						idx := i
						chapter := ch
						c.Key(fmt.Sprintf("novel-toc-%d", idx))
						selected := idx == r.chapterIdx
						btn := ui.Button(c, chapter.Title).FillWidth().BorderWidth(0).Radius(core.RadiusSM).
							Padding(core.Space8, core.Space10).Transition(core.RowTransition())
						bg := ui.Transparent
						if selected {
							bg = t.Accent.Mix(t.Surface, 0.86)
						}
						btn = btn.Background(core.AnimatedColor(btn, "novel-toc-bg", bg))
						if selected {
							btn = btn.TextColor(t.Accent)
						}
						btn = btn.OnClick(func() {
							p.mu.Lock()
							if p.reader != nil {
								p.reader.tocOpen = false
							}
							p.mu.Unlock()
							p.loadChapter(idx, svc)
						})
						core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
					}
				})
			})
		})
}

func (p *Page) readerSettingsSheet(c *ui.Context, t *ui.Theme, r *readerState, eff readerPrefs, svc ui.Services) {
	close := func() {
		p.mu.Lock()
		if p.reader != nil {
			p.reader.settingsOpen = false
		}
		p.mu.Unlock()
		svc.Invalidate()
	}
	p.readerSheet(c, t, "novel-reader-settings", "阅读设置（字号 / 背景 / 翻页）", 0, close, func() {
		ui.Column(c).FillWidth().Gap(core.Space10).Padding(0, core.Space20, core.Space8, core.Space20).Children(func() {
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(core.Space8).Children(func() {
				novelText(c, fmt.Sprintf("字号：%d", int(eff.fontSize)), core.BodyMedium).TextColor(t.TextMuted)
				c.Key("novel-reader-font-down")
				core.TonalButton(c, "字号 −", func() { p.updateReaderPref("fontSize", int(eff.fontSize)-1, svc) })
				c.Key("novel-reader-font-up")
				core.TonalButton(c, "字号 +", func() { p.updateReaderPref("fontSize", int(eff.fontSize)+1, svc) })
			})
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(core.Space6).Children(func() {
				novelText(c, "背景", core.BodyMedium).TextColor(t.TextMuted)
				for i, bg := range readerBackgrounds {
					idx := i
					option := bg
					c.Key(fmt.Sprintf("novel-reader-bg-%d", idx))
					btn := ui.Button(c, option.label).BorderWidth(1).BorderColor(t.Border).
						Radius(core.RadiusPill).Padding(core.Space6, core.Space12)
					target := t.Surface
					if eff.background == idx {
						target = t.Accent
					}
					btn = btn.Background(core.AnimatedColor(btn, "novel-reader-bg-btn", target))
					if eff.background == idx {
						btn = btn.TextColor(t.AccentText)
					} else {
						btn = btn.TextColor(t.Text)
					}
					btn = btn.OnClick(func() { p.updateReaderPref("background", idx, svc) })
					core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
				}
			})
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(core.Space6).Children(func() {
				novelText(c, "翻页", core.BodyMedium).TextColor(t.TextMuted)
				c.Key("novel-reader-turn-scroll")
				scrollBtn := ui.Button(c, "滚动").BorderWidth(1).BorderColor(t.Border).
					Radius(core.RadiusPill).Padding(core.Space6, core.Space12)
				scrollTarget := t.Surface
				if eff.pageTurn == 0 {
					scrollTarget = t.Accent
				}
				scrollBtn = scrollBtn.Background(core.AnimatedColor(scrollBtn, "novel-reader-turn-bg", scrollTarget))
				if eff.pageTurn == 0 {
					scrollBtn = scrollBtn.TextColor(t.AccentText)
				} else {
					scrollBtn = scrollBtn.TextColor(t.Text)
				}
				scrollBtn = scrollBtn.OnClick(func() { p.updateReaderPref("pageTurn", 0, svc) })
				core.ApplyInteraction(scrollBtn, scrollBtn.Hovered(), scrollBtn.Pressed())
				c.Key("novel-reader-turn-page")
				pageBtn := ui.Button(c, "翻页").BorderWidth(1).BorderColor(t.Border).
					Radius(core.RadiusPill).Padding(core.Space6, core.Space12)
				pageTarget := t.Surface
				if eff.pageTurn == 1 {
					pageTarget = t.Accent
				}
				pageBtn = pageBtn.Background(core.AnimatedColor(pageBtn, "novel-reader-turn-bg", pageTarget))
				if eff.pageTurn == 1 {
					pageBtn = pageBtn.TextColor(t.AccentText)
				} else {
					pageBtn = pageBtn.TextColor(t.Text)
				}
				pageBtn = pageBtn.OnClick(func() { p.updateReaderPref("pageTurn", 1, svc) })
				core.ApplyInteraction(pageBtn, pageBtn.Hovered(), pageBtn.Pressed())
			})
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(core.Space8).Children(func() {
				c.Key("novel-reader-bookonly")
				ui.Switch(c, &p.readerBookOnly).Label("仅对本书生效")
				novelText(c, "仅对本书生效（只保存与全局不同的字段）", core.BodySmall).TextColor(t.TextMuted)
				c.Key("novel-reader-reset")
				core.TonalButton(c, "恢复全局设置", func() { p.resetBookReaderPrefs(svc) })
			})
		})
	})
}

func (p *Page) readerBody(c *ui.Context, t *ui.Theme, r *readerState, eff readerPrefs,
	bgEntry readerBg, panel, secondary ui.Color, svc ui.Services) {
	bg := bgEntry.bg
	fg := bgEntry.fg
	if r.loading {
		ui.Column(c).Fill().Center().Children(func() {
			row := ui.Column(c).Gap(14).AlignItems(ui.Center)
			row.Children(func() {
				glyph := ui.Icon(c, core.IconRefresh).FontSize(core.IconMD).TextColor(t.Accent)
				glyph.Rotate(core.Spin(glyph, "reader-loading-spin"))
				novelText(c, "正在加载章节…", core.BodySmall).TextColor(secondary)
			})
			core.PulseOpacity(row, "reader-loading-pulse", 0.55, 1)
		})
		return
	}
	if r.missingPath != "" {
		ui.Column(c).Fill().Center().Padding(core.Space24).Children(func() {
			box := ui.Column(c).MaxWidth(460).AlignItems(ui.Center).Gap(0).Key("novel-reader-missing")
			box.Children(func() {
				novelText(c, "本地文件已缺失或无法读取："+r.missingPath, core.TitleMedium).
					TextColor(t.Danger).FillWidth().TextAlign(ui.Center)
				vSpace(c, 8)
				novelText(c, "下一步：把文件放回原处后点「重试本章」；或到「我的 → 本地书导入」用新路径重新导入（同一路径会保留阅读进度）。",
					core.BodyMedium).TextColor(t.TextMuted).FillWidth().TextAlign(ui.Center)
				vSpace(c, 20)
				ui.Row(c).Wrap().Gap(8).Children(func() {
					c.Key("novel-reader-missing-retry")
					core.FilledButton(c, "重试本章", func() { p.loadChapter(r.chapterIdx, svc) })
					c.Key("novel-reader-missing-import")
					core.TonalButton(c, "打开本地书导入", func() { p.openScreen(screenLocal, svc) })
					c.Key("novel-reader-missing-back")
					core.OutlinedButton(c, "返回详情", func() { p.closeReader(svc) })
				})
			})
		})
		return
	}
	if r.err != "" {
		ui.Column(c).Fill().Center().Padding(core.Space24).Children(func() {
			box := ui.Column(c).MaxWidth(460).AlignItems(ui.Center).Gap(0).Key("novel-reader-error")
			box.Children(func() {
				novelText(c, "加载正文失败："+r.err, core.TitleMedium).
					TextColor(t.Danger).FillWidth().TextAlign(ui.Center)
				vSpace(c, 8)
				novelText(c, "下一步：确认网络可用、书源未失效后重试；也可以在「我的 → 书源管理」校验书源规则。",
					core.BodyMedium).TextColor(t.TextMuted).FillWidth().TextAlign(ui.Center)
				vSpace(c, 20)
				ui.Row(c).Wrap().Gap(8).Children(func() {
					c.Key("novel-reader-retry")
					core.FilledButton(c, "重试本章", func() { p.loadChapter(r.chapterIdx, svc) })
					c.Key("novel-reader-error-sources")
					core.OutlinedButton(c, "打开书源管理", func() { p.openScreen(screenSources, svc) })
				})
			})
		})
		return
	}
	if r.content == nil {
		p.emptyState(c, t, "这一章还没有加载正文。", "点菜单里的「重试本章」，或切到其他章节再回来。")
		return
	}
	paras := r.content.Paragraphs
	if eff.pageTurn == 1 {
		pages := r.pages
		if len(pages) == 0 {
			pages = paginate(paras, 1200)
		}
		if len(pages) == 0 {
			pages = [][2]int{{0, len(paras)}}
		}
		pageIdx := clampInt(r.pageIdx, 0, len(pages)-1)
		span := pages[pageIdx]
		// NovelReaderBottomPanel paging row: prev / label / next.
		c.Key("novel-reader-page-nav")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Padding(core.Space8, core.Space24).
			Background(panel).Transition(core.PanelTransition()).Children(func() {
			c.Key("novel-reader-prev-page")
			prev := ui.Button(c, "上一页").BorderWidth(0).Radius(core.RadiusPill).Padding(core.Space6, core.Space12).
				TextColor(fg).Disabled(pageIdx == 0).OnClick(func() {
				p.setReaderPage(pageIdx-1, len(pages), svc)
			})
			core.ApplyInteraction(prev, prev.Hovered(), prev.Pressed())
			ui.Spacer(c).FillEqually()
			c.Key("novel-reader-page-label")
			novelText(c, fmt.Sprintf("第 %d/%d 页", pageIdx+1, len(pages)), core.BodySmall).
				TextColor(secondary).ContentTransition(ui.ContentTransition{Numeric: true})
			ui.Spacer(c).FillEqually()
			c.Key("novel-reader-next-page")
			next := ui.Button(c, "下一页").BorderWidth(0).Radius(core.RadiusPill).Padding(core.Space6, core.Space12).
				TextColor(fg).Disabled(pageIdx+1 >= len(pages)).OnClick(func() {
				p.setReaderPage(pageIdx+1, len(pages), svc)
			})
			core.ApplyInteraction(next, next.Hovered(), next.Pressed())
		})
		p.readerParagraphs(c, fmt.Sprintf("novel-reader-page-%d-%d", r.chapterIdx, pageIdx),
			paras[span[0]:span[1]], bg, fg, eff.fontSize)
		return
	}
	p.readerParagraphs(c, fmt.Sprintf("novel-reader-page-%d-0", r.chapterIdx), paras, bg, fg, eff.fontSize)
}

func (p *Page) readerParagraphs(c *ui.Context, key string, paras []string, bg, fg ui.Color, fontSize float32) {
	_ = bg
	// Scroll mode body: horizontal padding 24 (NovelReaderSettings
	// horizontalPadding), top gap 12, bottom gap 44, lineHeight 1.8,
	// paragraph spacing 12.
	container := ui.Column(c).Fill().Transition(core.PageTransition()).Key(key)
	container.Children(func() {
		ui.Scroll(c).Fill().Children(func() {
			col := ui.Column(c).FillWidth().Gap(12).Padding(core.Space12, core.Space24, 44, core.Space24)
			col.Children(func() {
				if len(paras) == 0 {
					txt := ui.Text(c, "这一章没有正文内容。")
					txt.TextColor(core.AnimatedColor(txt, "reader-fg", fg))
					return
				}
				for i, para := range paras {
					c.Key(fmt.Sprintf("novel-para-%d", i))
					txt := ui.Text(c, para).LineHeight(1.8)
					size := core.AnimatedValue(txt, "reader-font-size", fontSize)
					color := core.AnimatedColor(txt, "reader-fg", fg)
					txt.FontSize(size).TextColor(color)
				}
			})
		})
	})
}
