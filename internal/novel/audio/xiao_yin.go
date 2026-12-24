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
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	xiaoYinID   = "xiaoyin"
	xiaoYinName = "小音听书"

	xiaoYinSearchURL = "https://m.shuyinfm.com/ecmsapi/index.php"
	xiaoYinDetailURL = "https://m.shuyinfm.com/ecmsapi/index.php"
	xiaoYinStreamURL = "https://m.shuyinfm.com/ecmsapi/index.php"
	xiaoYinCoverBase = "https://m.shuyinfm.com"

	// 飞鸟听书内置的签名盐，generateToken 用它在排序后的参数末尾拼接 token=。
	xiaoYinTokenSalt = "056a308c515e16b2fe5a5c631319339cbc60a8ee0e03d016"

	xiaoYinUserAgent = "Mozilla/5.0 (Linux; Android 9) AppleWebKit/537.36"
)

// XiaoYinSource reads 书音FM (mekui) through the same public endpoints 飞鸟听书
// uses. Search returns albums, Detail pages through the album's episode list,
// and Stream signs the series request with an MD5 token.
type XiaoYinSource struct {
	client    *http.Client
	searchURL string
	detailURL string
	streamURL string
	tokenSalt string
	now       func() time.Time
	userAgent string
}

// NewXiaoYinSource builds a 小音听书 source.
func NewXiaoYinSource(client *http.Client) *XiaoYinSource {
	if client == nil {
		client = http.DefaultClient
	}
	return &XiaoYinSource{
		client:    client,
		searchURL: xiaoYinSearchURL,
		detailURL: xiaoYinDetailURL,
		streamURL: xiaoYinStreamURL,
		tokenSalt: xiaoYinTokenSalt,
		now:       time.Now,
		userAgent: xiaoYinUserAgent,
	}
}

func (s *XiaoYinSource) ID() string   { return xiaoYinID }
func (s *XiaoYinSource) Name() string { return xiaoYinName }

func (s *XiaoYinSource) get(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	ua := s.userAgent
	if ua == "" {
		ua = xiaoYinUserAgent
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", "https://m.shuyinfm.com/")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("xiaoyin: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("xiaoyin: read: %w", err)
	}
	return data, nil
}

func xiaoYinMD5(text string) string {
	sum := md5.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}

// xiaoYinAlbumID mirrors 飞鸟's getAlbumId: md5 of the canonical album URL.
func xiaoYinAlbumID(fromURL string) string {
	return xiaoYinMD5(xiaoYinCoverBase + fromURL)
}

type xiaoYinSearchResp struct {
	Code    json.RawMessage `json:"code"`
	Message string          `json:"message"`
	Data    *struct {
		Total int `json:"total"`
		List  []struct {
			ID       json.RawMessage `json:"id"`
			Title    string          `json:"title"`
			Player   string          `json:"player"`
			TitlePic string          `json:"titlepic"`
			MovieSay string          `json:"moviesay"`
			FileType string          `json:"filetype"`
		} `json:"list"`
	} `json:"data"`
}

func (s *XiaoYinSource) Search(ctx context.Context, keyword string) ([]Book, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("xiaoyin: 请输入书名或主播")
	}
	q := url.Values{}
	q.Set("act", "list")
	q.Set("mod", "movie")
	q.Set("classid", "0")
	q.Set("page", "1")
	q.Set("pagesize", "15")
	q.Set("keyword", keyword)
	raw, err := s.get(ctx, s.searchURL+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(raw), "502 Bad Gateway") {
		return []Book{}, nil
	}
	var body xiaoYinSearchResp
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("xiaoyin: decode: %w", err)
	}
	if flexString(body.Code) != "1" {
		return nil, fmt.Errorf("xiaoyin: %s", firstNonEmpty(body.Message, "搜索失败"))
	}
	books := make([]Book, 0)
	if body.Data == nil {
		return books, nil
	}
	for _, it := range body.Data.List {
		id := flexString(it.ID)
		if id == "" {
			continue
		}
		// 不按免费/付费过滤；上游标记只作为元数据保留。
		books = append(books, Book{
			ID:         id,
			Title:      strings.TrimSpace(it.Title),
			Author:     strings.TrimSpace(it.Player),
			CoverURL:   it.TitlePic,
			Intro:      it.MovieSay,
			SourceID:   xiaoYinID,
			SourceName: xiaoYinName,
			Free:       true,
		})
	}
	return books, nil
}

type xiaoYinDetailResp struct {
	Code    json.RawMessage `json:"code"`
	Message string          `json:"message"`
	Data    *struct {
		Count    int               `json:"count"`
		Moielist []json.RawMessage `json:"moielist"`
	} `json:"data"`
}

// xiaoYinBookID extracts the numeric book id between "-" and "." from the
// album URL (for example /album/8-107805.html -> 107805).
func xiaoYinBookID(book Book) (string, error) {
	raw := strings.TrimSpace(book.ID)
	if raw == "" {
		return "", errors.New("xiaoyin: 缺少专辑地址")
	}
	if dash := strings.Index(raw, "-"); dash >= 0 {
		rest := raw[dash+1:]
		if dot := strings.Index(rest, "."); dot > 0 {
			return rest[:dot], nil
		}
		if rest != "" {
			return rest, nil
		}
	}
	if _, err := strconv.Atoi(raw); err == nil {
		return raw, nil
	}
	return "", fmt.Errorf("xiaoyin: 无法从专辑地址解析书号：%s", raw)
}

func (s *XiaoYinSource) Detail(ctx context.Context, book Book) ([]Chapter, error) {
	bookID, err := xiaoYinBookID(book)
	if err != nil {
		return nil, err
	}
	const pageSize = 100
	var chapters []Chapter
	for page := 1; page <= 50; page++ {
		q := url.Values{}
		q.Set("mod", "movie")
		q.Set("act", "movielist")
		q.Set("id", bookID)
		q.Set("page", strconv.Itoa(page))
		q.Set("pagesize", strconv.Itoa(pageSize))
		raw, err := s.get(ctx, s.detailURL+"?"+q.Encode())
		if err != nil {
			return nil, err
		}
		var body xiaoYinDetailResp
		if err := json.Unmarshal(raw, &body); err != nil {
			return nil, fmt.Errorf("xiaoyin: decode: %w", err)
		}
		if flexString(body.Code) != "1" {
			return nil, fmt.Errorf("xiaoyin: %s", firstNonEmpty(body.Message, "读取章节失败"))
		}
		if body.Data == nil || len(body.Data.Moielist) == 0 {
			break
		}
		for _, itemRaw := range body.Data.Moielist {
			var item struct {
				ID    json.RawMessage `json:"id"`
				Title string          `json:"title"`
			}
			if err := json.Unmarshal(itemRaw, &item); err != nil {
				continue
			}
			movieID := flexString(item.ID)
			if movieID == "" {
				continue
			}
			index, _ := strconv.Atoi(movieID)
			trackID := bookID + "_" + movieID
			chapters = append(chapters, Chapter{
				ID:    trackID,
				Title: strings.TrimSpace(item.Title),
				Index: index,
				Extra: trackID,
			})
		}
		if len(body.Data.Moielist) < pageSize || (body.Data.Count > 0 && len(chapters) >= body.Data.Count) {
			break
		}
	}
	if len(chapters) == 0 {
		return nil, errors.New("xiaoyin: 该专辑没有可播放章节")
	}
	return chapters, nil
}

// generateXiaoYinToken builds the MD5 signature for a wapseries request:
// sorted parameters joined with "&", followed by token=<salt>.
func (s *XiaoYinSource) generateXiaoYinToken(id, movieID string, timestamp int64, userID string) string {
	params := map[string]string{
		"act":     "wapseries",
		"mod":     "movie",
		"id":      id,
		"movieId": movieID,
		"t":       strconv.FormatInt(timestamp, 10),
	}
	if userID != "" {
		params["userid"] = userID
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys)+1)
	for _, k := range keys {
		parts = append(parts, k+"="+params[k])
	}
	parts = append(parts, "token="+s.tokenSalt)
	return xiaoYinMD5(strings.Join(parts, "&"))
}

type xiaoYinStreamResp struct {
	Code    json.RawMessage `json:"code"`
	Message string          `json:"message"`
	Data    *struct {
		SeriesURL string `json:"SeriesUrl"`
	} `json:"data"`
}

func (s *XiaoYinSource) Stream(ctx context.Context, book Book, chapter Chapter) (string, error) {
	if strings.TrimSpace(chapter.URL) != "" {
		return chapter.URL, nil
	}
	trackID := strings.TrimSpace(chapter.Extra)
	if trackID == "" {
		trackID = strings.TrimSpace(chapter.ID)
	}
	if trackID == "" {
		return "", errors.New("xiaoyin: 章节缺少资源 ID")
	}
	parts := strings.SplitN(trackID, "_", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", errors.New("xiaoyin: 章节资源 ID 格式无效，请刷新目录后重试")
	}
	bookID := strings.TrimSpace(parts[0])
	movieID := strings.TrimSpace(parts[1])
	timestamp := s.now().Unix()
	token := s.generateXiaoYinToken(bookID, movieID, timestamp, "")

	q := url.Values{}
	q.Set("act", "wapseries")
	q.Set("mod", "movie")
	q.Set("id", bookID)
	q.Set("movieId", movieID)
	q.Set("t", strconv.FormatInt(timestamp, 10))
	q.Set("token", token)
	raw, err := s.get(ctx, s.streamURL+"?"+q.Encode())
	if err != nil {
		return "", err
	}
	var body xiaoYinStreamResp
	if err := json.Unmarshal(raw, &body); err != nil {
		return "", fmt.Errorf("xiaoyin: decode: %w", err)
	}
	if flexString(body.Code) != "1" {
		msg := strings.TrimSpace(body.Message)
		if strings.Contains(msg, "付费内容") {
			return "", errors.New("xiaoyin: 这本书为付费内容，无法获取播放地址，请换其它资源")
		}
		return "", fmt.Errorf("xiaoyin: %s", firstNonEmpty(msg, "获取播放地址失败"))
	}
	if body.Data == nil || strings.TrimSpace(body.Data.SeriesURL) == "" {
		return "", errors.New("xiaoyin: 该章节没有返回播放地址")
	}
	return body.Data.SeriesURL, nil
}
