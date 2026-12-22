package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// FetchPlaylistTracksDel removes file IDs from a cloud playlist via
// POST /v4/delete_songs. File IDs must come from a fresh playlist read,
// never from mixsongid (upstream comment).
func FetchPlaylistTracksDel(ctx context.Context, s *Session, q models.PlaylistTracksDelQuery) (models.CloudTrackChange, error) {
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
	if len(q.FileIDs) == 0 || len(q.FileIDs) > 300 {
		return models.CloudTrackChange{}, client.NewAPIError(client.KindInput, "删歌数量无效")
	}
	seen := map[int]bool{}
	data := make([]any, 0, len(q.FileIDs))
	for _, fileID := range q.FileIDs {
		if err := validateCloudListID(fileID); err != nil {
			return models.CloudTrackChange{}, err
		}
		if seen[fileID] {
			return models.CloudTrackChange{}, client.NewAPIError(client.KindInput, "文件 ID 重复")
		}
		seen[fileID] = true
		data = append(data, map[string]any{"fileid": fileID})
	}
	body, err := EncodeJSONBody(map[string]any{
		"userid":   id.UserID,
		"token":    id.Token,
		"listid":   q.CloudListID,
		"list_ver": 0,
		"type":     0,
		"data":     data,
	})
	if err != nil {
		return models.CloudTrackChange{}, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/v4/delete_songs",
		Router: "cloudlist.service.kugou.com",
		Method: "POST",
		Params: map[string]string{},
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
