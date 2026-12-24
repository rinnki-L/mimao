package audio

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	sanMaoID   = "sanmao"
	sanMaoName = "三毛听书"

	sanMaoSearchURL        = "https://api-bc.wtzw.com/search/v1/words"
	sanMaoAlbumChaptersURL = "https://api-ks.wtzw.com/api/v1/album/chapter-list"
	sanMaoAIChaptersURL    = "https://api-ks.wtzw.com/api/v1/chapter/chapter-list"
	sanMaoAlbumInfoURL     = "https://api-ks.wtzw.com/api/v1/album/info"

	// 七猫 / 三毛听书接口的固定签名盐，来自飞鸟听书反编译实现。
	sanMaoSignKey = "d3dGiJc651gSQ8w1"
)

var (
	sanMaoHTMLTag = regexp.MustCompile("<[^>]+>")

	// 与 SanMaoTingService.apiGet 中的 headerMap 保持一致。
	sanMaoHeaderValues = map[string]string{
		"AUTHORIZATION":  "",
		"app-version":    "81100",
		"application-id": "com.kmxs.reader",
		"channel":        "unknown",
		"net-env":        "1",
		"platform":       "android",
		"qm-params":      "",
		"reg":            "0",
	}
)

// SanMaoSource reads 七猫/三毛听书 (wtzw) through the signed public APIs used
// by 飞鸟听书. Search and chapter lists are direct HTTP JSON; a chapter's audio
// URL is resolved from the album info endpoint on demand.
type SanMaoSource struct {
	client           *http.Client
	searchURL        string
	albumChaptersURL string
	aiChaptersURL    string
	albumInfoURL     string
}

// NewSanMaoSource builds a 三毛听书 source.
func NewSanMaoSource(client *http.Client) *SanMaoSource {
	if client == nil {
		client = http.DefaultClient
	}
	return &SanMaoSource{
		client:           client,
		searchURL:        sanMaoSearchURL,
		albumChaptersURL: sanMaoAlbumChaptersURL,
		aiChaptersURL:    sanMaoAIChaptersURL,
		albumInfoURL:     sanMaoAlbumInfoURL,
	}
}

func (s *SanMaoSource) ID() string   { return sanMaoID }
func (s *SanMaoSource) Name() string { return sanMaoName }

// sanMaoSign ports SanMaoTingService.qianMing: keys sorted ascending, joined
// as k=v with no separator, then the fixed salt, hashed with MD5.
func sanMaoSign(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(params[k])
	}
	b.WriteString(sanMaoSignKey)
	sum := md5.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func sanMaoHeaderSign() string {
	return sanMaoSign(sanMaoHeaderValues)
}

func (s *SanMaoSource) apiGet(ctx context.Context, endpoint string, params map[string]string) ([]byte, error) {
	sign := sanMaoSign(params)
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	sep := "?"
	if strings.Contains(endpoint, "?") {
		sep = "&"
	}
	rawURL := endpoint + sep + q.Encode() + "&sign=" + sign

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range sanMaoHeaderValues {
		req.Header.Set(k, v)
	}
	req.Header.Set("sign", sanMaoHeaderSign())

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("三毛听书: 网络请求失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("三毛听书: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("三毛听书: 读取响应失败: %w", err)
	}
	return body, nil
}

type sanMaoErrors struct {
	Details string `json:"details"`
}

func sanMaoErrorFrom(errorsObj *sanMaoErrors, fallback string) error {
	if errorsObj == nil {
		return nil
	}
	details := strings.TrimSpace(errorsObj.Details)
	if details != "" {
		return fmt.Errorf("三毛听书: %s", details)
	}
	return fmt.Errorf("三毛听书: %s", fallback)
}

type sanMaoSearchResp struct {
	Errors *sanMaoErrors `json:"errors"`
	Data   *struct {
		Books []struct {
			IsAudio        json.RawMessage `json:"is_audio"`
			AlbumID        json.RawMessage `json:"album_id"`
			OriginalTitle  string          `json:"original_title"`
			Title          string          `json:"title"`
			Author         string          `json:"author"`
			OriginalAuthor string          `json:"original_author"`
			ImageLink      string          `json:"image_link"`
			Intro          string          `json:"intro"`
			IsOver         json.RawMessage `json:"is_over"`
		} `json:"books"`
	} `json:"data"`
}

func (s *SanMaoSource) Search(ctx context.Context, keyword string) ([]Book, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("三毛听书: 请输入书名或作者")
	}
	params := map[string]string{
		"gender":  "3",
		"imei_ip": "2937357107",
		"page":    "1",
		"tab":     "1",
		"wd":      keyword,
	}
	raw, err := s.apiGet(ctx, s.searchURL, params)
	if err != nil {
		return nil, err
	}
	var body sanMaoSearchResp
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("三毛听书: 解析搜索结果失败: %w", err)
	}
	if err := sanMaoErrorFrom(body.Errors, "搜索失败"); err != nil {
		return nil, err
	}
	if body.Data == nil || body.Data.Books == nil {
		return nil, errors.New("三毛听书: 没有搜索到数据，请换个关键词")
	}
	type rankedBook struct {
		book  Book
		human bool
	}
	ranked := make([]rankedBook, 0, len(body.Data.Books))
	for _, it := range body.Data.Books {
		if flexString(it.IsAudio) != "1" {
			continue
		}
		id := flexString(it.AlbumID)
		if id == "" {
			continue
		}
		title := firstNonEmpty(strings.TrimSpace(it.OriginalTitle), strings.TrimSpace(it.Title))
		author := firstNonEmpty(strings.TrimSpace(it.OriginalAuthor), strings.TrimSpace(it.Author))
		// 不按免费/付费或会员标记过滤：搜索结果全部保留，能否取到
		// 音频地址由 Stream 决定，拿不到时返回明确错误。
		ranked = append(ranked, rankedBook{
			book: Book{
				ID:         id,
				Title:      title,
				Author:     author,
				CoverURL:   it.ImageLink,
				Intro:      sanMaoStripHTML(it.Intro),
				SourceID:   sanMaoID,
				SourceName: sanMaoName,
				Free:       true,
			},
			// 原始 author 字段带“（主播：…）”的是真人朗读；AI 朗读的
			// original_author 与 author 都是原著作者，没有主播标记。
			human: strings.Contains(it.Author, "主播"),
		})
	}
	// 三毛返回的 AI 朗读专辑常常排在真人专辑前面，默认第一集取不到音频。
	// 把真人朗读专辑稳定地排到前面，其余顺序保持不变。
	sort.SliceStable(ranked, func(i, j int) bool {
		return ranked[i].human && !ranked[j].human
	})
	books := make([]Book, 0, len(ranked))
	for _, it := range ranked {
		books = append(books, it.book)
	}
	return books, nil
}

func sanMaoStripHTML(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return sanMaoHTMLTag.ReplaceAllString(s, "")
}

func sanMaoAlbumID(id string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(id), "SanMaoTing"))
}

type sanMaoChapterItem struct {
	ID         json.RawMessage `json:"id"`
	Index      json.RawMessage `json:"index"`
	Title      string          `json:"title"`
	Duration   json.RawMessage `json:"duration"`
	ContentMD5 string          `json:"content_md5"`
}

type sanMaoChaptersResp struct {
	Errors *sanMaoErrors `json:"errors"`
	Data   *struct {
		ChapterList  []sanMaoChapterItem `json:"chapter_list"`
		ChapterLists []sanMaoChapterItem `json:"chapter_lists"`
	} `json:"data"`
}

func sanMaoParseDuration(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if strings.Contains(raw, ":") {
		parts := strings.Split(raw, ":")
		var total time.Duration
		for _, part := range parts {
			n, err := strconv.Atoi(strings.TrimSpace(part))
			if err != nil || n < 0 {
				return 0
			}
			total = total*60 + time.Duration(n)*time.Second
		}
		return total
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0
	}
	return time.Duration(n) * time.Second
}

func sanMaoChapters(items []sanMaoChapterItem) []Chapter {
	chapters := make([]Chapter, 0, len(items))
	for _, it := range items {
		id := flexString(it.ID)
		if id == "" {
			continue
		}
		trackID := id
		if md5 := strings.TrimSpace(it.ContentMD5); md5 != "" {
			trackID = id + "_" + md5
		}
		index := flexInt(it.Index)
		if index <= 0 {
			index = len(chapters) + 1
		}
		chapters = append(chapters, Chapter{
			ID:       trackID,
			Title:    strings.TrimSpace(it.Title),
			Index:    index,
			Duration: sanMaoParseDuration(flexString(it.Duration)),
			Extra:    trackID,
		})
	}
	return chapters
}

func (s *SanMaoSource) Detail(ctx context.Context, book Book) ([]Chapter, error) {
	albumID := sanMaoAlbumID(book.ID)
	if albumID == "" {
		return nil, errors.New("三毛听书: 缺少专辑 ID")
	}

	// 真人音频专辑走 album/chapter-list，AI 朗读专辑的 chapter_list 为空，
	// 回退到 chapter/chapter-list（与 SanMaoTingService.zhuanJi 两条分支一致）。
	raw, err := s.apiGet(ctx, s.albumChaptersURL, map[string]string{"album_id": albumID})
	if err != nil {
		return nil, err
	}
	var human sanMaoChaptersResp
	if err := json.Unmarshal(raw, &human); err != nil {
		return nil, fmt.Errorf("三毛听书: 解析章节列表失败: %w", err)
	}
	if err := sanMaoErrorFrom(human.Errors, "读取章节失败"); err != nil {
		return nil, err
	}
	if human.Data != nil {
		if chapters := sanMaoChapters(human.Data.ChapterList); len(chapters) > 0 {
			return chapters, nil
		}
	}

	raw, err = s.apiGet(ctx, s.aiChaptersURL, map[string]string{"id": albumID})
	if err != nil {
		return nil, err
	}
	var ai sanMaoChaptersResp
	if err := json.Unmarshal(raw, &ai); err != nil {
		return nil, fmt.Errorf("三毛听书: 解析章节列表失败: %w", err)
	}
	if err := sanMaoErrorFrom(ai.Errors, "读取章节失败"); err != nil {
		return nil, err
	}
	if ai.Data != nil {
		items := ai.Data.ChapterList
		if len(items) == 0 {
			items = ai.Data.ChapterLists
		}
		if chapters := sanMaoChapters(items); len(chapters) > 0 {
			return chapters, nil
		}
	}
	return nil, errors.New("三毛听书: 该专辑没有可播放章节")
}

type sanMaoAlbumInfoResp struct {
	Errors *sanMaoErrors `json:"errors"`
	Data   *struct {
		VoiceList []struct {
			VoiceType json.RawMessage `json:"voice_type"`
			VoiceName string          `json:"voice_name"`
			VoiceURL  string          `json:"voice_url"`
			VoiceID   string          `json:"voice_id"`
		} `json:"voice_list"`
	} `json:"data"`
}

func sanMaoSplitTrack(raw string) (trackID, contentMD5 string) {
	raw = strings.TrimSpace(raw)
	if before, after, ok := strings.Cut(raw, "_"); ok {
		return strings.TrimSpace(before), strings.TrimSpace(after)
	}
	return raw, ""
}

func (s *SanMaoSource) Stream(ctx context.Context, book Book, chapter Chapter) (string, error) {
	if strings.TrimSpace(chapter.URL) != "" {
		return chapter.URL, nil
	}
	albumID := sanMaoAlbumID(book.ID)
	if albumID == "" {
		return "", errors.New("三毛听书: 缺少专辑 ID")
	}
	rawTrack := chapter.Extra
	if strings.TrimSpace(rawTrack) == "" {
		rawTrack = chapter.ID
	}
	trackID, contentMD5 := sanMaoSplitTrack(rawTrack)
	if trackID == "" {
		return "", errors.New("三毛听书: 章节缺少音频 ID")
	}

	params := map[string]string{
		"album_id":   albumID,
		"chapter_id": trackID,
		"new_user":   "0",
	}
	if contentMD5 != "" {
		params["content_md5"] = contentMD5
	}
	raw, err := s.apiGet(ctx, s.albumInfoURL, params)
	if err != nil {
		return "", err
	}
	var body sanMaoAlbumInfoResp
	if err := json.Unmarshal(raw, &body); err != nil {
		return "", fmt.Errorf("三毛听书: 解析音频信息失败: %w", err)
	}
	if err := sanMaoErrorFrom(body.Errors, "获取音频地址失败"); err != nil {
		return "", err
	}
	if body.Data == nil {
		return "", errors.New("三毛听书: 该章节没有返回音频信息")
	}

	var fallbackURL string
	hasAIVoice := false
	for _, voice := range body.Data.VoiceList {
		voiceType := flexString(voice.VoiceType)
		url := strings.TrimSpace(voice.VoiceURL)
		if voiceType == "5" {
			hasAIVoice = true
		}
		if url == "" {
			continue
		}
		if voiceType == "3" {
			return url, nil
		}
		if fallbackURL == "" {
			fallbackURL = url
		}
	}
	if fallbackURL != "" {
		return fallbackURL, nil
	}
	if hasAIVoice {
		return "", errors.New("三毛听书: 该章节为 AI 朗读，暂未获取到可播放的音频地址")
	}
	return "", errors.New("三毛听书: 该章节没有可用的音频地址")
}
