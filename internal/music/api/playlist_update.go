package api

import (
	"context"
	"strings"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// ValidatePlaylistUpdateQuery validates playlist_update inputs in upstream order.
func ValidatePlaylistUpdateQuery(q models.PlaylistUpdateQuery) error {
	if err := validateCloudListID(q.CloudListID); err != nil {
		return err
	}
	if err := validateCloudListText(q.Description, 16384, true); err != nil {
		return err
	}
	if err := validateCloudListText(q.Tags, 4096, true); err != nil {
		return err
	}
	if q.Title != nil {
		if err := validateCloudListText(*q.Title, 1024, false); err != nil {
			return err
		}
	}
	if q.CoverReference != nil {
		const prefix = "custom/"
		if !strings.HasPrefix(*q.CoverReference, prefix) ||
			!isValidCoverFileName(strings.TrimPrefix(*q.CoverReference, prefix)) {
			return client.NewAPIError(client.KindInput, "封面引用无效")
		}
	}
	return nil
}

// FetchPlaylistUpdate edits cloud playlist metadata via POST /v1/modify_list
// (cloudlist::encrypted, AES-128 envelope + cloud mode).
func FetchPlaylistUpdate(ctx context.Context, s *Session, q models.PlaylistUpdateQuery, seed string) (models.PlaylistChange, error) {
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.PlaylistChange{}, err
	}
	if err := RequireAccount(id); err != nil {
		return models.PlaylistChange{}, err
	}
	if err := ValidatePlaylistUpdateQuery(q); err != nil {
		return models.PlaylistChange{}, err
	}
	body := map[string]any{
		"listid":    q.CloudListID,
		"total_ver": q.TotalRevision,
		"type":      q.Kind.Wire(),
		"sort":      q.SortIndex,
		"intro":     q.Description,
		"tags":      q.Tags,
	}
	if q.Title != nil {
		body["name"] = *q.Title
	}
	if q.CoverReference != nil {
		body["pic"] = *q.CoverReference
	}
	plain, err := cloudListEncrypted(ctx, s, id, "/v1/modify_list", body, seed)
	if err != nil {
		return models.PlaylistChange{}, err
	}
	data, err := decodeCloudListData(plain)
	if err != nil {
		return models.PlaylistChange{}, err
	}
	return convertPlaylistChange(data), nil
}
