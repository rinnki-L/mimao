package core

import "github.com/egoist/mygo/ui"

// The UI follows the "便当盒网格 / Bento Box Grid" style from the user's
// UI 风格图鉴 (viking://resources/csdjk.github.io/UI_风格图鉴, style id
// "bento-box-grid"):
//
//   - Modules of different sizes (1x1 / 2x1 / 2x2) sit in one shared grid;
//     proportions and reading order come before decoration.
//   - Uniform gaps, rounded corners (24px), soft shadows, a warm neutral
//     background (#f4f3f1) with white cards and one blue accent (#4268e2).
//   - Narrow screens stack in DOM order; fixed heights are avoided so
//     translated or enlarged text is never truncated.
//
// The palette below is the exact recipe (light first, dark second) so every
// surface, card and accent in the app comes from one place.
const (
	// BentoGap is the one gap between bento modules (recipe: 16px).
	BentoGap = 16
	// BentoRadius rounds bento cards (recipe: 24px).
	BentoRadius = 24
	// bentoHoverScale is the subtle lift a card gets under the pointer
	// (checklist: hover scale 1.02).
	bentoHoverScale = 0.02
)

// BentoTheme returns the bento box grid theme. Light is the primary mode from
// the recipe (#f4f3f1 / #ffffff / #4268e2); dark is its documented counterpart
// (#181d28 / #292f40 / #96aaff). The other controls' metrics keep MyGo's
// platform defaults.
func BentoTheme(dark bool) *ui.Theme {
	if dark {
		t := ui.DarkTheme()
		t.Background = ui.Hex("#181d28")
		t.Surface = ui.Hex("#292f40")
		t.SurfaceHover = ui.Hex("#333a4d")
		t.SurfacePressed = ui.Hex("#3c445a")
		t.Border = ui.Hex("#4b5268")
		t.Text = ui.Hex("#f8faff")
		t.TextMuted = ui.Hex("#c9d0df")
		t.Accent = ui.Hex("#96aaff")
		t.AccentHover = ui.Hex("#aabaff")
		t.AccentPressed = ui.Hex("#7f92e6")
		t.AccentText = ui.Hex("#181d28")
		t.Selection = ui.RGBA(0x96, 0xaa, 0xff, 0.30)
		t.Focus = ui.RGBA(0x96, 0xaa, 0xff, 0.60)
		t.Scrollbar = ui.RGBA(255, 255, 255, 0.30)
		t.Radius = 16
		return t
	}
	t := ui.LightTheme()
	t.Background = ui.Hex("#f4f3f1")
	t.Surface = ui.Hex("#ffffff")
	t.SurfaceHover = ui.Hex("#f1efec")
	t.SurfacePressed = ui.Hex("#e9e6e1")
	t.Border = ui.Hex("#e4e5e8")
	t.Text = ui.Hex("#1f2833")
	t.TextMuted = ui.Hex("#69717b")
	t.Accent = ui.Hex("#4268e2")
	t.AccentHover = ui.Hex("#3457c9")
	t.AccentPressed = ui.Hex("#2c4bb0")
	t.AccentText = ui.Hex("#ffffff")
	t.Danger = ui.Hex("#dc2626")
	t.Warning = ui.Hex("#d97706")
	t.Success = ui.Hex("#16a34a")
	t.Selection = ui.RGBA(0x42, 0x68, 0xe2, 0.22)
	t.Focus = ui.RGBA(0x42, 0x68, 0xe2, 0.55)
	t.Scrollbar = ui.RGBA(0x1f, 0x28, 0x33, 0.28)
	t.Radius = 16
	return t
}

// bentoShadow is the soft card shadow. It is subtle in light mode and
// becomes a deeper ambient in dark mode where a light card face cannot lean
// on the border alone.
func bentoShadow(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(0, 0, 0, 0.42)
	}
	return ui.RGBA(0x1f, 0x28, 0x33, 0.08)
}

// BentoCols returns the shared grid column count for a window width:
// 12 columns on desktop, 6 on tablets and 2 on phones. Spans are always given
// on the desktop 12-column scale and mapped down by BentoSpan.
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
	switch BentoCols(width) {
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

// BentoGrid creates the shared responsive bento grid for width: uniform 16px
// gaps, the recipe's column count. Rows fit their content so text is never
// clipped; callers give hero tiles a MinHeight/RowSpan to shape the mosaic.
func BentoGrid(c *ui.Context, width float32) ui.Element {
	return ui.Grid(c).Columns(BentoCols(width)).Gap(BentoGap)
}

// bentoCard builds a surface card with the shared bento look: white face,
// 24px corners, a soft shadow and a 1.02 hover lift, placed in the grid when
// span is positive.
func bentoCard(c *ui.Context, key string, w float32, span int, bg, border ui.Color) ui.Element {
	t := c.Theme()
	card := ui.Column(c).Key(key).Gap(10).Padding(16, 18).Radius(BentoRadius).
		Background(bg).BorderWidth(1).BorderColor(border).
		Shadow(0, 6, 16, 0, bentoShadow(t)).
		Transition(RowTransition())
	if span > 0 {
		card = card.ColumnSpan(BentoSpan(w, span))
	}
	target := float32(0)
	if card.Hovered() {
		target = 1
	}
	pose := card.AnimateTo("bento-hover-"+key, target, ui.Animation{Duration: MotionFast, Ease: CurveStandard})
	return card.Scale(1+bentoHoverScale*pose, 1+bentoHoverScale*pose)
}

// BentoCard returns a neutral surface card placed in the shared grid. span is
// given in the desktop 12-column scale (0 keeps auto placement / a plain
// column child).
func BentoCard(c *ui.Context, key string, width float32, span int) ui.Element {
	t := c.Theme()
	return bentoCard(c, key, width, span, t.Surface, t.Border)
}

// BentoAccentCard is a bento tile tinted with color: a soft pastel face that
// keeps the theme's normal text contrast, with a stronger colored border so
// the tile still reads as a color block in the mosaic.
func BentoAccentCard(c *ui.Context, key string, width float32, span int, color ui.Color) ui.Element {
	t := c.Theme()
	bg := color.Mix(t.Surface, 0.80)
	border := color.Mix(t.Surface, 0.52)
	return bentoCard(c, key, width, span, bg, border)
}

// BentoBand lays children out as one bento row with uniform gaps, stacking
// them in DOM order on narrow widths so visual order stays equal to reading
// and focus order.
func BentoBand(c *ui.Context, width float32, children func()) {
	if width < 720 {
		ui.Column(c).FillWidth().Gap(BentoGap).Children(children)
		return
	}
	ui.Row(c).FillWidth().Gap(BentoGap).AlignItems(ui.Stretch).Children(children)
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
