package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// FetchTopSongs is POST /musicadservice/container/v1/newsong_publish
// with the fixed new-song rank id 21608.
func FetchTopSongs(ctx context.Context, s *Session) (models.RankNewSongs, error) {
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.RankNewSongs{}, err
	}
	body, err := EncodeJSONBody(map[string]any{
		"rank_id":  21608,
		"userid":   id.UserID,
		"page":     1,
		"pagesize": 30,
		"tags":     []any{},
	})
	if err != nil {
		return models.RankNewSongs{}, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/musicadservice/container/v1/newsong_publish",
		Method: "POST",
		Body:   body,
	}, false, false)
	if err != nil {
		return models.RankNewSongs{}, err
	}
	root, err := DecodeRoot(resp.Bytes)
	if err != nil {
		return models.RankNewSongs{}, err
	}
	status, err := RequiredScalarInt(root["status"], "status")
	if err != nil {
		return models.RankNewSongs{}, err
	}
	code, err := RequiredScalarInt(root["error_code"], "error_code")
	if err != nil {
		return models.RankNewSongs{}, err
	}
	if err := EnsureBusinessSuccess(status, code, "新歌首发"); err != nil {
		return models.RankNewSongs{}, err
	}
	items, err := WireList(root["data"], "data")
	if err != nil {
		return models.RankNewSongs{}, err
	}
	songs := make([]models.Song, 0, len(items))
	for _, raw := range items {
		wire, err := RequiredWireMap(raw, "新歌条目")
		if err != nil {
			return models.RankNewSongs{}, client.NewAPIError(client.KindDecode, "新歌条目不是 object")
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
			return models.RankNewSongs{}, err
		}
		refs := make([]models.ArtistRef, 0, len(authors))
		for _, a := range authors {
			m := WireMap(a)
			if m == nil {
				return models.RankNewSongs{}, client.NewAPIError(client.KindDecode, "新歌歌手条目不是 object")
			}
			refs = append(refs, models.ArtistRef{ID: OptionalInt(m["author_id"]), Name: WireText(m["author_name"])})
		}
		songs = append(songs, models.Song{
			ID:         WireText(wire["album_audio_id"]),
			Hash:       WireText(audio["hash_128"]),
			Title:      WireText(wire["songname"]),
			Artists:    refs,
			AlbumID:    WireText(wire["album_id"]),
			AlbumTitle: WireText(album["album_name"]),
			DurationMs: OptionalInt(audio["duration_128"]),
			CoverURL:   cover240(WireText(album["sizable_cover"])),
		})
	}
	return models.RankNewSongs{Total: OptionalInt(root["total"]), Songs: songs}, nil
}
