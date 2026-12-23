// Package shell owns navigation, theme, settings and module registration.
// It must not import any module package; main.go wires modules into Shell.
package shell

import (
	"context"
	"fmt"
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
}

// New creates the shell and loads persisted preferences.
func New(store *core.Store, httpClient *http.Client, dataDir string) *Shell {
	s := &Shell{
		store:     store,
		HTTP:      httpClient,
		dataDir:   dataDir,
		byID:      make(map[string]core.Module),
		state:     StateHome,
		themeMode: 0,
		seed:      "system",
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
	// Material You dynamic color: a manual palette pick seeds the tonal
	// palette; otherwise use the desktop accent, falling back to the
	// Material baseline purple when the system exposes none.
	seed := c.Preferences().Accent
	if s.seed != "" && s.seed != "system" {
		seed = core.AccentFor(s.seed)
	}
	return core.MD3ThemeFromSeed(seed, dark)
}

// navButton renders a button with the shared motion feedback.
func navButton(c *ui.Context, label string, primary bool, onClick func()) {
	var e ui.Element
	if primary {
		e = core.MD3FilledButton(c, label)
	} else {
		e = ui.Button(c, label)
	}
	e = core.ApplyInteraction(e, e.Hovered(), e.Pressed())
	if e.Clicked() {
		onClick()
	}
}

func moduleBlurb(id string) string {
	switch id {
	case "comic":
		return "Venera JS 源 · 章节阅读 · 本地缓存"
	case "music":
		return "酷狗概念版 · 多档音质 · 原生播放"
	case "novel":
		return "Legado 书源 · 本地书 · 听书"
	default:
		return "打开模块"
	}
}

// View builds one frame of the shell on the UI thread.
func (s *Shell) View(c *ui.Context) {
	theme := s.themeFor(c)
	ui.Themed(c, theme).Fill().Children(func() {
		ui.Column(c).Fill().Padding(12, 16).Gap(core.MD3Gap).Children(func() {
			s.topBar(c, theme)
			ui.Row(c).Fill().Gap(core.MD3Gap).Children(func() {
				s.bodyWithTransition(c)
				if s.settings {
					s.settingsPanel(c)
				}
			})
		})
	})
}

func (s *Shell) topBar(c *ui.Context, theme *ui.Theme) {
	bar := ui.Row(c).Key("shell-topbar").FillWidth().Padding(10, 14).Gap(10).
		Radius(core.RadiusLG).Background(theme.Surface).BorderWidth(1).BorderColor(theme.Border).
		AlignItems(ui.Center)
	bar.Children(func() {
		ui.Text(c, "mimao").FontSize(22).Bold()
		ui.Spacer(c).Width(8)
		navButton(c, "入口", false, func() { s.state = StateHome })
		navButton(c, "书架", false, func() {
			s.refreshEntries()
			s.state = StateLibrary
		})
		navButton(c, "模块", false, func() {
			if s.activeID == "" && len(s.modules) > 0 {
				s.activeID = s.modules[0].ID()
			}
			s.state = StateModule
		})
		ui.Spacer(c).FillEqually()
		navButton(c, "设置", false, func() { s.settings = !s.settings })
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
	ui.Column(c).Key(key).Grow(1).FillHeight().Transition(core.PageTransition()).Children(func() {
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

func (s *Shell) homeView(c *ui.Context) {
	t := c.Theme()
	w, _ := c.Size()
	stack := w < 720
	band := func(children func()) {
		if stack {
			ui.Column(c).FillWidth().Gap(core.MD3Gap).Children(children)
			return
		}
		ui.Row(c).FillWidth().Gap(core.MD3Gap).AlignItems(ui.Stretch).Children(children)
	}
	ui.Scroll(c).Fill().Padding(2).Children(func() {
		ui.Column(c).FillWidth().Gap(core.MD3Gap).Children(func() {
			// Row 1: a 2x2 hero beside a stack of two 1x1 tiles.
			band(func() {
				hero := core.MD3TonalCard(c, "home-hero", w, 0, t.Accent)
				if !stack {
					hero = hero.Grow(2)
				}
				hero = hero.MinHeight(230)
				hero.Children(func() {
					ui.Row(c).Children(func() { core.MD3Chip(c, "MATERIAL YOU · 本地优先") })
					ui.Text(c, "本地媒体聚合").FontSize(30).Bold()
					ui.Text(c, "漫画 · 音乐 · 小说，全部本地运行；进度与收藏汇入同一张书架。").
						TextColor(t.TextMuted)
					ui.Spacer(c).FillEqually()
					ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
						core.MD3FilledButton(c, "进入模块", func() {
							if s.activeID == "" && len(s.modules) > 0 {
								s.activeID = s.modules[0].ID()
							}
							s.state = StateModule
						})
						ui.Text(c, fmt.Sprintf("已注册 %d 个模块 · 书架 %d 条记录", len(s.modules), len(s.entries))).
							FontSize(12).TextColor(t.TextMuted)
					})
				})

				ui.Column(c).Grow(1).Gap(core.MD3Gap).Children(func() {
					lib := core.MD3Card(c, "home-library", w, 0).Grow(1).MinHeight(116)
					lib.Children(func() {
						ui.Text(c, "统一书架").FontSize(20).Bold()
						ui.Text(c, fmt.Sprintf("跨模块进度 · 共 %d 条", len(s.entries))).
							FontSize(12).TextColor(t.TextMuted)
						ui.Spacer(c).FillEqually()
						core.MD3TonalButton(c, "打开书架", func() {
							s.refreshEntries()
							s.state = StateLibrary
						})
					})

					set := core.MD3Card(c, "home-settings", w, 0).Grow(1).MinHeight(116)
					set.Children(func() {
						ui.Text(c, "外观与设置").FontSize(20).Bold()
						ui.Text(c, "主题模式 · 强调色 · 存储位置").
							FontSize(12).TextColor(t.TextMuted)
						ui.Spacer(c).FillEqually()
						core.MD3TonalButton(c, "打开设置", func() { s.settings = !s.settings })
					})
				})
			})

			// Row 2: one bento tile per module.
			band(func() {
				for i, m := range s.modules {
					mod := m
					idx := i
					card := core.MD3Card(c, fmt.Sprintf("home-tile-%d", idx), w, 0)
					if !stack {
						card = card.Grow(1)
					}
					card = card.MinHeight(158)
					card.Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
							ui.Text(c, mod.Name()).FontSize(20).Bold()
							ui.Spacer(c).FillEqually()
							core.MD3ColorChip(c, moduleBadge(mod.ID()), core.MD3ModuleColor(idx+2, t.Accent))
						})
						ui.Text(c, moduleBlurb(mod.ID())).FontSize(12).TextColor(t.TextMuted)
						ui.Spacer(c).FillEqually()
						core.MD3FilledButton(c, "进入", func() {
							s.activeID = mod.ID()
							_ = s.store.SetSetting("active_module", mod.ID())
							s.state = StateModule
						})
					})
				}
			})
		})
	})
}

// moduleBadge gives each module a one-word tag shown on its home tile.
func moduleBadge(id string) string {
	switch id {
	case "comic":
		return "漫画"
	case "music":
		return "音乐"
	case "novel":
		return "小说"
	default:
		return "模块"
	}
}

func (s *Shell) moduleView(c *ui.Context) {
	if len(s.modules) == 0 {
		ui.Column(c).Fill().Center().Gap(12).Children(func() {
			ui.Text(c, "还没有已注册的模块").FontSize(18).Bold()
			ui.Text(c, "回到入口页，或检查启动日志中的模块初始化失败原因").TextColor(c.Theme().TextMuted)
		})
		return
	}
	active, ok := s.byID[s.activeID]
	if !ok {
		active = s.modules[0]
		s.activeID = active.ID()
	}
	ui.Row(c).Fill().Gap(core.MD3Gap).Children(func() {
		t := c.Theme()
		ui.Column(c).Width(200).FillHeight().Padding(10, 12).Gap(8).
			Background(t.Surface).BorderWidth(1).BorderColor(t.Border).Radius(core.RadiusLG).Children(func() {
			ui.Text(c, "模块").FontSize(12).TextColor(t.TextMuted).PaddingX(8)
			for i, m := range s.modules {
				mod := m
				selected := mod.ID() == active.ID()
				btn := ui.Button(c, mod.Name()).Key(fmt.Sprintf("shell-mod-%d", i)).FillWidth()
				if selected {
					btn = btn.Background(core.AnimatedColor(btn, "shell-mod-bg-"+mod.ID(), t.Accent)).
						TextColor(t.AccentText)
				}
				btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
				if btn.Clicked() {
					s.activeID = mod.ID()
					_ = s.store.SetSetting("active_module", mod.ID())
				}
			}
			ui.Spacer(c).FillEqually()
			navButton(c, "设置", false, func() { s.settings = !s.settings })
		})
		ui.Column(c).Key("shell-module-main").Grow(1).Fill().Transition(core.PageTransition()).Children(func() {
			active.View(c)
		})
	})
}

func (s *Shell) libraryView(c *ui.Context) {
	t := c.Theme()
	w, _ := c.Size()
	ui.Scroll(c).Fill().Padding(2).Children(func() {
		grid := core.MD3Grid(c, w)
		grid.Children(func() {
			head := core.MD3Card(c, "library-head", w, 12)
			head.Children(func() {
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Text(c, "统一书架").FontSize(24).Bold()
						ui.Text(c, fmt.Sprintf("共 %d 条跨模块记录", len(s.entries))).FontSize(12).TextColor(t.TextMuted)
					})
					navButton(c, "刷新", false, func() { s.refreshEntries() })
				})
			})
			if s.entriesErr != nil {
				card := core.MD3Card(c, "library-error", w, 12)
				card.Children(func() {
					ui.Text(c, "读取书架失败："+s.entriesErr.Error()+"。请检查应用支持目录下的 mimao.db 是否可写。").
						TextColor(t.Danger)
				})
				return
			}
			if len(s.entries) == 0 {
				empty := core.MD3Card(c, "library-empty", w, 6)
				empty.Children(func() {
					ui.Text(c, "书架还是空的").FontSize(18).Bold()
					ui.Text(c, "还没有收藏或阅读记录；进入任意模块收藏作品或打开一次，进度会自动汇总到这里。").
						TextColor(t.TextMuted)
					navButton(c, "返回入口页", false, func() { s.state = StateHome })
				})
				return
			}
			for i, e := range s.entries {
				entry := e
				card := core.MD3TonalCard(c, fmt.Sprintf("library-row-%s-%s-%s", entry.MediaType, entry.ID, entry.SourceName),
					w, 4, core.MD3ModuleColor(i+1, t.Accent)).MinHeight(126)
				card.Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, entry.Title).FontSize(17).Bold().Grow(1)
						if entry.Starred {
							core.MD3Chip(c, "已收藏")
						}
					})
					ui.Text(c, fmt.Sprintf("%s · %s", entry.MediaType, entry.SourceName)).
						FontSize(12).TextColor(t.TextMuted)
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						if entry.ProgressText != "" {
							core.MD3Chip(c, entry.ProgressText)
						}
						ui.Spacer(c).FillEqually()
						if !entry.LastOpenedAt.IsZero() {
							ui.Text(c, entry.LastOpenedAt.Local().Format("2006-01-02 15:04")).
								FontSize(11).TextColor(t.TextMuted)
						}
					})
				})
			}
		})
	})
}

func (s *Shell) settingsPanel(c *ui.Context) {
	t := c.Theme()
	panel := ui.Column(c).Key("shell-settings").Width(340).FillHeight().Padding(16, 18).Gap(12).
		Background(t.Surface).BorderWidth(1).BorderColor(t.Border).Radius(core.RadiusLG).
		Transition(core.DrawerTransition())
	panel.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, "设置").FontSize(18).Bold()
			ui.Spacer(c).FillEqually()
			navButton(c, "关闭", false, func() { s.settings = false })
		})
		ui.Text(c, "外观").Bold()
		c.Key("theme-mode")
		if ui.Segmented(c, &s.themeMode, "跟随系统", "浅色", "深色").Changed() {
			s.persistTheme()
		}
		ui.Text(c, "主题色").Bold()
		grid := ui.Grid(c).Columns(2).Gap(8)
		grid.Children(func() {
			for _, seed := range core.SeedColors {
				key := seed.Key
				label := seed.Label
				selected := s.seed == key
				btn := ui.Button(c, label).Key("seed-" + key).FillWidth()
				if selected {
					btn = btn.Background(core.AnimatedColor(btn, "seed-bg-"+key, seed.Color)).
						TextColor(t.AccentText)
				}
				btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
				if btn.Clicked() {
					s.seed = key
					s.persistTheme()
				}
			}
			{
				selected := s.seed == "system"
				btn := ui.Button(c, "跟随系统强调色").Key("seed-system").FillWidth().ColumnSpan(2)
				if selected {
					btn = btn.Background(core.AnimatedColor(btn, "seed-bg-system", t.Accent)).
						TextColor(t.AccentText)
				}
				btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
				if btn.Clicked() {
					s.seed = "system"
					s.persistTheme()
				}
			}
		})
		ui.Text(c, "已注册模块").Bold()
		if len(s.modules) == 0 {
			ui.Text(c, "无").TextColor(t.TextMuted)
		}
		for _, m := range s.modules {
			ui.Text(c, "• "+m.Name())
		}
		ui.Text(c, "存储").Bold()
		ui.Text(c, "统一书架：mimao.db（模块内部库为权威）").TextColor(t.TextMuted)
		ui.Text(c, s.dataDir).TextColor(t.TextMuted)
	})
}
