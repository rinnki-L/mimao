// Package shell owns navigation, theme, settings and module registration.
// It must not import any module package; main.go wires modules into Shell.
package shell

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"time"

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
		seed:      "violet",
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

// navButton renders a button with motion-driven hover/press feedback.
func navButton(c *ui.Context, label string, primary bool, onClick func()) {
	var e ui.Element
	if primary {
		e = ui.PrimaryButton(c, label)
	} else {
		e = ui.Button(c, label)
	}
	e = core.ApplyInteraction(e, e.Hovered(), e.Pressed())
	if e.Clicked() {
		onClick()
	}
}

// View builds one frame of the shell on the UI thread.
func (s *Shell) View(c *ui.Context) {
	theme := s.themeFor(c)
	ui.Themed(c, theme).Fill().Children(func() {
		// A hairline accent bar that glides between seed colors.
		strip := ui.Box(c).FillWidth().Height(3)
		strip.Background(core.AnimatedColor(strip, "shell-accent", theme.Accent))

		ui.Row(c).FillWidth().Padding(14, 20).Gap(16).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "mimao").FontSize(22).Bold()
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

		ui.Row(c).Fill().Children(func() {
			s.bodyWithTransition(c)
			if s.settings {
				s.settingsPanel(c)
			}
		})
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
	ui.Column(c).Key(key).Fill().Transition(core.PageTransition()).Children(func() {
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
	ui.Scroll(c).Fill().Padding(24).Children(func() {
		ui.Text(c, "本地媒体聚合").FontSize(20).Bold()
		ui.Text(c, "漫画 · 音乐 · 小说，全部本地运行").TextColor(c.Theme().TextMuted)
		ui.Spacer(c).Height(12)
		tiles := make([]core.Module, 0, len(s.modules)+1)
		tiles = append(tiles, s.modules...)
		// A final tile opens the unified timeline.
		for i := 0; i < len(tiles)+1; i += 3 {
			ui.Row(c).FillWidth().Gap(14).MarginBottom(14).Children(func() {
				for j := i; j < i+3 && j <= len(tiles); j++ {
					idx := j
					card := ui.Column(c).Key(fmt.Sprintf("home-tile-%d", idx)).
						FillEqually().Gap(8).Padding(18).Radius(core.RadiusLG).
						Background(c.Theme().Surface).
						Transition(core.RowTransition()).Children(func() {
						if idx == len(tiles) {
							ui.Text(c, "统一书架").FontSize(18).Bold()
							ui.Text(c, "跨模块进度与收藏").TextColor(c.Theme().TextMuted)
							navButton(c, "打开书架", false, func() {
								s.refreshEntries()
								s.state = StateLibrary
							})
							return
						}
						m := tiles[idx]
						ui.Text(c, m.Name()).FontSize(18).Bold()
						navButton(c, "进入", true, func() {
							s.activeID = m.ID()
							_ = s.store.SetSetting("active_module", m.ID())
							s.state = StateModule
						})
					})
					core.ApplyInteraction(card, card.Hovered(), card.Pressed())
				}
			})
		}
	})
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
	ui.Row(c).Fill().Children(func() {
		ui.Column(c).Width(190).FillHeight().Padding(12, 14).Gap(8).
			Background(c.Theme().Surface).Children(func() {
			for i, m := range s.modules {
				mod := m
				selected := mod.ID() == active.ID()
				btn := ui.Button(c, mod.Name()).Key(fmt.Sprintf("shell-mod-%d", i)).FillWidth()
				if selected {
					btn = btn.Background(core.AnimatedColor(btn, "shell-mod-bg-"+mod.ID(), c.Theme().Accent)).
						TextColor(c.Theme().AccentText)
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
		ui.Column(c).Fill().Children(func() {
			active.View(c)
		})
	})
}

func (s *Shell) libraryView(c *ui.Context) {
	ui.Scroll(c).Fill().Padding(24).Children(func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "统一书架").FontSize(20).Bold()
			ui.Spacer(c).FillEqually()
			navButton(c, "刷新", false, func() { s.refreshEntries() })
		})
		if s.entriesErr != nil {
			ui.Text(c, "读取书架失败："+s.entriesErr.Error()+"。请检查应用支持目录下的 mimao.db 是否可写。")
			return
		}
		if len(s.entries) == 0 {
			empty := ui.Column(c).Key("library-empty").Gap(10).Padding(20).Radius(core.RadiusLG).
				Background(c.Theme().Surface).Transition(core.PanelTransition()).Children(func() {
				ui.Text(c, "书架还是空的").FontSize(17).Bold()
				ui.Text(c, "还没有收藏或阅读记录；进入任意模块收藏作品或打开一次，进度会自动汇总到这里。").
					TextColor(c.Theme().TextMuted)
				navButton(c, "返回入口页", false, func() { s.state = StateHome })
			})
			_ = empty
			return
		}
		for _, e := range s.entries {
			entry := e
			row := ui.Row(c).Key(fmt.Sprintf("library-row-%s-%s-%s", entry.MediaType, entry.ID, entry.SourceName)).
				FillWidth().Gap(12).Padding(12, 14).Radius(core.RadiusMD).
				Background(c.Theme().Surface).AlignItems(ui.Center).
				Transition(core.RowTransition()).Children(func() {
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, entry.Title).Bold()
					ui.Text(c, fmt.Sprintf("%s · %s", entry.MediaType, entry.SourceName)).
						TextColor(c.Theme().TextMuted)
				})
				ui.Spacer(c).FillEqually()
				if entry.ProgressText != "" {
					ui.Badge(c, entry.ProgressText)
				}
				if entry.Starred {
					ui.Badge(c, "已收藏")
				}
				if !entry.LastOpenedAt.IsZero() {
					ui.Text(c, entry.LastOpenedAt.Local().Format(time.RFC3339)).TextColor(c.Theme().TextMuted)
				}
			})
			core.ApplyInteraction(row, row.Hovered(), row.Pressed())
			ui.Spacer(c).Height(8)
		}
	})
}

func (s *Shell) settingsPanel(c *ui.Context) {
	ui.Column(c).Key("shell-settings").Width(320).FillHeight().Padding(18, 20).Gap(14).
		Background(c.Theme().Surface).Transition(core.DrawerTransition()).Children(func() {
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
		for _, seed := range core.SeedColors {
			key := seed.Key
			label := seed.Label
			selected := s.seed == key
			btn := ui.Button(c, label).Key("seed-" + key).FillWidth()
			if selected {
				btn = btn.Background(core.AnimatedColor(btn, "seed-bg-"+key, seed.Color)).
					TextColor(c.Theme().AccentText)
			}
			btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
			if btn.Clicked() {
				s.seed = key
				s.persistTheme()
			}
		}
		{
			selected := s.seed == "system"
			btn := ui.Button(c, "跟随系统强调色").Key("seed-system").FillWidth()
			if selected {
				btn = btn.Background(core.AnimatedColor(btn, "seed-bg-system", c.Theme().Accent)).
					TextColor(c.Theme().AccentText)
			}
			btn = core.ApplyInteraction(btn, btn.Hovered(), btn.Pressed())
			if btn.Clicked() {
				s.seed = "system"
				s.persistTheme()
			}
		}
		ui.Text(c, "已注册模块").Bold()
		if len(s.modules) == 0 {
			ui.Text(c, "无").TextColor(c.Theme().TextMuted)
		}
		for _, m := range s.modules {
			ui.Text(c, "• "+m.Name())
		}
		ui.Text(c, "存储").Bold()
		ui.Text(c, "统一书架：mimao.db（模块内部库为权威）").TextColor(c.Theme().TextMuted)
		ui.Text(c, s.dataDir).TextColor(c.Theme().TextMuted)
	})
}
