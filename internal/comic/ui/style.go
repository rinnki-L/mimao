package comicui

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
)

// Shared Flutter-faithful primitives for the comic module. The numbers come
// from lib/comic/pages/*.dart and lib/comic/reader/*.dart: Card r20, search
// bar r28, filled fields r10, poster grid max cross extent 190 / height 296,
// home cover row 150 high with 110 wide tiles, etc.

func (p *Page) showConfirm(title, detail string, action func(), svc ui.Services) {
	p.mu.Lock()
	p.confirm = &confirmState{title: title, detail: detail, action: action}
	p.mu.Unlock()
	svc.Invalidate()
}

// pageBar mirrors a Flutter AppBar: 56 high, titleLarge title, leading back
// action, trailing actions.
func (p *Page) pageBar(c *ui.Context, t *ui.Theme, title string, back func(), actions func()) {
	ui.Row(c).FillWidth().Height(56).PaddingX(core.Space16).AlignItems(ui.Center).Gap(core.Space8).Children(func() {
		if back != nil {
			btn := textButton(c, "返回")
			if btn.Clicked() {
				p.deferAction(back)
			}
		}
		core.Text(c, title, core.TitleLarge).TextColor(t.Text).MaxLines(1)
		ui.Spacer(c).FillEqually()
		if actions != nil {
			actions()
		}
	})
}

func (p *Page) statusBar(c *ui.Context, t *ui.Theme) {
	if p.busy != "" {
		ui.Row(c).FillWidth().Padding(core.Space2, core.Space16, core.Space2, core.Space16).Children(func() {
			busy := core.Text(c, p.busy, core.BodySmall).TextColor(t.TextMuted)
			core.PulseOpacity(busy, "comic-busy-pulse", 0.45, 1)
		})
		return
	}
	if p.status != "" {
		ui.Row(c).FillWidth().Padding(core.Space2, core.Space16, core.Space2, core.Space16).Children(func() {
			core.Text(c, p.status, core.BodySmall).TextColor(t.TextMuted).MaxLines(2)
		})
	}
}

// centeredMessage mirrors the Flutter _DiscoverMessage / empty-state pattern:
// a large icon in onSurfaceVariant, 12 gap, titleMedium, 6 gap, bodyMedium
// onSurfaceVariant, 12 gap, tonal retry/action.
func (p *Page) centeredMessage(c *ui.Context, t *ui.Theme, icon *ui.SVG, title, detail, actionLabel string, action func(), danger bool) {
	if icon == nil {
		icon = core.IconBook
	}
	iconColor := t.TextMuted
	if danger {
		iconColor = t.Danger
	}
	ui.Column(c).FillWidth().Padding(core.Space24).AlignItems(ui.Center).Gap(0).Children(func() {
		ui.Icon(c, icon).FontSize(56).TextColor(iconColor)
		ui.Box(c).Height(core.Space12)
		core.Text(c, title, core.TitleMedium).TextColor(t.Text).TextAlign(ui.Center)
		if detail != "" {
			ui.Box(c).Height(core.Space6)
			core.Text(c, detail, core.BodyMedium).TextColor(t.TextMuted).TextAlign(ui.Center)
		}
		if actionLabel != "" && action != nil {
			ui.Box(c).Height(core.Space12)
			btn := core.TonalButton(c, actionLabel)
			if btn.Clicked() {
				p.deferAction(action)
			}
		}
	})
}

func (p *Page) centeredMessageFill(c *ui.Context, t *ui.Theme, icon *ui.SVG, title, detail, actionLabel string, action func(), danger bool) {
	ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		p.centeredMessage(c, t, icon, title, detail, actionLabel, action, danger)
	})
}

func (p *Page) loadingState(c *ui.Context, t *ui.Theme, key, text string) {
	ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Column(c).AlignItems(ui.Center).Gap(core.Space8).Children(func() {
			ui.Spinner(c).Size(28, 28)
			msg := core.Text(c, text, core.BodyMedium).TextColor(t.TextMuted)
			core.PulseOpacity(msg, key, 0.45, 1)
		})
	})
}

func contentWidth(c *ui.Context, horizontalPad float32) float32 {
	w, _ := c.Size()
	side := float32(84)
	if w >= 720 {
		side = 240
	}
	avail := w - side - horizontalPad*2
	if avail < 1 {
		avail = 1
	}
	return avail
}

func contentColumns(c *ui.Context, maxExtent, gap, horizontalPad float32) int {
	avail := contentWidth(c, horizontalPad)
	n := int(math.Ceil(float64(avail) / float64(maxExtent+gap)))
	if n < 1 {
		n = 1
	}
	return n
}

func cardHeader(c *ui.Context, t *ui.Theme, icon *ui.SVG, title string, count int, showCount bool, trailing func()) ui.Element {
	row := ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space8)
	row.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(core.IconMD).TextColor(t.Accent)
		}
		core.Text(c, title, core.TitleMedium).TextColor(t.Text)
		if showCount {
			ui.Row(c).Radius(core.RadiusSM).Background(t.SurfacePressed).Padding(core.Space2, core.Space8).Children(func() {
				core.Text(c, fmt.Sprint(count), core.LabelMedium).TextColor(t.TextMuted)
			})
		}
		ui.Spacer(c).FillEqually()
		if trailing != nil {
			trailing()
		}
	})
	return row
}

func sectionHeader(c *ui.Context, t *ui.Theme, title string, trailing func()) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space8).Padding(core.Space8, 0).Children(func() {
		core.Text(c, title, core.TitleMedium).TextColor(t.Text).Grow(1).MaxLines(1)
		if trailing != nil {
			trailing()
		}
	})
}

// comicCover mirrors Flutter ComicCover: network/local image when available,
// otherwise a stable two-tone gradient placeholder with a book glyph and the
// first character of the title. Radius follows Flutter's MimaoRadii.
func comicCover(c *ui.Context, t *ui.Theme, title string, src ui.ImageSource, w, h, radius float32, compact bool) ui.Element {
	var e ui.Element
	if src != nil {
		e = ui.Image(c, src).Fit(ui.Cover).Radius(radius)
	} else {
		seed := 0
		for _, r := range title {
			seed += int(r)
		}
		from := t.Accent.Mix(t.Background, 0.80)
		to := t.Accent.Mix(t.Background, 0.62)
		palette := [][2]ui.Color{
			{t.Accent.Mix(t.Background, 0.78), t.Accent.Mix(t.Background, 0.58)},
			{t.Accent.Mix(t.Background, 0.90), t.Accent.Mix(t.Background, 0.72)},
			{t.SurfacePressed, t.Accent.Mix(t.Background, 0.76)},
			{t.Accent.Mix(t.Background, 0.68), t.SurfacePressed},
		}
		if len(palette) > 0 {
			pair := palette[(seed%len(palette)+len(palette))%len(palette)]
			from, to = pair[0], pair[1]
		}
		box := ui.Column(c).Gradient(from, to, 135).Radius(radius).Center()
		box.Children(func() {
			if compact {
				ui.Icon(c, core.IconImage).FontSize(core.IconSM).TextColor(t.TextMuted).Opacity(0.55)
				return
			}
			initial := "?"
			if runes := []rune(title); len(runes) > 0 {
				initial = string(runes[0])
			}
			ui.Column(c).AlignItems(ui.Center).Gap(core.Space8).Children(func() {
				ui.Icon(c, core.IconImage).FontSize(34).TextColor(t.TextMuted).Opacity(0.45)
				core.Text(c, initial, core.HeadlineMedium).TextColor(t.Text).Opacity(0.72)
			})
		})
		e = box
	}
	if w > 0 {
		e = e.Width(w)
	} else {
		e = e.FillWidth()
	}
	if h > 0 {
		e = e.Height(h)
	} else {
		e = e.FillHeight()
	}
	e = e.Clip()
	return e
}

// posterCard mirrors ComicPosterCard: Card(surfaceContainerLow, r20) with a
// cover over the title/subtitle block. The grid uses 296 high cards; width 0
// fills its grid cell, a positive width is used in horizontal poster rows.
func (p *Page) posterCard(c *ui.Context, t *ui.Theme, key, title, subtitle string, coverSrc ui.ImageSource, actions []posterAction, open func(), width float32) ui.Element {
	coverH := float32(220)
	if len(actions) > 0 {
		coverH = 192
	}
	card := ui.Button(c, "").Key(key).Height(296).BorderWidth(0).
		Radius(core.RadiusLG).Background(t.Surface).Padding(0).Clip().
		AlignItems(ui.Stretch).Justify(ui.Start)
	if width > 0 {
		card = card.Width(width)
	} else {
		card = card.FillWidth()
	}
	card = card.Children(func() {
		ui.Column(c).FillWidth().Gap(0).Children(func() {
			comicCover(c, t, title, coverSrc, 0, coverH, 0, false)
			ui.Column(c).FillWidth().Padding(core.Space8, core.Space10, core.Space10, core.Space10).Gap(0).Children(func() {
				core.Text(c, title, core.TitleSmall).TextColor(t.Text).MaxLines(2)
				if subtitle != "" {
					ui.Box(c).Height(core.Space2)
					core.Text(c, subtitle, core.BodySmall).TextColor(t.TextMuted).MaxLines(1)
				}
				if len(actions) > 0 {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space4).Children(func() {
						for _, a := range actions {
							p.compactButton(c, t, "", a.label, a.danger, a.fn)
						}
					})
				}
			})
		})
	})
	if card.Clicked() && open != nil {
		p.deferAction(open)
	}
	return card
}

type posterAction struct {
	label  string
	danger bool
	fn     func()
}

func (p *Page) compactButton(c *ui.Context, t *ui.Theme, key, label string, danger bool, action func()) ui.Element {
	if key != "" {
		c.Key(key)
	}
	fg := t.Accent
	if danger {
		fg = t.Danger
	}
	b := ui.Button(c, "").BorderWidth(0).Radius(core.RadiusPill).Padding(core.Space4, core.Space8)
	b = b.Children(func() {
		core.Text(c, label, core.LabelLarge).TextColor(fg).MaxLines(1)
	})
	if b.Clicked() {
		p.deferAction(action)
	}
	return b
}

// coverRow mirrors the home _CoverRow: horizontal list, 150 high, 110 wide
// tiles, 12 gap, optional progress scrim at the bottom of each cover.
// subtitleFor returns the scrim text for an entry; "" hides the scrim.
func (p *Page) coverRow(c *ui.Context, t *ui.Theme, height, tileW float32, items []coverRowItem) {
	scroll := ui.ScrollHorizontal(c).FillWidth().Height(height)
	scroll.Children(func() {
		for i, item := range items {
			if i > 0 {
				ui.Box(c).Width(core.Space12)
			}
			p.coverTile(c, t, item, height, tileW)
		}
	})
}

type coverRowItem struct {
	key      string
	title    string
	coverSrc ui.ImageSource
	subtitle string // bottom scrim text; empty = no scrim
	open     func()
	menu     func(m *ui.Menu)
}

func (p *Page) coverTile(c *ui.Context, t *ui.Theme, item coverRowItem, height, tileW float32) {
	btn := ui.Button(c, "").Key(item.key).Width(tileW).Height(height).BorderWidth(0).
		Radius(core.RadiusSM).Padding(0).Clip().Label(item.title).Tooltip(item.title).AlignItems(ui.Stretch).Justify(ui.Start)
	btn = btn.Children(func() {
		ui.Column(c).Width(tileW).Height(height).Children(func() {
			comicCover(c, t, item.title, item.coverSrc, tileW, height, 0, tileW < 72)
			if item.subtitle != "" {
				ui.Column(c).Absolute().Left(0).Right(0).Bottom(0).
					Gradient(ui.Transparent, ui.RGBA(0, 0, 0, 0.75), 180).
					Padding(core.Space16, core.Space8, core.Space6, core.Space8).Children(func() {
					core.Text(c, item.subtitle, core.BodySmall).
						TextColor(ui.RGB(255, 255, 255)).MaxLines(1)
				})
			}
		})
	})
	if item.menu != nil {
		btn = btn.ContextMenu(item.menu)
	}
	if btn.Clicked() && item.open != nil {
		p.deferAction(item.open)
	}
}

// infoChip renders the detail page's info chips: secondaryContainer label
// chip and surfaceContainerHigh value chip, pill shape, padding h12/v5.
func infoLabelChip(c *ui.Context, t *ui.Theme, label string) ui.Element {
	e := ui.Row(c).Radius(core.RadiusPill).Background(t.Accent.Mix(t.Background, 0.80)).Padding(5, 12)
	e.Children(func() {
		core.Text(c, label, core.LabelSmall).TextColor(t.Text)
	})
	return e
}

func infoValueChip(c *ui.Context, t *ui.Theme, label string) ui.Element {
	e := ui.Row(c).Radius(core.RadiusPill).Background(t.SurfacePressed).Padding(5, 12)
	e.Children(func() {
		core.Text(c, label, core.BodySmall).TextColor(t.Text)
	})
	return e
}

// selectableChip is a FilterChip/ChoiceChip: pill, compact, selected uses
// secondaryContainer and no outline; unselected is transparent with a hairline.
func (p *Page) selectableChip(c *ui.Context, t *ui.Theme, key, label string, selected bool, action func()) ui.Element {
	c.Key(key)
	bw := float32(1)
	bg := ui.Transparent
	fg := t.Text
	if selected {
		bw = 0
		bg = t.Accent.Mix(t.Background, 0.80)
	}
	b := ui.Button(c, "").BorderWidth(bw).BorderColor(t.Border).
		Radius(core.RadiusPill).Background(bg).Padding(core.Space6, core.Space12)
	b = b.Children(func() {
		core.Text(c, label, core.LabelLarge).TextColor(fg).MaxLines(1)
	})
	if b.Clicked() {
		p.deferAction(action)
	}
	return b
}

// pillButton is the compact outlined/tonal pill used by source rows.
func (p *Page) pillButton(c *ui.Context, t *ui.Theme, key, label string, danger bool, action func()) ui.Element {
	if key != "" {
		c.Key(key)
	}
	fg := t.Text
	if danger {
		fg = t.Danger
	}
	b := ui.Button(c, label).BorderWidth(1).BorderColor(t.Border).Radius(core.RadiusPill).
		Padding(core.Space6, core.Space12).FontSize(core.LabelLarge.Size).TextColor(fg).Background(ui.Transparent)
	if b.Clicked() {
		p.deferAction(action)
	}
	return b
}

// textButton and outlinedButton strip ui.Button's default filled background so
// they match Flutter's M3 TextButton (no background) and OutlinedButton
// (transparent background with a hairline outline).
func textButton(c *ui.Context, label string) ui.Element {
	return core.TextButton(c, label).Background(ui.Transparent)
}

func outlinedButton(c *ui.Context, label string) ui.Element {
	return core.OutlinedButton(c, label).Background(ui.Transparent)
}
