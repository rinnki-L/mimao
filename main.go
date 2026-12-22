package main

import (
	"log"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/shell"
)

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
	// Module registration is wired here as each MyGo module reaches parity.

	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "mimao",
			Width:     1120,
			Height:    760,
			MinWidth:  720,
			MinHeight: 520,
			StateKey:  "main",
			Content:   ui.View(sh.View),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
