package novelui

import (
	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
)

// Shared Flutter-faithful primitives for the novel module (mirrors
// lib/novel/pages/novel_widgets.dart). Values come from the reference:
// NovelPageHeader padding (4,8,4,16), NovelCard padding 20 / r20,
// NovelEmptyState circle 72 / max width 460, NovelTag pill padding (4,10).

func vSpace(c *ui.Context, h float32) {
	ui.Box(c).Height(h)
}

func hSpace(c *ui.Context, w float32) {
	ui.Box(c).Width(w).Height(1)
}

func novelText(c *ui.Context, s string, role core.TypeRole) ui.Element {
	return core.Text(c, s, role)
}

// novelHeader renders NovelPageHeader: headlineMedium title, bodySmall
// subtitle (gap 4), optional right actions, optional bottom row (gap 16).
// Flutter padding EdgeInsets.fromLTRB(4,8,4,16) -> top8 right4 bottom16 left4.
func novelHeader(c *ui.Context, t *ui.Theme, title, subtitle string, actions func(), bottom func()) {
	ui.Column(c).FillWidth().Padding(core.Space8, core.Space4, core.Space16, core.Space4).Gap(0).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				novelText(c, title, core.HeadlineMedium).TextColor(t.Text).MaxLines(1)
				if subtitle != "" {
					novelText(c, subtitle, core.BodySmall).TextColor(t.TextMuted).MaxLines(2)
				}
			})
			if actions != nil {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(actions)
			}
		})
		if bottom != nil {
			ui.Column(c).FillWidth().PaddingTop(core.Space16).Children(bottom)
		}
	})
}

// novelSectionHeader mirrors NovelSectionHeader: primary icon, 8 gap,
// titleMedium title, optional trailing.
func novelSectionHeader(c *ui.Context, t *ui.Theme, icon *ui.SVG, key, title string, trailing func()) {
	row := ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space8)
	if key != "" {
		row = row.Key(key)
	}
	row.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(core.IconSM).TextColor(t.Accent)
		}
		novelText(c, title, core.TitleMedium).TextColor(t.Text).Grow(1).MaxLines(1)
		if trailing != nil {
			trailing()
		}
	})
}

// novelTag is NovelTag: pill, padding (4,10), labelSmall, primaryContainer
// when highlighted and surfaceContainerHighest otherwise.
func novelTag(c *ui.Context, t *ui.Theme, label string, highlighted bool) ui.Element {
	bg := t.SurfacePressed
	fg := t.TextMuted
	if highlighted {
		bg = t.Accent.Mix(t.Background, 0.80)
		fg = t.Text
	}
	row := ui.Row(c).Radius(core.RadiusPill).Background(bg).Padding(core.Space4, core.Space10)
	row.Children(func() {
		novelText(c, label, core.LabelSmall).TextColor(fg).MaxLines(1)
	})
	return row
}

// novelCard wraps core.Card with Flutter NovelCard's 20px inset and no outer
// border. Callers pass their own child gaps/spacers.
func novelCard(c *ui.Context, key string) ui.Element {
	return core.Card(c, key).Padding(core.Space20).Gap(0)
}

// novelCover renders NovelBookCover's placeholder: rounded cover with a
// stable accent tint and the title's first character.
func novelCover(c *ui.Context, t *ui.Theme, title string, w, h float32, radius float32) ui.Element {
	seed := 0
	for _, r := range title {
		seed += int(r)
	}
	palette := []ui.Color{
		t.Accent.Mix(t.Surface, 0.78),
		t.Accent.Mix(t.Surface, 0.88),
		t.Success.Mix(t.Surface, 0.82),
		t.Warning.Mix(t.Surface, 0.82),
	}
	bg := palette[0]
	if len(palette) > 0 {
		bg = palette[seed%len(palette)]
	}
	initial := "?"
	if runes := []rune(title); len(runes) > 0 {
		initial = string(runes[0])
	}
	box := ui.Column(c)
	if w > 0 {
		box = box.Width(w)
	} else {
		box = box.FillWidth()
	}
	box = box.Height(h).Radius(radius).Background(bg).Center()
	compact := (w > 0 && w < 64) || (h < 64)
	fg := t.Text
	if compact {
		box.Children(func() {
			ui.Icon(c, core.IconBook).FontSize(core.IconSM).TextColor(fg)
		})
	} else {
		box.Children(func() {
			ui.Column(c).Center().Gap(core.Space6).Children(func() {
				ui.Icon(c, core.IconBook).FontSize(core.IconLG).TextColor(fg)
				core.Text(c, initial, core.TitleLarge).TextColor(fg)
			})
		})
	}
	box.Clip()
	return box
}

// novelCoverImg is novelCover with a real decoded cover when src is non-nil:
// the network image fills the same box (2:3 cover, clipped) and falls back to
// the tinted placeholder while it loads or when there is no URL.
func novelCoverImg(c *ui.Context, t *ui.Theme, title string, src ui.ImageSource, w, h, radius float32) ui.Element {
	if src == nil {
		return novelCover(c, t, title, w, h, radius)
	}
	var e ui.Element = ui.Image(c, src).Fit(ui.Cover).Radius(radius)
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
	return e.Clip()
}

func minF(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

// novelContentWidth returns the usable content width inside NovelPageContent
// (240 sidebar when wide, maxWidth clamp, 24/16 horizontal padding).
func novelContentWidth(c *ui.Context, maxWidth float32) float32 {
	w, _ := c.Size()
	avail := w
	if w >= 900 {
		avail = w - 240
	}
	if avail > maxWidth {
		avail = maxWidth
	}
	hpad := float32(core.Space24)
	if avail < 720 {
		hpad = core.Space16
	}
	out := avail - hpad*2
	if out < 1 {
		out = 1
	}
	return out
}

// novelSourceBadge mirrors NovelSourceBadge: 44px inverseSurface rounded
// square with the source's first character.
func novelSourceBadge(c *ui.Context, t *ui.Theme, name string, size float32) ui.Element {
	initial := "书"
	if runes := []rune(name); len(runes) > 0 {
		initial = string(runes[0])
	}
	box := ui.Column(c).Size(size, size).Radius(core.RadiusMD).Background(t.Inverse).Center()
	box.Children(func() {
		core.Text(c, initial, core.TitleMedium).TextColor(t.InverseText)
	})
	return box
}

// novelEmptyState renders NovelEmptyState: 72px circle, titleMedium title,
// bodyMedium message, optional action; keeps the "下一步：" copy contract.
func novelEmptyState(c *ui.Context, t *ui.Theme, icon *ui.SVG, why, next, actionLabel string, action func()) {
	if icon == nil {
		icon = core.IconBook
	}
	ui.Column(c).FillWidth().Padding(core.Space24).AlignItems(ui.Center).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(460).AlignItems(ui.Center).Gap(0).Children(func() {
			circle := ui.Column(c).Size(72, 72).Radius(core.RadiusPill).Background(t.SurfacePressed).Center()
			circle.Children(func() {
				ui.Icon(c, icon).FontSize(core.IconLG).TextColor(t.Accent)
			})
			vSpace(c, 18)
			novelText(c, why, core.TitleMedium).TextColor(t.Text).FillWidth().TextAlign(ui.Center)
			vSpace(c, 8)
			novelText(c, "下一步："+next, core.BodyMedium).TextColor(t.TextMuted).
				FillWidth().TextAlign(ui.Center)
			if actionLabel != "" && action != nil {
				vSpace(c, 20)
				c.Key("novel-empty-action-" + actionLabel)
				core.TonalButton(c, actionLabel, action)
			}
		})
	})
}

// novelErrorPanel renders a Flutter-faithful inline error card.
func novelErrorPanel(c *ui.Context, t *ui.Theme, key, title, message string, buttons func()) {
	card := ui.Column(c).FillWidth().Gap(0).Padding(core.Space16).Radius(core.RadiusMD).
		Background(t.Danger.Mix(t.Surface, 0.88)).Key(key)
	card.Children(func() {
		novelText(c, title, core.BodyMedium).TextColor(t.Danger)
		if message != "" {
			vSpace(c, 6)
			novelText(c, message, core.BodySmall).TextColor(t.TextMuted)
		}
		if buttons != nil {
			vSpace(c, 10)
			ui.Row(c).Wrap().Gap(8).Children(buttons)
		}
	})
}

// novelInput is a filled r10 text field (core.FilledField) with a label.
func novelInput(c *ui.Context, value *string, label, placeholder string) ui.Element {
	e := core.FilledField(c, value)
	if label != "" {
		e = e.Label(label)
	}
	if placeholder != "" {
		e = e.Placeholder(placeholder)
	}
	return e
}

// novelTextArea is a filled r10 multiline field.
func novelTextArea(c *ui.Context, t *ui.Theme, value *string, label, placeholder string, height float32) ui.Element {
	e := ui.TextArea(c, value).Background(t.SurfacePressed).BorderWidth(0).
		Radius(core.RadiusSM).Padding(core.Space12, 14).Height(height)
	if label != "" {
		e = e.Label(label)
	}
	if placeholder != "" {
		e = e.Placeholder(placeholder)
	}
	return e
}
