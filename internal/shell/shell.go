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
	store       *core.Store
	HTTP        *http.Client
	dataDir     string
	modules     []core.Module
	byID        map[string]core.Module
	state       ViewState
	activeID    string
	settings    bool
	themeMode   int // 0 system, 1 light, 2 dark
	seed        string
	entries     []core.MediaRef
	entriesErr  error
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
	var t *ui.Theme
	switch s.themeMode {
	case 1:
		t = ui.LightTheme()
	case 2:
		t = ui.DarkTheme()
	default:
		t = c.Theme()
	}
	if s.seed != "" && s.seed != "system" {
		t = t.WithAccent(core.AccentFor(s.seed))
	}
	return t
}

// View builds one frame of the shell on the UI thread.
func (s *Shell) View(c *ui.Context) {
	ui.Themed(c, s.themeFor(c)).Fill().Children(func() {
		ui.Row(c).FillWidth().Padding(14, 20).Gap(16).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "mimao").FontSize(22).Bold()
			if ui.Button(c, "入口").Clicked() {
				s.state = StateHome
			}
			if ui.Button(c, "书架").Clicked() {
				s.refreshEntries()
				s.state = StateLibrary
			}
			if ui.Button(c, "模块").Clicked() {
				if s.activeID == "" && len(s.modules) > 0 {
					s.activeID = s.modules[0].ID()
				}
				s.state = StateModule
			}
			ui.Spacer(c).FillEqually()
			if ui.Button(c, "设置").Clicked() {
				s.settings = !s.settings
			}
		})
		ui.Row(c).Fill().Children(func() {
			s.body(c)
			if s.settings {
				s.settingsPanel(c)
			}
		})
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
			row := ui.Row(c).FillWidth().Gap(14).MarginBottom(14)
			row.Children(func() {
				for j := i; j < i+3 && j <= len(tiles); j++ {
					idx := j
					ui.Column(c).FillEqually().Gap(8).Padding(18).Radius(core.RadiusLG).
						Background(c.Theme().Surface).Children(func() {
						if idx == len(tiles) {
							ui.Text(c, "统一书架").FontSize(18).Bold()
							ui.Text(c, "跨模块进度与收藏").TextColor(c.Theme().TextMuted)
							if ui.Button(c, "打开书架").Clicked() {
								s.refreshEntries()
								s.state = StateLibrary
							}
							return
						}
						m := tiles[idx]
						ui.Text(c, m.Name()).FontSize(18).Bold()
						if ui.PrimaryButton(c, "进入").Clicked() {
							s.activeID = m.ID()
							_ = s.store.SetSetting("active_module", m.ID())
							s.state = StateModule
						}
					})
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
			for _, m := range s.modules {
				mod := m
				if ui.Button(c, mod.Name()).FillWidth().Clicked() {
					s.activeID = mod.ID()
					_ = s.store.SetSetting("active_module", mod.ID())
				}
			}
			ui.Spacer(c).FillEqually()
			if ui.Button(c, "设置").FillWidth().Clicked() {
				s.settings = !s.settings
			}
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
			if ui.Button(c, "刷新").Clicked() {
				s.refreshEntries()
			}
		})
		if s.entriesErr != nil {
			ui.Text(c, "读取书架失败："+s.entriesErr.Error()+"。请检查应用支持目录下的 mimao.db 是否可写。")
			return
		}
		if len(s.entries) == 0 {
			ui.Column(c).Gap(10).Padding(20).Radius(core.RadiusLG).Background(c.Theme().Surface).Children(func() {
				ui.Text(c, "书架还是空的").FontSize(17).Bold()
				ui.Text(c, "还没有收藏或阅读记录；进入任意模块收藏作品或打开一次，进度会自动汇总到这里。").
					TextColor(c.Theme().TextMuted)
				if ui.Button(c, "返回入口页").Clicked() {
					s.state = StateHome
				}
			})
			return
		}
		for _, e := range s.entries {
			entry := e
			ui.Row(c).FillWidth().Gap(12).Padding(12, 14).Radius(core.RadiusMD).
				Background(c.Theme().Surface).AlignItems(ui.Center).Children(func() {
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
			ui.Spacer(c).Height(8)
		}
	})
}

func (s *Shell) settingsPanel(c *ui.Context) {
	ui.Column(c).Width(320).FillHeight().Padding(18, 20).Gap(14).
		Background(c.Theme().Surface).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, "设置").FontSize(18).Bold()
			ui.Spacer(c).FillEqually()
			if ui.Button(c, "关闭").Clicked() {
				s.settings = false
			}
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
			if ui.Button(c, label).FillWidth().Clicked() {
				s.seed = key
				s.persistTheme()
			}
		}
		if ui.Button(c, "跟随系统强调色").FillWidth().Clicked() {
			s.seed = "system"
			s.persistTheme()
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
