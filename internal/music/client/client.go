package client

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Origin selects the Kugou host (request.rs Origin).
type Origin string

const (
	OriginGateway      Origin = "gateway"
	OriginDeviceLogout Origin = "deviceLogout"
	OriginSumComment   Origin = "sumComment"
	OriginQrLogin      Origin = "qrLogin"
	OriginLyrics       Origin = "lyrics"
	OriginRelationUser Origin = "relationUser"
	OriginClimax       Origin = "climax"
	OriginArtistImages Origin = "artistImages"
	OriginMcloud       Origin = "mcloudService"
	OriginVideoCollect Origin = "videoCollect"
	OriginTracker      Origin = "tracker"
	OriginVerification Origin = "verification"
	OriginUserService  Origin = "userService"
	OriginRegistration Origin = "registration"
	OriginVip          Origin = "vip"
	OriginLoginRetry   Origin = "loginRetry"
)

const (
	GatewayBaseURL    = "https://gateway.kugou.com"
	DefaultUserAgent  = "Android15-1070-11083-46-0-DiscoveryDRADProtocol-wifi"
)

// OriginHost maps an Origin to its base URL (request.rs match block).
func OriginHost(o Origin) string {
	switch o {
	case OriginLyrics:
		return "https://lyrics.kugou.com"
	case OriginRelationUser:
		return "https://relationuser.kugou.com"
	case OriginClimax:
		return "https://expendablekmrcdn.kugou.com"
	case OriginArtistImages:
		return "https://expendablekmr.kugou.com"
	case OriginMcloud:
		return "https://mcloudservice.kugou.com"
	case OriginVideoCollect:
		return "https://collectservice.kugou.com"
	case OriginTracker:
		return "https://trackercdngz.kugou.com"
	case OriginVerification:
		return "https://verifyservice.kugou.com"
	case OriginUserService, OriginRegistration:
		return "https://userservice.kugou.com"
	case OriginQrLogin:
		return "https://login-user.kugou.com"
	case OriginVip:
		return "https://kugouvip.kugou.com"
	case OriginLoginRetry:
		return "https://loginserviceretry.kugou.com"
	default:
		return GatewayBaseURL
	}
}

// registrationOrder is the fixed query parameter order for registration
// endpoints (signature always last).
var registrationOrder = []string{
	"dfid", "mid", "uuid", "appid", "clientver", "clienttime", "part", "platid", "p",
}

// Endpoint describes one complete Kugou request.
type Endpoint struct {
	Origin  Origin
	Path    string
	Router  string // x-router header
	Method  string
	Params  map[string]string
	Body    []byte
	Headers [][2]string // ordered pairs; Content-Type is decided by body branch
}

// HTTPResponse is the raw byte response plus status and headers.
type HTTPResponse struct {
	Bytes      []byte
	StatusCode int
	Headers    http.Header
}

// Client is a stateless transport: identity is passed to each call.
// HTTP may be nil, in which case a default client with no redirects is used.
type Client struct {
	HTTP *http.Client
	Now  func() time.Time
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			// Rust reqwest Policy::none: redirects could leak signed params
			// and device headers to unexpected hosts.
			return http.ErrUseLastResponse
		},
	}
}

func (c *Client) unixSeconds() int64 {
	if c.Now == nil {
		return time.Now().Unix()
	}
	return c.Now().Unix()
}

// SendEndpoint performs parameter injection, signing, host selection and
// header assembly (send_endpoint in request.rs).
// cloud/clearDefaults mirror the Rust request_* variants:
// request → (false,false), request_cloud → (true,false), lyric/import → (false,true).
func (c *Client) SendEndpoint(
	ctx context.Context,
	identity Identity,
	ep Endpoint,
	cloud, clearDefaults bool,
) (*HTTPResponse, error) {
	if !identity.IsUsable() {
		return nil, IdentityNotUsableError(identity)
	}
	defaults := map[string]string{
		"appid":      "3116",
		"clientver":  "11440",
		"clienttime": strconv.FormatInt(c.unixSeconds(), 10),
		"dfid":       identity.Dfid,
		"mid":        identity.Mid,
		"uuid":       "-",
	}
	if cloud && ep.Origin != OriginVideoCollect {
		delete(defaults, "uuid")
	}
	if clearDefaults {
		defaults = map[string]string{}
	}
	injectAccount := (!cloud || ep.Origin == OriginVideoCollect) && !clearDefaults
	if injectAccount {
		if identity.Token != "" {
			defaults["token"] = identity.Token
		}
		if identity.UserID != 0 {
			defaults["userid"] = strconv.Itoa(identity.UserID)
		}
	}
	for k, v := range ep.Params {
		defaults[k] = v
	}
	if !cloud {
		var signed string
		if ep.Origin == OriginQrLogin || ep.Origin == OriginDeviceLogout || ep.Origin == OriginSumComment {
			signed = SignatureWeb(defaults, ep.Body)
		} else {
			signed = SignatureAndroid(defaults, ep.Body)
		}
		defaults["signature"] = signed
	}

	query := orderedQuery(defaults, ep.Origin)
	headers := map[string]string{
		"User-Agent": DefaultUserAgent,
		"dfid":       identity.Dfid,
		"mid":        identity.Mid,
	}
	for _, h := range ep.Headers {
		switch strings.ToLower(h[0]) {
		case "user-agent":
			headers["User-Agent"] = h[1]
		case "content-type":
			// Decided by the body branch below.
		default:
			headers[h[0]] = h[1]
		}
	}
	if clienttime, ok := defaults["clienttime"]; ok {
		headers["clienttime"] = clienttime
	}
	if ep.Router != "" {
		headers["x-router"] = ep.Router
	}
	if len(ep.Body) > 0 {
		contentType := "application/json"
		for _, h := range ep.Headers {
			if strings.ToLower(h[0]) == "content-type" {
				contentType = h[1]
			}
		}
		headers["Content-Type"] = contentType
	}
	return c.do(ctx, OriginHost(ep.Origin)+ep.Path, ep.Method, query, ep.Body, headers, false)
}

// SendRaw performs a bare request without identity defaults or signature
// (CSCC reporting, avatar/playlist cover uploads, dynamic cover).
func (c *Client) SendRaw(
	ctx context.Context,
	rawURL, method string,
	params map[string]string,
	body []byte,
	headers map[string]string,
	allowNon2xx bool,
) (*HTTPResponse, error) {
	query := url.Values{}
	for k, v := range params {
		query.Set(k, v)
	}
	return c.do(ctx, rawURL, method, query.Encode(), body, headers, allowNon2xx)
}

func (c *Client) do(
	ctx context.Context,
	rawURL, method, query string,
	body []byte,
	headers map[string]string,
	allowNon2xx bool,
) (*HTTPResponse, error) {
	target := rawURL
	if query != "" {
		separator := "?"
		if strings.Contains(target, "?") {
			separator = "&"
		}
		target += separator + query
	}
	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, NewAPIError(KindInput, "请求构造失败")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, NewAPIError(KindHTTP, "音乐服务网络请求失败")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, NewAPIError(KindHTTP, "音乐服务响应读取失败")
	}
	if !allowNon2xx && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		// Only status code and category — never echo response body (may carry credentials).
		return nil, NewAPIError(KindHTTP, fmt.Sprintf("音乐服务 HTTP 状态异常：%d", resp.StatusCode))
	}
	return &HTTPResponse{Bytes: data, StatusCode: resp.StatusCode, Headers: resp.Header}, nil
}

func orderedQuery(params map[string]string, origin Origin) string {
	if origin != OriginRegistration {
		values := url.Values{}
		for k, v := range params {
			values.Set(k, v)
		}
		return values.Encode()
	}
	var parts []string
	used := map[string]bool{}
	for _, key := range registrationOrder {
		if v, ok := params[key]; ok {
			parts = append(parts, url.QueryEscape(key)+"="+url.QueryEscape(v))
			used[key] = true
		}
	}
	remaining := make([]string, 0, len(params))
	for key := range params {
		if !used[key] && key != "signature" {
			remaining = append(remaining, key)
		}
	}
	sortStrings(remaining)
	for _, key := range remaining {
		parts = append(parts, url.QueryEscape(key)+"="+url.QueryEscape(params[key]))
	}
	if sig, ok := params["signature"]; ok {
		parts = append(parts, "signature="+url.QueryEscape(sig))
	}
	return strings.Join(parts, "&")
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
