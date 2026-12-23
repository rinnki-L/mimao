package api

import (
	"context"
	"strings"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// VerifyInfoQuery carries the event_id.
type VerifyInfoQuery struct{ EventID string }

func (q VerifyInfoQuery) Validate() error {
	if strings.TrimSpace(q.EventID) == "" || len(q.EventID) > 4096 {
		return client.NewAPIError(client.KindInput, "验证事件无效")
	}
	return nil
}

// FetchVerifyInfo is POST /verifyservice/v3/get_verify_info
// (gateway, no router, normal signed path).
func FetchVerifyInfo(ctx context.Context, s *Session, q VerifyInfoQuery) (models.VerificationConfiguration, error) {
	if err := q.Validate(); err != nil {
		return models.VerificationConfiguration{}, err
	}
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.VerificationConfiguration{}, err
	}
	body, err := EncodeJSONBody(map[string]any{
		"edt":     "",
		"eventid": q.EventID,
		"i":       "",
		"platid":  2,
		"rtype":   1,
		"sid":     "",
		"userid":  id.UserID,
		"wasm":    1,
	})
	if err != nil {
		return models.VerificationConfiguration{}, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/verifyservice/v3/get_verify_info",
		Method: "POST",
		Body:   body,
	}, false, false)
	if err != nil {
		return models.VerificationConfiguration{}, err
	}
	return convertVerifyInfo(resp.Bytes)
}

func convertVerifyInfo(data []byte) (models.VerificationConfiguration, error) {
	env, err := DecodeBusinessEnvelope(data, "验证配置")
	if err != nil {
		return models.VerificationConfiguration{}, err
	}
	wire, err := RequiredWireMap(env.Data, "data")
	if err != nil {
		return models.VerificationConfiguration{}, err
	}
	if v, ok := wire["show"]; ok && WireMap(v) == nil {
		return models.VerificationConfiguration{}, client.NewAPIError(client.KindDecode, "响应字段 show 不是 object")
	}
	for _, extKey := range []string{"verify_info", "extinfo"} {
		if v, ok := wire[extKey]; ok && WireMap(v) == nil {
			return models.VerificationConfiguration{}, client.NewAPIError(client.KindDecode,
				"响应字段 "+extKey+" 不是 object")
		}
	}
	var types []int
	if raw, ok := wire["v_type_list"]; ok && raw != nil {
		items, err := WireList(raw, "v_type_list")
		if err != nil {
			return models.VerificationConfiguration{}, err
		}
		for _, item := range items {
			n, err := RequiredScalarInt(item, "v_type_list")
			if err != nil {
				return models.VerificationConfiguration{}, err
			}
			types = append(types, n)
		}
	}
	var partnerStatus map[string]int
	if raw, ok := wire["partnerid_map"]; ok {
		m, err := RequiredWireMap(raw, "partnerid_map")
		if err != nil {
			return models.VerificationConfiguration{}, err
		}
		partnerStatus = make(map[string]int, len(m))
		for k, v := range m {
			n, err := RequiredScalarInt(v, "partnerid_map")
			if err != nil {
				return models.VerificationConfiguration{}, err
			}
			partnerStatus[k] = n
		}
	}
	var sessionID *string
	if v, ok := wire["sessionid"]; ok {
		sessionID = OptionalText(v)
	}
	var appID *int
	if v, ok := wire["txappid"]; ok {
		appID = OptionalInt(v)
	}
	return models.VerificationConfiguration{
		SessionID:      sessionID,
		AppID:          appID,
		AvailableTypes: types,
		PartnerStatus:  partnerStatus,
	}, nil
}
