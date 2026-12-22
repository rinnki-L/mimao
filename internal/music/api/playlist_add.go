package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// playlistAddBody preserves declaration order of the upstream Rust struct.
type playlistAddBody struct {
	UserID           int    `json:"userid"`
	Token            string `json:"token"`
	TotalVer         int    `json:"total_ver"`
	Name             string `json:"name"`
	Type             int    `json:"type"`
	Source           int    `json:"source"`
	IsPri            int    `json:"is_pri"`
	ListCreateUserID *int   `json:"list_create_userid,omitempty"`
	ListCreateListID *int   `json:"list_create_listid,omitempty"`
	ListCreateGID    string `json:"list_create_gid"`
	FromShupinMV     int    `json:"from_shupinmv"`
}

// FetchPlaylistAdd creates a cloud playlist or collects a public one via
// POST /cloudlist.service/v5/add_list (gateway, no router).
func FetchPlaylistAdd(ctx context.Context, s *Session, q models.PlaylistAddQuery) (models.PlaylistChange, error) {
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.PlaylistChange{}, err
	}
	if err := RequireAccount(id); err != nil {
		return models.PlaylistChange{}, err
	}
	if err := validateCloudListText(q.Title, 1024, false); err != nil {
		return models.PlaylistChange{}, err
	}
	seconds := cloudListUnixSeconds(s)
	body := playlistAddBody{
		UserID:       id.UserID,
		Token:        id.Token,
		Name:         q.Title,
		Type:         0,
		Source:       1,
		IsPri:        boolToInt(q.IsPrivate),
		FromShupinMV: 0,
	}
	var params map[string]string
	if c := q.Collection; c != nil {
		if err := validateCloudListID(c.CreatorListID); err != nil {
			return models.PlaylistChange{}, err
		}
		body.Type = 1
		body.IsPri = 0
		body.Source = c.Source
		body.ListCreateListID = &c.CreatorListID
		body.ListCreateUserID = c.CreatorID
		body.ListCreateGID = c.CreatorGlobalID
		params = map[string]string{}
	} else {
		params = cloudListWriteParams(id, seconds)
	}
	encoded, err := jsonMarshalOrdered(body)
	if err != nil {
		return models.PlaylistChange{}, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/cloudlist.service/v5/add_list",
		Method: "POST",
		Params: params,
		Body:   encoded,
	}, false, false)
	if err != nil {
		return models.PlaylistChange{}, err
	}
	data, err := decodeCloudListData(resp.Bytes)
	if err != nil {
		return models.PlaylistChange{}, err
	}
	return convertPlaylistChange(data), nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
