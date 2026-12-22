package api

import (
	"context"
	"encoding/json"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// userDetailBody preserves declaration order: visit_time/usertype/p/userid.
type userDetailBody struct {
	VisitTime int64  `json:"visit_time"`
	Usertype  int    `json:"usertype"`
	P         string `json:"p"`
	UserID    int    `json:"userid"`
}

// FetchUserDetail is POST /v3/get_my_info
// (gateway + x-router=usercenter.kugou.com, query plat=1).
// Portrait plaintext is struct-ordered {"token":...,"clienttime":...}.
func FetchUserDetail(ctx context.Context, s *Session) (models.UserProfile, error) {
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.UserProfile{}, err
	}
	if err := RequireAccount(id); err != nil {
		return models.UserProfile{}, err
	}
	seconds := cloudListUnixSeconds(s)
	// Portrait plaintext is struct-ordered {"token":…,"clienttime":…} (BTreeMap
	// would put clienttime first; upstream declaration order is token first).
	portraitPlain, err := json.Marshal(struct {
		Token      string `json:"token"`
		Clienttime int64  `json:"clienttime"`
	}{Token: id.Token, Clienttime: seconds})
	if err != nil {
		return models.UserProfile{}, err
	}
	portrait, err := client.UserPortrait(portraitPlain)
	if err != nil {
		return models.UserProfile{}, err
	}
	body, err := jsonMarshalOrdered(userDetailBody{
		VisitTime: seconds,
		Usertype:  1,
		P:         portrait,
		UserID:    id.UserID,
	})
	if err != nil {
		return models.UserProfile{}, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/v3/get_my_info",
		Router: "usercenter.kugou.com",
		Method: "POST",
		Params: map[string]string{"plat": "1"},
		Body:   body,
	}, false, false)
	if err != nil {
		return models.UserProfile{}, err
	}
	env, err := DecodeBusinessEnvelope(resp.Bytes, "用户资料")
	if err != nil {
		return models.UserProfile{}, err
	}
	wire, err := RequiredWireMap(env.Data, "data")
	if err != nil {
		return models.UserProfile{}, client.NewAPIError(client.KindDecode, "用户资料响应 data 不是 object")
	}
	return models.UserProfile{
		ID:               id.UserID,
		Nickname:         WireText(wire["nickname"]),
		AvatarURL:        WireText(wire["pic"]),
		Gender:           OptionalInt(wire["gender"]),
		VipType:          OptionalInt(wire["vip_type"]),
		Follows:          OptionalInt(wire["follows"]),
		Fans:             OptionalInt(wire["fans"]),
		Biography:        WireText(wire["descri"]),
		Friends:          OptionalInt(wire["friends"]),
		Grade:            OptionalInt(wire["p_grade"]),
		ListeningMinutes: OptionalInt(wire["duration"]),
		Visitors:         OptionalInt(wire["hvisitors"]),
		RegisteredAtSecs: OptionalInt(wire["rtime"]),
		Province:         WireText(wire["province"]),
		City:             WireText(wire["city"]),
		IPLocation:       WireText(wire["loc"]),
		Birthday:         WireText(wire["birthday"]),
	}, nil
}
