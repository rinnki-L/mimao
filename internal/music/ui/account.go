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
	w, _ := c.Size()
	grid := core.BentoGrid(c, w).FillWidth()
	grid.Children(func() {
		hero := core.BentoAccentCard(c, "account-hero", w, 8, t.Accent)
		hero.Children(func() {
			ui.Text(c, "账号与登录").FontSize(22).Bold()
			ui.Text(c, p.identityStatus())
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if ui.Button(c, "生成登录二维码").Clicked() {
					p.startQrLogin(svcOf(c))
				}
				if ui.Button(c, "检查扫码状态").Clicked() {
					p.pollQrLogin(svcOf(c))
				}
				if ui.Button(c, "刷新身份").Clicked() {
					p.reloadIdentity()
					p.loadPlaylists(svcOf(c))
				}
				if p.identity.HasAccount() {
					if ui.Button(c, "清除本地登录态").Clicked() {
						p.clearAccount(svcOf(c))
					}
				}
			})
		})
		if !p.identity.HasAccount() {
			warn := core.BentoAccentCard(c, "account-anon-warning", w, 4, core.BentoModuleColor(1, t.Accent))
			warn.Children(func() {
				ui.Text(c, "请先登录酷狗账号后播放").Bold()
				ui.Text(c, "匿名设备可以搜索曲目与浏览榜单，但不能播放或管理云歌单。").
					TextColor(t.TextMuted)
			})
		} else {
			bound := core.BentoCard(c, "account-bound", w, 4)
			bound.Children(func() {
				ui.Text(c, "已绑定账号 ID："+itoa(p.identity.UserID)).TextColor(t.TextMuted)
			})
		}
		if p.qrErr != "" {
			errCard := core.BentoAccentCard(c, "account-qr-err", w, 12, t.Danger)
			errCard.Children(func() {
				ui.Text(c, p.qrErr+"。请检查网络后点「生成登录二维码」重试。")
			})
		}
		if p.qr != nil {
			panel := core.BentoCard(c, "account-qr-panel", w, 8)
			panel.Children(func() {
				ui.Text(c, "扫码登录状态："+p.qrStatus).Bold()
				if p.qrImage != nil {
					ui.Image(c, p.qrImage).Size(180, 180)
				} else {
					ui.Text(c, "二维码图片暂不可用；请用手机酷狗扫码后点「检查扫码状态」。").
						TextColor(t.TextMuted)
				}
				ui.Text(c, "真窗扫码交互尚未验收；授权结果通过酷狗二维码状态端点确认。").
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
	w, _ := c.Size()
	canPlay := false
	if st := p.access.player(); st != nil {
		canPlay = st.State().CanPlay
	}
	grid := core.BentoGrid(c, w).FillWidth()
	grid.Children(func() {
		playback := core.BentoAccentCard(c, "settings-playback", w, 8, t.Accent)
		playback.Children(func() {
			ui.Text(c, "播放与上报").FontSize(20).Bold()
			if ui.Switch(c, &p.listenReport).Label("听歌上报（开启时上报听歌记录；播放出声后生效）").Changed() {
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
			ui.Text(c, engineText).TextColor(t.TextMuted)
		})
		account := core.BentoCard(c, "settings-account", w, 4)
		account.Children(func() {
			ui.Text(c, "账号与同步").Bold()
			ui.Text(c, p.identityStatus()).TextColor(t.TextMuted)
			if ui.Button(c, "前往扫码登录").Clicked() {
				p.selectSection(secAccount)
			}
		})
		unimplemented := core.BentoCard(c, "settings-unimplemented", w, 8)
		unimplemented.Children(func() {
			ui.Text(c, "尚未实现的能力").Bold()
			ui.Text(c, "扫码登录真窗验收、全局热键、后台播放与 SMTC、音效商城/耳机匹配/听歌识曲（已下线）。").
				TextColor(t.TextMuted)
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
