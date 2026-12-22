// Package music is the Go/MyGo implementation of the mimao music module
// (Kugou concept version). It owns its own SQLite tables and projects
// favorites/history into core.media_entries at persistence points.
package music

import (
	"context"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/music/api"
	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
	"github.com/rinnki-L/mimao/internal/music/player"
)

// Module implements core.Module. It never retains *ui.Context in a field.
type Module struct {
	coreStore *core.Store
	Store     *Store
	Client    *client.Client
	API       *api.KugouAPI
	Player    *player.Store
	status    string
}

var _ core.Module = (*Module)(nil)

func (m *Module) ID() string   { return "music" }
func (m *Module) Name() string { return "音乐" }

// Init wires the internal store, Kugou transport, identity bootstrap and the
// playback state machine. The audio engine factory is left unset in this batch
// (UI and native audio registration arrive together in batch 2).
func (m *Module) Init(deps core.Deps) error {
	if deps.Store == nil {
		return client.NewAPIError(client.KindInput, "音乐模块缺少共享数据库")
	}
	store, err := NewStore(deps.Store)
	if err != nil {
		return err
	}
	httpClient := deps.HTTP
	if httpClient == nil {
		httpClient = core.NewHTTPClient()
	}
	c := &client.Client{HTTP: httpClient}
	dataDir := deps.DataDir
	if dataDir == "" {
		dir, err := core.AppDataDir()
		if err != nil {
			return err
		}
		dataDir = dir
	}
	bootstrap := &api.DeviceBootstrap{
		Client: c,
		Store:  client.IdentityStore{Directory: filepath.Join(dataDir, "music_device")},
	}
	apiFacade := api.NewKugouAPI(bootstrap.Session())
	playerStore := player.NewStore(player.Options{
		Resolver: apiFacade,
		ProgressSink: func(song models.Song, position, duration time.Duration) {
			_ = store.RecordPlay(context.Background(), song,
				int(position.Milliseconds()), int(duration.Milliseconds()))
		},
	})
	m.coreStore = deps.Store
	m.Store = store
	m.Client = c
	m.API = apiFacade
	m.Player = playerStore
	identity, err := apiFacade.LoadIdentity()
	if err != nil || identity.GUID == "" {
		m.status = "尚未注册设备；首次搜索或播放时自动引导"
	} else if identity.HasAccount() {
		m.status = "已登录：" + identity.AccountLabel()
	} else {
		m.status = "匿名设备就绪；播放前请先登录酷狗账号"
	}
	return nil
}

// View renders a placeholder status in this batch; batch 2 replaces it with
// the full MyGo native UI.
func (m *Module) View(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Center().Gap(12).Padding(24).Children(func() {
		ui.Text(c, "音乐").FontSize(26).Bold()
		status := "音乐模块尚未初始化"
		if m.status != "" {
			status = m.status
		}
		ui.Text(c, status).TextColor(t.TextMuted)
		ui.Text(c, "搜索、发现、榜单、播放链与书架投影已就绪；界面将在批次 2 接入").TextColor(t.TextMuted)
	})
}
