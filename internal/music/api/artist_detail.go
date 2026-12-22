package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// FetchArtistDetail is POST /kmr/v3/author
// (gateway + x-router=openapi.kugou.com, kg-tid=36). Returns nil when absent.
func FetchArtistDetail(ctx context.Context, s *Session, id int) (*models.ArtistDetail, error) {
	if id < 0 {
		return nil, client.NewAPIError(client.KindInput, "歌手 id 无效")
	}
	identity, err := s.EnsureDevice(ctx)
	if err != nil {
		return nil, err
	}
	body, err := jsonMarshalOrdered(struct {
		AuthorID int `json:"author_id"`
	}{AuthorID: id})
	if err != nil {
		return nil, err
	}
	resp, err := s.Client.SendEndpoint(ctx, identity, client.Endpoint{
		Origin:  client.OriginGateway,
		Path:    "/kmr/v3/author",
		Router:  "openapi.kugou.com",
		Method:  "POST",
		Body:    body,
		Headers: [][2]string{{"kg-tid", "36"}},
	}, false, false)
	if err != nil {
		return nil, err
	}
	return convertArtistDetail(resp.Bytes)
}

func convertArtistDetail(data []byte) (*models.ArtistDetail, error) {
	env, err := DecodeBusinessEnvelope(data, "歌手详情")
	if err != nil {
		return nil, err
	}
	if env.Data == nil {
		return nil, nil
	}
	wire, err := RequiredWireMap(env.Data, "data")
	if err != nil {
		return nil, client.NewAPIError(client.KindDecode, "歌手详情响应 data 不是 object")
	}
	if len(wire) == 0 {
		return nil, nil
	}
	intro, err := WireList(wire["long_intro"], "long_intro")
	if err != nil {
		return nil, err
	}
	var parts []string
	for _, entry := range intro {
		m, err := RequiredWireMap(entry, "long_intro")
		if err != nil {
			return nil, client.NewAPIError(client.KindDecode, "歌手详情响应 long_intro 元素不是 object")
		}
		if text := WireText(m["content"]); text != "" {
			parts = append(parts, text)
		}
	}
	description := ""
	for i, p := range parts {
		if i > 0 {
			description += "\n\n"
		}
		description += p
	}
	return &models.ArtistDetail{
		ID:          parseUnsignedText(WireText(wire["author_id"])),
		Name:        WireText(wire["author_name"]),
		AvatarURL:   cover240(WireText(wire["sizable_avatar"])),
		Description: description,
		Birthday:    WireText(wire["birthday"]),
		Fans:        OptionalInt(wire["fansnums"]),
		AlbumCount:  OptionalInt(wire["album_count"]),
		MvCount:     OptionalInt(wire["mv_count"]),
		Published:   OptionalBool(wire["is_publish"]),
	}, nil
}
