package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// PlaylistTrackAllQuery is the public playlist tracks input.
type PlaylistTrackAllQuery struct {
	GlobalID string
	Page     int
	PageSize int
}

func (q PlaylistTrackAllQuery) Validate() error {
	if q.Page < 1 || q.PageSize < 1 || q.PageSize > 200 ||
		q.GlobalID == "" || len(q.GlobalID) > 256 {
		return client.NewAPIError(client.KindInput, "公开歌单或分页参数无效")
	}
	return nil
}

// FetchPlaylistTrackAll is GET /pubsongs/v2/get_other_list_file_nofilt.
func FetchPlaylistTrackAll(ctx context.Context, s *Session, q PlaylistTrackAllQuery) (models.Page[models.PlaylistTrack], error) {
	if err := q.Validate(); err != nil {
		return models.Page[models.PlaylistTrack]{}, err
	}
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.Page[models.PlaylistTrack]{}, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/pubsongs/v2/get_other_list_file_nofilt",
		Method: "GET",
		Params: map[string]string{
			"area_code":            "1",
			"begin_idx":            itoa((q.Page - 1) * q.PageSize),
			"plat":                 "1",
			"type":                 "1",
			"mode":                 "1",
			"personal_switch":      "1",
			"extend_fields":        "abtags,hot_cmt,popularization",
			"pagesize":             itoa(q.PageSize),
			"global_collection_id": q.GlobalID,
		},
	}, false, false)
	if err != nil {
		return models.Page[models.PlaylistTrack]{}, err
	}
	return convertPlaylistTrackAll(resp.Bytes, q.Page, q.PageSize)
}

func convertPlaylistTrackAll(data []byte, page, pageSize int) (models.Page[models.PlaylistTrack], error) {
	env, err := DecodeEnvelope(data)
	if err != nil {
		return models.Page[models.PlaylistTrack]{}, err
	}
	if err := EnsureBusinessSuccess(env.Status, env.ErrorCode, "歌单曲目"); err != nil {
		return models.Page[models.PlaylistTrack]{}, err
	}
	root, err := RequiredWireMap(env.Data, "data")
	if err != nil {
		return models.Page[models.PlaylistTrack]{}, err
	}
	items, err := WireList(root["songs"], "songs")
	if err != nil {
		return models.Page[models.PlaylistTrack]{}, err
	}
	tracks := make([]models.PlaylistTrack, 0, len(items))
	for _, raw := range items {
		wire, err := RequiredWireMap(raw, "歌单曲目行")
		if err != nil {
			return models.Page[models.PlaylistTrack]{}, client.NewAPIError(client.KindDecode, "歌单曲目行不是 object")
		}
		singers, err := WireList(wire["singerinfo"], "singerinfo")
		if err != nil {
			return models.Page[models.PlaylistTrack]{}, err
		}
		artists := make([]models.ArtistRef, 0, len(singers))
		for _, s := range singers {
			m := WireMap(s)
			if m == nil {
				return models.Page[models.PlaylistTrack]{}, client.NewAPIError(client.KindDecode, "歌单歌手条目不是 object")
			}
			artists = append(artists, models.ArtistRef{ID: OptionalInt(m["id"]), Name: WireText(m["name"])})
		}
		durationMs := OptionalInt(wire["timelen"])
		album := WireMap(wire["albuminfo"])
		if album == nil {
			album = map[string]any{}
		}
		hash := WireText(wire["hash"])
		tracks = append(tracks, models.PlaylistTrack{
			Song: models.Song{
				ID:         WireText(wire["album_audio_id"]),
				Hash:       hash,
				Title:      WireText(wire["name"]),
				Artists:    artists,
				AlbumID:    WireText(album["albumid"]),
				AlbumTitle: WireText(album["albumname"]),
				DurationMs: durationMs,
				CoverURL:   cover240(WireText(wire["pic"])),
			},
			DurationMs: durationMs,
			FileHash:   hash,
		})
	}
	return models.Page[models.PlaylistTrack]{
		Page:     &page,
		PageSize: &pageSize,
		Total:    OptionalInt(root["count"]),
		Items:    tracks,
	}, nil
}
