package musicui

import (
	"context"
	"encoding/base64"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/music/api"
	"github.com/rinnki-L/mimao/internal/music/models"
)

func (p *Page) accountView(c *ui.Context) {
	t := c.Theme()
	// Flutter account center: 12 all-round padding, r20 surfaceContainerLow
	// cards with titleMedium headings, 14/16 body padding.
	ui.Column(c).FillWidth().Padding(core.Space12).Gap(core.Space12).Children(func() {
		core.TitleLargeText(c, "账号与登录").TextColor(t.Text)
		ui.Column(c).Key("account-profile").FillWidth().Gap(core.Space8).
			Padding(14, 16).Radius(core.RadiusLG).Background(t.Surface).
			Transition(core.PanelTransition()).Children(func() {
			ui.Row(c).FillWidth().Gap(core.Space12).AlignItems(ui.Center).Children(func() {
				p.cover(c, 56, core.RadiusPill, p.identity.AvatarURL, core.IconAccount)
				ui.Column(c).Grow(1).Gap(core.Space4).Children(func() {
					core.BodyMediumText(c, p.identityStatus()).TextColor(t.Text)
					if p.identity.HasAccount() {
						core.BodySmallText(c, "已绑定账号 ID："+itoa(p.identity.UserID)).TextColor(t.TextMuted)
					} else {
						core.BodySmallText(c, "匿名设备可以搜索曲目与浏览榜单，但不能播放或管理云歌单。").
							TextColor(t.TextMuted)
					}
				})
			})
		})
		if !p.identity.HasAccount() {
			ui.Column(c).Key("account-anon-warning").FillWidth().Gap(core.Space4).
				Padding(14, 16).Radius(core.RadiusLG).Background(t.Surface).
				Transition(core.PanelTransition()).Children(func() {
				core.TitleSmallText(c, "请先登录酷狗账号后播放").TextColor(t.Text)
				core.BodySmallText(c, "匿名设备可以搜索曲目与浏览榜单，但不能播放或管理云歌单。").
					TextColor(t.TextMuted)
			})
		}
		ui.Row(c).Gap(core.Space8).Wrap().AlignItems(ui.Center).Children(func() {
			core.TonalButton(c, "生成登录二维码", func() { p.startQrLogin(p.services) })
			if p.qr == nil {
				if !p.identity.HasAccount() {
					core.BodySmallText(c, "扫码后状态每 2 秒自动刷新，无需手动检查。").TextColor(t.TextMuted)
				}
			}
			core.TextButton(c, "刷新身份", func() {
				p.reloadIdentity()
				p.loadPlaylists(p.services)
			})
			if p.identity.HasAccount() {
				core.OutlinedButton(c, "清除本地登录态", func() { p.clearAccount(p.services) })
			}
		})
		if p.qrErr != "" {
			ui.Row(c).Key("account-qr-err").FillWidth().Padding(10, 14).
				Radius(core.RadiusSM).Background(t.Surface).Transition(core.PanelTransition()).
				Children(func() {
					core.BodySmallText(c, p.qrErr+"。请检查网络后点「生成登录二维码」重试。").
						TextColor(t.Danger)
				})
		}
		if p.qr != nil {
			ui.Column(c).Key("account-qr-panel").FillWidth().Gap(core.Space8).
				Padding(14, 16).Radius(core.RadiusLG).Background(t.Surface).
				Transition(core.PanelTransition()).Children(func() {
				core.TitleSmallText(c, "扫码登录状态："+p.qrStatus).TextColor(t.Text)
				if p.qrImage != nil {
					// Flutter QrCodeImage: 220x220, fit contain.
					ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
						ui.Image(c, p.qrImage).Size(220, 220)
					})
				} else {
					core.BodySmallText(c, "二维码图片暂不可用；请点「生成登录二维码」重新获取。").
						TextColor(t.TextMuted)
				}
				polling := "授权结果会自动刷新。"
				if p.qrPolling {
					polling = "扫码后请稍候，状态每 2 秒自动刷新。"
				}
				core.BodySmallText(c, polling).TextColor(t.TextMuted)
			})
		}
	})
}

func (p *Page) startQrLogin(svc ui.Services) {
	a := p.access.api()
	if a == nil {
		p.qrErr = "音乐 API 尚未初始化"
		svc.Invalidate()
		return
	}
	p.stopQrPolling()
	p.qrErr = ""
	p.qrStatus = "正在获取二维码…"
	go func() {
		ctx := context.Background()
		id, err := a.EnsureDevice(ctx)
		var sess models.QrLoginSession
		if err == nil {
			sess, err = api.StartQrLogin(ctx, p.access.client(), id)
		}
		var img ui.ImageSource
		if err == nil {
			img = decodeDataURL(sess.ImageDataURL)
		}
		p.publish(svc, nil, func(cur *Page) {
			if err != nil {
				cur.qrErr = actionableError(err)
				cur.qrStatus = "获取二维码失败"
				return
			}
			cur.qr = &sess
			cur.qrImage = img
			cur.qrStatus = "等待扫码…"
			// Begin the periodic status poll on the UI thread so all Page
			// mutations stay serialized through drain.
			cur.startQrPolling(svc, sess.Key)
		})
	}()
}

// startQrPolling runs a fixed-interval status loop (goroutine + Invalidate)
// for the session with the given key. Only one loop runs at a time: it first
// stops any previous loop. The loop ends when status reaches authorized or
// expired, or when stopQrPolling closes qrStop (leaving the account page,
// generating a fresh QR, or clearing the login).
func (p *Page) startQrPolling(svc ui.Services, key string) {
	p.stopQrPolling()
	p.qrLoopGen++
	gen := p.qrLoopGen
	stop := make(chan struct{})
	p.qrStop = stop
	p.qrPolling = true
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
			a := p.access.api()
			if a == nil {
				return
			}
			ctx := context.Background()
			id, err := a.LoadIdentity()
			var status models.QrLoginStatus
			if err == nil {
				status, err = api.PollQrLogin(ctx, p.access.client(), id, key)
			}
			authorized := err == nil && status.State == models.QrStateAuthorized && status.Authorization != nil
			if authorized {
				auth := status.Authorization
				err = a.SaveIdentity(id.WithAccount(auth.UserID, auth.Token, "", auth.Nickname, auth.AvatarURL))
			}
			expired := err == nil && status.State == models.QrStateExpired
			p.publish(svc, func(cur *Page) bool {
				return cur.qr == nil || cur.qr.Key != key || cur.qrLoopGen != gen
			}, func(cur *Page) {
				if err != nil {
					// A transient poll error stops the loop and shows the
					// actionable message; the user can regenerate the QR.
					cur.qrPolling = false
					cur.qrErr = actionableError(err)
					return
				}
				switch status.State {
				case models.QrStateWaiting:
					cur.qrStatus = "等待扫码"
				case models.QrStateScanned:
					cur.qrStatus = "已扫码，等待手机端确认"
				case models.QrStateExpired:
					cur.qrStatus = "二维码已过期，请重新生成"
					cur.qrPolling = false
				case models.QrStateAuthorized:
					cur.qrStatus = "授权成功"
					cur.qrPolling = false
					cur.reloadIdentity()
					cur.loadPlaylists(svc)
				}
			})
			if authorized || expired || err != nil {
				return
			}
		}
	}()
}

// stopQrPolling cancels the status loop (if any) without clearing the current
// QR display. Safe to call repeatedly; must run on the UI thread.
func (p *Page) stopQrPolling() {
	if p.qrStop != nil {
		close(p.qrStop)
		p.qrStop = nil
	}
	p.qrPolling = false
}

func (p *Page) clearAccount(svc ui.Services) {
	a := p.access.api()
	if a == nil {
		return
	}
	p.stopQrPolling()
	p.qr = nil
	p.qrImage = nil
	p.qrStatus = ""
	id, err := a.LoadIdentity()
	if err != nil {
		p.note("读取身份失败：" + err.Error())
		return
	}
	if err := a.SaveIdentity(id.WithoutAccount()); err != nil {
		p.note("清除本地登录态失败：" + err.Error())
		return
	}
	p.reloadIdentity()
	p.playlists = nil
	p.selectedPlaylist = nil
	p.cloudTracks = nil
	p.note("已清除本地登录态；云端歌单需重新登录后同步。")
	svc.Invalidate()
}

func decodeDataURL(raw string) ui.ImageSource {
	_, encoded, ok := strings.Cut(raw, ",")
	if !ok || encoded == "" {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil
	}
	src, err := ui.DecodeImage(data)
	if err != nil {
		return nil
	}
	return src
}

func (p *Page) settingsView(c *ui.Context) {
	t := c.Theme()
	canPlay := false
	if st := p.access.player(); st != nil {
		canPlay = st.State().CanPlay
	}
	// Flutter MusicModuleSettings: 16/12/16/24 padding, max width 720
	// centered, _SettingsCard r20 with 14/14/14/12 padding and 12 bottom gap.
	ui.Column(c).FillWidth().Padding(core.Space12, core.Space16, core.Space24, core.Space16).AlignItems(ui.Center).Children(func() {
		ui.Column(c).MaxWidth(720).FillWidth().Gap(core.Space12).Children(func() {
			core.TitleLargeText(c, "设置").TextColor(t.Text)
			settingsCard(c, "settings-playback", "播放与上报", "上报、歌词开关与显示方式", core.IconMusic, func() {
				if ui.Switch(c, &p.listenReport).
					Label("听歌上报（开启时上报听歌记录；播放出声后生效）").Changed() {
					if st := p.access.coreStore(); st != nil {
						v := "0"
						if p.listenReport {
							v = "1"
						}
						_ = st.SetSetting("music_listen_report", v)
					}
				}
				engineText := "播放引擎未接入：当前不会出声。"
				if canPlay {
					engineText = "播放引擎：MyGo audio（mp3/flac/aac/vorbis/mp4），首次播放时加载解码器。"
				}
				core.BodySmallText(c, engineText).TextColor(t.TextMuted)
			})
			settingsCard(c, "settings-account", "账号与同步", "扫码登录后同步数据", core.IconAccount, func() {
				core.BodySmallText(c, p.identityStatus()).TextColor(t.TextMuted)
				core.TextButton(c, "前往扫码登录", func() { p.selectSection(secAccount) })
			})
			settingsCard(c, "settings-unimplemented", "尚未实现的能力", "", core.IconSettings, func() {
				core.BodySmallText(c,
					"扫码登录真窗验收、全局热键、后台播放与 SMTC、音效商城/耳机匹配/听歌识曲（已下线）。").
					TextColor(t.TextMuted)
			})
		})
	})
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
