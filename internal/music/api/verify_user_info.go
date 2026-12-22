package api

import (
	"context"
	"math/rand"
	"strings"
	"time"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// VerifyUserInfoQuery is the captcha submission input.
type VerifyUserInfoQuery struct {
	EventID    string
	VerifyType int
	Proof      string
}

func (q VerifyUserInfoQuery) Validate() error {
	if strings.TrimSpace(q.EventID) == "" || len(q.EventID) > 4096 ||
		strings.TrimSpace(q.Proof) == "" || len(q.Proof) > 16384 {
		return client.NewAPIError(client.KindInput, "验证事件或验证码无效")
	}
	if q.VerifyType != 23 && q.VerifyType != 32 {
		return client.NewAPIError(client.KindInput, "此验证类型不能提交验证码")
	}
	return nil
}

// FetchVerifyUserInfo is POST https://verifyservice.kugou.com/v4/verify_user_info
// (clientver=11510). The internal acknowledgement does not grant authorization.
// fingerprint is injectable for deterministic tests.
func FetchVerifyUserInfo(
	ctx context.Context,
	s *Session,
	q VerifyUserInfoQuery,
	fingerprint *SidedtFingerprint,
	seed string,
	r *rand.Rand,
	now func() time.Time,
) (models.VerifyAcknowledgement, error) {
	if err := q.Validate(); err != nil {
		return models.VerifyAcknowledgement{}, err
	}
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.VerifyAcknowledgement{}, err
	}
	fp := fingerprint
	if fp == nil {
		generated, err := GenerateSidedtFingerprint(id, r, now)
		if err != nil {
			return models.VerifyAcknowledgement{}, err
		}
		fp = &generated
	}
	envelopeValue := map[string]any{}
	if q.VerifyType == 32 {
		envelopeValue["code"] = q.Proof
	}
	verification, err := client.VerificationEnvelope(envelopeValue, seed)
	if err != nil {
		return models.VerifyAcknowledgement{}, err
	}
	body := map[string]any{
		"edt":     fp.EDT,
		"eventid": q.EventID,
		"i":       "",
		"params":  verification.Params,
		"pk":      verification.Portrait,
		"platid":  2,
		"sid":     fp.SID,
		"v_type":  q.VerifyType,
		"userid":  id.UserID,
		"wasm":    1,
	}
	if q.VerifyType == 32 {
		body["code"] = q.Proof
	} else {
		body["verifycode"] = q.Proof
	}
	encoded, err := EncodeJSONBody(body)
	if err != nil {
		return models.VerifyAcknowledgement{}, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginVerification,
		Path:   "/v4/verify_user_info",
		Method: "POST",
		Params: map[string]string{"clientver": "11510"},
		Body:   encoded,
	}, false, false)
	if err != nil {
		return models.VerifyAcknowledgement{}, err
	}
	return convertVerifyAcknowledgement(resp.Bytes)
}

func convertVerifyAcknowledgement(data []byte) (models.VerifyAcknowledgement, error) {
	root, err := DecodeRoot(data)
	if err != nil {
		return models.VerifyAcknowledgement{}, err
	}
	rawStatus, ok := root["status"]
	if !ok {
		return models.VerifyAcknowledgement{}, client.NewAPIError(client.KindDecode, "验证回执缺少 status")
	}
	status, err := RequiredScalarInt(rawStatus, "status")
	if err != nil {
		return models.VerifyAcknowledgement{}, err
	}
	code := 0
	for _, key := range []string{"error_code", "err_code", "errcode"} {
		if root[key] == nil {
			continue
		}
		strict, err := RequiredScalarInt(root[key], key)
		if err != nil {
			return models.VerifyAcknowledgement{}, err
		}
		code = strict
		break
	}
	if status != 1 || code != 0 {
		return models.VerifyAcknowledgement{}, client.NewAPIErrorWithCode(client.KindBusiness, "请求失败", code)
	}
	return models.VerifyAcknowledgement{Accepted: true}, nil
}
