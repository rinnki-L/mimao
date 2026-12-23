package novelui

import (
	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
)

// md3Scroll lays out one page in the shared responsive bento grid inside a
// single vertical scroll container. build receives the window width so cards
// pass desktop 12-column spans to core.MD3Card / core.MD3TonalCard.
func md3Scroll(c *ui.Context, build func(w float32)) {
	w, _ := c.Size()
	ui.Scroll(c).Fill().Children(func() {
		grid := core.MD3Grid(c, w)
		grid.Children(func() {
			build(w)
		})
	})
}

// md3ActionCard renders a whole-card action as a bento tile.
func md3ActionCard(c *ui.Context, t *ui.Theme, key string, w float32, span int, color ui.Color, accent bool, title, subtitle string, action func()) {
	var card ui.Element
	if accent {
		card = core.MD3TonalCard(c, key, w, span, color)
	} else {
		card = core.MD3Card(c, key, w, span)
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

// md3ListTile is a lighter clickable tile used inside a bento section card.
func md3ListTile(c *ui.Context, t *ui.Theme, key, title, subtitle string, action func()) {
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

// md3PlainText adds a plain full-row line inside a bento grid, letting
// section summaries and status lines keep the grid flow without a filler card.
func md3PlainText(c *ui.Context, w float32, text string) ui.Element {
	return ui.Text(c, text).ColumnSpan(core.MD3Span(w, 12))
}
