package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// UserPlaylistQuery is the cloud playlist pagination input.
type UserPlaylistQuery struct {
	Page     int
	PageSize int
}

func (q UserPlaylistQuery) Validate() error {
	if q.Page == 0 || q.PageSize < 1 || q.PageSize > 200 {
		return client.NewAPIError(client.KindInput, "歌单分页参数无效")
	}
	return nil
}

// userPlaylistBody preserves declaration order (named struct, not BTreeMap).
type userPlaylistBody struct {
	UserID    int    `json:"userid"`
	Token     string `json:"token"`
	TotalVer  int    `json:"total_ver"`
	Type      int    `json:"type"`
	Page      int    `json:"page"`
	Pagesize  int    `json:"pagesize"`
}

// FetchUserPlaylist is POST /v7/get_all_list
// (gateway + x-router=cloudlist.service.kugou.com; requires an account).
func FetchUserPlaylist(ctx context.Context, s *Session, q UserPlaylistQuery) (models.UserPlaylists, error) {
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.UserPlaylists{}, err
	}
	if err := RequireAccount(id); err != nil {
		return models.UserPlaylists{}, err
	}
	if err := q.Validate(); err != nil {
		return models.UserPlaylists{}, err
	}
	body, err := jsonMarshalOrdered(userPlaylistBody{
		UserID:   id.UserID,
		Token:    id.Token,
		TotalVer: 979,
		Type:     2,
		Page:     q.Page,
		Pagesize: q.PageSize,
	})
	if err != nil {
		return models.UserPlaylists{}, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/v7/get_all_list",
		Router: "cloudlist.service.kugou.com",
		Method: "POST",
		Params: map[string]string{
			"plat":   "1",
			"userid": itoa(id.UserID),
			"token":  id.Token,
		},
		Body: body,
	}, false, false)
	if err != nil {
		return models.UserPlaylists{}, err
	}
	return convertUserPlaylists(resp.Bytes, q.Page, q.PageSize)
}

func convertUserPlaylists(data []byte, page, pageSize int) (models.UserPlaylists, error) {
	env, err := DecodeEnvelope(data)
	if err != nil {
		return models.UserPlaylists{}, err
	}
	if env.Status != 1 && env.ErrorCode == 20017 {
		return models.UserPlaylists{}, client.NewAPIErrorWithCode(client.KindAuthentication,
			"账号认证无效，请重新登录", 20017)
	}
	if err := EnsureBusinessSuccess(env.Status, env.ErrorCode, "云歌单"); err != nil {
		return models.UserPlaylists{}, err
	}
	root, err := RequiredWireMap(env.Data, "data")
	if err != nil {
		return models.UserPlaylists{}, err
	}
	var rawItems []any
	if root["info"] != nil {
		var err error
		rawItems, err = WireList(root["info"], "info")
		if err != nil {
			return models.UserPlaylists{}, client.NewAPIError(client.KindDecode, "云歌单响应 info 不是数组")
		}
	}
	items := make([]models.UserPlaylist, 0, len(rawItems))
	for _, raw := range rawItems {
		wire, err := RequiredWireMap(raw, "云歌单条目")
		if err != nil {
			return models.UserPlaylists{}, client.NewAPIError(client.KindDecode, "云歌单条目不是 object")
		}
		items = append(items, models.UserPlaylist{
			CloudListID:   OptionalInt(wire["listid"]),
			GlobalID:      WireText(wire["global_collection_id"]),
			Title:         WireText(wire["name"]),
			Description:   OptionalText(wire["intro"]),
			Tags:          OptionalText(wire["tags"]),
			CoverURL:      cover240(WireText(wire["pic"])),
			SongCount:     OptionalInt(wire["song_count"]),
			PlayCount:     OptionalInt(wire["play_count"]),
			Kind:          OptionalInt(wire["type"]),
			IsPrivate:     OptionalBool(wire["is_pri"]),
			TotalRevision: OptionalInt(wire["total_ver"]),
			SortIndex:     OptionalInt(wire["sort"]),
		})
	}
	return models.UserPlaylists{
		Page: models.Page[models.UserPlaylist]{
			Page:     &page,
			PageSize: &pageSize,
			Total:    OptionalInt(root["list_count"]),
			Items:    items,
		},
		UserID:          OptionalInt(root["userid"]),
		TotalRevision:   OptionalInt(root["total_ver"]),
		CollectionCount: OptionalInt(root["collect_count"]),
		AlbumCount:      OptionalInt(root["album_count"]),
	}, nil
}
