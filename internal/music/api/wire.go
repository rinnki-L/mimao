// Package api implements the Kugou endpoints, one endpoint per file, aligned
// with lib/music/api/ parameter-by-parameter (no "convenience" deviations).
package api

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/rinnki-L/mimao/internal/music/client"
)

func md5Hex(data []byte) string {
	sum := md5.Sum(data)
	return hex.EncodeToString(sum[:])
}

func md5HexString(s string) string { return md5Hex([]byte(s)) }

// ErrorCodeAuthenticationExpired is the universal login-expired code.
const ErrorCodeAuthenticationExpired = 20018

// ErrorCodeUserVerifyLoginRequired is the user_verify login-required code.
const ErrorCodeUserVerifyLoginRequired = 35005

// Envelope is {status, error_code, data}.
type Envelope struct {
	Status    int
	ErrorCode int
	Data      any
}

// ParseWireJSON decodes JSON with exact number preservation (json.Number).
func ParseWireJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, client.NewAPIError(client.KindDecode, "响应不是合法 JSON")
	}
	return v, nil
}

// WireMap returns a map when value is a JSON object.
func WireMap(value any) map[string]any {
	if m, ok := value.(map[string]any); ok {
		return m
	}
	return nil
}

// RequiredWireMap requires a JSON object.
func RequiredWireMap(value any, field string) (map[string]any, error) {
	m := WireMap(value)
	if m == nil {
		return nil, client.NewAPIError(client.KindDecode, "响应字段 "+field+" 不是 object")
	}
	return m, nil
}

// OptionalInt accepts a number or numeric string (including json.Number).
func OptionalInt(value any) *int {
	switch v := value.(type) {
	case nil:
		return nil
	case int:
		return &v
	case int64:
		i := int(v)
		return &i
	case float64:
		if v != v || v < -9e18 || v > 9e18 || v != float64(int64(v)) {
			return nil
		}
		i := int(v)
		return &i
	case json.Number:
		if n, err := strconv.ParseInt(v.String(), 10, 64); err == nil {
			i := int(n)
			return &i
		}
		if f, err := strconv.ParseFloat(v.String(), 64); err == nil && f == float64(int64(f)) {
			i := int(f)
			return &i
		}
		return nil
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return nil
		}
		i := int(n)
		return &i
	default:
		return nil
	}
}

// RequiredScalarInt is like OptionalInt but rejects missing/non-scalar values.
func RequiredScalarInt(value any, field string) (int, error) {
	parsed := OptionalInt(value)
	if parsed == nil {
		return 0, client.NewAPIError(client.KindDecode, "响应字段 "+field+" 缺失或不是标量数字")
	}
	return *parsed, nil
}

// WireText converts a string or number to text; bool and composite become "".
func WireText(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	default:
		return ""
	}
}

// OptionalText converts null → nil, string/number → text, bool/composite → nil.
func OptionalText(value any) *string {
	switch value.(type) {
	case nil, bool, map[string]any, []any:
		return nil
	default:
		text := WireText(value)
		return &text
	}
}

// OptionalFloat accepts a number or numeric string.
func OptionalFloat(value any) *float64 {
	switch v := value.(type) {
	case float64:
		return &v
	case float32:
		f := float64(v)
		return &f
	case int:
		f := float64(v)
		return &f
	case json.Number:
		f, err := strconv.ParseFloat(v.String(), 64)
		if err != nil {
			return nil
		}
		return &f
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return nil
		}
		return &f
	default:
		return nil
	}
}

// WireList accepts null → [], [] → as-is, {} → [], anything else → decode error.
func WireList(value any, field string) ([]any, error) {
	switch v := value.(type) {
	case nil:
		return nil, nil
	case []any:
		return v, nil
	case map[string]any:
		if len(v) == 0 {
			return nil, nil
		}
	}
	return nil, client.NewAPIError(client.KindDecode, "响应字段 "+field+" 不是数组")
}

// OptionalBool maps 0→false, 1→true, otherwise nil.
func OptionalBool(value any) *bool {
	n := OptionalInt(value)
	if n == nil || (*n != 0 && *n != 1) {
		return nil
	}
	b := *n == 1
	return &b
}

// CoverURL resolves the {size} placeholder in a cover template.
func CoverURL(template string, size int) string {
	return strings.ReplaceAll(template, "{size}", strconv.Itoa(size))
}

func itoa(v int) string { return strconv.Itoa(v) }

// StringList decodes a wire array of scalar strings/numbers.
func StringList(value any, field string) ([]string, error) {
	items, err := WireList(value, field)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text := OptionalText(item)
		if text == nil {
			return nil, client.NewAPIError(client.KindDecode, "响应字段 "+field+" 含非文本项")
		}
		out = append(out, *text)
	}
	return out, nil
}

// EncodeJSONBody encodes a request body with sorted keys (serde_json BTreeMap).
func EncodeJSONBody(value any) ([]byte, error) {
	return client.SortedJSON(value)
}

// jsonMarshalOrdered encodes a struct preserving its field declaration order,
// matching upstream Rust structs whose serialization order is not BTreeMap.
func jsonMarshalOrdered(value any) ([]byte, error) {
	return json.Marshal(value)
}

// DecodeRoot parses a JSON object and applies the authentication-expiration
// mapping before endpoint-specific field decoding.
func DecodeRoot(bytes []byte) (map[string]any, error) {
	value, err := ParseWireJSON(bytes)
	if err != nil {
		return nil, err
	}
	root := WireMap(value)
	if root == nil {
		return nil, client.NewAPIError(client.KindDecode, "响应信封不是 JSON object")
	}
	msg, _ := root["msg"].(string)
	if OptionalInt(root["error_code"]) != nil && *OptionalInt(root["error_code"]) == ErrorCodeAuthenticationExpired ||
		strings.Contains(msg, "登录已过期") {
		return nil, client.NewAPIError(client.KindAuthentication, "登录已过期，请重新登录酷狗账号")
	}
	return root, nil
}

// DecodeEnvelopeWithFields decodes an envelope with configurable status/error
// keys and authentication-expiration mapping.
func DecodeEnvelopeWithFields(
	data []byte,
	statusKey, errorCodeKey string,
	mapAuthExpired, errorCodeRequired bool,
) (Envelope, error) {
	root, err := DecodeRoot(data)
	if err != nil {
		return Envelope{}, err
	}
	if mapAuthExpired {
		// Only error_code (not errcode aliases) participates in 20018 mapping.
		if errorCodeKey == "error_code" && errorCodeRequired &&
			OptionalInt(root["error_code"]) != nil && *OptionalInt(root["error_code"]) == ErrorCodeAuthenticationExpired {
			return Envelope{}, client.NewAPIError(client.KindAuthentication, "登录已过期，请重新登录酷狗账号")
		}
	}
	status, err := RequiredScalarInt(root[statusKey], statusKey)
	if err != nil {
		return Envelope{}, err
	}
	code := 0
	if errorCodeRequired || root[errorCodeKey] != nil {
		code, err = RequiredScalarInt(root[errorCodeKey], errorCodeKey)
		if err != nil {
			return Envelope{}, err
		}
	}
	return Envelope{Status: status, ErrorCode: code, Data: root["data"]}, nil
}

// DecodeEnvelope decodes the standard {status, error_code, data} envelope.
func DecodeEnvelope(data []byte) (Envelope, error) {
	return DecodeEnvelopeWithFields(data, "status", "error_code", true, true)
}

// DecodeEnvelopeErrcode decodes the {status, errcode, data} variant.
func DecodeEnvelopeErrcode(data []byte) (Envelope, error) {
	return DecodeEnvelopeWithFields(data, "status", "errcode", true, true)
}

// EnsureBusinessSuccess enforces status==1 && error_code==0.
func EnsureBusinessSuccess(status, errorCode int, context string) error {
	if status == 1 && errorCode == 0 {
		return nil
	}
	suffix := ""
	if context != "" {
		suffix = "（" + context + "）"
	}
	return client.NewAPIErrorWithCode(client.KindBusiness,
		"音乐服务返回失败"+suffix+"（status="+strconv.Itoa(status)+"）", errorCode)
}

// DecodeBusinessEnvelope decodes and checks the standard business envelope.
func DecodeBusinessEnvelope(data []byte, context string) (Envelope, error) {
	env, err := DecodeEnvelope(data)
	if err != nil {
		return Envelope{}, err
	}
	if err := EnsureBusinessSuccess(env.Status, env.ErrorCode, context); err != nil {
		return Envelope{}, err
	}
	return env, nil
}
