package comicui

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
)

// readerSettings is the minimal reader appearance model persisted in the
// module's app_settings table under comic.reader.* keys. It mirrors the
// Flutter reader's "font / background / page-turn" essentials without the
// full Venera settings surface.
type readerSettings struct {
	font int // 0 小, 1 中, 2 大
	bg   int // 0 跟随主题, 1 白色, 2 黑色, 3 护眼
	turn int // 0 按钮翻页, 1 点击画面
}

const (
	readerKeyFont = "comic.reader.fontSize"
	readerKeyBg   = "comic.reader.background"
	readerKeyTurn = "comic.reader.pageTurn"
)

func (p *Page) loadReaderSettings(store *core.Store) {
	if p.readerLoaded {
		return
	}
	p.readerLoaded = true
	def := readerSettings{font: 1, bg: 0, turn: 0}
	if store == nil {
		p.readerCfg, p.readerCfgSaved = def, def
		return
	}
	if v, ok, err := store.GetSetting(readerKeyFont); err == nil && ok {
		if n, e := strconv.Atoi(v); e == nil {
			def.font = n
		}
	}
	if v, ok, err := store.GetSetting(readerKeyBg); err == nil && ok {
		if n, e := strconv.Atoi(v); e == nil {
			def.bg = n
		}
	}
	if v, ok, err := store.GetSetting(readerKeyTurn); err == nil && ok {
		if n, e := strconv.Atoi(v); e == nil {
			def.turn = n
		}
	}
	p.readerCfg = clampReaderSettings(def)
	p.readerCfgSaved = p.readerCfg
}

func clampReaderSettings(s readerSettings) readerSettings {
	s.font = clampInt(s.font, 0, 2)
	s.bg = clampInt(s.bg, 0, 3)
	s.turn = clampInt(s.turn, 0, 1)
	return s
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// saveReaderSettings persists the current values if they differ from the last
// saved snapshot. It runs off the build path (via deferAction); the snapshot is
// read and updated under Page.mu so several windows sharing the Page stay
// consistent, and the DB writes happen without holding the lock.
func (p *Page) saveReaderSettings(store *core.Store) {
	if store == nil {
		return
	}
	p.mu.Lock()
	if p.readerCfg == p.readerCfgSaved {
		p.mu.Unlock()
		return
	}
	font, bg, turn := p.readerCfg.font, p.readerCfg.bg, p.readerCfg.turn
	p.readerCfgSaved = p.readerCfg
	p.mu.Unlock()
	_ = store.SetSetting(readerKeyFont, strconv.Itoa(font))
	_ = store.SetSetting(readerKeyBg, strconv.Itoa(bg))
	_ = store.SetSetting(readerKeyTurn, strconv.Itoa(turn))
}

// readerFontScale maps the font setting to a multiplier applied to the reader
// chrome text (title and page badge).
func (p *Page) readerFontScale() float32 {
	switch p.readerCfg.font {
	case 0:
		return 0.85
	case 2:
		return 1.2
	default:
		return 1.0
	}
}

// readerBackground returns the letterbox color behind the page image.
func (p *Page) readerBackground(t *ui.Theme) ui.Color {
	switch p.readerCfg.bg {
	case 1:
		return ui.RGB(255, 255, 255)
	case 2:
		return ui.RGB(16, 16, 16)
	case 3:
		return ui.RGB(245, 236, 214)
	default:
		return t.Background
	}
}

// readerTapZone lays an invisible full-height hotspot over the left (side 0)
// or right (side 1) third of the page so "点击画面" mode can turn pages.
func (p *Page) readerTapZone(c *ui.Context, key string, side int, _ int, delta int, svc ui.Services) {
	c.Key(key)
	var b ui.Element
	if side == 0 {
		b = ui.Button(c, "").Absolute().Left(0).Top(0).Bottom(0).WidthPercent(33).
			Background(ui.Transparent).BorderWidth(0)
	} else {
		b = ui.Button(c, "").Absolute().Right(0).Top(0).Bottom(0).WidthPercent(33).
			Background(ui.Transparent).BorderWidth(0)
	}
	if b.Clicked() {
		p.deferAction(func() { p.stepPage(delta, svc) })
	}
}

// readerSettingsDialog renders the reader appearance panel as an MD3 modal.
// Changes are persisted off the build path.
func (p *Page) readerSettingsDialog(c *ui.Context, svc ui.Services) {
	if !p.readerSettingsOpen {
		return
	}
	t := c.Theme()
	ui.Modal(c, &p.readerSettingsOpen, func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space8).Children(func() {
			core.Text(c, "阅读设置", core.TitleLarge).TextColor(t.Text).Grow(1)
			c.Key("comic-reader-settings-close")
			closeBtn := textButton(c, "关闭")
			if closeBtn.Clicked() {
				p.readerSettingsOpen = false
			}
		})
		ui.Divider(c).BorderColor(t.Border)

		core.Text(c, "字号", core.TitleSmall).TextColor(t.Text)
		ui.Segmented(c, &p.readerCfg.font, "小", "中", "大")

		core.Text(c, "背景", core.TitleSmall).TextColor(t.Text)
		ui.Segmented(c, &p.readerCfg.bg, "跟随主题", "白色", "黑色", "护眼")

		core.Text(c, "翻页方式", core.TitleSmall).TextColor(t.Text)
		ui.Segmented(c, &p.readerCfg.turn, "按钮翻页", "点击画面")

		core.Text(c, "改动即时生效；字号影响阅读器顶部标题与页码。",
			core.BodySmall).TextColor(t.TextMuted)
	})
	p.readerCfg = clampReaderSettings(p.readerCfg)
	if p.readerCfg != p.readerCfgSaved {
		p.deferAction(func() {
			p.saveReaderSettings(p.m.store())
			svc.Invalidate()
		})
	}
}
