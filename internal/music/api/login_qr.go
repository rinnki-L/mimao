package api

import (
	"context"
	"strings"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// StartQrLogin is GET /v2/qrcode on login-user.kugou.com (web signature).
// The request always uses an anonymous identity so stale tokens cannot pollute
// the server session.
func StartQrLogin(ctx context.Context, c *client.Client, device client.Identity) (models.QrLoginSession, error) {
	anon := device.WithoutAccount()
	resp, err := c.SendEndpoint(ctx, anon, client.Endpoint{
		Origin: client.OriginQrLogin,
		Path:   "/v2/qrcode",
		Method: "GET",
		Params: map[string]string{
			"appid":      "1001",
			"type":       "1",
			"plat":       "4",
			"qrcode_txt": "https://h5.kugou.com/apps/loginQRCode/html/index.html?appid=3116&",
			"srcappid":   "2919",
		},
	}, false, false)
	if err != nil {
		return models.QrLoginSession{}, err
	}
	env, err := DecodeBusinessEnvelope(resp.Bytes, "二维码")
	if err != nil {
		return models.QrLoginSession{}, err
	}
	wire, err := RequiredWireMap(env.Data, "data")
	if err != nil {
		return models.QrLoginSession{}, client.NewAPIError(client.KindDecode, "二维码响应 data 不是 object")
	}
	key, err := scalarText(wire, "qrcode")
	if err != nil {
		return models.QrLoginSession{}, err
	}
	image, err := scalarText(wire, "qrcode_img")
	if err != nil {
		return models.QrLoginSession{}, err
	}
	return models.QrLoginSession{Key: key, ImageDataURL: image}, nil
}

// PollQrLogin is GET /v2/get_userinfo_qrcode (web signature, anonymous).
func PollQrLogin(ctx context.Context, c *client.Client, device client.Identity, key string) (models.QrLoginStatus, error) {
	if strings.TrimSpace(key) == "" || len(key) > 4096 {
		return models.QrLoginStatus{}, client.NewAPIError(client.KindInput, "二维码会话无效")
	}
	anon := device.WithoutAccount()
	resp, err := c.SendEndpoint(ctx, anon, client.Endpoint{
		Origin: client.OriginQrLogin,
		Path:   "/v2/get_userinfo_qrcode",
		Method: "GET",
		Params: map[string]string{
			"appid":    "3116",
			"srcappid": "2919",
			"plat":     "4",
			"qrcode":   key,
			"dev":      anon.DeviceName,
		},
	}, false, false)
	if err != nil {
		return models.QrLoginStatus{}, err
	}
	env, err := DecodeBusinessEnvelope(resp.Bytes, "二维码状态")
	if err != nil {
		return models.QrLoginStatus{}, err
	}
	wire, err := RequiredWireMap(env.Data, "data")
	if err != nil {
		return models.QrLoginStatus{}, client.NewAPIError(client.KindDecode, "二维码状态响应 data 不是 object")
	}
	status, err := RequiredScalarInt(wire["status"], "status")
	if err != nil {
		return models.QrLoginStatus{}, err
	}
	switch status {
	case 0:
		return models.QrLoginStatus{State: models.QrStateExpired}, nil
	case 1:
		return models.QrLoginStatus{State: models.QrStateWaiting}, nil
	case 2:
		return models.QrLoginStatus{State: models.QrStateScanned}, nil
	case 4:
		userID, err1 := scalarText(wire, "userid")
		token, err2 := scalarText(wire, "token")
		if err1 != nil || err2 != nil {
			return models.QrLoginStatus{}, client.NewAPIError(client.KindDecode, "二维码授权字段不是标量")
		}
		if userID == "" || token == "" {
			return models.QrLoginStatus{}, client.NewAPIError(client.KindAuthentication, "服务未返回有效登录凭证")
		}
		uid, err := RequiredScalarInt(wire["userid"], "userid")
		if err != nil {
			return models.QrLoginStatus{}, err
		}
		if uid == 0 {
			return models.QrLoginStatus{}, client.NewAPIError(client.KindAuthentication, "服务未返回有效登录凭证")
		}
		return models.QrLoginStatus{
			State: models.QrStateAuthorized,
			Authorization: &models.QrAuthorization{
				UserID:    uid,
				Token:     token,
				Nickname:  WireText(wire["nickname"]),
				AvatarURL: WireText(wire["pic"]),
			},
		}, nil
	default:
		return models.QrLoginStatus{}, client.NewAPIErrorWithCode(client.KindBusiness,
			"二维码状态异常（status="+itoa(status)+"）", status)
	}
}

func scalarText(wire map[string]any, field string) (string, error) {
	value, ok := wire[field]
	if !ok {
		return "", client.NewAPIError(client.KindDecode, "响应字段 "+field+" 缺失")
	}
	switch value.(type) {
	case string, float64, int, int64:
		return WireText(value), nil
	default:
		if _, isNum := value.(interface{ String() string }); isNum {
			return WireText(value), nil
		}
		return "", client.NewAPIError(client.KindDecode, "响应字段 "+field+" 不是标量文本")
	}
}
