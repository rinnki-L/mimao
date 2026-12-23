package core

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// The UI follows "Material Design 3 / Material You" from the user's library:
//
//   - 依据1: viking://resources/csdjk.github.io/UI_风格图鉴 的 material-you-md3-mobile
//     （material-you-md3-mobile / Material 3 表现力）配方：浅色 bg #fffbfe / surface #f2edf7 /
//     ink #221f27 / accent #6750a4 / line #d7cfdf；深色 #211c2b / #332b3e / #c3a5f6。
//     圆角 26、药丸按钮、状态层、ambient 柔和阴影、无纯白底、无硬阴影。
//   - 依据2: viking://resources/HapeLee/legado-with-MD3 的 ui/theme 与 colorScheme
//     （12 套 Material You 配色，如 Sora primary #3B608F / primaryContainer #D4E3FF）。
//
// 取色跟随系统动态（Material You dynamic）：从桌面强调色生成一整套 tonal 调色板，
// 系统没给强调色时回退到图鉴紫色 #6750a4。所有语义色角色集中在这里，界面只读主题。
//
// MD3Gap 是栅格间距；MD3Radius 是卡片容器的圆角（配方 16–28，这里取 26）。
const (
	MD3Gap    = 16
	MD3Radius = RadiusLG
)

// fallbackSeed is the Material You baseline purple used when the desktop
// exposes no accent color.
var fallbackSeed = ui.Hex("#6750a4")

// md3Roles is one Material 3 tonal palette (light or dark).
type md3Roles struct {
	primary, onPrimary                   ui.Color
	primaryContainer, onPrimaryContainer ui.Color
	background                           ui.Color
	surfaceContainer, surfaceHigh        ui.Color
	surfacePressed, surfaceLow           ui.Color
	onSurface, onSurfaceVariant          ui.Color
	outline, outlineVariant              ui.Color
	error                                ui.Color
}

// rgbToHSL converts an sRGB color to hue [0,360), saturation and lightness
// [0,1].
func rgbToHSL(c ui.Color) (h, s, l float64) {
	r := float64(c.R) / 255
	g := float64(c.G) / 255
	b := float64(c.B) / 255
	maxc := max(r, max(g, b))
	minc := min(r, min(g, b))
	l = (maxc + minc) / 2
	if maxc == minc {
		return 0, 0, l
	}
	d := maxc - minc
	if l > 0.5 {
		s = d / (2 - maxc - minc)
	} else {
		s = d / (maxc + minc)
	}
	switch maxc {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60
	return h, s, l
}

// hslToColor converts hue [0,360), saturation and lightness [0,1] to sRGB.
func hslToColor(h, s, l float64) ui.Color {
	h = math.Mod(math.Mod(h, 360)+360, 360)
	s = clamp01(s)
	l = clamp01(l)
	c := (1 - abs(2*l-1)) * s
	x := c * (1 - abs(mod2(h/60)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	to8 := func(v float64) uint8 { return uint8(clamp01(v+m)*255 + 0.5) }
	return ui.RGB(to8(r), to8(g), to8(b))
}

func clamp01(v float64) float64 { return min(max(v, 0), 1) }
func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
func mod2(v float64) float64 { return v - 2*float64(int(v/2)) }

// luminance returns the perceptual luma 0..1 of a color, to choose text that
// stands out on it.
func luminance(c ui.Color) float64 {
	return (0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)) / 255
}

// onColor picks near-white or near-black text for a filled color, as MD3's
// on-color roles do.
func onColor(c ui.Color) ui.Color {
	if luminance(c) > 0.55 {
		return ui.Hex("#1a1a1f")
	}
	return ui.Hex("#ffffff")
}

// buildMD3Roles derives a Material You tonal palette from a seed color.
func buildMD3Roles(seed ui.Color, dark bool) md3Roles {
	h, s, _ := rgbToHSL(seed)
	// Keep a little chroma so a near-gray system accent still yields a tinted
	// Material You palette rather than a dead gray.
	if s < 0.18 {
		s = 0.34
	}
	var r md3Roles
	if !dark {
		r.primary = hslToColor(h, clampF(s, 0.34, 0.72), 0.42)
		r.onPrimary = onColor(r.primary)
		r.primaryContainer = hslToColor(h, clampF(s, 0.30, 0.58), 0.90)
		r.onPrimaryContainer = hslToColor(h, clampF(s, 0.30, 0.55), 0.18)
		r.background = hslToColor(h, 0.22, 0.985)
		r.surfaceContainer = hslToColor(h, 0.28, 0.945)
		r.surfaceHigh = hslToColor(h, 0.26, 0.915)
		r.surfacePressed = hslToColor(h, 0.24, 0.885)
		r.surfaceLow = hslToColor(h, 0.24, 0.972)
		r.onSurface = hslToColor(h, 0.16, 0.13)
		r.onSurfaceVariant = hslToColor(h, 0.10, 0.42)
		r.outline = hslToColor(h, 0.10, 0.62)
		r.outlineVariant = hslToColor(h, 0.10, 0.85)
		r.error = ui.Hex("#ba1a1a")
	} else {
		r.primary = hslToColor(h, clampF(s, 0.30, 0.62), 0.80)
		r.onPrimary = onColor(r.primary)
		r.primaryContainer = hslToColor(h, clampF(s, 0.26, 0.50), 0.30)
		r.onPrimaryContainer = hslToColor(h, clampF(s, 0.30, 0.55), 0.90)
		r.background = hslToColor(h, 0.14, 0.11)
		r.surfaceContainer = hslToColor(h, 0.16, 0.175)
		r.surfaceHigh = hslToColor(h, 0.16, 0.225)
		r.surfacePressed = hslToColor(h, 0.16, 0.27)
		r.surfaceLow = hslToColor(h, 0.15, 0.14)
		r.onSurface = hslToColor(h, 0.10, 0.93)
		r.onSurfaceVariant = hslToColor(h, 0.09, 0.75)
		r.outline = hslToColor(h, 0.08, 0.55)
		r.outlineVariant = hslToColor(h, 0.08, 0.32)
		r.error = ui.Hex("#ffb4ab")
	}
	return r
}

func clampF(v, lo, hi float64) float64 { return min(max(v, lo), hi) }

// MD3ThemeFromSeed builds the Material You theme from a seed color. When seed
// carries no color (A=0, as a desktop without an accent gives), it uses the
// baseline purple. dark selects the dark tonal palette.
func MD3ThemeFromSeed(seed ui.Color, dark bool) *ui.Theme {
	if seed.A == 0 {
		seed = fallbackSeed
	}
	r := buildMD3Roles(seed, dark)
	var t *ui.Theme
	if dark {
		t = ui.DarkTheme()
	} else {
		t = ui.LightTheme()
	}
	t.Background = r.background
	t.Surface = r.surfaceContainer
	t.SurfaceHover = r.surfaceHigh
	t.SurfacePressed = r.surfacePressed
	t.Border = r.outline
	t.Text = r.onSurface
	t.TextMuted = r.onSurfaceVariant
	t.Accent = r.primary
	if dark {
		t.AccentHover = hslToColor(rgbHue(r.primary), 0.5, 0.86)
		t.AccentPressed = hslToColor(rgbHue(r.primary), 0.5, 0.74)
	} else {
		t.AccentHover = hslToColor(rgbHue(r.primary), 0.55, 0.34)
		t.AccentPressed = hslToColor(rgbHue(r.primary), 0.55, 0.27)
	}
	t.AccentText = r.onPrimary
	t.Danger = r.error
	t.Warning = ui.Hex("#c77700")
	t.Success = ui.Hex("#3f7d3f")
	if dark {
		t.Warning = ui.Hex("#e0b062")
		t.Success = ui.Hex("#8fd18f")
	}
	t.Selection = ui.RGBA(r.primary.R, r.primary.G, r.primary.B, 0.22)
	t.Focus = ui.RGBA(r.primary.R, r.primary.G, r.primary.B, 0.55)
	if dark {
		t.Selection = ui.RGBA(r.primary.R, r.primary.G, r.primary.B, 0.30)
		t.Focus = ui.RGBA(r.primary.R, r.primary.G, r.primary.B, 0.60)
	}
	t.Scrollbar = ui.RGBA(r.onSurfaceVariant.R, r.onSurfaceVariant.G, r.onSurfaceVariant.B, 0.30)
	// Material 3 pills controls; cards keep MD3Radius on their own.
	t.Radius = 999
	return t
}

// rgbHue returns the hue of a color.
func rgbHue(c ui.Color) float64 { h, _, _ := rgbToHSL(c); return h }

// MD3Theme builds the theme with the baseline Material You seed.
func MD3Theme(dark bool) *ui.Theme { return MD3ThemeFromSeed(ui.Color{}, dark) }

// md3Shadow is the ambient (not harsh) card elevation. Material 3 leans on
// tonal surface; the shadow stays very soft.
func md3Shadow(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(0, 0, 0, 0.30)
	}
	return ui.RGBA(0x20, 0x18, 0x2c, 0.07)
}

// MD3Cols returns the responsive column count (12 / 6 / 2) for a width. Spans
// are given on the desktop 12-column scale and mapped by MD3Span.
func MD3Cols(width float32) int {
	switch {
	case width >= 980:
		return 12
	case width >= 640:
		return 6
	default:
		return 2
	}
}

// MD3Span maps a 12-column span onto the responsive grid.
func MD3Span(width float32, span int) int {
	if span < 1 {
		span = 1
	}
	switch MD3Cols(width) {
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

// MD3Grid creates the shared responsive grid for width.
func MD3Grid(c *ui.Context, width float32) ui.Element {
	return ui.Grid(c).Columns(MD3Cols(width)).Gap(MD3Gap)
}

// md3Card builds a filled Material 3 card: tonal surface, 26px container
// corners, ambient elevation, and a hover state layer that tints the surface
// toward primary (rather than a scale lift).
func md3Card(c *ui.Context, key string, w float32, span int, bg ui.Color) ui.Element {
	t := c.Theme()
	hovered := false
	card := ui.Column(c).Key(key).Gap(10).Padding(16, 20).Radius(MD3Radius).
		Background(bg).
		Shadow(0, 2, 6, 0, md3Shadow(t)).
		Transition(RowTransition())
	if span > 0 {
		card = card.ColumnSpan(MD3Span(w, span))
	}
	hovered = card.Hovered()
	target := bg
	if hovered {
		target = bg.Mix(t.Accent, 0.07)
	}
	cur := card.AnimateColor("md3-state-"+key, target, ui.Animation{Duration: MotionFast, Ease: CurveStandard, Oklab: true})
	return card.Background(cur)
}

// MD3Card returns a filled tonal surface card (the default Material 3 card).
func MD3Card(c *ui.Context, key string, width float32, span int) ui.Element {
	return md3Card(c, key, width, span, c.Theme().Surface)
}

// MD3TonalCard returns a card tinted toward color, for Material 3
// primary/secondary/tertiary container tiles.
func MD3TonalCard(c *ui.Context, key string, width float32, span int, color ui.Color) ui.Element {
	t := c.Theme()
	bg := color.Mix(t.Surface, 0.74)
	return md3Card(c, key, width, span, bg)
}

// MD3Band lays children in one row with uniform gaps, stacking in DOM order on
// narrow widths (focus order stays equal to visual order).
func MD3Band(c *ui.Context, width float32, children func()) {
	if width < 720 {
		ui.Column(c).FillWidth().Gap(MD3Gap).Children(children)
		return
	}
	ui.Row(c).FillWidth().Gap(MD3Gap).AlignItems(ui.Stretch).Children(children)
}

// MD3ModuleColor cycles the app palette for module tiles.
func MD3ModuleColor(index int, fallback ui.Color) ui.Color {
	if len(SeedColors) == 0 {
		return fallback
	}
	if index < 0 {
		index = 0
	}
	return SeedColors[index%len(SeedColors)].Color
}
