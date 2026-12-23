package core

import "github.com/egoist/mygo/ui"

// Bento style tokens. The UI follows the "便当盒网格 / Bento Box Grid" style:
// meaningful modules of different sizes sit in one shared grid, spacing is
// uniform, and reading order is decided by importance rather than decoration.
const BentoGap = 14

// BentoCols returns the shared grid column count for a window width:
// 12 columns on desktop, 6 on tablets and 2 on phones.
func BentoCols(width float32) int {
	switch {
	case width >= 980:
		return 12
	case width >= 640:
		return 6
	default:
		return 2
	}
}

// BentoSpan maps a 12-column bento span onto the responsive grid.
func BentoSpan(width float32, span int) int {
	if span < 1 {
		span = 1
	}
	cols := BentoCols(width)
	switch cols {
	case 12:
		if span > 12 {
			return 12
		}
		return span
	case 6:
		mapped := (span + 1) / 2
		if mapped < 1 {
			mapped = 1
		}
		if mapped > 6 {
			mapped = 6
		}
		return mapped
	default:
		if span >= 6 {
			return 2
		}
		return 1
	}
}

// BentoGrid creates the shared responsive bento grid for width.
func BentoGrid(c *ui.Context, width float32) ui.Element {
	return ui.Grid(c).Columns(BentoCols(width)).Gap(BentoGap)
}

// BentoCard returns a surface card placed in the shared grid. span is given
// in the desktop 12-column scale (0 keeps auto placement).
func BentoCard(c *ui.Context, key string, width float32, span int) ui.Element {
	t := c.Theme()
	card := ui.Column(c).Key(key).Gap(10).Padding(16, 18).Radius(RadiusLG).
		Background(t.Surface).BorderWidth(1).BorderColor(t.Border).
		Transition(RowTransition())
	if span > 0 {
		card = card.ColumnSpan(BentoSpan(width, span))
	}
	return card
}

// BentoAccentCard is a bento tile tinted with color. The tint stays close to
// the surface so normal theme text keeps its contrast; the border carries the
// stronger color accent.
func BentoAccentCard(c *ui.Context, key string, width float32, span int, color ui.Color) ui.Element {
	t := c.Theme()
	bg := color.Mix(t.Surface, 0.84)
	border := color.Mix(t.Surface, 0.50)
	card := ui.Column(c).Key(key).Gap(10).Padding(16, 18).Radius(RadiusLG).
		Background(bg).BorderWidth(1).BorderColor(border).
		Transition(RowTransition())
	if span > 0 {
		card = card.ColumnSpan(BentoSpan(width, span))
	}
	return card
}

// BentoModuleColor cycles the app seed palette for module tiles.
func BentoModuleColor(index int, fallback ui.Color) ui.Color {
	if len(SeedColors) == 0 {
		return fallback
	}
	if index < 0 {
		index = 0
	}
	return SeedColors[index%len(SeedColors)].Color
}
