package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

const albumDetailFields = "album_id,album_name,publish_date,sizable_cover,intro,language,is_publish," +
	"heat,type,quality,authors,exclusive,author_name,trans_param,publish_company"

// albumDetailBody preserves the upstream struct declaration order.
type albumDetailBody struct {
	Data   []map[string]string `json:"data"`
	IsBuy  int                 `json:"is_buy"`
	Fields string              `json:"fields"`
}

// FetchAlbumDetail is POST /kmr/v2/albums
// (gateway + x-router=openapi.kugou.com, kg-tid=255). Returns nil when absent.
func FetchAlbumDetail(ctx context.Context, s *Session, id int) (*models.AlbumDetail, error) {
	identity, err := s.EnsureDevice(ctx)
	if err != nil {
		return nil, err
	}
	body, err := jsonMarshalOrdered(albumDetailBody{
		Data:   []map[string]string{{"album_id": itoa(id)}},
		IsBuy:  0,
		Fields: albumDetailFields,
	})
	if err != nil {
		return nil, err
	}
	resp, err := s.Client.SendEndpoint(ctx, identity, client.Endpoint{
		Origin:  client.OriginGateway,
		Path:    "/kmr/v2/albums",
		Router:  "openapi.kugou.com",
		Method:  "POST",
		Body:    body,
		Headers: [][2]string{{"kg-tid", "255"}},
	}, false, false)
	if err != nil {
		return nil, err
	}
	return convertAlbumDetail(resp.Bytes)
}

func convertAlbumDetail(data []byte) (*models.AlbumDetail, error) {
	env, err := DecodeBusinessEnvelope(data, "专辑详情")
	if err != nil {
		return nil, err
	}
	items, err := WireList(env.Data, "data")
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	wire, err := RequiredWireMap(items[0], "专辑详情条目")
	if err != nil {
		return nil, client.NewAPIError(client.KindDecode, "专辑详情条目不是 object")
	}
	if len(wire) == 0 {
		return nil, nil
	}
	authors, err := WireList(wire["authors"], "authors")
	if err != nil {
		return nil, err
	}
	refs := make([]models.ArtistRef, 0, len(authors))
	for _, raw := range authors {
		m, err := RequiredWireMap(raw, "专辑作者")
		if err != nil {
			return nil, client.NewAPIError(client.KindDecode, "专辑作者条目不是 object")
		}
		refs = append(refs, models.ArtistRef{ID: parseUnsignedText(WireText(m["author_id"])), Name: WireText(m["author_name"])})
	}
	return &models.AlbumDetail{
		ID:          parseUnsignedText(WireText(wire["album_id"])),
		Title:       WireText(wire["album_name"]),
		Artists:     refs,
		CoverURL:    cover240(WireText(wire["sizable_cover"])),
		PublishedAt: WireText(wire["publish_date"]),
		Publisher:   WireText(wire["publish_company"]),
		Description: WireText(wire["intro"]),
		Language:    WireText(wire["language"]),
		Category:    WireText(wire["type"]),
		Heat:        parseUnsignedText(WireText(wire["heat"])),
		Quality:     parseUnsignedText(WireText(wire["quality"])),
		Exclusive:   flagText(WireText(wire["exclusive"])),
		Published:   flagText(WireText(wire["is_publish"])),
	}, nil
}

func parseUnsignedText(text string) *int {
	if text == "" {
		return nil
	}
	if text[0] == '+' {
		text = text[1:]
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return nil
		}
	}
	return OptionalInt(text)
}

func flagText(text string) *bool {
	switch text {
	case "0":
		b := false
		return &b
	case "1":
		b := true
		return &b
	default:
		return nil
	}
}
