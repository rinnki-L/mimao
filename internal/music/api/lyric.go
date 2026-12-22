package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

const (
	lyricStatusOK          = 200
	lyricContentByteLimit  = 4 * 1024 * 1024
)

// LyricDownloadQuery requires both id and accesskey (lyric.rs Query).
type LyricDownloadQuery struct {
	ID        string
	Accesskey string
}

func (q LyricDownloadQuery) Validate() error {
	if q.ID == "" || q.Accesskey == "" {
		return client.NewAPIError(client.KindInput, "歌词标识不完整")
	}
	return nil
}

// FetchLyricDownload is GET /download on lyrics.kugou.com. The content is
// returned as base64 text; decoding is the lyric parser's responsibility.
func FetchLyricDownload(ctx context.Context, s *Session, q LyricDownloadQuery) (models.LyricDownload, error) {
	if err := q.Validate(); err != nil {
		return models.LyricDownload{}, err
	}
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.LyricDownload{}, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginLyrics,
		Path:   "/download",
		Method: "GET",
		Params: map[string]string{
			"ver":       "1",
			"client":    "android",
			"id":        q.ID,
			"accesskey": q.Accesskey,
			"fmt":       "krc",
			"charset":   "utf8",
		},
	}, false, false)
	if err != nil {
		return models.LyricDownload{}, err
	}
	return convertLyricDownload(resp.Bytes)
}

func convertLyricDownload(data []byte) (models.LyricDownload, error) {
	root, err := DecodeRoot(data)
	if err != nil {
		return models.LyricDownload{}, err
	}
	status, err1 := RequiredScalarInt(root["status"], "status")
	errorCode, err2 := RequiredScalarInt(root["error_code"], "error_code")
	contentType, err3 := RequiredScalarInt(root["contenttype"], "contenttype")
	if err1 != nil || err2 != nil || err3 != nil {
		// decode_envelope recovery: error_code != 0 → business(code),
		// else status == 0 → business(0), else keep decode error.
		if code := OptionalInt(root["error_code"]); code != nil && *code != 0 {
			return models.LyricDownload{}, client.NewAPIErrorWithCode(client.KindBusiness, "歌词获取失败", *code)
		}
		if statusCode := OptionalInt(root["status"]); statusCode != nil && *statusCode == 0 {
			return models.LyricDownload{}, client.NewAPIErrorWithCode(client.KindBusiness, "歌词获取失败", 0)
		}
		if err1 != nil {
			return models.LyricDownload{}, err1
		}
		if err2 != nil {
			return models.LyricDownload{}, err2
		}
		return models.LyricDownload{}, err3
	}
	if status != lyricStatusOK || errorCode != 0 {
		return models.LyricDownload{}, client.NewAPIErrorWithCode(client.KindBusiness, "歌词获取失败", errorCode)
	}
	var format string
	switch contentType {
	case 0:
		format = "krc"
	case 1:
		format = "lrc"
	case 2:
		format = "text"
	default:
		return models.LyricDownload{}, client.NewAPIError(client.KindUnsupported, "暂不支持此歌词编码")
	}
	content := WireText(root["content"])
	if len(content) > lyricContentByteLimit {
		return models.LyricDownload{}, client.NewAPIError(client.KindLimit, "接口资源超过解码内存预算")
	}
	return models.LyricDownload{Format: format, Encoding: "base64", Content: content}, nil
}
