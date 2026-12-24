package audio

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	xiaoGouID   = "xiaogou"
	xiaoGouName = "小狗听书"

	xiaoGouSearchURL  = "http://mobilecdn.kugou.com/api/v3/search/album"
	xiaoGouGatewayURL = "https://gateway.kugou.com"

	xiaoGouAppID     = "1005"
	xiaoGouKeySecret = "57ae12eb6890223e355ccfcb74edf70d1005"
	xiaoGouSecret    = "OIlwieks28dk2k092lksi2UIkp"
	xiaoGouUA        = "Android15-1070-11083-46-0-DiscoveryDRADProtocol-wifi"
)

// XiaoGouSource reads 酷狗听书 through the public mobile CDN search API and
// 酷狗's signed gateway (gateway.kugou.com). Search, album list and stream URL
// resolution follow the 飞鸟听书 XiaoGouService implementation: the gateway
// requests are signed with MD5 over sorted parameters (plus the JSON body for
// POST). Paid/member albums are not filtered out during search; Stream reports
// a clear error when 酷狗 returns no playable URL.
type XiaoGouSource struct {
	client     *http.Client
	searchURL  string
	gatewayURL string
	appID      string
	keySecret  string
	secret     string
	mid        string
	userAgent  string
	now        func() time.Time
}

// NewXiaoGouSource builds a 小狗听书 source.
func NewXiaoGouSource(client *http.Client) *XiaoGouSource {
	if client == nil {
		client = http.DefaultClient
	}
	return &XiaoGouSource{
		client:     client,
		searchURL:  xiaoGouSearchURL,
		gatewayURL: xiaoGouGatewayURL,
		appID:      xiaoGouAppID,
		keySecret:  xiaoGouKeySecret,
		secret:     xiaoGouSecret,
		mid:        newXiaoGouMID(),
		userAgent:  xiaoGouUA,
		now:        time.Now,
	}
}

func (s *XiaoGouSource) ID() string   { return xiaoGouID }
func (s *XiaoGouSource) Name() string { return xiaoGouName }

// newXiaoGouMID mirrors Md5UtilFun.getMd5Str(UUID.randomUUID().toString()):
// a random v4 UUID string hashed with MD5 (32 lowercase hex chars).
func newXiaoGouMID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return xiaoGouMD5(strconv.FormatInt(time.Now().UnixNano(), 10))
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	uuid := fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
	return xiaoGouMD5(uuid)
}

func xiaoGouMD5(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// xiaoGouSign reproduces XiaoGouService.qianMing: MD5(secret + sorted
// key=value pairs + body + secret).
func (s *XiaoGouSource) sign(params map[string]string, body string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	sb.WriteString(s.secret)
	for _, k := range keys {
		sb.WriteString(k)
		sb.WriteByte('=')
		sb.WriteString(params[k])
	}
	sb.WriteString(body)
	sb.WriteString(s.secret)
	return xiaoGouMD5(sb.String())
}

func (s *XiaoGouSource) baseParams(clienttime string) map[string]string {
	return map[string]string{
		"dfid":       "-",
		"mid":        s.mid,
		"uuid":       "-",
		"appid":      s.appID,
		"clientver":  "20489",
		"clienttime": clienttime,
	}
}

func (s *XiaoGouSource) doRequest(ctx context.Context, req *http.Request) ([]byte, error) {
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("xiaogou: read body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("xiaogou: HTTP %d", resp.StatusCode)
	}
	return data, nil
}

// gateway performs a signed GET (body == "") or POST (JSON body) request to
// the 酷狗 gateway. extraHeaders are added on top of the standard gateway
// headers (for example x-router and KG-TID).
func (s *XiaoGouSource) gateway(ctx context.Context, method, path string, params map[string]string, body string, extraHeaders map[string]string) ([]byte, error) {
	clienttime := strconv.FormatInt(s.now().Unix(), 10)
	all := s.baseParams(clienttime)
	for k, v := range params {
		all[k] = v
	}
	signature := s.sign(all, body)

	q := url.Values{}
	for k, v := range all {
		q.Set(k, v)
	}
	rawURL := strings.TrimRight(s.gatewayURL, "/") + path + "?" + q.Encode() + "&signature=" + signature

	var bodyReader io.Reader
	if method == http.MethodPost {
		bodyReader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", s.userAgent)
	req.Header.Set("dfid", "-")
	req.Header.Set("mid", s.mid)
	req.Header.Set("clienttime", clienttime)
	req.Header.Set("kg-rc", "1")
	req.Header.Set("kg-thash", "5d816a0")
	req.Header.Set("kg-rec", "1")
	req.Header.Set("kg-rf", "B9EDA08A64250DEFFBCADDEE00F8F25F")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	return s.doRequest(ctx, req)
}

type xiaoGouSearchResp struct {
	Data *struct {
		Info []struct {
			AlbumID   json.RawMessage `json:"albumid"`
			AlbumName string          `json:"albumname"`
			Singer    string          `json:"singername"`
			SongCount json.RawMessage `json:"songcount"`
			ImgURL    string          `json:"imgurl"`
			Intro     string          `json:"intro"`
			Category  json.RawMessage `json:"category"`
			Privilege json.RawMessage `json:"privilege"`
		} `json:"info"`
	} `json:"data"`
}

func (s *XiaoGouSource) Search(ctx context.Context, keyword string) ([]Book, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("xiaogou: 请输入书名或主播")
	}
	q := url.Values{}
	q.Set("format", "json")
	q.Set("keyword", keyword)
	q.Set("page", "1")
	q.Set("pagesize", "20")
	q.Set("showtype", "1")
	q.Set("category", "2")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.searchURL+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", s.userAgent)
	raw, err := s.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	var body xiaoGouSearchResp
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("xiaogou: decode: %w", err)
	}
	if body.Data == nil {
		return nil, errors.New("xiaogou: 搜索返回数据为空")
	}
	books := make([]Book, 0, len(body.Data.Info))
	for _, it := range body.Data.Info {
		id := flexString(it.AlbumID)
		if id == "" {
			continue
		}
		// 与飞鸟一致只接受听书专辑；付费/会员（privilege）不过滤，
		// 播放时由 Stream 解析并给出明确提示。
		if cat := flexString(it.Category); cat != "" && cat != "2" {
			continue
		}
		books = append(books, Book{
			ID:           id,
			Title:        strings.TrimSpace(it.AlbumName),
			Author:       strings.TrimSpace(strings.ReplaceAll(it.Singer, "主播", "")),
			CoverURL:     it.ImgURL,
			Intro:        xiaoGouCleanIntro(it.Intro),
			SourceID:     xiaoGouID,
			SourceName:   xiaoGouName,
			ChapterCount: flexInt(it.SongCount),
		})
	}
	return books, nil
}

// xiaoGouCleanIntro mirrors YeWuUtilFun.getJianJieGuoLv: cut boilerplate
// tails (购买须知/微博/粉丝群/微信/主播) from album intros.
func xiaoGouCleanIntro(intro string) string {
	intro = strings.TrimSpace(intro)
	if intro == "" {
		return ""
	}
	for _, marker := range []string{"购买须知", "微博", "粉丝群", "微信", "主播"} {
		if i := strings.Index(intro, marker); i > 0 {
			intro = intro[:i]
			break
		}
	}
	return strings.TrimSpace(intro)
}

func xiaoGouBookID(albumID string) string {
	return strings.ReplaceAll(albumID, "kuGou", "")
}

type xiaoGouAlbumResp struct {
	ErrorCode json.RawMessage `json:"error_code"`
	Message   string          `json:"message"`
	Total     json.RawMessage `json:"total"`
	Data      []struct {
		Hash         string          `json:"hash"`
		AlbumAudioID json.RawMessage `json:"album_audio_id"`
		TimeLength   json.RawMessage `json:"timelength"`
		AudioName    string          `json:"audio_name"`
		PublishDate  string          `json:"publish_date"`
	} `json:"data"`
}

func (s *XiaoGouSource) fetchAlbumPage(ctx context.Context, bookID string, page, pageSize int) (*xiaoGouAlbumResp, error) {
	body := fmt.Sprintf(`{"album_id":"%s","area_code":1,"tagid":0,"page":%d,"pagesize":%d}`, bookID, page, pageSize)
	headers := map[string]string{
		"x-router": "openapi.kugou.com",
		"KG-TID":   "78",
	}
	raw, err := s.gateway(ctx, http.MethodPost, "/longaudio/v2/album_audios", nil, body, headers)
	if err != nil {
		return nil, err
	}
	var resp xiaoGouAlbumResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("xiaogou: decode: %w", err)
	}
	if code := flexString(resp.ErrorCode); code != "" && code != "0" {
		return &resp, fmt.Errorf("%s", firstNonEmpty(resp.Message, "专辑接口失败"))
	}
	return &resp, nil
}

func (s *XiaoGouSource) Detail(ctx context.Context, book Book) ([]Chapter, error) {
	if strings.TrimSpace(book.ID) == "" {
		return nil, errors.New("xiaogou: 缺少专辑 ID")
	}
	bookID := xiaoGouBookID(book.ID)
	const pageSize = 60
	var chapters []Chapter
	retried := false
	for page := 1; page <= 50; page++ {
		resp, err := s.fetchAlbumPage(ctx, bookID, page, pageSize)
		if err != nil {
			// 酷狗提示“需要验证”时，换一个随机 MID 重试一次（与飞鸟一致）。
			if !retried && resp != nil && strings.Contains(resp.Message, "需要验证") {
				retried = true
				s.mid = newXiaoGouMID()
				page--
				continue
			}
			return nil, fmt.Errorf("xiaogou: %s", firstNonEmpty(err.Error(), "读取专辑失败"))
		}
		if len(resp.Data) == 0 {
			if page == 1 {
				return nil, errors.New("xiaogou: 该专辑没有数据，请换个资源")
			}
			break
		}
		for _, it := range resp.Data {
			hash := strings.ToLower(strings.TrimSpace(it.Hash))
			trackID := flexString(it.AlbumAudioID)
			if hash == "" || trackID == "" {
				continue
			}
			duration := flexInt(it.TimeLength)
			track := fmt.Sprintf("%s@%s@%d", trackID, hash, duration)
			chapters = append(chapters, Chapter{
				ID:       track,
				Title:    strings.TrimSpace(it.AudioName),
				Index:    len(chapters) + 1,
				Duration: time.Duration(duration) * time.Millisecond,
				Extra:    track,
			})
		}
		total := flexInt(resp.Total)
		if len(resp.Data) < pageSize || (total > 0 && len(chapters) >= total) {
			break
		}
	}
	if len(chapters) == 0 {
		return nil, errors.New("xiaogou: 该专辑没有可播放章节")
	}
	return chapters, nil
}

type xiaoGouStreamResp struct {
	URL     []string `json:"url"`
	ErrCode int      `json:"errcode"`
	ErrMsg  string   `json:"errmsg"`
	Message string   `json:"message"`
}

func (s *XiaoGouSource) Stream(ctx context.Context, book Book, chapter Chapter) (string, error) {
	if strings.TrimSpace(chapter.URL) != "" {
		return chapter.URL, nil
	}
	track := strings.TrimSpace(chapter.Extra)
	if track == "" {
		track = strings.TrimSpace(chapter.ID)
	}
	parts := strings.Split(track, "@")
	if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", errors.New("xiaogou: 章节缺少音频标识")
	}
	albumAudioID := strings.TrimSpace(parts[0])
	hash := strings.TrimSpace(parts[1])
	if strings.TrimSpace(book.ID) == "" {
		return "", errors.New("xiaogou: 缺少专辑 ID")
	}
	key := xiaoGouMD5(hash + s.keySecret + s.mid + "0")

	params := map[string]string{
		"album_id":       xiaoGouBookID(book.ID),
		"area_code":      "1",
		"hash":           hash,
		"ssa_flag":       "is_fromtrack",
		"version":        "11430",
		"page_id":        "151369488",
		"quality":        "128",
		"album_audio_id": albumAudioID,
		"behavior":       "play",
		"pid":            "2",
		"cmd":            "26",
		"pidversion":     "3001",
		"IsFreePart":     "0",
		"ppage_id":       "463467626,350369493,788954147",
		"cdnBackup":      "1",
		"module":         "",
		"clientver":      "11430",
		"key":            key,
	}
	headers := map[string]string{
		"x-router": "trackercdn.kugou.com",
	}
	raw, err := s.gateway(ctx, http.MethodGet, "/v5/url", params, "", headers)
	if err != nil {
		return "", err
	}
	var resp xiaoGouStreamResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("xiaogou: decode: %w", err)
	}
	for _, u := range resp.URL {
		if u = strings.TrimSpace(u); u != "" {
			return u, nil
		}
	}
	if msg := firstNonEmpty(resp.ErrMsg, resp.Message); msg != "" {
		return "", fmt.Errorf("xiaogou: 该音频需要酷狗会员或付费，或暂不可播放（%s），请换个资源", msg)
	}
	return "", errors.New("xiaogou: 该音频需要酷狗会员或付费，请换个资源")
}
