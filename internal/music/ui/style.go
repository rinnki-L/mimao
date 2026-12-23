package musicui

import (
	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/core"
)

// secondaryContainer mirrors core.md3SecondaryContainer: the M3 secondary
// container role used by the selected account card, nav indicator pill and
// embedded sidebar playlist row in the Flutter reference.
func secondaryContainer(t *ui.Theme) ui.Color {
	return t.Accent.Mix(t.Surface, 0.80)
}

// coverThumb renders the music cover fallback: surfaceContainerHighest
// (theme.SurfacePressed) rounded square with a primary note glyph. Flutter
// uses Image.network with this exact fallback while loading/offline; MyGo
// keeps the placeholder so layouts stay deterministic without blocking the UI
// thread on network image work.
func coverThumb(c *ui.Context, size, radius float32, glyph string, glyphSize float32) ui.Element {
	t := c.Theme()
	return ui.Row(c).Size(size, size).Radius(radius).Background(t.SurfacePressed).Center().
		Children(func() {
			ui.Text(c, glyph).FontSize(glyphSize).TextColor(t.Accent)
		})
}

// sectionHeader is a Flutter _SectionHeader: titleMedium text on the left,
// optional trailing action on the right.
func sectionHeader(c *ui.Context, title string, trailing func()) ui.Element {
	row := ui.Row(c).FillWidth().AlignItems(ui.Center)
	row.Children(func() {
		core.TitleMediumText(c, title).Grow(1)
		if trailing != nil {
			trailing()
		}
	})
	return row
}

// settingsCard mirrors music_module_settings.dart's _SettingsCard: Card r20
// with 14/14/14/12 padding, titleMedium header (icon + title + optional
// subtitle), 8 gap, and 12 bottom margin.
func settingsCard(c *ui.Context, key, title, subtitle string, body func()) ui.Element {
	t := c.Theme()
	col := ui.Column(c).Key(key).FillWidth().Gap(core.Space8).
		Padding(14, 14, 12, 14).MarginBottom(core.Space12).
		Radius(core.RadiusLG).Background(t.Surface).Transition(core.PanelTransition())
	col.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space8).Children(func() {
			ui.Text(c, "◈").FontSize(18).TextColor(t.Accent)
			core.TitleMediumText(c, title).Grow(1)
			if subtitle != "" {
				core.BodySmallText(c, subtitle).TextColor(t.TextMuted)
			}
		})
		body()
	})
	return col
}

// lyricRole is the explicit Flutter LyricView line style (fontSize 20,
// height 1.3, not an M3 role).
func lyricRole() core.TypeRole {
	return core.TypeRole{Size: 20, Line: 26, Bold: false}
}
