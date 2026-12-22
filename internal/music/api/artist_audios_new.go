package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// ArtistAudiosQuery is the paginated artist songs input (page=1, pageSize=100, sort=new).
type ArtistAudiosQuery struct {
	ID       int
	Page     int
	PageSize int
	Sort     string
}

func (q ArtistAudiosQuery) withDefaults() ArtistAudiosQuery {
	if q.Page == 0 {
		q.Page = 1
	}
	if q.PageSize == 0 {
		q.PageSize = 100
	}
	if q.Sort == "" {
		q.Sort = "new"
	}
	return q
}

func (q ArtistAudiosQuery) Validate() error {
	if q.ID < 0 {
		return client.NewAPIError(client.KindInput, "歌手 id 无效")
	}
	if q.Page < 1 || q.PageSize < 1 || q.PageSize > 100 {
		return client.NewAPIError(client.KindInput, "歌手歌曲分页参数无效")
	}
	if q.Sort != "hot" && q.Sort != "new" {
		return client.NewAPIError(client.KindInput, "歌手歌曲排序无效")
	}
	return nil
}

// FetchArtistAudiosNew is GET /openapi/kmr/v2/audio_group/author (kg-tid=36).
func FetchArtistAudiosNew(ctx context.Context, s *Session, q ArtistAudiosQuery) (models.Page[models.ArtistSong], error) {
	q = q.withDefaults()
	if err := q.Validate(); err != nil {
		return models.Page[models.ArtistSong]{}, err
	}
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.Page[models.ArtistSong]{}, err
	}
	sortCode := "2"
	if q.Sort == "hot" {
		sortCode = "1"
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/openapi/kmr/v2/audio_group/author",
		Method: "GET",
		Params: map[string]string{
			"author_id":             itoa(q.ID),
			"area_code":             "all",
			"sort":                  sortCode,
			"page":                  itoa(q.Page),
			"pagesize":              itoa(q.PageSize),
			"replace_api_version":   "1",
			"mvdata_need":           "1",
			"show_audio_honor":      "1",
			"show_audio_tag":        "1",
			"replace_need":          "1",
		},
		Headers: [][2]string{{"kg-tid", "36"}},
	}, false, false)
	if err != nil {
		return models.Page[models.ArtistSong]{}, err
	}
	return convertArtistAudios(resp.Bytes, q.Page, q.PageSize)
}

func convertArtistAudios(data []byte, page, pageSize int) (models.Page[models.ArtistSong], error) {
	env, err := DecodeBusinessEnvelope(data, "歌手歌曲")
	if err != nil {
		return models.Page[models.ArtistSong]{}, err
	}
	root, err := RequiredWireMap(env.Data, "data")
	if err != nil {
		return models.Page[models.ArtistSong]{}, err
	}
	items, err := WireList(root["songs"], "songs")
	if err != nil {
		return models.Page[models.ArtistSong]{}, err
	}
	out := make([]models.ArtistSong, 0, len(items))
	for _, raw := range items {
		wire, err := RequiredWireMap(raw, "歌手歌曲条目")
		if err != nil {
			return models.Page[models.ArtistSong]{}, client.NewAPIError(client.KindDecode, "歌手歌曲响应 songs 元素不是 object")
		}
		audio := WireMap(wire["audio_info"])
		if audio == nil {
			audio = map[string]any{}
		}
		albumInfo := WireMap(wire["album_info"])
		if albumInfo == nil {
			albumInfo = map[string]any{}
		}
		authors, err := WireList(wire["authors"], "authors")
		if err != nil {
			return models.Page[models.ArtistSong]{}, err
		}
		refs := make([]models.ArtistRef, 0, len(authors))
		for _, a := range authors {
			m := WireMap(a)
			if m == nil {
				return models.Page[models.ArtistSong]{}, client.NewAPIError(client.KindDecode, "歌手歌曲作者条目不是 object")
			}
			refs = append(refs, models.ArtistRef{ID: OptionalInt(m["author_id"]), Name: WireText(m["author_name"])})
		}
		durationMs := OptionalInt(audio["duration"])
		if durationMs == nil {
			durationMs = OptionalInt(wire["timelength"])
		}
		resources := []models.AudioResource{
			{Quality: "128", Hash: strPtr(WireText(audio["hash_128"])), SizeBytes: OptionalInt(audio["filesize_128"]), DurationMs: durationMs},
			{Quality: "320", Hash: strPtr(WireText(audio["hash_320"])), SizeBytes: OptionalInt(audio["filesize_320"]), DurationMs: OptionalInt(audio["duration_320"])},
			{Quality: "flac", Hash: strPtr(WireText(audio["hash_flac"])), SizeBytes: OptionalInt(audio["filesize_flac"]), DurationMs: OptionalInt(audio["duration_flac"])},
			{Quality: "high", Hash: strPtr(WireText(audio["hash_high"])), SizeBytes: OptionalInt(audio["filesize_high"]), DurationMs: OptionalInt(audio["duration_high"])},
		}
		out = append(out, models.ArtistSong{
			Song: models.Song{
				ID:         WireText(wire["album_audio_id"]),
				Hash:       WireText(audio["hash_128"]),
				Title:      WireText(wire["songname"]),
				Artists:    refs,
				AlbumID:    WireText(wire["album_id"]),
				AlbumTitle: WireText(albumInfo["album_name"]),
				DurationMs: durationMs,
				CoverURL:   cover240(WireText(albumInfo["sizable_cover"])),
				Privilege:  OptionalInt(wire["privilege"]),
			},
			Resources:  resources,
			DurationMs: durationMs,
		})
	}
	return models.Page[models.ArtistSong]{
		Page:     &page,
		PageSize: &pageSize,
		Total:    OptionalInt(root["total"]),
		Items:    out,
	}, nil
}
