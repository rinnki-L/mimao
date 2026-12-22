package api

import (
	"context"
	"strings"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// PlaylistDetailQuery carries up to 100 public global collection ids.
type PlaylistDetailQuery struct{ GlobalIDs []string }

func (q PlaylistDetailQuery) Validate() error {
	if len(q.GlobalIDs) == 0 || len(q.GlobalIDs) > 100 {
		return client.NewAPIError(client.KindInput, "公开歌单标识无效")
	}
	for _, id := range q.GlobalIDs {
		if id == "" || len(id) > 256 || strings.Contains(id, ",") {
			return client.NewAPIError(client.KindInput, "公开歌单标识无效")
		}
	}
	return nil
}

// playlistDetailBody preserves declaration order: data → userid → token.
type playlistDetailBody struct {
	Data   []map[string]string `json:"data"`
	UserID int                 `json:"userid"`
	Token  string              `json:"token"`
}

// FetchPlaylistDetail is POST /v3/get_list_info
// (gateway + x-router=pubsongs.kugou.com).
func FetchPlaylistDetail(ctx context.Context, s *Session, q PlaylistDetailQuery) ([]models.PlaylistDetail, error) {
	if err := q.Validate(); err != nil {
		return nil, err
	}
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return nil, err
	}
	data := make([]map[string]string, 0, len(q.GlobalIDs))
	for _, gid := range q.GlobalIDs {
		data = append(data, map[string]string{"global_collection_id": gid})
	}
	body, err := jsonMarshalOrdered(playlistDetailBody{Data: data, UserID: id.UserID, Token: id.Token})
	if err != nil {
		return nil, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/v3/get_list_info",
		Router: "pubsongs.kugou.com",
		Method: "POST",
		Body:   body,
	}, false, false)
	if err != nil {
		return nil, err
	}
	return convertPlaylistDetail(resp.Bytes)
}

func convertPlaylistDetail(data []byte) ([]models.PlaylistDetail, error) {
	env, err := DecodeEnvelope(data)
	if err != nil {
		return nil, err
	}
	if err := EnsureBusinessSuccess(env.Status, env.ErrorCode, "歌单详情"); err != nil {
		return nil, err
	}
	if m, ok := env.Data.(map[string]any); ok && len(m) == 0 {
		return []models.PlaylistDetail{}, nil
	}
	items, err := WireList(env.Data, "data")
	if err != nil {
		return nil, client.NewAPIError(client.KindDecode, "歌单详情响应 data 不是数组")
	}
	out := make([]models.PlaylistDetail, 0, len(items))
	for _, raw := range items {
		wire, err := RequiredWireMap(raw, "歌单详情条目")
		if err != nil {
			return nil, client.NewAPIError(client.KindDecode, "歌单详情条目不是 object")
		}
		tags := OptionalText(wire["tags"])
		out = append(out, models.PlaylistDetail{
			GlobalID:         WireText(wire["global_collection_id"]),
			PublicID:         OptionalInt(wire["specialid"]),
			Title:            WireText(wire["name"]),
			Description:      WireText(wire["intro"]),
			CoverURL:         cover240(WireText(wire["pic"])),
			CreatorID:        OptionalInt(wire["list_create_userid"]),
			CreatorListID:    OptionalInt(wire["list_create_listid"]),
			CreatorName:      WireText(wire["list_create_username"]),
			CreatorAvatarURL: cover240(WireText(wire["create_user_pic"])),
			SongCount:        OptionalInt(wire["count"]),
			Revision:         OptionalInt(wire["list_ver"]),
			PublishedAt:      WireText(wire["publish_date"]),
			CollectionCount:  OptionalInt(wire["collect_total"]),
			Private:          OptionalBool(wire["is_pri"]),
			Published:        OptionalBool(wire["is_publish"]),
			Tags:             tags,
			CreatedAtSeconds: OptionalInt(wire["create_time"]),
			UpdatedAtSeconds: OptionalInt(wire["update_time"]),
		})
	}
	return out, nil
}
