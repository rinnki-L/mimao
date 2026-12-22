package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// FetchPlaylistTracksAdd adds 1..300 tracks to a cloud playlist via
// POST /cloudlist.service/v6/add_song (gateway, no router).
func FetchPlaylistTracksAdd(ctx context.Context, s *Session, q models.PlaylistTracksAddQuery) (models.CloudTrackChange, error) {
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.CloudTrackChange{}, err
	}
	if err := RequireAccount(id); err != nil {
		return models.CloudTrackChange{}, err
	}
	if err := validateCloudListID(q.CloudListID); err != nil {
		return models.CloudTrackChange{}, err
	}
	if len(q.Tracks) == 0 || len(q.Tracks) > 300 {
		return models.CloudTrackChange{}, client.NewAPIError(client.KindInput, "加歌数量无效")
	}
	data := make([]any, 0, len(q.Tracks))
	for _, track := range q.Tracks {
		if err := validateCloudListText(track.Title, 4096, false); err != nil {
			return models.CloudTrackChange{}, err
		}
		if err := validateTrackHash(track.Hash); err != nil {
			return models.CloudTrackChange{}, err
		}
		data = append(data, map[string]any{
			"number":     1,
			"name":       track.Title,
			"hash":       track.Hash,
			"size":       0,
			"sort":       0,
			"timelen":    0,
			"bitrate":    0,
			"album_id":   track.AlbumID,
			"mixsongid":  track.SongID,
		})
	}
	body, err := EncodeJSONBody(map[string]any{
		"userid":       id.UserID,
		"token":        id.Token,
		"listid":       q.CloudListID,
		"list_ver":     0,
		"type":         0,
		"slow_upload":  1,
		"scene":        "false;null",
		"data":         data,
	})
	if err != nil {
		return models.CloudTrackChange{}, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/cloudlist.service/v6/add_song",
		Method: "POST",
		Params: cloudListWriteParams(id, cloudListUnixSeconds(s)),
		Body:   body,
	}, false, false)
	if err != nil {
		return models.CloudTrackChange{}, err
	}
	root, err := decodeCloudListData(resp.Bytes)
	if err != nil {
		return models.CloudTrackChange{}, err
	}
	return convertCloudTrackChange(root), nil
}

func validateTrackHash(hash string) error {
	if len(hash) != 32 {
		return client.NewAPIError(client.KindInput, "歌曲 hash 无效")
	}
	for i := 0; i < len(hash); i++ {
		c := hash[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return client.NewAPIError(client.KindInput, "歌曲 hash 无效")
		}
	}
	return nil
}
