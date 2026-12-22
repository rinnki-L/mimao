package api

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// cloudlist helpers shared by playlist write endpoints (util/cloudlist.rs).

func cloudListUnixSeconds(s *Session) int64 {
	if s.Client != nil && s.Client.Now != nil {
		return s.Client.Now().Unix()
	}
	return time.Now().Unix()
}

func cloudListWriteParams(id client.Identity, seconds int64) map[string]string {
	return map[string]string{
		"last_time": itoa(int(seconds)),
		"last_area": "gztx",
		"userid":    itoa(id.UserID),
		"token":     id.Token,
	}
}

var cloudListHeaders = [][2]string{
	{"Content-Type", "application/json;charset=utf-8"},
	{"kg-rc", "1"},
	{"kg-thash", "5d816a0"},
	{"kg-rec", "1"},
	{"kg-rf", "B9EDA08A64250DEFFBCADDEE00F8F25F"},
}

func validateCloudListID(value int) error {
	if value <= 0 {
		return client.NewAPIError(client.KindInput, "云歌单或文件 ID 无效")
	}
	return nil
}

func validateCloudListText(value string, limit int, allowEmpty bool) error {
	if (!allowEmpty && strings.TrimSpace(value) == "") || len(value) > limit || strings.ContainsRune(value, 0) {
		return client.NewAPIError(client.KindInput, "歌单文本参数无效")
	}
	return nil
}

// cloudListEncrypted sends an AES-128 envelope using cloud=true (no signature,
// no account defaults) and decrypts the binary response with the same seed.
func cloudListEncrypted(
	ctx context.Context,
	s *Session,
	id client.Identity,
	path string,
	body any,
	seed string,
) ([]byte, error) {
	if seed == "" {
		seed = client.RandomPlaylistSeed(nil)
	}
	envelope, err := client.NewPlaylistEnvelope(body, seed, id.UserID, id.Token)
	if err != nil {
		return nil, err
	}
	seconds := cloudListUnixSeconds(s)
	params := map[string]string{
		"clienttime": itoa(int(seconds)),
		"key":        client.CloudListKeyedTime(seconds),
	}
	params["p"] = strings.ToUpper(envelope.Portrait)
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin:  client.OriginGateway,
		Path:    path,
		Router:  "cloudlist.service.kugou.com",
		Method:  "POST",
		Params:  params,
		Body:    envelope.Body,
		Headers: cloudListHeaders,
	}, true, false)
	if err != nil {
		return nil, err
	}
	return envelope.Decrypt(resp.Bytes)
}

func decodeCloudListEnvelope(data []byte) (Envelope, error) {
	env, err := DecodeEnvelope(data)
	if err != nil {
		return Envelope{}, err
	}
	if env.Status != 1 && env.ErrorCode == 20017 {
		return Envelope{}, client.NewAPIErrorWithCode(client.KindAuthentication, "账号认证无效，请重新登录", 20017)
	}
	if err := EnsureBusinessSuccess(env.Status, env.ErrorCode, ""); err != nil {
		return Envelope{}, err
	}
	return env, nil
}

func decodeCloudListData(data []byte) (map[string]any, error) {
	env, err := decodeCloudListEnvelope(data)
	if err != nil {
		return nil, err
	}
	if env.Data == nil {
		return map[string]any{}, nil
	}
	return RequiredWireMap(env.Data, "data")
}

func convertPlaylistChange(data map[string]any) models.PlaylistChange {
	info := WireMap(data["info"])
	var change models.PlaylistChange
	change.UserID = OptionalInt(data["userid"])
	change.PreviousTotalRevision = OptionalInt(data["pre_total_ver"])
	change.TotalRevision = OptionalInt(data["total_ver"])
	change.PlaylistCount = OptionalInt(data["list_count"])
	if info != nil {
		change.CloudListID = OptionalInt(info["listid"])
		change.ProviderStatus = OptionalInt(info["status"])
		change.ResourceCode = OptionalInt(info["code"])
		if pic := WireText(info["pic"]); pic != "" {
			change.CoverURL = cover240(pic)
		}
	}
	return change
}

func convertCloudTrackChange(data map[string]any) models.CloudTrackChange {
	return models.CloudTrackChange{
		UserID:           OptionalInt(data["userid"]),
		CloudListID:      OptionalInt(data["listid"]),
		ProviderStatus:   OptionalInt(data["status"]),
		PreviousRevision: OptionalInt(data["pre_list_ver"]),
		Revision:         OptionalInt(data["list_ver"]),
		SongCount:        OptionalInt(data["count"]),
	}
}

func isValidCoverFileName(name string) bool {
	if name == "" || len(name) > 128 || strings.ContainsAny(name, "/\\") {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return utf8.ValidString(name)
}
