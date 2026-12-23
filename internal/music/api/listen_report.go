package api

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"time"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

const (
	listenReportAppKey      = "LnT6xpN3khm36zse0QzvmgTZ3waWdRSA"
	listenReportGenUA       = "Android9-1070-10597-18-0-CsccGen-wifi"
	listenReportPostUA      = "Android9-1070-10597-18-0-CsccPost-wifi"
	listenReportSessionTTL  = 1800 * time.Second
	listenReportMaxSessions = 256
	listenReportZeroBlock   = "000000000000000000000000000000000000"
	listenReportEventFo3    = "3878,4320,4326,5747,5749,7229,7289,7863"
)

// ListenReportSession is the CSCC encrypted session from /v2/gen.
type ListenReportSession struct {
	Cookie     string
	Clienttime int
	Serverstr  string
	Seed       string
	ExpiresAt  time.Time
}

// ListenReportSessionCache is an instance-private in-memory session table
// (Rust client.listen_sessions: tokio::Mutex + 1800s TTL + 256 entries).
type ListenReportSessionCache struct {
	mu       sync.Mutex
	sessions map[string]ListenReportSession
}

func NewListenReportSessionCache() *ListenReportSessionCache {
	return &ListenReportSessionCache{sessions: map[string]ListenReportSession{}}
}

// Guarded serializes handshake + report so concurrent calls share initialization.
func (c *ListenReportSessionCache) Guarded(action func() error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return action()
}

func (c *ListenReportSessionCache) purgeExpired(now time.Time) {
	for k, v := range c.sessions {
		if !v.ExpiresAt.After(now) {
			delete(c.sessions, k)
		}
	}
}

func (c *ListenReportSessionCache) put(key string, value ListenReportSession) {
	if c.sessions == nil {
		c.sessions = map[string]ListenReportSession{}
	}
	if len(c.sessions) >= listenReportMaxSessions {
		var oldestKey string
		var oldest time.Time
		for k, v := range c.sessions {
			if oldestKey == "" || v.ExpiresAt.Before(oldest) {
				oldestKey = k
				oldest = v.ExpiresAt
			}
		}
		delete(c.sessions, oldestKey)
	}
	c.sessions[key] = value
}

func (c *ListenReportSessionCache) remove(key string) {
	delete(c.sessions, key)
}

func listenReportSessionKey(id client.Identity, uuid string) string {
	payload, _ := json.Marshal([]any{uuid, id.Mid, id.UserID, id.Token, id.DeviceName})
	return md5Hex(payload)
}

func normalizeListenReportUUID(id client.Identity) string {
	raw := id.UUID
	if raw == "-" || raw == "" {
		raw = id.GUID
	}
	return strings.ReplaceAll(raw, "-", "")
}

func listenReportPortraitText(uuid, seed string, milliseconds int64, deviceID string) string {
	return fmt.Sprintf("%s\t%s\t%d\t%s", uuid, seed, milliseconds, deviceID)
}

// FetchListenReport performs the CSCC three-step reporting protocol:
// /v3/qrydid → /v2/gen → /v2/post, with session caching and failure eviction.
func FetchListenReport(
	ctx context.Context,
	s *Session,
	q models.ListenReportQuery,
	cache *ListenReportSessionCache,
	clock func() time.Time,
	r *rand.Rand,
	seed string,
) (models.ListenReportAcceptance, error) {
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return models.ListenReportAcceptance{}, err
	}
	if cache == nil {
		cache = NewListenReportSessionCache()
	}
	if clock == nil {
		clock = time.Now
	}
	if r == nil {
		r = client.NewSecureMathRand()
	}
	var acceptance models.ListenReportAcceptance
	err = cache.Guarded(func() error {
		uuid := normalizeListenReportUUID(id)
		if id.UserID == 0 || id.Token == "" || len(uuid) != 32 || !isASCIIAlnum(uuid) ||
			id.Mid == "" || q.MixSongID <= 0 ||
			(q.Event == models.ListenReportEnd && q.DurationMs == nil) {
			return client.NewAPIError(client.KindInput, "听歌上报身份或事件不完整")
		}
		if id.DeviceName == "" || len([]rune(id.DeviceName)) > 128 ||
			hasControlOrAmpersand(id.DeviceName) || hasControlOrAmpersand(id.Mid) {
			return client.NewAPIError(client.KindInput, "听歌上报设备资料无效")
		}
		key := listenReportSessionKey(id, uuid)
		now := clock()
		cache.purgeExpired(now)
		session, ok := cache.sessions[key]
		if !ok {
			var err error
			session, err = establishListenReportSession(ctx, s, id, uuid, clock, r, seed)
			if err != nil {
				return err
			}
			cache.put(key, session)
		}
		plain := buildListenReportEvent(id, uuid, q, clock, r)
		cipherKey := []byte(md5HexString(fmt.Sprintf("%s%d%s%s", uuid, session.Clienttime, session.Seed, session.Serverstr)))
		encrypted, err := client.AES256CBCPKCS7(plain, cipherKey, []byte(uuid[:16]), true)
		if err != nil {
			return client.NewAPIError(client.KindEncoding, "上报事件加密失败")
		}
		seconds := clock().Unix()
		joined := fmt.Sprintf("_t%dappid3116cookie%slength%d", seconds, session.Cookie, len(plain))
		sign := md5Hex(append([]byte(joined+listenReportAppKey), encrypted...))
		params := map[string]string{
			"_t":     fmt.Sprint(seconds),
			"appid":  "3116",
			"length": fmt.Sprint(len(plain)),
			"sign":   sign,
		}
		params["cookie"] = session.Cookie
		resp, err := s.Client.SendRaw(ctx, "http://d.kugou.com/v2/post", "POST",
			params, encrypted, map[string]string{
				"KG-Rec":       "1",
				"User-Agent":   listenReportPostUA,
				"Content-Type": "application/octet-stream",
			}, false)
		if err != nil {
			cache.remove(key)
			return err
		}
		if _, err := csccEnvelope(resp.Bytes); err != nil {
			cache.remove(key)
			return err
		}
		acceptance = models.ListenReportAcceptance{Accepted: true}
		return nil
	})
	return acceptance, err
}

func establishListenReportSession(
	ctx context.Context,
	s *Session,
	id client.Identity,
	uuid string,
	clock func() time.Time,
	r *rand.Rand,
	seed string,
) (ListenReportSession, error) {
	c := s.Client
	deviceBody, err := EncodeJSONBody(map[string]any{
		"machine": id.DeviceName,
		"mid":     id.Mid,
		"uuid":    uuid,
		"wh":      []int{1920, 1080},
	})
	if err != nil {
		return ListenReportSession{}, err
	}
	deviceSeconds := clock().Unix()
	deviceSign := md5Hex(append([]byte(fmt.Sprintf("_t%dappidand02pbKC7zn{4U*ydo2M1Rir", deviceSeconds)), deviceBody...))
	deviceResp, err := c.SendRaw(ctx, "http://d.kugou.com/v3/qrydid", "POST",
		map[string]string{"_t": fmt.Sprint(deviceSeconds), "appid": "and02", "sign": deviceSign},
		deviceBody, map[string]string{"Content-Type": "application/octet-stream"}, false)
	if err != nil {
		return ListenReportSession{}, err
	}
	devEnv, err := csccEnvelope(deviceResp.Bytes)
	if err != nil {
		return ListenReportSession{}, err
	}
	deviceID, err := requiredDeviceID(devEnv.Data)
	if err != nil {
		return ListenReportSession{}, err
	}
	if seed == "" {
		seedBytes := make([]byte, 16)
		for i := range seedBytes {
			seedBytes[i] = byte(r.Intn(256))
		}
		seed = hex.EncodeToString(seedBytes)
	}
	portraitPlain := listenReportPortraitText(uuid, seed, clock().UnixMilli(), deviceID)
	portrait, err := client.RSAPKCS1v15EncryptBase64([]byte(portraitPlain), nil)
	if err != nil {
		return ListenReportSession{}, err
	}
	genSeconds := clock().Unix()
	genSign := md5HexString(fmt.Sprintf("_t%dappid3116s%s%s", genSeconds, portrait, listenReportAppKey))
	genResp, err := c.SendRaw(ctx, "http://d.kugou.com/v2/gen", "GET",
		map[string]string{"_t": fmt.Sprint(genSeconds), "appid": "3116", "s": portrait, "sign": genSign},
		nil, map[string]string{"KG-Rec": "1", "User-Agent": listenReportGenUA}, false)
	if err != nil {
		return ListenReportSession{}, err
	}
	genEnv, err := csccEnvelope(genResp.Bytes)
	if err != nil {
		return ListenReportSession{}, err
	}
	if genEnv.Data == nil {
		return ListenReportSession{}, client.NewAPIError(client.KindDecode, "上报会话响应缺少 data")
	}
	ciphertext, err := base64.StdEncoding.DecodeString(scalarString(genEnv.Data, "data"))
	if err != nil {
		return ListenReportSession{}, client.NewAPIError(client.KindDecode, "上报会话密文不是合法 base64")
	}
	plainBytes, err := client.AES256CBCPKCS7(ciphertext, []byte(seed), []byte(uuid[:16]), false)
	if err != nil {
		return ListenReportSession{}, client.NewAPIError(client.KindDecode, "上报会话解密失败")
	}
	root, err := DecodeRoot(plainBytes)
	if err != nil {
		return ListenReportSession{}, err
	}
	cookie := requiredScalarString(root, "cookie")
	clienttime := requiredScalarUnsigned(root, "clienttime")
	serverstr := requiredScalarString(root, "serverstr")
	if cookie == "" || serverstr == "" {
		return ListenReportSession{}, client.NewAPIError(client.KindDecode, "上报会话数据不完整")
	}
	return ListenReportSession{
		Cookie:     cookie,
		Clienttime: clienttime,
		Serverstr:  serverstr,
		Seed:       seed,
		ExpiresAt:  clock().Add(listenReportSessionTTL),
	}, nil
}

func buildListenReportEvent(
	id client.Identity,
	uuid string,
	q models.ListenReportQuery,
	clock func() time.Time,
	r *rand.Rand,
) []byte {
	var fields strings.Builder
	if q.Event == models.ListenReportStart {
		fields.WriteString(fmt.Sprintf("type_id=20431&action=play&fo3=%s"+
			"&spt=0&sty=手动&mixsongid=%d&source=46&ivar1=1&fo=/专辑播放页",
			listenReportEventFo3, q.MixSongID))
	} else {
		duration := 0
		if q.DurationMs != nil {
			duration = *q.DurationMs
		}
		state := "中断播放"
		if q.Completed {
			state = "完整播放"
		}
		fields.WriteString(fmt.Sprintf("type_id=4&action=play&fo3=%s"+
			"&duration=%d&svar3=0&svar2=0"+
			"&fo=我的音乐/主态/自建歌单/RU&sty=手动&state=%s&mixsongid=%d"+
			"&source=46&ivar3=0&type=1&fs=1.0&ivar1=1",
			listenReportEventFo3, duration, state, q.MixSongID))
	}
	millis := clock().UnixMilli()
	ss3 := md5HexString(randomHex(r, 16))
	fields.WriteString(fmt.Sprintf("&mid=%s&uuid=%s&ss1=1&ss2=1&sys=9"+
		"&mod=%s&channelid=18&ip=0.0.0.0&net=1&ver=10597"+
		"&gitversion=7aa8a76&time=%d&userid=%d&ss3=%s",
		id.Mid, uuid, id.DeviceName, millis, id.UserID, ss3))
	fieldsBytes := []byte(fields.String())
	compressed := zlibCompress(fieldsBytes)
	header := fmt.Sprintf("4\t1\t%s\t0\t3116\t10597\t18\t9\t%s"+
		"\t%s\t%s\t0\t%s\r\n"+
		"%d\t10048\t0\t%d\t1\t%d\t0\t0\r\n",
		uuid, id.DeviceName, uuid, id.Mid, listenReportZeroBlock,
		len(fieldsBytes), clock().Unix(), id.UserID)
	return append([]byte(header), compressed...)
}

func zlibCompress(data []byte) []byte {
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	_, _ = zw.Write(data)
	_ = zw.Close()
	return buf.Bytes()
}

func randomHex(r *rand.Rand, count int) string {
	b := make([]byte, count)
	for i := range b {
		b[i] = byte(r.Intn(256))
	}
	return hex.EncodeToString(b)
}

type csccWireEnvelope struct {
	Status    *int
	Errcode   *int
	ErrorCode *int
	Data      any
}

func csccEnvelopeOf(data []byte) (csccWireEnvelope, error) {
	root, err := DecodeRoot(data)
	if err != nil {
		return csccWireEnvelope{}, err
	}
	return csccWireEnvelope{
		Status:    exactU32(root["status"]),
		Errcode:   OptionalInt(root["errcode"]),
		ErrorCode: OptionalInt(root["error_code"]),
		Data:      root["data"],
	}, nil
}

func csccEnvelope(data []byte) (csccWireEnvelope, error) {
	env, err := csccEnvelopeOf(data)
	if err != nil {
		return csccWireEnvelope{}, err
	}
	var code *int
	if env.ErrorCode != nil && *env.ErrorCode != 0 {
		code = env.ErrorCode
	} else if env.Errcode != nil && *env.Errcode != 0 {
		code = env.Errcode
	}
	if (env.Status != nil && *env.Status == 0) || code != nil {
		if code != nil {
			return csccWireEnvelope{}, client.NewAPIErrorWithCode(client.KindBusiness, "音乐服务拒绝了上报", *code)
		}
		return csccWireEnvelope{}, client.NewAPIErrorWithCode(client.KindBusiness, "音乐服务拒绝了上报", 0)
	}
	return env, nil
}

func exactU32(value any) *int {
	n := OptionalInt(value)
	if n == nil || *n < 0 || *n > 0xffffffff {
		return nil
	}
	return n
}

func requiredDeviceID(data any) (string, error) {
	root, err := RequiredWireMap(data, "data")
	if err != nil {
		return "", client.NewAPIError(client.KindDecode, "设备注册响应 data 不是 object")
	}
	v, ok := root["deviceid"]
	if !ok {
		return "", client.NewAPIError(client.KindDecode, "设备注册响应缺少 deviceid")
	}
	id := scalarString(v, "deviceid")
	if id == "" {
		return "", client.NewAPIError(client.KindDecode, "设备注册响应 deviceid 为空")
	}
	return id, nil
}

func scalarString(value any, field string) string {
	switch value.(type) {
	case string, float64, int, int64:
		return WireText(value)
	default:
		if _, ok := value.(interface{ String() string }); ok {
			return WireText(value)
		}
		return ""
	}
}

func requiredScalarString(root map[string]any, field string) string {
	v, ok := root[field]
	if !ok {
		return ""
	}
	switch v.(type) {
	case string, float64, int, int64:
		return WireText(v)
	default:
		if _, ok := v.(interface{ String() string }); ok {
			return WireText(v)
		}
		return ""
	}
}

func requiredScalarUnsigned(root map[string]any, field string) int {
	n := OptionalInt(root[field])
	if n == nil || *n < 0 {
		return 0
	}
	return *n
}

func isASCIIAlnum(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')) {
			return false
		}
	}
	return true
}

func hasControlOrAmpersand(s string) bool {
	for _, r := range s {
		if r == '&' || r <= 0x1f || (r >= 0x7f && r <= 0x9f) {
			return true
		}
	}
	return false
}
