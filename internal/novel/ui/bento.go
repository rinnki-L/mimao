package novelui

import (
	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
)

// bentoScroll lays out one page in the shared responsive bento grid inside a
// single vertical scroll container. build receives the window width so cards
// pass desktop 12-column spans to core.BentoCard / core.BentoAccentCard.
func bentoScroll(c *ui.Context, build func(w float32)) {
	w, _ := c.Size()
	ui.Scroll(c).Fill().Children(func() {
		grid := core.BentoGrid(c, w)
		grid.Children(func() {
			build(w)
		})
	})
}

// bentoActionCard renders a whole-card action as a bento tile.
func bentoActionCard(c *ui.Context, t *ui.Theme, key string, w float32, span int, color ui.Color, accent bool, title, subtitle string, action func()) {
	var card ui.Element
	if accent {
		card = core.BentoAccentCard(c, key, w, span, color)
	} else {
		card = core.BentoCard(c, key, w, span)
	}
	card = card.OnClick(action)
	card.Children(func() {
		ui.Text(c, title).Bold()
		if subtitle != "" {
			ui.Text(c, subtitle).FontSize(12).TextColor(t.TextMuted)
		}
	})
	core.ApplyInteraction(card, card.Hovered(), card.Pressed())
}

// bentoListTile is a lighter clickable tile used inside a bento section card.
func bentoListTile(c *ui.Context, t *ui.Theme, key, title, subtitle string, action func()) {
	c.Key(key)
	tile := ui.Button(c, "").FillWidth().BorderWidth(1).BorderColor(t.Border).
		Radius(core.RadiusMD).Padding(12, 14).Background(t.Background).
		OnClick(action).Transition(core.RowTransition())
	tile = tile.Children(func() {
		ui.Column(c).Gap(4).Children(func() {
			ui.Text(c, title).Bold()
			if subtitle != "" {
				ui.Text(c, subtitle).FontSize(12).TextColor(t.TextMuted)
			}
		})
	})
	core.ApplyInteraction(tile, tile.Hovered(), tile.Pressed())
}

// bentoPlainText adds a plain full-row line inside a bento grid, letting
// section summaries and status lines keep the grid flow without a filler card.
func bentoPlainText(c *ui.Context, w float32, text string) ui.Element {
	return ui.Text(c, text).ColumnSpan(core.BentoSpan(w, 12))
}
