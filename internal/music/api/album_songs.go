package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// AlbumSongsQuery is the paginated album tracks input (page=1, pageSize=30).
type AlbumSongsQuery struct {
	ID       int
	Page     int
	PageSize int
}

func (q AlbumSongsQuery) withDefaults() AlbumSongsQuery {
	if q.Page == 0 {
		q.Page = 1
	}
	if q.PageSize == 0 {
		q.PageSize = 30
	}
	return q
}

func (q AlbumSongsQuery) Validate() error {
	if q.Page < 1 || q.PageSize < 1 || q.PageSize > 100 {
		return client.NewAPIError(client.KindInput, "专辑分页参数无效")
	}
	return nil
}

// albumSongsBody preserves declaration order: album_id → is_buy → page → pagesize.
type albumSongsBody struct {
	AlbumID  string `json:"album_id"`
	IsBuy    string `json:"is_buy"`
	Page     int    `json:"page"`
	Pagesize int    `json:"pagesize"`
}

// FetchAlbumSongs is POST /v1/album_audio/lite
// (gateway + x-router=openapi.kugou.com, kg-tid=255).
func FetchAlbumSongs(ctx context.Context, s *Session, q AlbumSongsQuery) (models.AlbumTracks, error) {
	q = q.withDefaults()
	if err := q.Validate(); err != nil {
		return models.AlbumTracks{}, err
	}
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.AlbumTracks{}, err
	}
	body, err := jsonMarshalOrdered(albumSongsBody{
		AlbumID:  itoa(q.ID),
		IsBuy:    "",
		Page:     q.Page,
		Pagesize: q.PageSize,
	})
	if err != nil {
		return models.AlbumTracks{}, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin:  client.OriginGateway,
		Path:    "/v1/album_audio/lite",
		Router:  "openapi.kugou.com",
		Method:  "POST",
		Body:    body,
		Headers: [][2]string{{"kg-tid", "255"}},
	}, false, false)
	if err != nil {
		return models.AlbumTracks{}, err
	}
	return convertAlbumSongs(resp.Bytes, q.Page, q.PageSize)
}

func convertAlbumSongs(data []byte, page, pageSize int) (models.AlbumTracks, error) {
	root, err := DecodeRoot(data)
	if err != nil {
		return models.AlbumTracks{}, err
	}
	status, err := RequiredScalarInt(root["status"], "status")
	if err != nil {
		return models.AlbumTracks{}, err
	}
	code, err := RequiredScalarInt(root["error_code"], "error_code")
	if err != nil {
		return models.AlbumTracks{}, err
	}
	if err := EnsureBusinessSuccess(status, code, "专辑歌曲"); err != nil {
		return models.AlbumTracks{}, err
	}
	body, err := RequiredWireMap(root["data"], "data")
	if err != nil {
		return models.AlbumTracks{}, err
	}
	items, err := WireList(body["songs"], "songs")
	if err != nil {
		return models.AlbumTracks{}, err
	}
	tracks := make([]models.AlbumTrack, 0, len(items))
	for _, raw := range items {
		wire, err := RequiredWireMap(raw, "专辑歌曲条目")
		if err != nil {
			return models.AlbumTracks{}, client.NewAPIError(client.KindDecode, "专辑歌曲条目不是 object")
		}
		audio := WireMap(wire["audio_info"])
		if audio == nil {
			audio = map[string]any{}
		}
		authors, err := WireList(wire["authors"], "authors")
		if err != nil {
			return models.AlbumTracks{}, err
		}
		refs := make([]models.ArtistRef, 0, len(authors))
		for _, a := range authors {
			m := WireMap(a)
			if m == nil {
				return models.AlbumTracks{}, client.NewAPIError(client.KindDecode, "专辑歌曲歌手条目不是 object")
			}
			refs = append(refs, models.ArtistRef{ID: OptionalInt(m["author_id"]), Name: WireText(m["author_name"])})
		}
		var durationMs *int
		if ms := OptionalInt(audio["duration"]); ms != nil {
			durationMs = ms
		} else {
			durationMs = OptionalInt(wire["timelength"])
		}
		cover := WireText(wire["sizable_cover"])
		if cover == "" {
			cover = WireText(wire["cover"])
		}
		tracks = append(tracks, models.AlbumTrack{
			Song: models.Song{
				ID:         WireText(wire["album_audio_id"]),
				AudioID:    OptionalInt(wire["audio_id"]),
				Hash:       WireText(audio["hash"]),
				Title:      WireText(wire["songname"]),
				Artists:    refs,
				AlbumID:    WireText(wire["album_id"]),
				AlbumTitle: WireText(wire["album_name"]),
				DurationMs: durationMs,
				CoverURL:   cover240(cover),
				Privilege:  OptionalInt(wire["privilege"]),
			},
			DiscNumber: OptionalInt(wire["disc_number"]),
			TrackOrder: OptionalInt(wire["seq"]),
		})
	}
	discCount := (*int)(nil)
	if extra := WireMap(root["extra"]); extra != nil {
		discCount = OptionalInt(extra["disc_cnt"])
	}
	return models.AlbumTracks{
		Page: models.Page[models.AlbumTrack]{
			Page:     &page,
			PageSize: &pageSize,
			Total:    OptionalInt(body["total"]),
			Items:    tracks,
		},
		DiscCount: discCount,
	}, nil
}
