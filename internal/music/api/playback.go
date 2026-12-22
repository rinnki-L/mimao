package api

import (
	"context"
	"strconv"
	"strings"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// ResolvePlayback runs the full playback chain:
// user_verify → song_auth → tracker, skipping user_verify when authorization
// is injected. On a business failure at the default higher quality it retries
// standard (128) exactly once.
func ResolvePlayback(
	ctx context.Context,
	s *Session,
	song models.Song,
	quality models.Quality,
	authorization string,
) (models.PlaybackSource, error) {
	if quality == "" {
		quality = models.QualityHigher
	}
	normalizedHash := strings.ToLower(song.Hash)
	if err := validateHash(normalizedHash); err != nil {
		return models.PlaybackSource{}, err
	}
	songID, err := strconv.Atoi(song.ID)
	if err != nil {
		// Only MixSongID is authoritative; never fall back to Audioid.
		return models.PlaybackSource{}, client.NewAPIError(client.KindInput, "曲目信息不完整")
	}
	albumID, err := strconv.Atoi(song.AlbumID)
	if err != nil {
		return models.PlaybackSource{}, client.NewAPIError(client.KindInput, "曲目信息不完整")
	}
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.PlaybackSource{}, err
	}

	userAuth := authorization
	if userAuth == "" {
		ua, err := UserVerify(ctx, s.Client, id)
		if err != nil {
			// Anonymous devices can search but user_verify returns business/35002:
			// map to actionable "请先登录" only for anonymous callers.
			if apiErr, ok := client.AsAPIError(err); ok && !id.HasAccount() && apiErr.Kind == client.KindBusiness {
				return models.PlaybackSource{}, client.NewAPIErrorWithCode(client.KindAuthentication,
					"请先登录酷狗账号后播放", codeOf(apiErr))
			}
			return models.PlaybackSource{}, err
		}
		userAuth = ua.Authorization
	}

	songAuth, err := SongAuthorize(ctx, s.Client, id, normalizedHash, songID, userAuth)
	if err != nil {
		return models.PlaybackSource{}, err
	}

	source, err := ResolveSongURL(ctx, s.Client, id, normalizedHash, albumID, songID, quality, songAuth, "")
	if err != nil {
		apiErr, ok := client.AsAPIError(err)
		if !ok || apiErr.Kind != client.KindBusiness || quality != models.QualityHigher {
			return models.PlaybackSource{}, err
		}
		return ResolveSongURL(ctx, s.Client, id, normalizedHash, albumID, songID, models.QualityStandard, songAuth, "")
	}
	return source, nil
}

func validateHash(hash string) error {
	if len(hash) != 32 {
		return client.NewAPIError(client.KindInput, "歌曲 hash 无效")
	}
	for i := 0; i < len(hash); i++ {
		c := hash[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return client.NewAPIError(client.KindInput, "歌曲 hash 无效")
		}
	}
	return nil
}

func codeOf(e *client.APIError) int {
	if e.Code != nil {
		return *e.Code
	}
	return 0
}
