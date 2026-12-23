package core

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// Radii mirrors lib/core/theme.dart's MimaoRadii so MyGo views stay consistent.
const (
	RadiusSM   = 10
	RadiusMD   = 14
	RadiusLG   = 20
	RadiusXL   = 28
	RadiusPill = 999
)

// SeedColor is one entry of the nine-state theme palette (8 seeds + system accent).
type SeedColor struct {
	Key   string
	Label string
	Color ui.Color
}

// SeedColors mirrors lib/shell/app.dart's seedColors.
var SeedColors = []SeedColor{
	{"violet", "紫罗兰", ui.RGB(0x7C, 0x6B, 0xFF)},
	{"green", "青绿", ui.RGB(0x3E, 0x8E, 0x6E)},
	{"ochre", "赭黄", ui.RGB(0xB4, 0x78, 0x2E)},
	{"blue", "天蓝", ui.RGB(0x3D, 0x6F, 0xE0)},
	{"rose", "玫红", ui.RGB(0xD0, 0x54, 0x74)},
	{"teal", "青碧", ui.RGB(0x00, 0x89, 0x7B)},
	{"orange", "橘橙", ui.RGB(0xE0, 0x6C, 0x00)},
	{"slate", "石板灰", ui.RGB(0x54, 0x6E, 0x7A)},
}

// AccentFor returns the seed color for key, defaulting to violet.
func AccentFor(key string) ui.Color {
	for _, s := range SeedColors {
		if s.Key == key {
			return s.Color
		}
	}
	return SeedColors[0].Color
}

// scheme is the subset of Material 3 ColorScheme roles the app maps onto
// MyGo's theme fields. Values mirror lib/core/theme.dart's
// ColorScheme.fromSeed(seedColor, brightness).
type scheme struct {
	surface, surfaceContainerLow, surfaceContainer, surfaceContainerHigh, surfaceContainerHighest ui.Color
	onSurface, onSurfaceVariant                                                                   ui.Color
	primary, onPrimary, primaryContainer, onPrimaryContainer                                      ui.Color
	secondaryContainer                                                                            ui.Color
	outline, outlineVariant                                                                       ui.Color
	inverseSurface, onInverseSurface                                                              ui.Color
	error                                                                                         ui.Color
}

func rgbToHSL(c ui.Color) (h, s, l float64) {
	r := float64(c.R) / 255
	g := float64(c.G) / 255
	b := float64(c.B) / 255
	mx := max(r, max(g, b))
	mn := min(r, min(g, b))
	l = (mx + mn) / 2
	if mx == mn {
		return 0, 0, l
	}
	d := mx - mn
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	switch mx {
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
	return h * 60, s, l
}

func hslToColor(h, s, l float64) ui.Color {
	h = math.Mod(math.Mod(h, 360)+360, 360)
	s, l = clampF(s, 0, 1), clampF(l, 0, 1)
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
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
	to8 := func(v float64) uint8 { return uint8(clampF(v+m, 0, 1)*255 + 0.5) }
	return ui.RGB(to8(r), to8(g), to8(b))
}

func clampF(v, lo, hi float64) float64 { return min(max(v, lo), hi) }

// tone is a Material tonal-palette entry: hue h, chroma scaled from sat, at
// perceptual tone t (0-100). HCT tone maps to sRGB lightness roughly as
// (t/100)^0.8 (tone 40 → L≈0.48, tone 90 → L≈0.92), which keeps primary at a
// muted Material purple rather than a dark saturated indigo.
func tone(h, sat, t float64) ui.Color {
	return hslToColor(h, sat, math.Pow(clampF(t, 0, 100)/100, 0.8))
}

// schemeFromSeed builds an approximate Material 3 tonal-spot scheme from a
// seed color. It follows ColorScheme.fromSeed's role/tone structure (primary
// tone 40/80, surfaces 98/…, outline 50/60 …) with an HSL lightness ≈ tone
// approximation of HCT; the structural token values match lib/core/theme.dart.
func schemeFromSeed(seed ui.Color, dark bool) scheme {
	h, s, _ := rgbToHSL(seed)
	if s < 0.05 {
		s = 0.30 // a near-gray seed still yields a tinted tonal palette
	}
	sp := clampF(s*0.34, 0.18, 0.42) // primary chroma (Material primary is muted)
	ss := clampF(s*0.06, 0.02, 0.08) // surface chroma (barely tinted)
	if dark {
		return scheme{
			surface:                 tone(h, ss, 6),
			surfaceContainerLow:     tone(h, ss, 10),
			surfaceContainer:        tone(h, ss, 12),
			surfaceContainerHigh:    tone(h, ss, 17),
			surfaceContainerHighest: tone(h, ss, 22),
			onSurface:               tone(h, ss*2, 90),
			onSurfaceVariant:        tone(h, ss*2.4, 80),
			primary:                 tone(h, sp, 80),
			onPrimary:               tone(h, sp*0.7, 20),
			primaryContainer:        tone(h, sp*0.8, 30),
			onPrimaryContainer:      tone(h, sp*0.85, 90),
			secondaryContainer:      tone(h, sp*0.5, 30),
			outline:                 tone(h, ss*2.4, 60),
			outlineVariant:          tone(h, ss*2.4, 30),
			inverseSurface:          tone(h, ss*2, 90),
			onInverseSurface:        tone(h, ss, 20),
			error:                   ui.Hex("#ffb4ab"),
		}
	}
	return scheme{
		surface:                 tone(h, ss, 98),
		surfaceContainerLow:     tone(h, ss, 96),
		surfaceContainer:        tone(h, ss, 94),
		surfaceContainerHigh:    tone(h, ss, 92),
		surfaceContainerHighest: tone(h, ss, 90),
		onSurface:               tone(h, ss*2, 10),
		onSurfaceVariant:        tone(h, ss*2.4, 30),
		primary:                 tone(h, sp, 40),
		onPrimary:               tone(h, sp*0.3, 100),
		primaryContainer:        tone(h, sp*0.85, 90),
		onPrimaryContainer:      tone(h, sp*0.9, 10),
		secondaryContainer:      tone(h, sp*0.5, 90),
		outline:                 tone(h, ss*2.4, 50),
		outlineVariant:          tone(h, ss*2.4, 80),
		inverseSurface:          tone(h, ss*2, 20),
		onInverseSurface:        tone(h, ss, 95),
		error:                   ui.Hex("#b3261e"),
	}
}

// BuildMimaoTheme mirrors lib/core/theme.dart's buildMimaoTheme: it turns a
// seed color and brightness into a MyGo theme whose roles follow the Flutter
// ColorScheme.fromSeed. Component shapes (card r20 / input r10 / searchbar r28
// / snackbar r14 / chip pill) are applied by the component layer; the base
// Radius here is pill so default buttons/segmented match MD3's full shape.
func BuildMimaoTheme(seed ui.Color, dark bool) *ui.Theme {
	p := schemeFromSeed(seed, dark)
	var t *ui.Theme
	if dark {
		t = ui.DarkTheme()
	} else {
		t = ui.LightTheme()
	}
	t.Background = p.surface
	t.Surface = p.surfaceContainerLow
	t.SurfaceHover = p.surfaceContainer
	t.SurfacePressed = p.surfaceContainerHigh
	t.Border = p.outlineVariant
	t.Text = p.onSurface
	t.TextMuted = p.onSurfaceVariant
	t.Accent = p.primary
	t.AccentText = p.onPrimary
	if dark {
		t.AccentHover = tone(hueOf(p.primary), 0.5, 86)
		t.AccentPressed = tone(hueOf(p.primary), 0.5, 74)
	} else {
		t.AccentHover = tone(hueOf(p.primary), 0.5, 34)
		t.AccentPressed = tone(hueOf(p.primary), 0.5, 27)
	}
	t.Danger = p.error
	t.Warning = ui.Hex("#c77700")
	t.Success = ui.Hex("#3f7d3f")
	if dark {
		t.Warning = ui.Hex("#e0b062")
		t.Success = ui.Hex("#8fd18f")
	}
	t.Selection = ui.RGBA(p.primary.R, p.primary.G, p.primary.B, 0.22)
	t.Focus = ui.RGBA(p.primary.R, p.primary.G, p.primary.B, 0.55)
	if dark {
		t.Selection = ui.RGBA(p.primary.R, p.primary.G, p.primary.B, 0.30)
		t.Focus = ui.RGBA(p.primary.R, p.primary.G, p.primary.B, 0.60)
	}
	t.Inverse = p.inverseSurface
	t.InverseText = p.onInverseSurface
	t.Scrollbar = ui.RGBA(p.onSurfaceVariant.R, p.onSurfaceVariant.G, p.onSurfaceVariant.B, 0.30)
	// MD3 buttons/segmented use the full (pill) shape; card/input shapes are
	// component-level (r20 / r10) and set where those widgets are built.
	t.Radius = RadiusPill
	return t
}

func hueOf(c ui.Color) float64 { h, _, _ := rgbToHSL(c); return h }
