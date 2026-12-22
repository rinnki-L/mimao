package api

import (
	"context"
	"strings"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// SearchQuery is the shared input for all search branches (search.rs Query).
type SearchQuery struct {
	Keyword  string
	Page     int
	PageSize int
}

func (q SearchQuery) Validate() error {
	if strings.TrimSpace(q.Keyword) == "" {
		return client.NewAPIError(client.KindInput, "搜索关键词不能为空")
	}
	if q.Page < 1 {
		return client.NewAPIError(client.KindInput, "搜索页码无效")
	}
	if q.PageSize < 1 || q.PageSize > 100 {
		return client.NewAPIError(client.KindInput, "搜索分页大小无效")
	}
	return nil
}

// DefaultSearchQuery returns the upstream defaults (page=1, pageSize=30).
func DefaultSearchQuery(keyword string) SearchQuery {
	return SearchQuery{Keyword: keyword, Page: 1, PageSize: 30}
}

// SearchSongs is GET /v2/search/song (gateway + x-router=complexsearch.kugou.com).
func SearchSongs(ctx context.Context, s *Session, q SearchQuery) (models.Page[models.Song], error) {
	if err := q.Validate(); err != nil {
		return models.Page[models.Song]{}, err
	}
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.Page[models.Song]{}, err
	}
	params := map[string]string{
		"keyword":          q.Keyword,
		"page":             itoa(q.Page),
		"pagesize":         itoa(q.PageSize),
		"platform":         "AndroidFilter",
		"iscorrection":     "1",
		"userid":           itoa(id.UserID),
		"clientver":        "201",
		"privilegefilter":  "0",
		"area_code":        "1",
		"dopicfull":        "1",
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/v2/search/song",
		Router: "complexsearch.kugou.com",
		Method: "GET",
		Params: params,
	}, false, false)
	if err != nil {
		return models.Page[models.Song]{}, err
	}
	return convertSearchSongs(resp.Bytes)
}

func convertSearchSongs(data []byte) (models.Page[models.Song], error) {
	env, err := DecodeBusinessEnvelope(data, "搜索")
	if err != nil {
		return models.Page[models.Song]{}, err
	}
	page := WireMap(env.Data)
	if page == nil {
		return models.Page[models.Song]{}, client.NewAPIError(client.KindDecode, "搜索响应 data 不是 object")
	}
	if _, ok := page["lists"]; !ok {
		return models.Page[models.Song]{}, client.NewAPIError(client.KindDecode, "搜索响应缺少 lists")
	}
	items, err := WireList(page["lists"], "lists")
	if err != nil {
		return models.Page[models.Song]{}, err
	}
	songs := make([]models.Song, 0, len(items))
	for _, raw := range items {
		song, err := convertSong(raw)
		if err != nil {
			return models.Page[models.Song]{}, err
		}
		songs = append(songs, song)
	}
	return models.Page[models.Song]{
		Page:     OptionalInt(page["page"]),
		PageSize: OptionalInt(page["pagesize"]),
		Total:    OptionalInt(page["total"]),
		Items:    songs,
	}, nil
}

func convertSong(raw any) (models.Song, error) {
	wire, err := RequiredWireMap(raw, "搜索结果项")
	if err != nil {
		return models.Song{}, client.NewAPIError(client.KindDecode, "搜索结果项不是 object")
	}
	singers, err := WireList(wire["Singers"], "Singers")
	if err != nil {
		return models.Song{}, err
	}
	artists := make([]models.ArtistRef, 0, len(singers))
	for _, s := range singers {
		m := WireMap(s)
		if m == nil {
			artists = append(artists, models.ArtistRef{})
			continue
		}
		artists = append(artists, models.ArtistRef{ID: OptionalInt(m["id"]), Name: WireText(m["name"])})
	}
	duration := OptionalInt(wire["Duration"])
	var durationMs *int
	if duration != nil {
		v := *duration * 1000
		durationMs = &v
	}
	return models.Song{
		ID:         WireText(wire["MixSongID"]),
		AudioID:    OptionalInt(wire["Audioid"]),
		Hash:       WireText(wire["FileHash"]),
		Title:      WireText(wire["SongName"]),
		Artists:    artists,
		AlbumID:    WireText(wire["AlbumID"]),
		AlbumTitle: WireText(wire["AlbumName"]),
		DurationMs: durationMs,
		CoverURL:   cover240(WireText(wire["Image"])),
		Privilege:  firstInt(wire["AlbumPrivilege"], wire["Privilege"]),
		Resources:  songFacts(wire),
	}, nil
}

func cover240(template string) string { return CoverURL(template, 240) }

func firstInt(values ...any) *int {
	for _, v := range values {
		if n := OptionalInt(v); n != nil {
			return n
		}
	}
	return nil
}

func flatExt(value any) *string {
	text := OptionalText(value)
	if text == nil || *text == "" {
		return nil
	}
	return text
}

// songFacts folds flat HQ/SQ/Res fields and nested HQ/SQ/Res objects into a
// deduplicated resource list (search.rs SongFacts).
func songFacts(wire map[string]any) []models.AudioResource {
	var resources []models.AudioResource
	push := func(quality, hashText string, size, durationSec, bitrate *int, ext *string, privilege, payType, failure *int) {
		var hash *string
		if hashText != "" {
			h := hashText
			hash = &h
		}
		if hash == nil && size == nil && durationSec == nil && bitrate == nil && ext == nil {
			return
		}
		var durationMs, bitRateBps *int
		if durationSec != nil {
			v := *durationSec * 1000
			durationMs = &v
		}
		if bitrate != nil {
			v := *bitrate * 1000
			bitRateBps = &v
		}
		for _, r := range resources {
			if r.Quality == quality && strPtrEq(r.Hash, hash) {
				return
			}
		}
		resources = append(resources, models.AudioResource{
			Quality:     quality,
			Hash:        hash,
			SizeBytes:   size,
			DurationMs:  durationMs,
			BitRateBps:  bitRateBps,
			Extension:   ext,
			Privilege:   privilege,
			PayType:     payType,
			FailureCode: failure,
		})
	}
	push("320", WireText(wire["HQFileHash"]), OptionalInt(wire["HQFileSize"]), OptionalInt(wire["HQDuration"]),
		OptionalInt(wire["HQBitrate"]), flatExt(wire["HQExtName"]), OptionalInt(wire["HQPrivilege"]),
		OptionalInt(wire["HQPayType"]), OptionalInt(wire["HQFailProcess"]))
	push("flac", WireText(wire["SQFileHash"]), OptionalInt(wire["SQFileSize"]), OptionalInt(wire["SQDuration"]),
		OptionalInt(wire["SQBitrate"]), flatExt(wire["SQExtName"]), OptionalInt(wire["SQPrivilege"]),
		OptionalInt(wire["SQPayType"]), OptionalInt(wire["SQFailProcess"]))
	push("high", WireText(wire["ResFileHash"]), OptionalInt(wire["ResFileSize"]), OptionalInt(wire["ResDuration"]),
		OptionalInt(wire["ResBitrate"]), nil, nil, nil, nil)

	for _, pair := range [][2]string{{"320", "HQ"}, {"flac", "SQ"}, {"high", "Res"}} {
		nested := WireMap(wire[pair[1]])
		if nested == nil {
			continue
		}
		push(pair[0], WireText(nested["hash"]), OptionalInt(nested["fileSize"]), OptionalInt(nested["duration"]),
			OptionalInt(nested["bitRate"]), OptionalText(nested["extName"]), OptionalInt(nested["privilege"]),
			OptionalInt(nested["payType"]), OptionalInt(nested["failProcess"]))
	}
	if resources == nil {
		resources = []models.AudioResource{}
	}
	return resources
}

func strPtrEq(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func searchPageParams(q SearchQuery) map[string]string {
	return map[string]string{
		"keyword":      q.Keyword,
		"page":         itoa(q.Page),
		"pagesize":     itoa(q.PageSize),
		"platform":     "AndroidFilter",
		"iscorrection": "1",
	}
}

func searchBranch(ctx context.Context, s *Session, q SearchQuery, path string, extra map[string]string) (Envelope, error) {
	if err := q.Validate(); err != nil {
		return Envelope{}, err
	}
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return Envelope{}, err
	}
	params := searchPageParams(q)
	for k, v := range extra {
		params[k] = v
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   path,
		Router: "complexsearch.kugou.com",
		Method: "GET",
		Params: params,
	}, false, false)
	if err != nil {
		return Envelope{}, err
	}
	return DecodeBusinessEnvelope(resp.Bytes, "搜索")
}

func convertSearchPage[T any](env Envelope, convert func(any) (T, error)) (models.Page[T], error) {
	page := WireMap(env.Data)
	if page == nil {
		return models.Page[T]{}, client.NewAPIError(client.KindDecode, "搜索响应 data 不是 object")
	}
	items, err := WireList(page["lists"], "lists")
	if err != nil {
		return models.Page[T]{}, err
	}
	out := make([]T, 0, len(items))
	for _, raw := range items {
		item, err := convert(raw)
		if err != nil {
			return models.Page[T]{}, err
		}
		out = append(out, item)
	}
	return models.Page[T]{
		Page:     OptionalInt(page["page"]),
		PageSize: OptionalInt(page["pagesize"]),
		Total:    OptionalInt(page["total"]),
		Items:    out,
	}, nil
}

func searchSingers(raw any) ([]models.ArtistRef, error) {
	items, err := WireList(raw, "singers")
	if err != nil {
		return nil, err
	}
	out := make([]models.ArtistRef, 0, len(items))
	for _, item := range items {
		m, err := RequiredWireMap(item, "歌手项")
		if err != nil {
			return nil, client.NewAPIError(client.KindDecode, "搜索结果歌手项不是 object")
		}
		out = append(out, models.ArtistRef{ID: OptionalInt(m["id"]), Name: WireText(m["name"])})
	}
	return out, nil
}

// SearchAlbums is GET /v1/search/album.
func SearchAlbums(ctx context.Context, s *Session, q SearchQuery) (models.Page[models.AlbumSummary], error) {
	env, err := searchBranch(ctx, s, q, "/v1/search/album", map[string]string{
		"clientver": "201", "category": "1", "sorttype": "0", "searchsong": "0",
	})
	if err != nil {
		return models.Page[models.AlbumSummary]{}, err
	}
	return convertSearchPage(env, func(raw any) (models.AlbumSummary, error) {
		wire, err := RequiredWireMap(raw, "专辑项")
		if err != nil {
			return models.AlbumSummary{}, client.NewAPIError(client.KindDecode, "搜索结果项不是 object")
		}
		singers, err := searchSingers(wire["singers"])
		if err != nil {
			return models.AlbumSummary{}, err
		}
		return models.AlbumSummary{
			ID:          OptionalInt(wire["albumid"]),
			Title:       WireText(wire["albumname"]),
			Artists:     singers,
			CoverURL:    cover240(WireText(wire["img"])),
			SongCount:   OptionalInt(wire["songcount"]),
			PublishedAt: WireText(wire["publish_time"]),
		}, nil
	})
}

// SearchArtists is GET /v1/search/author.
func SearchArtists(ctx context.Context, s *Session, q SearchQuery) (models.Page[models.ArtistSummary], error) {
	env, err := searchBranch(ctx, s, q, "/v1/search/author", map[string]string{
		"albumhide": "0", "nocollect": "0",
	})
	if err != nil {
		return models.Page[models.ArtistSummary]{}, err
	}
	return convertSearchPage(env, func(raw any) (models.ArtistSummary, error) {
		wire, err := RequiredWireMap(raw, "歌手项")
		if err != nil {
			return models.ArtistSummary{}, client.NewAPIError(client.KindDecode, "搜索结果项不是 object")
		}
		// Author avatar is not passed through cover_url placeholder replacement.
		return models.ArtistSummary{
			ID:         OptionalInt(wire["AuthorId"]),
			Name:       WireText(wire["AuthorName"]),
			AvatarURL:  WireText(wire["Avatar"]),
			AlbumCount: OptionalInt(wire["AlbumCount"]),
			SongCount:  OptionalInt(wire["AudioCount"]),
			Fans:       OptionalInt(wire["FansNum"]),
		}, nil
	})
}

// SearchPlaylists is GET /v1/search/special.
func SearchPlaylists(ctx context.Context, s *Session, q SearchQuery) (models.Page[models.PlaylistSummary], error) {
	env, err := searchBranch(ctx, s, q, "/v1/search/special", map[string]string{
		"albumhide": "0", "nocollect": "0",
	})
	if err != nil {
		return models.Page[models.PlaylistSummary]{}, err
	}
	return convertSearchPage(env, func(raw any) (models.PlaylistSummary, error) {
		wire, err := RequiredWireMap(raw, "歌单项")
		if err != nil {
			return models.PlaylistSummary{}, client.NewAPIError(client.KindDecode, "搜索结果项不是 object")
		}
		var playCount *int
		if text := WireText(wire["play_count"]); !strings.HasPrefix(text, "-") {
			playCount = OptionalInt(text)
		}
		return models.PlaylistSummary{
			ID:          OptionalInt(wire["specialid"]),
			GlobalID:    WireText(wire["gid"]),
			Title:       WireText(wire["specialname"]),
			CreatorID:   WireText(wire["suid"]),
			CreatorName: WireText(wire["nickname"]),
			CoverURL:    WireText(wire["img"]),
			SongCount:   OptionalInt(wire["song_count"]),
			PlayCount:   playCount,
		}, nil
	})
}

// SearchLyrics is GET /v1/search/lyric.
func SearchLyrics(ctx context.Context, s *Session, q SearchQuery) (models.Page[models.LyricHit], error) {
	env, err := searchBranch(ctx, s, q, "/v1/search/lyric", map[string]string{
		"albumhide": "0", "nocollect": "0",
	})
	if err != nil {
		return models.Page[models.LyricHit]{}, err
	}
	return convertSearchPage(env, func(raw any) (models.LyricHit, error) {
		wire, err := RequiredWireMap(raw, "歌词命中项")
		if err != nil {
			return models.LyricHit{}, client.NewAPIError(client.KindDecode, "搜索结果项不是 object")
		}
		singers, err := searchSingers(wire["Singers"])
		if err != nil {
			return models.LyricHit{}, err
		}
		duration := OptionalInt(wire["TimeLength"])
		var durationMs *int
		if duration != nil {
			v := *duration * 1000
			durationMs = &v
		}
		song := models.Song{
			ID:         WireText(wire["MixSongID"]),
			Hash:       WireText(wire["FileHash"]),
			Title:      WireText(wire["SongName"]),
			Artists:    singers,
			AlbumID:    WireText(wire["AlbumID"]),
			AlbumTitle: "",
			DurationMs: durationMs,
			CoverURL:   cover240(WireText(wire["Image"])),
			Privilege:  firstInt(wire["AlbumPrivilege"], wire["Privilege"]),
			Resources:  songFacts(wire),
		}
		return models.LyricHit{
			Song:    song,
			LyricID: OptionalInt(wire["LyricID"]),
			Excerpt: WireText(wire["Lyric"]),
		}, nil
	})
}
