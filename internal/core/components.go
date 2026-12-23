package core

import "github.com/egoist/mygo/ui"

// Flutter-faithful Material 3 components. These mirror lib/core/theme.dart's
// buildMimaoTheme component themes on top of BuildMimaoTheme's color roles:
//
//	Card       surfaceContainerLow, elevation 0, r20, no border
//	FilledField  filled surfaceContainerHigh, r10, no border, focus 2px primary
//	SearchBar  flat surfaceContainerHigh, outlineVariant hairline, r28
//	SnackBar   floating inverseSurface, r14
//	Chip       pill, outlineVariant border
//	FilledButton / TonalButton / OutlinedButton / TextButton / Fab  pill (full)
//
// The theme maps Surface=surfaceContainerLow, SurfacePressed=surfaceContainerHigh,
// Border=outlineVariant, Inverse=inverseSurface, Accent=primary.

func md3SecondaryContainer(t *ui.Theme) ui.Color { return t.Accent.Mix(t.Surface, 0.80) }

func md3Act(b ui.Element, onClick []func()) ui.Element {
	if len(onClick) > 0 && onClick[0] != nil {
		b = b.OnClick(onClick[0])
	}
	return ApplyInteraction(b, b.Hovered(), b.Pressed())
}

// Card is a filled Material 3 card: surfaceContainerLow, r20, elevation 0, no
// border. Callers add gap/padding/children.
func Card(c *ui.Context, key string) ui.Element {
	t := c.Theme()
	return ui.Column(c).Key(key).Gap(10).Padding(16).Radius(RadiusLG).
		Background(t.Surface).Transition(RowTransition())
}

// FilledField is a filled text field: surfaceContainerHigh, r10, no border.
func FilledField(c *ui.Context, value *string) ui.Element {
	t := c.Theme()
	return ui.TextInput(c, value).Background(t.SurfacePressed).BorderWidth(0).
		Radius(RadiusSM).Padding(12, 14)
}

// SearchBar is a flat search bar: surfaceContainerHigh, outlineVariant
// hairline, r28.
func SearchBar(c *ui.Context, value *string, placeholder string) ui.Element {
	t := c.Theme()
	return ui.TextInput(c, value).Placeholder(placeholder).FillWidth().
		Background(t.SurfacePressed).BorderWidth(1).BorderColor(t.Border).
		Radius(RadiusXL).Padding(12, 16)
}

// SnackBar is a floating pill message (inverseSurface, r14).
func SnackBar(c *ui.Context, text, action string, onAction func()) ui.Element {
	t := c.Theme()
	row := ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).
		Radius(RadiusMD).Background(t.Inverse).Padding(10, 16)
	row.Children(func() {
		ui.Text(c, text).TextColor(t.InverseText).Grow(1)
		if action != "" {
			TextButton(c, action, onAction).TextColor(t.Accent)
		}
	})
	return row
}

// Chip is a pill tag with an outlineVariant border.
func Chip(c *ui.Context, label string) ui.Element {
	t := c.Theme()
	return ui.Row(c).Radius(RadiusPill).BorderWidth(1).BorderColor(t.Border).
		Padding(4, 12).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.TextMuted)
	})
}

// ColorChip tints a pill tag with a module accent (spot color on a card).
func ColorChip(c *ui.Context, label string, color ui.Color) ui.Element {
	t := c.Theme()
	return ui.Row(c).Radius(RadiusPill).Background(color.Mix(t.Surface, 0.82)).
		Padding(4, 12).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.Text)
	})
}

// FilledButton is the primary filled action (pill).
func FilledButton(c *ui.Context, label string, onClick ...func()) ui.Element {
	t := c.Theme()
	b := ui.Button(c, label).Background(t.Accent).TextColor(t.AccentText).
		BorderWidth(0).Radius(RadiusPill).Padding(10, 20)
	return md3Act(b, onClick)
}

// TonalButton is the filled-tonal secondary action (pill).
func TonalButton(c *ui.Context, label string, onClick ...func()) ui.Element {
	t := c.Theme()
	b := ui.Button(c, label).Background(md3SecondaryContainer(t)).TextColor(t.Text).
		BorderWidth(0).Radius(RadiusPill).Padding(10, 20)
	return md3Act(b, onClick)
}

// OutlinedButton is the outlined action (pill).
func OutlinedButton(c *ui.Context, label string, onClick ...func()) ui.Element {
	t := c.Theme()
	b := ui.Button(c, label).BorderWidth(1).BorderColor(t.Border).
		Radius(RadiusPill).Padding(10, 20)
	return md3Act(b, onClick)
}

// TextButton is the low-emphasis action (pill).
func TextButton(c *ui.Context, label string, onClick ...func()) ui.Element {
	b := ui.Button(c, label).BorderWidth(0).Radius(RadiusPill).Padding(10, 16)
	return md3Act(b, onClick)
}

// Fab is a floating action button (pill, primary, gentle elevation).
func Fab(c *ui.Context, label string, onClick ...func()) ui.Element {
	t := c.Theme()
	b := ui.Button(c, label).Background(t.Accent).TextColor(t.AccentText).
		BorderWidth(0).Radius(RadiusPill).Padding(12, 22).
		Shadow(0, 3, 8, 0, ui.RGBA(0, 0, 0, 0.18))
	return md3Act(b, onClick)
}
