package api

import (
	"context"
	"strings"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// DefaultOriginPage is the ppage_id default (song_url_auth_merge.rs).
const DefaultOriginPage = "356753938,823673182,967485191"

// ResolveSongURL is GET /tracker/v5/url on the gateway (Origin::Gateway, not
// Origin::Tracker). All protocol keys are sent explicitly.
func ResolveSongURL(
	ctx context.Context,
	c *client.Client,
	id client.Identity,
	hash string,
	albumID, songID int,
	quality models.Quality,
	songAuth SongAuthorization,
	originPage string,
) (models.PlaybackSource, error) {
	if originPage == "" {
		originPage = DefaultOriginPage
	}
	normalizedHash := strings.ToLower(hash)
	params := map[string]string{
		"album_id":       itoa(albumID),
		"area_code":      "1",
		"module":         "",
		"hash":           normalizedHash,
		"need_m":         "0",
		"ssa_flag":       "is_fromtrack",
		"version":        "11430",
		"open_time":      itoa(songAuth.OpensAt),
		"ptype":          "0",
		"need_ogg":       "1",
		"page_id":        "967177915",
		"mtype":          "0",
		"quality":        models.TrackerQuality(quality),
		"album_audio_id": itoa(songID),
		"behavior":       "play",
		"pid":            "411",
		"module_id":      "51",
		"cmd":            "26",
		"ppage_id":       originPage,
		"clientver":      "11561",
		"pidversion":     "3001",
		"cdnBackup":      "1",
		"key":            client.TrackerKey(normalizedHash, id.Mid, id.UserID),
	}
	params["auth"] = songAuth.Authorization
	resp, err := c.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/tracker/v5/url",
		Method: "GET",
		Params: params,
	}, false, false)
	if err != nil {
		return models.PlaybackSource{}, err
	}
	return convertPlaybackSource(resp.Bytes)
}

// convertPlaybackSource decodes the flat tracker root (no data envelope).
func convertPlaybackSource(data []byte) (models.PlaybackSource, error) {
	root, err := DecodeRoot(data)
	if err != nil {
		return models.PlaybackSource{}, err
	}
	status, err := RequiredScalarInt(root["status"], "status")
	if err != nil {
		return models.PlaybackSource{}, err
	}
	if status != 1 {
		// Only protocol status/code, never msg/data/URL/auth.
		var codePtr *int
		if code := OptionalInt(root["error_code"]); code != nil {
			codePtr = code
		}
		if codePtr != nil {
			return models.PlaybackSource{}, client.NewAPIErrorWithCode(client.KindBusiness,
				"音乐服务未返回播放地址", *codePtr)
		}
		return models.PlaybackSource{}, client.NewAPIError(client.KindBusiness, "音乐服务未返回播放地址")
	}
	urls, err := StringList(root["url"], "url")
	if err != nil {
		return models.PlaybackSource{}, err
	}
	if len(urls) == 0 {
		return models.PlaybackSource{}, client.NewAPIError(client.KindBusiness, "音乐服务未返回播放地址")
	}
	backups, err := StringList(root["backupUrl"], "backupUrl")
	if err != nil {
		return models.PlaybackSource{}, err
	}
	var durationMs *int
	if seconds := OptionalInt(root["timeLength"]); seconds != nil {
		v := *seconds * 1000
		durationMs = &v
	}
	return models.PlaybackSource{
		Hash:               WireText(root["hash"]),
		URLs:               urls,
		BackupURLs:         backups,
		FileSizeBytes:      OptionalInt(root["fileSize"]),
		BitRateBps:         OptionalInt(root["bitRate"]),
		DurationMs:         durationMs,
		StandardDurationMs: OptionalInt(root["std_hash_time"]), // already milliseconds
		Extension:          WireText(root["extName"]),
		FileName:           WireText(root["fileName"]),
		FileHead:           OptionalInt(root["fileHead"]),
		Loudness:           OptionalFloat(root["volume"]),
		Peak:               OptionalFloat(root["volume_peak"]),
		Gain:               OptionalFloat(root["volume_gain"]),
	}, nil
}
