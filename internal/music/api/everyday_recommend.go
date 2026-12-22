package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// FetchEverydayRecommend is POST /everyday_song_recommend
// (gateway + x-router=everydayrec.service.kugou.com, platform=ios, empty body).
func FetchEverydayRecommend(ctx context.Context, s *Session) (models.DailyRecommendations, error) {
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.DailyRecommendations{}, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/everyday_song_recommend",
		Router: "everydayrec.service.kugou.com",
		Method: "POST",
		Params: map[string]string{"platform": "ios"},
	}, false, false)
	if err != nil {
		return models.DailyRecommendations{}, err
	}
	return convertEverydayRecommend(resp.Bytes)
}

func convertEverydayRecommend(data []byte) (models.DailyRecommendations, error) {
	env, err := DecodeEnvelope(data)
	if err != nil {
		return models.DailyRecommendations{}, err
	}
	if err := EnsureBusinessSuccess(env.Status, env.ErrorCode, "每日推荐"); err != nil {
		return models.DailyRecommendations{}, err
	}
	root, err := RequiredWireMap(env.Data, "data")
	if err != nil {
		return models.DailyRecommendations{}, err
	}
	items, err := WireList(root["song_list"], "song_list")
	if err != nil {
		return models.DailyRecommendations{}, err
	}
	songs := make([]models.Song, 0, len(items))
	for _, raw := range items {
		wire, err := RequiredWireMap(raw, "每日推荐歌曲项")
		if err != nil {
			return models.DailyRecommendations{}, client.NewAPIError(client.KindDecode, "每日推荐歌曲项不是 object")
		}
		songs = append(songs, convertRecommendationSong(wire))
	}
	return models.DailyRecommendations{
		Songs:    songs,
		Date:     WireText(root["creation_date"]),
		Subtitle: WireText(root["sub_title"]),
	}, nil
}

func convertRecommendationSong(wire map[string]any) models.Song {
	singers, _ := WireList(wire["singerinfo"], "singerinfo")
	artists := make([]models.ArtistRef, 0, len(singers))
	for _, item := range singers {
		m := WireMap(item)
		if m == nil {
			continue
		}
		artists = append(artists, models.ArtistRef{ID: OptionalInt(m["id"]), Name: WireText(m["name"])})
	}
	timeLength := OptionalInt(wire["time_length"])
	var durationMs *int
	if timeLength != nil {
		v := *timeLength * 1000
		durationMs = &v
	}
	bitrate := OptionalInt(wire["bitrate"])
	qualities := [][3]string{
		{"128", "hash_128", "filesize_128"},
		{"192", "hash_192", "filesize_192"},
		{"320", "hash_320", "filesize_320"},
		{"flac", "hash_flac", "filesize_flac"},
		{"ape", "hash_ape", "filesize_ape"},
		{"other", "hash_other", "filesize_other"},
	}
	resources := make([]models.AudioResource, 0, len(qualities))
	for _, q := range qualities {
		r := models.AudioResource{
			Quality:   q[0],
			Hash:      strPtr(WireText(wire[q[1]])),
			SizeBytes: OptionalInt(wire[q[2]]),
		}
		if q[0] == "128" {
			r.DurationMs = durationMs
			r.Extension = strPtr(WireText(wire["extname"]))
			if bitrate != nil {
				v := *bitrate * 1000
				r.BitRateBps = &v
			}
		} else if q[0] == "320" {
			r.DurationMs = mulMs(OptionalInt(wire["timelength_320"]))
		}
		resources = append(resources, r)
	}
	return models.Song{
		ID:         WireText(wire["album_audio_id"]),
		Hash:       WireText(wire["hash"]),
		Title:      WireText(wire["songname"]),
		Artists:    artists,
		AlbumID:    WireText(wire["album_id"]),
		AlbumTitle: WireText(wire["album_name"]),
		DurationMs: durationMs,
		CoverURL:   cover240(WireText(wire["sizable_cover"])),
		Privilege:  OptionalInt(wire["privilege"]),
		Resources:  resources,
	}
}

func mulMs(seconds *int) *int {
	if seconds == nil {
		return nil
	}
	v := *seconds * 1000
	return &v
}
