package audio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

const (
	xiaoShi3ID   = "xiaoshi3"
	xiaoShi3Name = "小十听书·备用2"

	xiaoShi3BaseURL    = "https://m.itingshu.net"
	xiaoShi3StreamBase = "https://www.itingshu.net"
	xiaoShi3SearchURL  = "https://www.itingshu.net/novelsearch/search/result.html"
	xiaoShi3PlayURL    = "https://www.itingshu.net/api/mapi/play"

	xiaoShi3UA = "Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/116.0.5845.97 Safari/537.36"

	// 飞鸟内置 PTCMS 会话（与主线路 XiaoShiService 内置的同款站点 cookie）。
	xiaoShi3Cookie = "3ecb54fe5952b8a0920e89f79e1514c0=ead9541b725005e3d8b0f8ad7d79010e;PTCMS_token=5083b3935cd9a2d75ac3fc009911cf60;PTCMS_usernames=%E5%90%AC%E5%8F%8B_27289;PHPSESSID=dsis90cd81mdv6ajnrg3phlrg7;PTCMS_username=juzikantu@163.com;PTCMS_userid=25457;PTCMS_history=28485,201874;PTCMS_logintime=1757831447"
)

var (
	xiaoShi3MetaRe   = regexp.MustCompile(`(?s)<meta[^>]*name="(_[cbpd])"[^>]*content="([^"]*)"`)
	xiaoShi3DigitsRe = regexp.MustCompile(`\d+`)
)

// XiaoShi3Source ports 飞鸟's 小十备用2 line (itingshu.net): HTML search, HTML
// album catalog pages and the signed /api/mapi/play endpoint.
type XiaoShi3Source struct {
	client     *http.Client
	baseURL    string
	streamBase string
	searchURL  string
	playURL    string
	cookie     string
}

// NewXiaoShi3Source builds the 小十备用2 source.
func NewXiaoShi3Source(client *http.Client) *XiaoShi3Source {
	if client == nil {
		client = http.DefaultClient
	}
	return &XiaoShi3Source{
		client:     client,
		baseURL:    xiaoShi3BaseURL,
		streamBase: xiaoShi3StreamBase,
		searchURL:  xiaoShi3SearchURL,
		playURL:    xiaoShi3PlayURL,
		cookie:     xiaoShi3Cookie,
	}
}

func (s *XiaoShi3Source) ID() string   { return xiaoShi3ID }
func (s *XiaoShi3Source) Name() string { return xiaoShi3Name }

func (s *XiaoShi3Source) request(ctx context.Context, method, rawURL string, form url.Values, headers map[string]string) (string, error) {
	var body io.Reader = strings.NewReader("")
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", xiaoShi3UA)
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
		return "", fmt.Errorf("xiaoshi3: HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (s *XiaoShi3Source) Search(ctx context.Context, keyword string) ([]Book, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("xiaoshi3: 请输入书名或主播")
	}
	raw, err := s.request(ctx, http.MethodPost, s.searchURL, url.Values{"searchword": {keyword}}, map[string]string{
		"Cookie": "s.cookie",
	})
	if err != nil {
		return nil, err
	}
	if strings.Contains(raw, "抱歉，无相关内容") {
		return []Book{}, nil
	}
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("xiaoshi3: 解析搜索页失败: %w", err)
	}
	content := xiaoShi3FindClass(doc, "content")
	if content == nil {
		return []Book{}, nil
	}
	books := make([]Book, 0, 8)
	for _, li := range xiaoShi3FindAll(content, "li") {
		dt := xiaoShi3FindClass(li, "list-book-dt")
		if dt == nil {
			continue
		}
		links := xiaoShi3FindAll(dt, "a")
		if len(links) == 0 {
			continue
		}
		title := strings.ReplaceAll(xiaoShi3Text(links[0]), "-", "")
		fromURL := xiaoShi3Attr(links[0], "href")
		if fromURL == "" {
			continue
		}
		parts := strings.Split(strings.TrimRight(fromURL, "/"), "/")
		id := parts[len(parts)-1]
		if id == "" {
			continue
		}
		count := 0
		if len(links) > 1 {
			if n := xiaoShi3DigitsRe.FindString(xiaoShi3Text(links[1])); n != "" {
				count, _ = strconv.Atoi(n)
			}
		}
		author := ""
		if boyin := xiaoShi3FindClass(li, "book-boyin"); boyin != nil {
			if a := xiaoShi3FindAll(boyin, "a"); len(a) > 0 {
				author = xiaoShi3Text(a[0])
			} else {
				author = xiaoShi3Text(boyin)
			}
		}
		cover := ""
		if img := xiaoShi3FindAll(li, "img"); len(img) > 0 {
			cover = xiaoShi3Attr(img[0], "src")
		}
		intro := ""
		if des := xiaoShi3FindClass(li, "list-book-des"); des != nil {
			intro = xiaoShi3Text(des)
		}
		if len(intro) > 5000 {
			intro = intro[:5000]
		}
		books = append(books, Book{
			ID:           id,
			Title:        title,
			Author:       author,
			CoverURL:     cover,
			Intro:        intro,
			SourceID:     xiaoShi3ID,
			SourceName:   xiaoShi3Name,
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

func (s *XiaoShi3Source) Detail(ctx context.Context, book Book) ([]Chapter, error) {
	if strings.TrimSpace(book.ID) == "" {
		return nil, errors.New("xiaoshi3: 缺少专辑 ID")
	}
	fromURL := strings.TrimSpace(book.DetailURL)
	if fromURL == "" {
		fromURL = "/" + strings.TrimLeft(book.ID, "/")
	}
	base := strings.TrimRight(s.baseURL, "/")
	pageURL := fromURL
	if !strings.Contains(pageURL, "m.itingshu.net") {
		if !strings.HasPrefix(pageURL, "http") {
			pageURL = base + pageURL
		}
	}
	raw, err := s.request(ctx, http.MethodGet, pageURL, nil, nil)
	if err != nil {
		return nil, err
	}
	if strings.Contains(raw, "小说不存在或者被禁止查看") {
		return nil, errors.New("xiaoshi3: 这本书没有数据，请在搜索页换一个资源")
	}
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("xiaoshi3: 解析专辑页失败: %w", err)
	}
	catalogPath := ""
	for _, a := range xiaoShi3FindAll(doc, "a") {
		if strings.Contains(xiaoShi3Text(a), "查看完整目录") {
			catalogPath = xiaoShi3Attr(a, "href")
			break
		}
	}
	if catalogPath == "" {
		return nil, errors.New("xiaoshi3: 获取目录地址失败，请稍后重试")
	}
	catalogURL := catalogPath
	if !strings.Contains(catalogURL, "itingshu.net") {
		catalogURL = base + catalogURL
	}
	sep := "?"
	if strings.Contains(catalogURL, "?") {
		sep = "&"
	}
	var chapters []Chapter
	seen := map[string]bool{}
	total := 0
	for page := 1; page <= 100; page++ {
		rawPage, err := s.request(ctx, http.MethodGet, fmt.Sprintf("%s%spage=%d&sort=asc", catalogURL, sep, page), nil, nil)
		if err != nil {
			return nil, err
		}
		if strings.Contains(rawPage, "小说不存在或者被禁止查看") {
			return nil, errors.New("xiaoshi3: 这本书没有数据，请在搜索页换一个资源")
		}
		pageDoc, err := html.Parse(strings.NewReader(rawPage))
		if err != nil {
			return nil, fmt.Errorf("xiaoshi3: 解析目录页失败: %w", err)
		}
		if total == 0 {
			if header := xiaoShi3FindClass(pageDoc, "novel-header-l"); header != nil {
				if span := xiaoShi3FindAll(header, "span"); len(span) > 0 {
					if n := xiaoShi3DigitsRe.FindString(xiaoShi3Text(span[0])); n != "" {
						total, _ = strconv.Atoi(n)
					}
				}
			}
		}
		list := xiaoShi3FindClass(pageDoc, "novel-text-list")
		if list == nil {
			break
		}
		added := 0
		for _, a := range xiaoShi3FindAll(list, "a") {
			href := xiaoShi3Attr(a, "href")
			title := xiaoShi3Text(a)
			if href == "" || title == "" {
				continue
			}
			if seen[href] {
				continue
			}
			seen[href] = true
			digits := strings.ReplaceAll(xiaoShi3AllDigits(href), book.ID, "")
			if digits == "" {
				digits = xiaoShi3AllDigits(href)
			}
			chapters = append(chapters, Chapter{
				ID:    digits,
				Title: title,
				Index: len(chapters) + 1,
				Extra: href,
			})
			added++
		}
		if added == 0 || (total > 0 && len(chapters) >= total) {
			break
		}
	}
	if len(chapters) == 0 {
		return nil, errors.New("xiaoshi3: 该专辑没有可播放章节")
	}
	return chapters, nil
}

type xiaoShi3PlayResp struct {
	Status json.RawMessage `json:"status"`
	Msg    string          `json:"msg"`
	URL    string          `json:"url"`
}

func (s *XiaoShi3Source) Stream(ctx context.Context, book Book, chapter Chapter) (string, error) {
	if strings.TrimSpace(chapter.URL) != "" {
		return chapter.URL, nil
	}
	fromURL := strings.TrimSpace(chapter.Extra)
	if fromURL == "" {
		return "", errors.New("xiaoshi3: 章节缺少播放页面地址")
	}
	pageURL := fromURL
	if !strings.Contains(pageURL, "www.itingshu.net") && !strings.HasPrefix(pageURL, "http") {
		pageURL = strings.TrimRight(s.streamBase, "/") + pageURL
	}
	raw, err := s.request(ctx, http.MethodGet, pageURL, nil, map[string]string{
		"Cookie": "s.cookie",
	})
	if err != nil {
		return "", err
	}
	if strings.Contains(raw, "小说不存在或者被禁止查看") {
		return "", errors.New("xiaoshi3: 这一集没有内容，可以在搜索页换一个资源")
	}
	meta := map[string]string{}
	for _, m := range xiaoShi3MetaRe.FindAllStringSubmatch(raw, -1) {
		meta[m[1]] = m[2]
	}
	sc, albumID, trackID, sort := meta["_c"], meta["_b"], meta["_p"], meta["_d"]
	if albumID == "" {
		return "", errors.New("xiaoshi3: 获取失败，请稍后重试")
	}
	if sc == "" || trackID == "" {
		return "", errors.New("xiaoshi3: 播放页面缺少必要参数")
	}
	form := url.Values{}
	form.Set("nid", albumID)
	form.Set("cid", trackID)
	form.Set("sort", sort)
	headers := map[string]string{
		"Cookie":           "s.cookie",
		"sp":               xiaoShiTransform(sc),
		"sc":               sc,
		"Connection":       "keep-alive",
		"X-Requested-With": "XMLHttpRequest",
	}
	rawResp, err := s.request(ctx, http.MethodPost, s.playURL, form, headers)
	if err != nil {
		return "", err
	}
	if strings.Contains(rawResp, "error code: 520") {
		return "", errors.New("xiaoshi3: 获取播放地址失败，请稍后重试")
	}
	var body xiaoShi3PlayResp
	if err := json.Unmarshal([]byte(rawResp), &body); err != nil {
		return "", fmt.Errorf("xiaoshi3: decode: %w", err)
	}
	if flexInt(body.Status) != 200 {
		msg := strings.TrimSpace(body.Msg)
		switch {
		case strings.Contains(msg, "登录"):
			return "", errors.New("xiaoshi3: 需要登录或会话已过期")
		case strings.Contains(msg, "访问过快"):
			return "", errors.New("xiaoshi3: 访问太快，请稍后再试（小十官方有频次控制）")
		case flexInt(body.Status) == 400 || flexInt(body.Status) == 404:
			return "", errors.New("xiaoshi3: 这一集没有数据，请更新目录后重试")
		case msg != "":
			return "", fmt.Errorf("xiaoshi3: %s", msg)
		default:
			return "", errors.New("xiaoshi3: 获取播放地址失败")
		}
	}
	if strings.TrimSpace(body.URL) == "" {
		return "", errors.New("xiaoshi3: 该章节没有返回播放地址")
	}
	return body.URL, nil
}

func xiaoShi3AllDigits(s string) string {
	return strings.Join(xiaoShi3DigitsRe.FindAllString(s, -1), "")
}

func xiaoShi3FindClass(n *html.Node, class string) *html.Node {
	if n == nil {
		return nil
	}
	if n.Type == html.ElementNode {
		for _, attr := range n.Attr {
			if attr.Key != "class" {
				continue
			}
			for _, f := range strings.Fields(attr.Val) {
				if f == class {
					return n
				}
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if got := xiaoShi3FindClass(c, class); got != nil {
			return got
		}
	}
	return nil
}

func xiaoShi3FindAll(n *html.Node, tag string) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == tag {
			out = append(out, node)
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	if n != nil {
		walk(n)
	}
	return out
}

func xiaoShi3Attr(n *html.Node, key string) string {
	if n == nil {
		return ""
	}
	for _, attr := range n.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}

func xiaoShi3Text(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.TrimSpace(strings.Join(strings.Fields(b.String()), " "))
}
