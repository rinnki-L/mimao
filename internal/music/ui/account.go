package musicui

import (
	"context"
	"encoding/base64"
	"strings"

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
				coverThumb(c, 56, core.RadiusPill, "♪", 24)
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
			core.OutlinedButton(c, "检查扫码状态", func() { p.pollQrLogin(p.services) })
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
					core.BodySmallText(c, "二维码图片暂不可用；请用手机酷狗扫码后点「检查扫码状态」。").
						TextColor(t.TextMuted)
				}
				core.BodySmallText(c, "真窗扫码交互尚未验收；授权结果通过酷狗二维码状态端点确认。").
					TextColor(t.TextMuted)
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
			cur.qrStatus = "等待扫码；扫码后点「检查扫码状态」"
		})
	}()
}

func (p *Page) pollQrLogin(svc ui.Services) {
	a := p.access.api()
	if a == nil || p.qr == nil {
		p.qrErr = "请先点「生成登录二维码」"
		svc.Invalidate()
		return
	}
	key := p.qr.Key
	p.qrErr = ""
	go func() {
		ctx := context.Background()
		id, err := a.LoadIdentity()
		var status models.QrLoginStatus
		if err == nil {
			status, err = api.PollQrLogin(ctx, p.access.client(), id, key)
		}
		if err == nil && status.State == models.QrStateAuthorized && status.Authorization != nil {
			auth := status.Authorization
			err = a.SaveIdentity(id.WithAccount(auth.UserID, auth.Token, "", auth.Nickname, auth.AvatarURL))
		}
		p.publish(svc, func(cur *Page) bool { return cur.qr == nil || cur.qr.Key != key }, func(cur *Page) {
			if err != nil {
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
			case models.QrStateAuthorized:
				cur.qrStatus = "授权成功"
				cur.reloadIdentity()
				cur.loadPlaylists(svc)
			}
		})
	}()
}

func (p *Page) clearAccount(svc ui.Services) {
	a := p.access.api()
	if a == nil {
		return
	}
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
	ui.Column(c).FillWidth().Padding(12, 16, 24, 16).AlignItems(ui.Center).Children(func() {
		ui.Column(c).MaxWidth(720).FillWidth().Gap(core.Space12).Children(func() {
			core.TitleLargeText(c, "设置").TextColor(t.Text)
			settingsCard(c, "settings-playback", "播放与上报", "上报、歌词开关与显示方式", func() {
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
			settingsCard(c, "settings-account", "账号与同步", "扫码登录后同步数据", func() {
				core.BodySmallText(c, p.identityStatus()).TextColor(t.TextMuted)
				core.TextButton(c, "前往扫码登录", func() { p.selectSection(secAccount) })
			})
			settingsCard(c, "settings-unimplemented", "尚未实现的能力", "", func() {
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
