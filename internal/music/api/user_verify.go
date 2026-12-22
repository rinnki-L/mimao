package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
)

// UserAuthorization is the user-level playback authorization.
type UserAuthorization struct {
	Valid         bool
	Authorization string
}

// UserVerify is GET /v1/user_verify (gateway + x-router=trackercdngz.kugou.com,
// module_id=51). Anonymous devices can call it; the authorization string must
// never be logged or persisted.
func UserVerify(ctx context.Context, c *client.Client, id client.Identity) (UserAuthorization, error) {
	resp, err := c.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/v1/user_verify",
		Router: "trackercdngz.kugou.com",
		Method: "GET",
		Params: map[string]string{"module_id": "51"},
	}, false, false)
	if err != nil {
		return UserAuthorization{}, err
	}
	return convertUserAuthorization(resp.Bytes)
}

func convertUserAuthorization(data []byte) (UserAuthorization, error) {
	env, err := DecodeEnvelope(data)
	if err != nil {
		return UserAuthorization{}, err
	}
	// Upstream special case: status=0 && error_code=35005 → authentication.
	if env.Status == 0 && env.ErrorCode == ErrorCodeUserVerifyLoginRequired {
		return UserAuthorization{}, client.NewAPIErrorWithCode(client.KindAuthentication,
			"播放授权无效", ErrorCodeUserVerifyLoginRequired)
	}
	if env.Status != 1 || env.ErrorCode != 0 {
		return UserAuthorization{}, client.NewAPIErrorWithCode(client.KindBusiness,
			"获取歌曲播放授权失败", env.ErrorCode)
	}
	wire, err := RequiredWireMap(env.Data, "data")
	if err != nil {
		return UserAuthorization{}, client.NewAPIError(client.KindDecode, "播放授权响应 data 不是 object")
	}
	auth, ok := wire["auth"].(string)
	if !ok || trimSpaceEmpty(auth) {
		return UserAuthorization{}, client.NewAPIError(client.KindAuthentication, "播放授权无效")
	}
	return UserAuthorization{
		Valid:         OptionalInt(wire["valid"]) != nil && *OptionalInt(wire["valid"]) == 1,
		Authorization: auth,
	}, nil
}

func trimSpaceEmpty(s string) bool {
	for _, r := range s {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' {
			return false
		}
	}
	return true
}
