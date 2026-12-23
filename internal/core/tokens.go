package core

import "github.com/egoist/mygo/ui"

// Design tokens mirrored verbatim from the Flutter reference so a screen can
// be reproduced by numbers, not by eye:
//
//   - Typography: Material 3 (Typography.material2021) type scale, with
//     MimaoFonts' weight收口 — display/headline/title = Bold(700),
//     body/label = Regular(400) — see lib/core/theme.dart:82-105.
//   - Spacing: 4pt grid used across the Flutter pages' EdgeInsets.
//   - Shape: MimaoRadii ladder (theme.go).
//   - Elevation: Material 3 (cards/inputs 0).
//   - Component metrics: from lib/core/theme.dart component themes.

// ── Spacing (4pt grid) ─────────────────────────────────────────────
const (
	Space2  = 2
	Space4  = 4
	Space6  = 6
	Space8  = 8
	Space10 = 10
	Space12 = 12
	Space16 = 16
	Space20 = 20
	Space24 = 24
	Space32 = 32
	Space40 = 40
	Space48 = 48
)

// ── Component metrics ──────────────────────────────────────────────
const (
	NavBarHeight  = 64 // navigationBarTheme.height (theme.dart:202)
	CardPad       = 16 // card content inset (M3 default / pages use 16)
	InputPadH     = 14 // inputDecoration contentPadding horizontal (theme.dart:209)
	InputPadV     = 12 // inputDecoration contentPadding vertical (theme.dart:209)
	SearchBarH    = 56 // MD3 SearchBar height
	MinTouch      = 48 // MD3 min touch target
	IconSM        = 18
	IconMD        = 24
	IconLG        = 32
	AvatarSM      = 32
	AvatarMD      = 40
	CoverAspect   = 0.72 // poster cover width:height
	MiniBarHeight = 64
)

// ── Elevation ─────────────────────────────────────────────────────
const (
	ElevationNone = 0
	ElevationLow  = 1
	ElevationMid  = 3
)

// TypeRole is one step of the M3 type scale: size/line in DIPs, letter
// spacing in DIPs, and the MimaoFonts weight (bold for display/headline/title,
// regular for body/label).
type TypeRole struct {
	Size   float32
	Line   float32
	Letter float32
	Bold   bool
}

// M3 type scale (Typography.material2021), weights per MimaoFonts.
var (
	DisplayLarge   = TypeRole{57, 64, -0.25, true}
	DisplayMedium  = TypeRole{45, 52, 0, true}
	DisplaySmall   = TypeRole{36, 44, 0, true}
	HeadlineLarge  = TypeRole{32, 40, 0, true}
	HeadlineMedium = TypeRole{28, 36, 0, true}
	HeadlineSmall  = TypeRole{24, 32, 0, true}
	TitleLarge     = TypeRole{22, 28, 0, true}
	TitleMedium    = TypeRole{16, 24, 0.15, true}
	TitleSmall     = TypeRole{14, 20, 0.1, true}
	BodyLarge      = TypeRole{16, 24, 0.5, false}
	BodyMedium     = TypeRole{14, 20, 0.25, false}
	BodySmall      = TypeRole{12, 16, 0.4, false}
	LabelLarge     = TypeRole{14, 20, 0.1, false}
	LabelMedium    = TypeRole{12, 16, 0.5, false}
	LabelSmall     = TypeRole{11, 16, 0.5, false}
)

// Text renders s at the given M3 type role: font size, line height (as a
// multiple of size), letter spacing, and the role's weight. Callers can chain
// .TextColor(...) afterwards.
func Text(c *ui.Context, s string, r TypeRole) ui.Element {
	e := ui.Text(c, s).FontSize(r.Size)
	if r.Line > 0 {
		e = e.LineHeight(r.Line / r.Size)
	}
	if r.Letter != 0 {
		e = e.LetterSpacing(r.Letter)
	}
	if r.Bold {
		e = e.Bold()
	}
	return e
}

// Convenience constructors for the roles used most: they read at call sites
// like core.TitleLarge(c, "统一书架").
func DisplayLargeText(c *ui.Context, s string) ui.Element   { return Text(c, s, DisplayLarge) }
func HeadlineLargeText(c *ui.Context, s string) ui.Element  { return Text(c, s, HeadlineLarge) }
func HeadlineMediumText(c *ui.Context, s string) ui.Element { return Text(c, s, HeadlineMedium) }
func HeadlineSmallText(c *ui.Context, s string) ui.Element  { return Text(c, s, HeadlineSmall) }
func TitleLargeText(c *ui.Context, s string) ui.Element     { return Text(c, s, TitleLarge) }
func TitleMediumText(c *ui.Context, s string) ui.Element    { return Text(c, s, TitleMedium) }
func TitleSmallText(c *ui.Context, s string) ui.Element     { return Text(c, s, TitleSmall) }
func BodyLargeText(c *ui.Context, s string) ui.Element      { return Text(c, s, BodyLarge) }
func BodyMediumText(c *ui.Context, s string) ui.Element     { return Text(c, s, BodyMedium) }
func BodySmallText(c *ui.Context, s string) ui.Element      { return Text(c, s, BodySmall) }
func LabelLargeText(c *ui.Context, s string) ui.Element     { return Text(c, s, LabelLarge) }
func LabelMediumText(c *ui.Context, s string) ui.Element    { return Text(c, s, LabelMedium) }
func LabelSmallText(c *ui.Context, s string) ui.Element     { return Text(c, s, LabelSmall) }
