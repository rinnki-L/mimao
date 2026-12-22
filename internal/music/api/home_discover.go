package api

import (
	"context"
	"encoding/json"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

const HomeDiscoverDefaultPageSize = 4

// HomeDiscoverQuery validates pageSize (>= 0; 0 selects the default 4).
type HomeDiscoverQuery struct{ PageSize int }

func (q HomeDiscoverQuery) Validate() error {
	if q.PageSize < 0 {
		return client.NewAPIError(client.KindInput, "首页发现分页大小无效")
	}
	return nil
}

// homeDiscoverBody preserves the upstream struct field declaration order.
type homeDiscoverBody struct {
	GoKyExtra    []map[string]string `json:"go_ky_extra"`
	Pagesize     int                 `json:"pagesize"`
	RecallType   string              `json:"recall_type"`
	Support      string              `json:"support"`
	TodayPlayNum int                 `json:"today_play_num"`
	UserID       int                 `json:"userid"`
}

// FetchHomeDiscover is POST /homediscoverrec/v1/client/home_discover_rec
// (clientver=20809 avoids silently empty responses from older/lite requests).
func FetchHomeDiscover(ctx context.Context, s *Session, q HomeDiscoverQuery) (models.DiscoverRecommendations, error) {
	if err := q.Validate(); err != nil {
		return models.DiscoverRecommendations{}, err
	}
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.DiscoverRecommendations{}, err
	}
	pageSize := q.PageSize
	if pageSize == 0 {
		pageSize = HomeDiscoverDefaultPageSize
	}
	body, err := json.Marshal(homeDiscoverBody{
		GoKyExtra: []map[string]string{
			{"key": "network", "val": "2"},
			{"key": "play_mode", "val": "2"},
			{"key": "no_mv_ret", "val": "1"},
		},
		Pagesize:     pageSize,
		RecallType:   "song",
		Support:      "only_song",
		TodayPlayNum: 0,
		UserID:       id.UserID,
	})
	if err != nil {
		return models.DiscoverRecommendations{}, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/homediscoverrec/v1/client/home_discover_rec",
		Method: "POST",
		Params: map[string]string{
			"module_key": "home_discover_rec",
			"module_id":  "1",
			"area_code":  "1",
			"platform":   "android",
			"userid":     itoa(id.UserID),
			"clientver":  "20809",
		},
		Body: body,
	}, false, false)
	if err != nil {
		return models.DiscoverRecommendations{}, err
	}
	return convertHomeDiscover(resp.Bytes)
}

func convertHomeDiscover(data []byte) (models.DiscoverRecommendations, error) {
	env, err := DecodeEnvelopeErrcode(data)
	if err != nil {
		return models.DiscoverRecommendations{}, err
	}
	if err := EnsureBusinessSuccess(env.Status, env.ErrorCode, "首页发现"); err != nil {
		return models.DiscoverRecommendations{}, err
	}
	out := models.DiscoverRecommendations{
		Items:    []models.DiscoveredItem{},
		Unmapped: []any{},
	}
	root := WireMap(env.Data)
	if root == nil {
		return out, nil
	}
	items, err := WireList(root["items"], "items")
	if err != nil {
		return models.DiscoverRecommendations{}, err
	}
	for _, raw := range items {
		item := WireMap(raw)
		info := WireMap(item["song_info"])
		if item == nil || WireText(item["item_type"]) != "song" || info == nil {
			out.Unmapped = append(out.Unmapped, raw)
			continue
		}
		hash := WireText(info["hash_128"])
		if hash == "" {
			hash = WireText(info["hash_320"])
		}
		idText := WireText(info["mixsongid"])
		if idText == "" {
			if albumAudioID := OptionalInt(info["album_audio_id"]); albumAudioID != nil {
				idText = itoa(*albumAudioID)
			}
		}
		albumTitle := WireText(info["album_name"])
		artistName := WireText(info["author_name"])
		artists := []models.ArtistRef{}
		if artistName != "" {
			artists = append(artists, models.ArtistRef{Name: artistName})
		}
		albumID := ""
		if ori := OptionalInt(info["ori_album_id"]); ori != nil {
			albumID = itoa(*ori)
		}
		var durationMs *int
		if ms := OptionalInt(info["timelength_128"]); ms != nil {
			durationMs = ms
		} else {
			durationMs = OptionalInt(info["timelength_320"])
		}
		resources := []models.AudioResource{
			{Quality: "128", Hash: strPtr(WireText(info["hash_128"])), SizeBytes: OptionalInt(info["filesize_128"]),
				DurationMs: OptionalInt(info["timelength_128"])},
			{Quality: "320", Hash: strPtr(WireText(info["hash_320"])), SizeBytes: OptionalInt(info["filesize_320"]),
				DurationMs: OptionalInt(info["timelength_320"])},
			{Quality: "flac", Hash: strPtr(WireText(info["hash_flac"])), SizeBytes: OptionalInt(info["filesize_flac"]),
				DurationMs: OptionalInt(info["timelength_flac"])},
		}
		song := models.Song{
			ID:         idText,
			Hash:       hash,
			Title:      WireText(info["songname"]),
			Artists:    artists,
			AlbumID:    albumID,
			AlbumTitle: albumTitle,
			DurationMs: durationMs,
			CoverURL:   cover240(WireText(info["album_cover"])),
			Privilege:  OptionalInt(info["privilege"]),
			Resources:  resources,
		}
		out.Items = append(out.Items, models.DiscoveredItem{ItemType: "song", Song: &song})
	}
	return out, nil
}
