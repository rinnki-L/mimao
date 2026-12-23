package main

import (
	_ "embed"
	"log"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/comic"
	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/music"
	"github.com/rinnki-L/mimao/internal/novel"
	"github.com/rinnki-L/mimao/internal/shell"
)

//go:embed resources/icon.png
var trayIcon []byte

func main() {
	dataDir, err := core.AppDataDir()
	if err != nil {
		log.Fatalf("mimao: app data dir: %v", err)
	}
	store, err := core.OpenStore(filepath.Join(dataDir, "mimao.db"))
	if err != nil {
		log.Fatalf("mimao: storage error: %v", err)
	}
	defer store.Close()

	sh := shell.New(store, core.NewHTTPClient(), dataDir)
	// Each module initializes in isolation: a broken module is skipped, the
	// shell still starts and the others stay usable.
	for _, m := range []core.Module{comic.NewModule(), &music.Module{}, &novel.Module{}} {
		if err := sh.Register(m); err != nil {
			log.Printf("mimao: module %s failed to initialize: %v", m.ID(), err)
		}
	}

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     "mimao",
			Width:     1120,
			Height:    760,
			MinWidth:  720,
			MinHeight: 520,
			StateKey:  "main",
			Content:   ui.View(sh.View),
		})
		menu := mygo.NewMenu([]*mygo.MenuItem{
			{Label: "显示主窗口", Click: func(*mygo.MenuItem, *mygo.Window) { win.Show(); win.Focus() }},
			mygo.Separator(),
			{Label: "退出 mimao", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
		})
		if _, err := mygo.NewTray(mygo.TrayOptions{
			Icon:    trayIcon,
			ToolTip: "mimao",
			Menu:    menu,
		}); err != nil {
			log.Printf("mimao: tray unavailable: %v", err)
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
