package core

import "github.com/egoist/mygo/ui"

// Material 3 component helpers. MyGo ships Button/PrimaryButton/TextInput/
// Badge but no MD3 named variants or tonal/secondary roles, so the app layer
// expresses them here on top of the theme's semantic colors. Every control is
// pill-shaped (Material 3 uses the `full` shape for buttons, chips, FABs and
// search bars) and keeps a comfortable hit target.
//
// Reference: viking://user/default/skills/material-3-frosted
// (references/expressive-system.md) — buttons/chips/FAB use `full`, cards use
// the corner ladder, filled text fields are tonal with no hard outline.
//
// The onClick parameters are variadic so these drop in for ui.Button /
// ui.PrimaryButton at call sites that either pass a callback or chain
// .OnClick/.Clicked themselves.

func md3SecondaryContainer(t *ui.Theme) ui.Color { return t.Accent.Mix(t.Surface, 0.80) }

func md3BindClick(b ui.Element, onClick []func()) ui.Element {
	if len(onClick) > 0 && onClick[0] != nil {
		b = b.OnClick(onClick[0])
	}
	return ApplyInteraction(b, b.Hovered(), b.Pressed())
}

// MD3FilledButton is the primary filled action button.
func MD3FilledButton(c *ui.Context, label string, onClick ...func()) ui.Element {
	t := c.Theme()
	b := ui.Button(c, label).Background(t.Accent).TextColor(t.AccentText).
		BorderWidth(0).Radius(RadiusPill).Padding(10, 20)
	return md3BindClick(b, onClick)
}

// MD3TonalButton is the filled-tonal secondary action.
func MD3TonalButton(c *ui.Context, label string, onClick ...func()) ui.Element {
	t := c.Theme()
	b := ui.Button(c, label).Background(md3SecondaryContainer(t)).TextColor(t.Text).
		BorderWidth(0).Radius(RadiusPill).Padding(10, 20)
	return md3BindClick(b, onClick)
}

// MD3OutlinedButton is the outlined action.
func MD3OutlinedButton(c *ui.Context, label string, onClick ...func()) ui.Element {
	t := c.Theme()
	b := ui.Button(c, label).BorderWidth(1).BorderColor(t.Border).
		Radius(RadiusPill).Padding(10, 20)
	return md3BindClick(b, onClick)
}

// MD3TextButton is the lowest-emphasis action.
func MD3TextButton(c *ui.Context, label string, onClick ...func()) ui.Element {
	b := ui.Button(c, label).BorderWidth(0).Radius(RadiusPill).Padding(10, 16)
	return md3BindClick(b, onClick)
}

// MD3Chip is a pill tag tinted with the tonal container.
func MD3Chip(c *ui.Context, label string) ui.Element {
	t := c.Theme()
	return ui.Row(c).Radius(RadiusPill).Background(md3SecondaryContainer(t)).
		Padding(4, 12).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.Text)
	})
}

// MD3ColorChip is a small pill tag tinted with a specific color, for spot
// accents on neutral cards.
func MD3ColorChip(c *ui.Context, label string, color ui.Color) ui.Element {
	t := c.Theme()
	bg := color.Mix(t.Surface, 0.80)
	return ui.Row(c).Radius(RadiusPill).Background(bg).Padding(4, 12).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.Text)
	})
}

// MD3FilledField is a filled Material 3 text field: tonal fill, no hard
// outline, rounded ends. It is a drop-in for ui.TextInput (callers can still
// chain .Placeholder/.Label/.OnSubmit/.FillWidth/.Key as before).
func MD3FilledField(c *ui.Context, value *string) ui.Element {
	t := c.Theme()
	return ui.TextInput(c, value).Background(t.SurfaceHover).BorderWidth(0).
		Radius(RadiusPill).Padding(10, 18)
}

// MD3SearchField is a filled search bar with a fixed placeholder, used where
// the caller does not need the label plumbing.
func MD3SearchField(c *ui.Context, value *string, placeholder string) ui.Element {
	return MD3FilledField(c, value).Placeholder(placeholder)
}

// MD3Fab is a floating action button: primary fill, pill, gentle elevation.
func MD3Fab(c *ui.Context, label string, onClick ...func()) ui.Element {
	t := c.Theme()
	b := ui.Button(c, label).Background(t.Accent).TextColor(t.AccentText).
		BorderWidth(0).Radius(RadiusPill).Padding(12, 22).
		Shadow(0, 3, 8, 0, md3Shadow(t))
	return md3BindClick(b, onClick)
}

// MD3Snackbar is a floating pill SnackBar: tonal container, pill shape, a
// short text and an optional action label.
func MD3Snackbar(c *ui.Context, text, action string, onAction func()) ui.Element {
	t := c.Theme()
	row := ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).
		Radius(RadiusPill).Background(t.Accent.Mix(t.Surface, 0.78)).
		Padding(10, 18).Shadow(0, 3, 8, 0, md3Shadow(t))
	row.Children(func() {
		ui.Text(c, text).TextColor(t.Text).Grow(1)
		if action != "" {
			MD3TextButton(c, action, onAction)
		}
	})
	return row
}
