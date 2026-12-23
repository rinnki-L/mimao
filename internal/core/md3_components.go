package core

import "github.com/egoist/mygo/ui"

// Material 3 component helpers. MyGo ships Button/PrimaryButton/TextInput/
// Badge but no MD3 named variants or tonal/secondary roles, so the app layer
// expresses them here on top of the theme's semantic colors. Every control is
// pill-shaped (Material 3 uses the `full` shape for buttons, chips and FABs)
// and keeps the standard 48dp-ish hit target.
//
// Reference: viking://user/default/skills/material-3-frosted
// (references/expressive-system.md) — buttons/chips/FAB use `full`, cards use
// the corner ladder, text fields use the small rung.

// md3SecondaryContainer is the tonal role for filled-tonal buttons and chips,
// derived from the theme's primary so it follows dynamic color.
func md3SecondaryContainer(t *ui.Theme) ui.Color { return t.Accent.Mix(t.Surface, 0.80) }

// MD3FilledButton is the primary, filled action button.
func MD3FilledButton(c *ui.Context, label string, onClick func()) ui.Element {
	t := c.Theme()
	b := ui.Button(c, label).Background(t.Accent).TextColor(t.AccentText).
		BorderWidth(0).Radius(RadiusPill).Padding(10, 20)
	if onClick != nil {
		b = b.OnClick(onClick)
	}
	return ApplyInteraction(b, b.Hovered(), b.Pressed())
}

// MD3TonalButton is the filled-tonal secondary action.
func MD3TonalButton(c *ui.Context, label string, onClick func()) ui.Element {
	t := c.Theme()
	b := ui.Button(c, label).Background(md3SecondaryContainer(t)).TextColor(t.Text).
		BorderWidth(0).Radius(RadiusPill).Padding(10, 20)
	if onClick != nil {
		b = b.OnClick(onClick)
	}
	return ApplyInteraction(b, b.Hovered(), b.Pressed())
}

// MD3OutlinedButton is the outlined action (the default button, pill-shaped).
func MD3OutlinedButton(c *ui.Context, label string, onClick func()) ui.Element {
	t := c.Theme()
	b := ui.Button(c, label).BorderWidth(1).BorderColor(t.Border).
		Radius(RadiusPill).Padding(10, 20)
	if onClick != nil {
		b = b.OnClick(onClick)
	}
	return ApplyInteraction(b, b.Hovered(), b.Pressed())
}

// MD3TextButton is the lowest-emphasis action.
func MD3TextButton(c *ui.Context, label string, onClick func()) ui.Element {
	b := ui.Button(c, label).BorderWidth(0).Radius(RadiusPill).Padding(10, 16)
	if onClick != nil {
		b = b.OnClick(onClick)
	}
	return ApplyInteraction(b, b.Hovered(), b.Pressed())
}

// MD3Chip is a pill tag (filter/assist chip) tinted with the tonal container.
func MD3Chip(c *ui.Context, label string) ui.Element {
	t := c.Theme()
	return ui.Row(c).Radius(RadiusPill).Background(md3SecondaryContainer(t)).
		Padding(4, 12).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.Text)
	})
}

// MD3ColorChip is a small pill tag tinted with a specific color, used to give a
// neutral card a spot of the module's accent without painting the whole card.
func MD3ColorChip(c *ui.Context, label string, color ui.Color) ui.Element {
	t := c.Theme()
	bg := color.Mix(t.Surface, 0.80)
	return ui.Row(c).Radius(RadiusPill).Background(bg).Padding(4, 12).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.Text)
	})
}

// MD3SearchField is a filled, pill search bar (Material 3 SearchBar look):
// tonal fill, no harsh border, full-round ends.
func MD3SearchField(c *ui.Context, value *string, placeholder string) ui.Element {
	t := c.Theme()
	return ui.TextInput(c, value).Placeholder(placeholder).FillWidth().
		Background(t.SurfaceHover).BorderWidth(0).Radius(RadiusPill).Padding(10, 18)
}

// MD3Fab is a floating action button: primary fill, pill, gentle elevation.
func MD3Fab(c *ui.Context, label string, onClick func()) ui.Element {
	t := c.Theme()
	b := ui.Button(c, label).Background(t.Accent).TextColor(t.AccentText).
		BorderWidth(0).Radius(RadiusPill).Padding(12, 22).
		Shadow(0, 3, 8, 0, md3Shadow(t))
	if onClick != nil {
		b = b.OnClick(onClick)
	}
	return ApplyInteraction(b, b.Hovered(), b.Pressed())
}
