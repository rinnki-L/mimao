package musicui

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/core"
)

// ErrCoverNotImage marks a cover/avatar response that is not a decodable image
// (for example an error page or JSON body). The UI treats it as "no picture"
// and does not retry the same URL every frame.
var errCoverNotImage = fmt.Errorf("酷狗返回的不是图片")

// secondaryContainer mirrors core.md3SecondaryContainer: the M3 secondary
// container role used by the selected account card, nav indicator pill and
// embedded sidebar playlist row in the Flutter reference.
func secondaryContainer(t *ui.Theme) ui.Color {
	return t.Accent.Mix(t.Surface, 0.80)
}

// cover renders a real cover/avatar loaded off the UI thread and cached by
// core.ImageStore (Flutter Image.network with cover fit). While the picture
// loads, when the URL is empty, or after a failed load it falls back to a
// surfaceContainerHighest tile with a tinted icon — the same shape as the
// Flutter _MiniCover / _Avatar / _QueueCover fallbacks, so layouts stay
// deterministic without blocking the UI thread on network image work.
func (p *Page) cover(c *ui.Context, size, radius float32, url string, fallback *ui.SVG) ui.Element {
	t := c.Theme()
	box := ui.Row(c).Size(size, size).Radius(radius).ClipInset(0, 0, 0, 0, radius).
		Background(t.SurfacePressed).Center()
	if url != "" && p.covers != nil {
		if _, failed := p.coverFailed.Load(url); !failed {
			src := p.covers.Cover(url,
				func() ([]byte, error) {
					data, err := p.fetchCover(url)
					if err != nil {
						p.coverFailed.Store(url, true)
						return nil, err
					}
					return data, nil
				},
				p.services.Invalidate)
			if src != nil {
				box.Children(func() {
					ui.Image(c, src).Size(size, size).Fit(ui.Cover)
				})
				return box
			}
		}
	}
	box.Children(func() {
		ui.Icon(c, fallback).FontSize(size * 0.45).TextColor(t.Accent)
	})
	return box
}

// fetchCover downloads cover/avatar bytes through the module's music HTTP
// client (client.Client.SendRaw), so image requests share the music transport,
// user agent and error redaction with every other Kugou call.
func (p *Page) fetchCover(url string) ([]byte, error) {
	cl := p.access.client()
	if cl == nil {
		return nil, fmt.Errorf("音乐 HTTP 客户端尚未初始化")
	}
	resp, err := cl.SendRaw(context.Background(), url, "GET", nil, nil, nil, true)
	if err != nil {
		return nil, err
	}
	if !looksLikeImage(resp.Bytes) {
		return nil, errCoverNotImage
	}
	return resp.Bytes, nil
}

// looksLikeImage sniffs the common image magic bytes so a non-image response
// is rejected before it reaches the decoder (and before it is retried forever).
func looksLikeImage(b []byte) bool {
	if len(b) < 12 {
		return false
	}
	switch {
	case b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G':
		return true // PNG
	case b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return true // JPEG
	case b[0] == 'G' && b[1] == 'I' && b[2] == 'F' && b[3] == '8':
		return true // GIF
	case b[0] == 'R' && b[1] == 'I' && b[2] == 'F' && b[3] == 'F' &&
		b[8] == 'W' && b[9] == 'E' && b[10] == 'B' && b[11] == 'P':
		return true // WebP
	case b[0] == 'B' && b[1] == 'M':
		return true // BMP
	}
	return false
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
// with a leading primary-coloured icon, titleMedium header (icon + title +
// optional subtitle), 8 gap, and 12 bottom margin.
func settingsCard(c *ui.Context, key, title, subtitle string, icon *ui.SVG, body func()) ui.Element {
	t := c.Theme()
	col := ui.Column(c).Key(key).FillWidth().Gap(core.Space8).
		Padding(14, 14, 12, 14).MarginBottom(core.Space12).
		Radius(core.RadiusLG).Background(t.Surface).Transition(core.PanelTransition())
	col.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(core.Space8).Children(func() {
			ui.Icon(c, icon).FontSize(core.IconSM).TextColor(t.Accent)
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
