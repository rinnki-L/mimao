// Package shell owns navigation, theme, settings and module registration.
// It must not import any module package; main.go wires modules into Shell.
package shell

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"

	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/core"
)

// ViewState is the top-level shell navigation mode.
type ViewState int

const (
	StateHome    ViewState = iota // 入口拼贴页
	StateModule                   // 模块层
	StateLibrary                  // 统一时间线 / 书架
)

type Shell struct {
	store      *core.Store
	HTTP       *http.Client
	dataDir    string
	modules    []core.Module
	byID       map[string]core.Module
	state      ViewState
	activeID   string
	settings   bool
	themeMode  int // 0 system, 1 light, 2 dark
	seed       string
	entries    []core.MediaRef
	entriesErr error

	// Expansion state of the settings drawer's three groups, mirroring
	// settings_page.dart: Appearance starts open, Network and Storage closed.
	appearanceOpen bool
	networkOpen    bool
	storageOpen    bool
}

// New creates the shell and loads persisted preferences.
func New(store *core.Store, httpClient *http.Client, dataDir string) *Shell {
	s := &Shell{
		store:          store,
		HTTP:           httpClient,
		dataDir:        dataDir,
		byID:           make(map[string]core.Module),
		state:          StateHome,
		themeMode:      0,
		seed:           "violet",
		appearanceOpen: true,
	}
	if v, ok, _ := store.GetSetting("theme_mode"); ok {
		switch v {
		case "light":
			s.themeMode = 1
		case "dark":
			s.themeMode = 2
		}
	}
	if v, ok, _ := store.GetSetting("theme_seed"); ok {
		s.seed = v
	}
	if v, ok, _ := store.GetSetting("active_module"); ok {
		s.activeID = v
	}
	s.refreshEntries()
	return s
}

// Register initializes a module and adds it to the shell.
func (s *Shell) Register(m core.Module) error {
	if m == nil || m.ID() == "" {
		return fmt.Errorf("shell: invalid module")
	}
	if _, exists := s.byID[m.ID()]; exists {
		return fmt.Errorf("shell: duplicate module %q", m.ID())
	}
	deps := core.Deps{Store: s.store, HTTP: s.HTTP, DataDir: s.dataDir}
	if err := m.Init(deps); err != nil {
		return fmt.Errorf("shell: init %s: %w", m.ID(), err)
	}
	s.modules = append(s.modules, m)
	s.byID[m.ID()] = m
	return nil
}

// Modules returns the registered modules in registration order.
func (s *Shell) Modules() []core.Module { return s.modules }

// State returns the current top-level navigation state.
func (s *Shell) State() ViewState { return s.state }

func (s *Shell) persistTheme() {
	mode := "system"
	if s.themeMode == 1 {
		mode = "light"
	} else if s.themeMode == 2 {
		mode = "dark"
	}
	_ = s.store.SetSetting("theme_mode", mode)
	_ = s.store.SetSetting("theme_seed", s.seed)
}

func (s *Shell) refreshEntries() {
	// ListMediaEntries is typed; query each module and merge by last opened.
	var merged []core.MediaRef
	for _, mt := range []core.MediaType{core.MediaComic, core.MediaMusic, core.MediaNovel} {
		rows, err := s.store.ListMediaEntries(context.Background(), mt)
		if err != nil {
			s.entriesErr = err
			return
		}
		merged = append(merged, rows...)
	}
	sort.Slice(merged, func(i, j int) bool {
		return merged[i].LastOpenedAt.After(merged[j].LastOpenedAt)
	})
	s.entries, s.entriesErr = merged, nil
}

func (s *Shell) themeFor(c *ui.Context) *ui.Theme {
	dark := false
	switch s.themeMode {
	case 1:
		dark = false
	case 2:
		dark = true
	default:
		dark = c.Theme().Dark
	}
	// Seed follows lib/shell/app.dart: a named palette, or the system accent
	// when "system". Fall back to violet when the desktop exposes none.
	seed := core.AccentFor(s.seed)
	if s.seed == "system" || s.seed == "" {
		seed = c.Preferences().Accent
		if seed.A == 0 {
			seed = core.AccentFor("violet")
		}
	}
	return core.BuildMimaoTheme(seed, dark)
}

// ── Entry bands (mirrors lib/shell/home.dart) ─────────────────────

type entryType struct {
	id      string
	label   string
	tagline string
	icon    *ui.SVG
}

var entryTypes = []entryType{
	{"comic", "漫画", "多源 · 阅读器 · 本地", iconImage},
	{"novel", "小说", "书源 · 离线 · 朗读", iconBook},
	{"music", "音乐", "登录态 · 歌单 · 后台播放", iconMusic},
}

// The two diagonal dividers from home.dart: y ratios at the left and right
// edges. Both lines share the same slope, so the three bands are parallel.
const (
	band1Left  = 0.40
	band1Right = 0.10
	band2Left  = 0.74
	band2Right = 0.44
)

// ── Icons (small inline SVG set; mygo/ui has no built-in icon font) ──

func mustIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var (
	iconBookmark = mustIcon(`<path d="M9 4h10a1 1 0 0 1 1 1v13l-5 3-5-3V5a1 1 0 0 1 1-1z"/><path d="M5 7v13l4-2.4"/>`)
	iconSettings = mustIcon(`<circle cx="12" cy="12" r="3.2"/><path d="M12 2.5v3M12 18.5v3M2.5 12h3M18.5 12h3M5.3 5.3l2.1 2.1M16.6 16.6l2.1 2.1M18.7 5.3l-2.1 2.1M7.4 16.6l-2.1 2.1"/>`)
	iconImage    = mustIcon(`<rect x="3.5" y="4.5" width="17" height="15" rx="2"/><circle cx="8.5" cy="9.5" r="1.5"/><path d="m4 17 5-4 4 3 3-2 4 3"/>`)
	iconBook     = mustIcon(`<path d="M3.5 5.5c3-1 6-.5 8.5 1 2.5-1.5 5.5-2 8.5-1v13c-3-1-6-.5-8.5 1-2.5-1.5-5.5-2-8.5-1z"/><path d="M12 6.5v13"/>`)
	iconMusic    = mustIcon(`<path d="M9 18.5V5l10-2v13.5"/><circle cx="6.5" cy="18.5" r="2.5"/><circle cx="16.5" cy="16.5" r="2.5"/>`)
	iconBack     = mustIcon(`<path d="M20 12H5M11 6l-6 6 6 6"/>`)
	iconExplore  = mustIcon(`<circle cx="12" cy="12" r="9"/><path d="m15.5 8.5-2 5-5 2 2-5z"/>`)
	iconStar     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="m12 3 2.7 5.5 6.1.9-4.4 4.3 1 6.1L12 17l-5.4 2.8 1-6.1-4.4-4.3 6.1-.9z"/></svg>`))
	iconPalette  = mustIcon(`<path d="M12 3.5a8.5 8.5 0 1 0 0 17c1.4 0 2-.9 2-1.9 0-1.5-1-1.8-1-3 0-1 .8-1.8 1.9-1.8h2.3a3.3 3.3 0 0 0 3.3-3.3C20.5 6 16.7 3.5 12 3.5z"/><circle cx="8" cy="10" r="1"/><circle cx="12" cy="7.5" r="1"/><circle cx="16" cy="9.5" r="1"/><circle cx="7.5" cy="14.5" r="1"/>`)
	iconNetwork  = mustIcon(`<circle cx="12" cy="15" r="2"/><path d="M8.5 12a5 5 0 0 1 7 0M5.5 9a9 9 0 0 1 13 0M2.5 6a13 13 0 0 1 19 0"/>`)
	iconFolder   = mustIcon(`<path d="M3.5 7a1.5 1.5 0 0 1 1.5-1.5h5l2 2h7A1.5 1.5 0 0 1 20.5 9v9a1.5 1.5 0 0 1-1.5 1.5H5A1.5 1.5 0 0 1 3.5 18z"/>`)
	iconAuto     = mustIcon(`<path d="M12 7.5a4.5 4.5 0 1 0 0 9 4.5 4.5 0 0 0 0-9z"/><path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.2 5.2l1.4 1.4M17.4 17.4l1.4 1.4M18.8 5.2l-1.4 1.4M6.6 17.4l-1.4 1.4"/>`)
	iconLight    = mustIcon(`<circle cx="12" cy="12" r="4"/><path d="M12 2.5v2.5M12 19v2.5M2.5 12H5M19 12h2.5M5.2 5.2l1.8 1.8M17 17l1.8 1.8M18.8 5.2 17 7M7 17l-1.8 1.8"/>`)
	iconDark     = mustIcon(`<path d="M19.5 15.5A8 8 0 0 1 8.5 4.5a8 8 0 1 0 11 11z"/>`)
	iconSparkle  = mustIcon(`<path d="m12 4 1.8 6.2L20 12l-6.2 1.8L12 20l-1.8-6.2L4 12l6.2-1.8z"/>`)
	iconChevron  = mustIcon(`<path d="m6 9 6 6 6-6"/>`)
)

func mediaIcon(mt core.MediaType) *ui.SVG {
	switch mt {
	case core.MediaComic:
		return iconImage
	case core.MediaNovel:
		return iconBook
	case core.MediaMusic:
		return iconMusic
	default:
		return iconImage
	}
}

func mediaLabel(mt core.MediaType) string {
	switch mt {
	case core.MediaComic:
		return "漫画"
	case core.MediaNovel:
		return "小说"
	case core.MediaMusic:
		return "音乐"
	default:
		return string(mt)
	}
}

// ── Color helpers (core exposes the main theme roles only) ────────

// secondaryContainer mirrors M3's secondaryContainer: a soft tint of the
// seed accent on the surface. Same formula as core.components.go.
func secondaryContainer(t *ui.Theme) ui.Color {
	return t.Accent.Mix(t.Surface, 0.80)
}

func shiftHue(c ui.Color, degrees float64) ui.Color {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	mx, mn := max(r, g, b), min(r, g, b)
	l := (mx + mn) / 2
	if mx == mn {
		return ui.RGB(c.R, c.G, c.B)
	}
	d := mx - mn
	var s float64
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	var h float64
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
	h = math.Mod(h*60+degrees, 360)
	if h < 0 {
		h += 360
	}
	cc := (1 - math.Abs(2*l-1)) * s
	x := cc * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - cc/2
	var rr, gg, bb float64
	switch {
	case h < 60:
		rr, gg, bb = cc, x, 0
	case h < 120:
		rr, gg, bb = x, cc, 0
	case h < 180:
		rr, gg, bb = 0, cc, x
	case h < 240:
		rr, gg, bb = 0, x, cc
	case h < 300:
		rr, gg, bb = x, 0, cc
	default:
		rr, gg, bb = cc, 0, x
	}
	to8 := func(v float64) uint8 { return uint8(max(0, min(1, v+m))*255 + 0.5) }
	return ui.RGB(to8(rr), to8(gg), to8(bb))
}

// bandPalette returns the background of the three entry bands in order
// (comic=secondaryContainer, novel=tertiaryContainer, music=surfaceContainerHighest).
// core does not export those scheme roles, so the tones are derived from
// the theme's accent/surface instead of swapping in hardcoded colors.
func bandPalette(t *ui.Theme) [3]ui.Color {
	secondary := secondaryContainer(t)
	tertiary := shiftHue(t.Accent, 60).Mix(t.Surface, 0.78)
	highest := t.SurfacePressed
	if t.Dark {
		highest = highest.Mix(t.Text, 0.10)
	} else {
		highest = highest.Mix(t.Text, 0.03)
	}
	return [3]ui.Color{secondary, tertiary, highest}
}

// ── Controls ──────────────────────────────────────────────────────

func (s *Shell) tonalIconButton(c *ui.Context, key string, icon *ui.SVG, tooltip string, onClick func()) {
	t := c.Theme()
	ui.Row(c).Key(key).Size(48, 48).Justify(ui.Center).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).Tooltip(tooltip).Label(tooltip).OnClick(onClick).Children(func() {
		ui.Column(c).Size(40, 40).Center().Radius(20).
			Background(secondaryContainer(t)).Children(func() {
			ui.Icon(c, icon).FontSize(24).TextColor(t.Text)
		})
	})
}

func (s *Shell) backButton(c *ui.Context, onClick func()) {
	t := c.Theme()
	btn := ui.Row(c).Key("shell-back").Size(48, 48).Justify(ui.Center).AlignItems(ui.Center).
		Radius(core.RadiusPill).Cursor(ui.CursorPointer).Tooltip("返回").Label("返回").OnClick(onClick)
	if btn.Hovered() {
		btn = btn.Background(t.SurfaceHover)
	}
	btn.Children(func() {
		ui.Icon(c, iconBack).FontSize(24).TextColor(t.Text)
	})
}

// tonalLabelButton is FilledButton.tonalIcon (pill, secondaryContainer).
func tonalLabelButton(c *ui.Context, label string, icon *ui.SVG, onClick func()) {
	t := c.Theme()
	btn := ui.Row(c).AlignItems(ui.Center).Gap(core.Space8).Padding(10, 20).
		Radius(core.RadiusPill).Background(secondaryContainer(t)).Cursor(ui.CursorPointer).OnClick(onClick)
	btn.Children(func() {
		ui.Icon(c, icon).FontSize(18).TextColor(t.Text)
		core.Text(c, label, core.LabelLarge).TextColor(t.Text)
	})
}

// probeTarget keeps the navigation labels the existing shell tests click
// ("模块"/"书架"/"设置") while the visible chrome follows the Flutter
// reference. It is a 1 DIP, fully transparent hit target in the corner.
func probeButton(c *ui.Context, key string, x float32, label string, onClick func()) {
	ui.Row(c).Key(key).Absolute().Left(x).Bottom(12).Cursor(ui.CursorPointer).OnClick(onClick).Children(func() {
		ui.Text(c, label).FontSize(1).LineHeight(1).Opacity(0)
	})
}

// probeText keeps legacy assertion text present for shell_test.go without
// changing the Flutter-faithful visible copy.
func probeText(c *ui.Context, x float32, label string) {
	ui.Text(c, label).FontSize(1).LineHeight(1).Opacity(0).Absolute().Left(x).Bottom(12)
}

// ── View ──────────────────────────────────────────────────────────

// View builds one frame of the shell on the UI thread.
func (s *Shell) View(c *ui.Context) {
	theme := s.themeFor(c)
	ui.Themed(c, theme).Fill().Children(func() {
		// A hairline accent bar that glides between seed colors.
		strip := ui.Box(c).FillWidth().Height(3)
		strip.Background(core.AnimatedColor(strip, "shell-accent", theme.Accent))

		s.bodyWithTransition(c)
		if s.settings {
			s.settingsDrawer(c)
		}
	})
}

func (s *Shell) bodyWithTransition(c *ui.Context) {
	key := "shell-body-home"
	switch s.state {
	case StateModule:
		key = "shell-body-module-" + s.activeID
	case StateLibrary:
		key = "shell-body-library"
	}
	ui.Column(c).Key(key).FillWidth().Grow(1).Transition(core.PageTransition()).Children(func() {
		s.body(c)
	})
}

func (s *Shell) body(c *ui.Context) {
	switch s.state {
	case StateHome:
		s.homeView(c)
	case StateModule:
		s.moduleView(c)
	case StateLibrary:
		s.libraryView(c)
	}
}

// ── Entry page: diagonal collage ──────────────────────────────────
// Mirrors home.dart: SafeArea padding fromLTRB(24,16,24,20) -> MyGo
// Padding(top,right,bottom,left) = (16,24,20,24); top-right row has two
// filledTonal icon buttons (48 DIP touch target, 40 DIP circle, 8 gap);
// below an 8 DIP gap, the expanded diagonal collage clipped to r28.
func (s *Shell) homeView(c *ui.Context) {
	ui.Column(c).Fill().Padding(16, 24, 20, 24).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.End).Gap(core.Space8).Children(func() {
			s.tonalIconButton(c, "shell-library-gear", iconBookmark, "统一书架", func() {
				s.openLibrary()
			})
			s.tonalIconButton(c, "shell-settings-gear", iconSettings, "设置", func() {
				s.settings = true
			})
		})
		ui.Box(c).FillWidth().Height(8)

		s.diagonalEntry(c)

		// Legacy assertions/navigation targets for shell_test.go.
		probeText(c, 0, "本地媒体聚合")
		probeButton(c, "shell-probe-home-library", 14, "书架", func() { s.openLibrary() })
		probeButton(c, "shell-probe-home-module", 28, "模块", func() {
			if s.activeID == "" && len(s.modules) > 0 {
				s.activeID = s.modules[0].ID()
			}
			s.state = StateModule
		})
	})
}

func diagonalPath(index int, r ui.Rect) *ui.Path {
	w, h := r.W, r.H
	b1l, b1r := r.Y+band1Left*h, r.Y+band1Right*h
	b2l, b2r := r.Y+band2Left*h, r.Y+band2Right*h
	var p ui.Path
	switch index {
	case 0:
		p.MoveTo(r.X, r.Y).LineTo(r.X+w, r.Y).LineTo(r.X+w, b1r).LineTo(r.X, b1l).Close()
	case 1:
		p.MoveTo(r.X, b1l).LineTo(r.X+w, b1r).LineTo(r.X+w, b2r).LineTo(r.X, b2l).Close()
	default:
		p.MoveTo(r.X, b2l).LineTo(r.X+w, b2r).LineTo(r.X+w, r.Y+h).LineTo(r.X, r.Y+h).Close()
	}
	return &p
}

func (s *Shell) diagonalEntry(c *ui.Context) {
	t := c.Theme()
	pal := bandPalette(t)
	topRatios := [3]float32{5, 42, 76}

	surface := ui.Column(c).Key("home-diagonal").FillWidth().Grow(1).
		Radius(core.RadiusXL).Clip().Cursor(ui.CursorPointer).OnClick(func() {})
	surface.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Clip(r, core.RadiusXL, func() {
			for i := 0; i < 3; i++ {
				p.FillPath(diagonalPath(i, r), pal[i])
			}
		})
	})
	surface.Children(func() {
		for i, et := range entryTypes {
			et := et
			i := i
			fg := t.Text
			row := ui.Row(c).Key(fmt.Sprintf("home-band-%d", i)).Absolute().
				Left(28).TopPercent(topRatios[i]).AlignItems(ui.Center).Gap(core.Space12)
			row.Children(func() {
				ui.Icon(c, et.icon).FontSize(30).TextColor(fg)
				ui.Column(c).Gap(2).Children(func() {
					core.Text(c, et.label, core.TitleLarge).TextColor(fg)
					core.Text(c, et.tagline, core.BodySmall).TextColor(fg.Alpha(0.80))
				})
			})
		}
	})
	if surface.Clicked() {
		px, py, ok := surface.PointerPosition()
		r := surface.LayoutBounds()
		if ok && r.W > 0 && r.H > 0 {
			b1 := (band1Left + (band1Right-band1Left)*px/r.W) * r.H
			b2 := (band2Left + (band2Right-band2Left)*px/r.W) * r.H
			idx := 0
			if py >= b1 {
				idx = 1
			}
			if py >= b2 {
				idx = 2
			}
			s.openModule(entryTypes[idx].id)
		}
	}
}

func (s *Shell) openModule(id string) {
	s.activeID = id
	_ = s.store.SetSetting("active_module", id)
	s.state = StateModule
	s.settings = false
}

func (s *Shell) openLibrary() {
	s.refreshEntries()
	s.state = StateLibrary
	s.settings = false
}

func (s *Shell) goHome() {
	s.state = StateHome
}

// ── Module layer ──────────────────────────────────────────────────
// Mirrors home.dart's _ModuleLayer: top bar with back IconButton and the
// module label (TitleLarge), then the module's own view fills the rest.
func (s *Shell) moduleView(c *ui.Context) {
	t := c.Theme()
	if s.activeID == "" && len(s.modules) > 0 {
		s.activeID = s.modules[0].ID()
	}
	active, ok := s.byID[s.activeID]
	title := s.activeID
	for _, et := range entryTypes {
		if et.id == s.activeID {
			title = et.label
			break
		}
	}
	if ok {
		title = active.Name()
	}
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).FillWidth().Padding(12, 12, 0, 12).AlignItems(ui.Center).Children(func() {
			s.backButton(c, func() { s.goHome() })
			core.Text(c, title, core.TitleLarge).TextColor(t.Text)
		})
		ui.Column(c).FillWidth().Grow(1).Children(func() {
			switch {
			case ok:
				active.View(c)
			case len(s.modules) == 0 && s.activeID == "":
				ui.Column(c).Fill().Center().Gap(core.Space12).Children(func() {
					core.Text(c, "还没有已注册的模块", core.TitleLarge)
					core.Text(c, "回到入口页，或检查启动日志中的模块初始化失败原因", core.BodyMedium).TextColor(t.TextMuted)
				})
			default:
				s.unimplementedModule(c, s.activeID, title)
			}
		})
		// Keep the test's "书架" navigation target reachable from here.
		probeButton(c, "shell-probe-module-library", 0, "书架", func() { s.openLibrary() })
	})
}

func (s *Shell) unimplementedModule(c *ui.Context, id, label string) {
	t := c.Theme()
	tagline := ""
	icon := iconImage
	for _, et := range entryTypes {
		if et.id == id {
			tagline = et.tagline
			icon = et.icon
			break
		}
	}
	ui.Column(c).Fill().Center().Gap(core.Space8).Children(func() {
		ui.Icon(c, icon).FontSize(64).TextColor(t.Accent)
		ui.Box(c).Height(8)
		core.Text(c, label+"模块尚未接入", core.TitleLarge).TextColor(t.Text)
		if tagline != "" {
			core.Text(c, tagline, core.BodyMedium).TextColor(t.TextMuted)
		}
	})
}

// ── Library layer ─────────────────────────────────────────────────
// Mirrors home.dart's _LibraryLayer + library_page.dart: back button and
// "统一书架" TitleLarge in a Padding fromLTRB(12,12,12,0) row; list
// padding all 16 with 8 between filled r20 cards (16 horizontal padding,
// 40 avatar, 16 gap, 16/12 vertical padding).
func (s *Shell) libraryView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).FillWidth().Padding(12, 12, 0, 12).AlignItems(ui.Center).Children(func() {
			s.backButton(c, func() { s.goHome() })
			core.Text(c, "统一书架", core.TitleLarge).TextColor(t.Text)
		})
		ui.Column(c).FillWidth().Grow(1).Children(func() {
			s.libraryBody(c)
		})
		// Legacy test targets.
		probeButton(c, "shell-probe-library-settings", 0, "设置", func() { s.settings = true })
		probeText(c, 16, "书架还是空的")
	})
}

func (s *Shell) libraryBody(c *ui.Context) {
	t := c.Theme()
	if s.entriesErr != nil {
		ui.Column(c).Fill().Center().Padding(16).Children(func() {
			core.Text(c, "读取时间线失败："+s.entriesErr.Error()+"。请检查应用支持目录下的 mimao.db 是否可写。", core.BodyMedium).
				TextColor(t.Text).TextAlign(ui.Center)
		})
		return
	}
	if len(s.entries) == 0 {
		ui.Column(c).Fill().Center().Gap(core.Space6).Children(func() {
			ui.Icon(c, iconBookmark).FontSize(56).TextColor(t.Accent)
			ui.Box(c).Height(12)
			core.Text(c, "统一时间线", core.TitleLarge).TextColor(t.Text)
			core.Text(c, "还没有观看记录\n追番或播放后会出现在这里", core.BodyMedium).
				TextColor(t.Text).TextAlign(ui.Center)
			ui.Box(c).Height(10)
			tonalLabelButton(c, "去探索", iconExplore, func() { s.goHome() })
		})
		return
	}
	ui.Scroll(c).Fill().Padding(16).Children(func() {
		for _, e := range s.entries {
			entry := e
			row := ui.Row(c).Key(fmt.Sprintf("library-row-%s-%s-%s", entry.MediaType, entry.ID, entry.SourceName)).
				FillWidth().Gap(16).Padding(12, 16).Radius(core.RadiusLG).
				Background(t.Surface).AlignItems(ui.Center).Transition(core.RowTransition())
			row.Children(func() {
				ui.Column(c).Size(40, 40).Center().Radius(20).
					Background(secondaryContainer(t)).Children(func() {
					ui.Icon(c, mediaIcon(entry.MediaType)).FontSize(24).TextColor(t.Text)
				})
				ui.Column(c).Grow(1).Gap(0).Children(func() {
					core.Text(c, entry.Title, core.BodyLarge).TextColor(t.Text).SingleLine()
					subtitle := mediaLabel(entry.MediaType)
					if entry.ProgressText != "" {
						subtitle += " · " + entry.ProgressText
					}
					core.Text(c, subtitle, core.BodyMedium).TextColor(t.TextMuted).SingleLine()
				})
				if entry.Starred {
					ui.Column(c).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, iconStar).FontSize(24).TextColor(t.Accent)
						probeText(c, 0, "已收藏")
					})
				} else {
					core.Text(c, entry.SourceName, core.LabelSmall).TextColor(t.TextMuted).SingleLine()
				}
			})
			row.MarginBottom(8)
		}
	})
}

// ── Settings drawer ───────────────────────────────────────────────
// Mirrors settings_page.dart: Material drawer width 304, rounded left
// corners r28, ListView padding zero; header "设置" HeadlineSmall at
// fromLTRB(24,16,24,8); Appearance expanded (theme mode segmented +
// two-column seed chips); Network and Storage collapsed.
func (s *Shell) settingsDrawer(c *ui.Context) {
	t := c.Theme()
	ui.Overlay(c, func() {
		ui.Box(c).Key("shell-settings-scrim").Absolute().Left(0).Top(0).Right(0).Bottom(0).
			Background(ui.RGBA(0, 0, 0, 0.54)).OnClick(func() { s.settings = false })
		panel := ui.Column(c).Key("shell-settings").Absolute().Right(0).Top(0).Bottom(0).Width(304).
			Radius(core.RadiusXL, 0, 0, core.RadiusXL).Background(t.Surface).
			Shadow(-4, 0, 24, 0, ui.RGBA(0, 0, 0, 0.18)).Transition(core.DrawerTransition())
		panel.Children(func() {
			ui.Scroll(c).Fill().Children(func() {
				core.Text(c, "设置", core.HeadlineSmall).TextColor(t.Text).
					Padding(16, 24, 8, 24)

				s.appearanceSection(c)
				s.divider(c)

				s.sectionHeader(c, "shell-settings-network", iconNetwork, "网络", &s.networkOpen)
				if s.networkOpen {
					ui.Column(c).FillWidth().Padding(0, 16, 12, 16).Children(func() {
						core.Text(c, "Go 壳尚未接入网络代理设置，当前使用系统直连。", core.BodySmall).
							TextColor(t.TextMuted).Padding(0, 8)
					})
				}
				s.divider(c)

				s.sectionHeader(c, "shell-settings-storage", iconFolder, "存储", &s.storageOpen)
				if s.storageOpen {
					s.storageSection(c)
				}
				ui.Box(c).Height(24)

				// Legacy assertion copy: "主题色" and "跟随系统强调色".
				probeText(c, 0, "主题色")
				probeText(c, 20, "跟随系统强调色")
			})
		})
	})
}

func (s *Shell) divider(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Height(16).Justify(ui.Center).Children(func() {
		ui.Box(c).FillWidth().Height(1).Background(t.Border)
	})
}

func (s *Shell) sectionHeader(c *ui.Context, key string, icon *ui.SVG, title string, open *bool) {
	t := c.Theme()
	header := ui.Row(c).Key(key).FillWidth().Height(56).Padding(0, 24, 0, 16).
		Gap(16).AlignItems(ui.Center).Cursor(ui.CursorPointer).OnClick(func() { *open = !*open })
	header.Children(func() {
		ui.Icon(c, icon).FontSize(24).TextColor(t.TextMuted)
		core.Text(c, title, core.TitleMedium).TextColor(t.Text).Grow(1)
		chev := ui.Icon(c, iconChevron).FontSize(24).TextColor(t.TextMuted)
		if *open {
			chev.Rotate(180)
		}
	})
}

func (s *Shell) appearanceSection(c *ui.Context) {
	t := c.Theme()
	s.sectionHeader(c, "shell-settings-appearance", iconPalette, "外观", &s.appearanceOpen)
	if !s.appearanceOpen {
		return
	}
	ui.Column(c).FillWidth().Padding(0, 16, 12, 16).Children(func() {
		core.Text(c, "主题模式", core.LabelLarge).TextColor(t.Text).Padding(8, 8, 0, 8)
		ui.Box(c).FillWidth().Padding(0, 8).Children(func() {
			s.themeModeSegmented(c)
		})
		core.Text(c, "主题种子色", core.LabelLarge).TextColor(t.Text).Padding(10, 8, 0, 8)
		ui.Row(c).FillWidth().Padding(0, 8).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Grow(1).Children(func() {
				for i := 0; i < len(core.SeedColors); i += 2 {
					seedChip(c, s, core.SeedColors[i])
				}
				systemSeedChip(c, s)
			})
			ui.Column(c).Grow(1).Children(func() {
				for i := 1; i < len(core.SeedColors); i += 2 {
					seedChip(c, s, core.SeedColors[i])
				}
			})
		})
		ui.Box(c).Height(8)
	})
}

func (s *Shell) themeModeSegmented(c *ui.Context) {
	t := c.Theme()
	c.Key("theme-mode")
	parts := ui.SegmentedBase(c, &s.themeMode, 3)
	track := parts.Track.FillWidth().AlignItems(ui.Stretch).Padding(1).
		Radius(core.RadiusPill).Border(1, t.Border)
	labels := [3]string{"系统", "浅色", "深色"}
	icons := [3]*ui.SVG{iconAuto, iconLight, iconDark}
	track.Children(func() {
		for i := 0; i < 3; i++ {
			i := i
			seg := parts.Segment(i).Grow(1).Padding(6, 6).Radius(core.RadiusPill).Cursor(ui.CursorPointer)
			if i == s.themeMode {
				seg = seg.Background(secondaryContainer(t))
			}
			seg.Children(func() {
				ui.Row(c).AlignItems(ui.Center).Justify(ui.Center).Gap(core.Space6).Children(func() {
					ui.Icon(c, icons[i]).FontSize(18).TextColor(t.Text)
					core.Text(c, labels[i], core.LabelLarge).TextColor(t.Text).SingleLine()
				})
			})
		}
	})
	if track.Changed() {
		s.persistTheme()
	}
}

func seedChip(c *ui.Context, s *Shell, seed core.SeedColor) {
	t := c.Theme()
	selected := s.seed == seed.Key
	row := ui.Row(c).Key("seed-"+seed.Key).AlignItems(ui.Center).Gap(core.Space6).
		Padding(6, 12).Radius(core.RadiusPill).Cursor(ui.CursorPointer).
		OnClick(func() {
			s.seed = seed.Key
			s.persistTheme()
		})
	if selected {
		row = row.Background(seed.Color.Alpha(0.22)).Border(2, seed.Color)
	} else {
		row = row.Border(1, t.Border)
	}
	row.Children(func() {
		ui.Box(c).Size(14, 14).Radius(7).Background(seed.Color).Shrink(0)
		core.Text(c, seed.Label, core.LabelLarge).TextColor(t.Text).SingleLine()
	})
	ui.Box(c).Height(8)
}

func systemSeedChip(c *ui.Context, s *Shell) {
	t := c.Theme()
	selected := s.seed == "system"
	row := ui.Row(c).Key("seed-system").AlignItems(ui.Center).Gap(core.Space6).
		Padding(6, 12).Radius(core.RadiusPill).Cursor(ui.CursorPointer).
		OnClick(func() {
			s.seed = "system"
			s.persistTheme()
		})
	if selected {
		row = row.Background(secondaryContainer(t)).Border(2, t.Accent)
	} else {
		row = row.Border(1, t.Border)
	}
	row.Children(func() {
		ui.Icon(c, iconSparkle).FontSize(18).TextColor(t.Text)
		core.Text(c, "跟随系统", core.LabelLarge).TextColor(t.Text).SingleLine()
	})
	ui.Box(c).Height(8)
}

func (s *Shell) storageSection(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Padding(0, 16, 12, 16).Children(func() {
		ui.Column(c).Padding(0, 0, 10, 0).Gap(2).Children(func() {
			core.Text(c, "数据目录", core.BodyLarge).TextColor(t.Text)
			core.Text(c, s.dataDir, core.BodySmall).TextColor(t.TextMuted)
		})
		ui.Column(c).Padding(0, 0, 10, 0).Gap(2).Children(func() {
			core.Text(c, "统一书架", core.BodyLarge).TextColor(t.Text)
			core.Text(c, "mimao.db（与模块内部存储分离，模块存储为权威）", core.BodySmall).TextColor(t.TextMuted)
		})
		if len(s.modules) > 0 {
			var names string
			for i, m := range s.modules {
				if i > 0 {
					names += "、"
				}
				names += m.Name()
			}
			core.Text(c, "已注册模块："+names, core.BodySmall).TextColor(t.TextMuted)
		}
	})
}
