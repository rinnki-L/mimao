package api

import (
	"context"
	"strings"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// FetchPlaylistDel deletes a cloud playlist via POST /v2/delete_list
// (gateway + x-router=cloudlist.service.kugou.com). Even type=0 playlists use
// type=1 here (upstream comment).
func FetchPlaylistDel(ctx context.Context, s *Session, q models.PlaylistDelQuery, seed string) (models.PlaylistChange, error) {
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.PlaylistChange{}, err
	}
	if err := RequireAccount(id); err != nil {
		return models.PlaylistChange{}, err
	}
	if err := validateCloudListID(q.CloudListID); err != nil {
		return models.PlaylistChange{}, err
	}
	if seed == "" {
		seed = client.RandomPlaylistSeed(nil)
	}
	envelope, err := client.NewPlaylistEnvelope(map[string]any{
		"listid":    q.CloudListID,
		"total_ver": 0,
		"type":      1,
	}, seed, id.UserID, id.Token)
	if err != nil {
		return models.PlaylistChange{}, err
	}
	seconds := cloudListUnixSeconds(s)
	params := map[string]string{
		"clienttime": itoa(int(seconds)),
		"key":        client.CloudListKeyedTime(seconds),
		"last_area":  "gztx",
		"last_time":  itoa(int(seconds)),
	}
	params["p"] = strings.ToUpper(envelope.Portrait)
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/v2/delete_list",
		Router: "cloudlist.service.kugou.com",
		Method: "POST",
		Params: params,
		Body:   envelope.Base64Body(),
	}, false, false)
	if err != nil {
		return models.PlaylistChange{}, err
	}
	plain, err := envelope.Decrypt(resp.Bytes)
	if err != nil {
		return models.PlaylistChange{}, err
	}
	data, err := decodeCloudListData(plain)
	if err != nil {
		return models.PlaylistChange{}, err
	}
	// playlist_del returns info as an array; take the first item.
	if items, err := WireList(data["info"], "info"); err == nil && len(items) > 0 {
		if first := WireMap(items[0]); first != nil {
			data["info"] = first
		}
	}
	change := convertPlaylistChange(data)
	if change.CloudListID == nil {
		listID := q.CloudListID
		change.CloudListID = &listID
	}
	return change, nil
}
