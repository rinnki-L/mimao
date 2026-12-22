package api

import (
	"context"
	"strings"

	"github.com/rinnki-L/mimao/internal/music/client"
)

// SongAuthorization is the song-level authorization (tracker auth + open_time).
type SongAuthorization struct {
	Authorization string
	OpensAt       int
}

// SongAuthorize is GET /v1/authorization (gateway + x-router=trackercdngz.kugou.com).
// Five explicit parameters, clientver=11561, lowercase hash.
func SongAuthorize(
	ctx context.Context,
	c *client.Client,
	id client.Identity,
	hash string,
	songID int,
	auth string,
) (SongAuthorization, error) {
	params := map[string]string{
		"module_id":      "51",
		"album_audio_id": itoa(songID),
		"clientver":      "11561",
		"hash":           strings.ToLower(hash),
	}
	params["authorization"] = auth
	resp, err := c.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/v1/authorization",
		Router: "trackercdngz.kugou.com",
		Method: "GET",
		Params: params,
	}, false, false)
	if err != nil {
		return SongAuthorization{}, err
	}
	return convertSongAuthorization(resp.Bytes)
}

func convertSongAuthorization(data []byte) (SongAuthorization, error) {
	env, err := DecodeBusinessEnvelope(data, "歌曲授权")
	if err != nil {
		return SongAuthorization{}, err
	}
	wire, err := RequiredWireMap(env.Data, "data")
	if err != nil {
		return SongAuthorization{}, client.NewAPIError(client.KindDecode, "歌曲授权响应 data 不是 object")
	}
	auth := WireText(wire["auth"])
	if auth == "" {
		return SongAuthorization{}, client.NewAPIError(client.KindAuthentication, "无法取得歌曲授权")
	}
	opensAt, err := RequiredScalarInt(wire["open_time"], "open_time")
	if err != nil {
		return SongAuthorization{}, err
	}
	return SongAuthorization{Authorization: auth, OpensAt: opensAt}, nil
}
