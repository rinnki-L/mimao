package audio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const (
	xiaoShiID   = "xiaoshi"
	xiaoShiName = "小十听书"

	xiaoShiBaseURL   = "https://m.ting13.cc"
	xiaoShiSearchURL = "https://www.ting13.cc/novelsearch/search/result.html"
	xiaoShiPlayURL   = "https://m.ting13.cc/api/mapi/play"

	xiaoShiAlpha = "PXhw7U1B0a9kQDKZsTjIASmOeNzxYG4CHo1JyRfg2b8FLpEvr3FtVnlqMidu6c"
)

var (
	xiaoShiListRe     = regexp.MustCompile(`(?s)<li[^>]*>(.*?)</li>`)
	xiaoShiLinkRe     = regexp.MustCompile(`(?s)<a[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	xiaoShiImageRe    = regexp.MustCompile(`(?s)<img[^>]*src="([^"]+)"`)
	xiaoShiDesRe      = regexp.MustCompile(`(?s)class="list-book-des"[^>]*>(.*?)</`)
	xiaoShiBoyinRe    = regexp.MustCompile(`(?s)class="book-boyin"[^>]*>.*?<a[^>]*>(.*?)</a>`)
	xiaoShiPlayItem   = regexp.MustCompile(`(?s)<a[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	xiaoShiMetaRe     = regexp.MustCompile(`(?s)<meta[^>]*name="(_[cbpd])"[^>]*content="([^"]*)"`)
	xiaoShiPlayListRe = regexp.MustCompile(`(?s)class="play-list"[^>]*>(.*?)</(?:div|ul)>`)
	xiaoShiTotalRe    = regexp.MustCompile(`(?s)class="more fr"[^>]*>(.*?)</`)
	xiaoShiDigitsRe   = regexp.MustCompile(`\d+`)
	xiaoShiTagRe      = regexp.MustCompile(`<[^>]+>`)
)

// XiaoShiSource ports 飞鸟's 小十 (ting13.cc) line: HTML search, HTML album
// pages and the signed /api/mapi/play endpoint.
type XiaoShiSource struct {
	client    *http.Client
	baseURL   string
	searchURL string
	playURL   string
	cookie    string
}

// NewXiaoShiSource builds the 小十 source.
func NewXiaoShiSource(client *http.Client) *XiaoShiSource {
	if client == nil {
		client = http.DefaultClient
	}
	return &XiaoShiSource{
		client:    client,
		baseURL:   xiaoShiBaseURL,
		searchURL: xiaoShiSearchURL,
		playURL:   xiaoShiPlayURL,
		cookie:    "3ecb54fe5952b8a0920e89f79e1514c0=ead9541b725005e3d8b0f8ad7d79010e",
	}
}

func (s *XiaoShiSource) ID() string   { return xiaoShiID }
func (s *XiaoShiSource) Name() string { return xiaoShiName }

func (s *XiaoShiSource) request(ctx context.Context, method, rawURL string, form url.Values, headers map[string]string) (string, error) {
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/116.0.5845.97 Safari/537.36")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("xiaoshi: HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func stripTags(s string) string {
	return strings.TrimSpace(xiaoShiTagRe.ReplaceAllString(s, ""))
}

func (s *XiaoShiSource) Search(ctx context.Context, keyword string) ([]Book, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("xiaoshi: 请输入书名或主播")
	}
	raw, err := s.request(ctx, http.MethodPost, s.searchURL, url.Values{"searchword": {keyword}}, nil)
	if err != nil {
		return nil, err
	}
	books := make([]Book, 0, 8)
	for _, block := range xiaoShiListRe.FindAllStringSubmatch(raw, -1) {
		item := block[1]
		if !strings.Contains(item, "list-book-dt") {
			continue
		}
		links := xiaoShiLinkRe.FindAllStringSubmatch(item, -1)
		if len(links) == 0 {
			continue
		}
		title := strings.ReplaceAll(stripTags(links[0][2]), "-", "")
		fromURL := links[0][1]
		idParts := strings.Split(strings.TrimRight(fromURL, "/"), "/")
		id := idParts[len(idParts)-1]
		if id == "" {
			continue
		}
		author := ""
		if m := xiaoShiBoyinRe.FindStringSubmatch(item); len(m) > 1 {
			author = stripTags(m[1])
		}
		cover := ""
		if m := xiaoShiImageRe.FindStringSubmatch(item); len(m) > 1 {
			cover = m[1]
		}
		intro := ""
		if m := xiaoShiDesRe.FindStringSubmatch(item); len(m) > 1 {
			intro = stripTags(m[1])
		}
		count := 0
		if len(links) > 1 {
			if n := xiaoShiDigitsRe.FindString(stripTags(links[1][2])); n != "" {
				count, _ = strconv.Atoi(n)
			}
		}
		books = append(books, Book{
			ID:           id,
			Title:        title,
			Author:       author,
			CoverURL:     cover,
			Intro:        intro,
			SourceID:     xiaoShiID,
			SourceName:   xiaoShiName,
			ChapterCount: count,
			Free:         true,
			DetailURL:    fromURL,
		})
		if len(books) >= 8 {
			break
		}
	}
	return books, nil
}

func (s *XiaoShiSource) Detail(ctx context.Context, book Book) ([]Chapter, error) {
	if strings.TrimSpace(book.ID) == "" {
		return nil, errors.New("xiaoshi: 缺少专辑 ID")
	}
	fromURL := strings.TrimSpace(book.DetailURL)
	if fromURL == "" {
		fromURL = "/" + strings.TrimLeft(book.ID, "/")
	}
	base := strings.TrimRight(s.baseURL, "/")
	if strings.HasPrefix(fromURL, "http") {
		base = ""
	}
	var chapters []Chapter
	seen := map[string]bool{}
	for page := 1; page <= 50; page++ {
		raw, err := s.request(ctx, http.MethodGet, fmt.Sprintf("%s%s?p=%d", base, fromURL, page), nil, nil)
		if err != nil {
			return nil, err
		}
		listBlock := ""
		if m := xiaoShiPlayListRe.FindStringSubmatch(raw); len(m) > 1 {
			listBlock = m[1]
		}
		if listBlock == "" {
			break
		}
		added := 0
		for _, m := range xiaoShiPlayItem.FindAllStringSubmatch(listBlock, -1) {
			href := m[1]
			title := stripTags(m[2])
			if title == "" || strings.Contains(title, "全部章节") {
				continue
			}
			digits := strings.ReplaceAll(xiaoShiDigitsRe.FindString(href), book.ID, "")
			if digits == "" {
				digits = xiaoShiDigitsRe.FindString(href)
			}
			if digits == "" {
				continue
			}
			key := href
			if seen[key] {
				continue
			}
			seen[key] = true
			chapters = append(chapters, Chapter{
				ID:    digits,
				Title: title,
				Index: len(chapters) + 1,
				Extra: href,
				URL:   "",
			})
			added++
		}
		if added == 0 {
			break
		}
	}
	if len(chapters) == 0 {
		return nil, errors.New("xiaoshi: 该专辑没有可播放章节")
	}
	return chapters, nil
}

type xiaoShiPlayResp struct {
	Status json.RawMessage `json:"status"`
	Msg    string          `json:"msg"`
	URL    string          `json:"url"`
}

func (s *XiaoShiSource) Stream(ctx context.Context, book Book, chapter Chapter) (string, error) {
	if strings.TrimSpace(chapter.URL) != "" {
		return chapter.URL, nil
	}
	fromURL := chapter.Extra
	if fromURL == "" {
		return "", errors.New("xiaoshi: 章节缺少播放页面地址")
	}
	base := strings.TrimRight(s.baseURL, "/")
	pageURL := fromURL
	if !strings.HasPrefix(pageURL, "http") {
		pageURL = base + pageURL
	}
	raw, err := s.request(ctx, http.MethodGet, pageURL, nil, map[string]string{
		"Cookie": "s.cookie,",
	})
	if err != nil {
		return "", err
	}
	meta := map[string]string{}
	for _, m := range xiaoShiMetaRe.FindAllStringSubmatch(raw, -1) {
		meta[m[1]] = m[2]
	}
	sc, albumID, trackID, sort := meta["_c"], meta["_b"], meta["_p"], meta["_d"]
	if albumID == "" || trackID == "" || sc == "" {
		return "", errors.New("xiaoshi: 播放页面缺少必要参数")
	}
	form := url.Values{}
	form.Set("nid", albumID)
	form.Set("cid", trackID)
	form.Set("sort", sort)
	headers := map[string]string{
		"Cookie":           "s.cookie,",
		"sp":               xiaoShiTransform(sc),
		"sc":               sc,
		"Connection":       "keep-alive",
		"X-Requested-With": "XMLHttpRequest",
	}
	rawResp, err := s.request(ctx, http.MethodPost, s.playURL, form, headers)
	if err != nil {
		return "", err
	}
	var body xiaoShiPlayResp
	if err := json.Unmarshal([]byte(rawResp), &body); err != nil {
		return "", fmt.Errorf("xiaoshi: decode: %w", err)
	}
	if flexInt(body.Status) != 200 {
		msg := firstNonEmpty(body.Msg, "获取播放地址失败")
		if strings.Contains(msg, "访问过快") {
			return "", errors.New("xiaoshi: 访问太快，请稍后再试")
		}
		if strings.Contains(msg, "登录") {
			return "", errors.New("xiaoshi: 需要登录或会话已过期")
		}
		return "", fmt.Errorf("xiaoshi: %s", msg)
	}
	if strings.TrimSpace(body.URL) == "" {
		return "", errors.New("xiaoshi: 该章节没有返回播放地址")
	}
	return body.URL, nil
}

func xiaoShiTransform(s string) string {
	var b strings.Builder
	for _, ch := range s {
		idx := strings.IndexRune(xiaoShiAlpha, ch)
		out := ch
		if idx >= 0 {
			out = rune(xiaoShiAlpha[(idx+3)%len(xiaoShiAlpha)])
		}
		b.WriteRune(rune(xiaoShiAlpha[rand.Intn(len(xiaoShiAlpha))]))
		b.WriteRune(out)
		b.WriteRune(rune(xiaoShiAlpha[rand.Intn(len(xiaoShiAlpha))]))
	}
	return b.String()
}
