package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// RankAudioQuery carries the rank id (rank_audio.rs Query).
type RankAudioQuery struct{ RankID int }

func (q RankAudioQuery) Validate() error {
	if q.RankID <= 0 {
		return client.NewAPIError(client.KindInput, "排行榜无效")
	}
	return nil
}

// FetchRankAudio is POST /openapi/kmr/v2/rank/audio with kg-tid=369.
func FetchRankAudio(ctx context.Context, s *Session, q RankAudioQuery) (models.RankSongs, error) {
	if err := q.Validate(); err != nil {
		return models.RankSongs{}, err
	}
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.RankSongs{}, err
	}
	body, err := EncodeJSONBody(map[string]any{
		"show_portrait_mv":        1,
		"show_type_total":         1,
		"filter_original_remarks": 1,
		"area_code":               1,
		"pagesize":                100,
		"rank_cid":                0,
		"type":                    1,
		"page":                    1,
		"rank_id":                 q.RankID,
	})
	if err != nil {
		return models.RankSongs{}, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin:  client.OriginGateway,
		Path:    "/openapi/kmr/v2/rank/audio",
		Method:  "POST",
		Body:    body,
		Headers: [][2]string{{"kg-tid", "369"}},
	}, false, false)
	if err != nil {
		return models.RankSongs{}, err
	}
	return convertRankAudio(resp.Bytes)
}

func convertRankAudio(data []byte) (models.RankSongs, error) {
	env, err := DecodeEnvelope(data)
	if err != nil {
		return models.RankSongs{}, err
	}
	if err := EnsureBusinessSuccess(env.Status, env.ErrorCode, "榜单歌曲"); err != nil {
		return models.RankSongs{}, err
	}
	root, err := RequiredWireMap(env.Data, "data")
	if err != nil {
		return models.RankSongs{}, err
	}
	items, err := WireList(root["songlist"], "songlist")
	if err != nil {
		return models.RankSongs{}, err
	}
	songs := make([]models.RankSong, 0, len(items))
	for _, raw := range items {
		wire, err := RequiredWireMap(raw, "榜单歌曲条目")
		if err != nil {
			return models.RankSongs{}, client.NewAPIError(client.KindDecode, "榜单歌曲条目不是 object")
		}
		audio := WireMap(wire["audio_info"])
		if audio == nil {
			audio = map[string]any{}
		}
		album := WireMap(wire["album_info"])
		if album == nil {
			album = map[string]any{}
		}
		authors, err := WireList(wire["authors"], "authors")
		if err != nil {
			return models.RankSongs{}, err
		}
		refs := make([]models.ArtistRef, 0, len(authors))
		for _, a := range authors {
			m := WireMap(a)
			if m == nil {
				return models.RankSongs{}, client.NewAPIError(client.KindDecode, "榜单歌手条目不是 object")
			}
			refs = append(refs, models.ArtistRef{ID: OptionalInt(m["author_id"]), Name: WireText(m["author_name"])})
		}
		duration128 := OptionalInt(audio["duration_128"])
		song := models.Song{
			ID:         WireText(wire["album_audio_id"]),
			AudioID:    OptionalInt(wire["audio_id"]),
			Hash:       WireText(audio["hash_128"]),
			Title:      WireText(wire["songname"]),
			Artists:    refs,
			AlbumID:    WireText(wire["album_id"]),
			AlbumTitle: WireText(album["album_name"]),
			DurationMs: duration128,
			CoverURL:   cover240(WireText(album["sizable_cover"])),
		}
		// Five qualities are pushed unconditionally (rank_audio.rs loop).
		resources := []models.AudioResource{
			{Quality: "128", Hash: strPtr(WireText(audio["hash_128"])), SizeBytes: OptionalInt(audio["filesize_128"]),
				DurationMs: duration128, BitRateBps: mulBitrate(OptionalInt(audio["bitrate"])), Extension: strPtr(WireText(audio["extname"]))},
			{Quality: "320", Hash: strPtr(WireText(audio["hash_320"])), SizeBytes: OptionalInt(audio["filesize_320"]),
				DurationMs: OptionalInt(audio["duration_320"])},
			{Quality: "flac", Hash: strPtr(WireText(audio["hash_flac"])), SizeBytes: OptionalInt(audio["filesize_flac"]),
				DurationMs: OptionalInt(audio["duration_flac"]), BitRateBps: mulBitrate(OptionalInt(audio["bitrate_flac"]))},
			{Quality: "high", Hash: strPtr(WireText(audio["hash_high"])), SizeBytes: OptionalInt(audio["filesize_high"]),
				DurationMs: OptionalInt(audio["duration_high"]), BitRateBps: mulBitrate(OptionalInt(audio["bitrate_high"]))},
			{Quality: "super", Hash: strPtr(WireText(audio["hash_super"])), SizeBytes: OptionalInt(audio["filesize_super"]),
				DurationMs: OptionalInt(audio["duration_super"]), BitRateBps: mulBitrate(OptionalInt(audio["bitrate_super"])),
				Extension: strPtr(WireText(audio["extname_super"]))},
		}
		songs = append(songs, models.RankSong{
			Song:      song,
			Position:  OptionalInt(wire["rank"]),
			Resources: resources,
		})
	}
	return models.RankSongs{Total: OptionalInt(root["total"]), Songs: songs}, nil
}

func strPtr(s string) *string { return &s }

func mulBitrate(v *int) *int {
	if v == nil {
		return nil
	}
	out := *v * 1000
	return &out
}
