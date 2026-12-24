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
	xiaoShi2ID   = "xiaoshi2"
	xiaoShi2Name = "小十听书·备用1"

	xiaoShi2BaseURL   = "https://m.ysts.cc"
	xiaoShi2SearchURL = "https://www.ysts.cc/search.html"
	xiaoShi2PlayURL   = "https://m.ysts.cc/api/act/play"

	xiaoShi2UA = "Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/116.0.5845.97 Safari/537.36"

	// 飞鸟内置 PTCMS 会话（原 XiaoShiService 中内置的同款站点 cookie）。
	xiaoShi2Cookie = "3ecb54fe5952b8a0920e89f79e1514c0=ead9541b725005e3d8b0f8ad7d79010e;PTCMS_token=5083b3935cd9a2d75ac3fc009911cf60;PTCMS_usernames=%E5%90%AC%E5%8F%8B_27289;PHPSESSID=dsis90cd81mdv6ajnrg3phlrg7;PTCMS_username=juzikantu@163.com;PTCMS_userid=25457;PTCMS_history=28485,201874;PTCMS_logintime=1757831447"
)

var (
	xiaoShi2MetaRe   = regexp.MustCompile(`(?s)<meta[^>]*name="(_[cbpd])"[^>]*content="([^"]*)"`)
	xiaoShi2DigitsRe = regexp.MustCompile(`\d+`)
)

// XiaoShi2Source ports 飞鸟's 小十备用1 line (ysts.cc): HTML search, HTML album
// catalog pages and the /api/act/play endpoint.
type XiaoShi2Source struct {
	client    *http.Client
	baseURL   string
	searchURL string
	playURL   string
	cookie    string
}

// NewXiaoShi2Source builds the 小十备用1 source.
func NewXiaoShi2Source(client *http.Client) *XiaoShi2Source {
	if client == nil {
		client = http.DefaultClient
	}
	return &XiaoShi2Source{
		client:    client,
		baseURL:   xiaoShi2BaseURL,
		searchURL: xiaoShi2SearchURL,
		playURL:   xiaoShi2PlayURL,
		cookie:    xiaoShi2Cookie,
	}
}

func (s *XiaoShi2Source) ID() string   { return xiaoShi2ID }
func (s *XiaoShi2Source) Name() string { return xiaoShi2Name }

func (s *XiaoShi2Source) request(ctx context.Context, method, rawURL string, form url.Values, headers map[string]string) (string, error) {
	var body io.Reader = strings.NewReader("")
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", xiaoShi2UA)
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
		return "", fmt.Errorf("xiaoshi2: HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (s *XiaoShi2Source) Search(ctx context.Context, keyword string) ([]Book, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("xiaoshi2: 请输入书名或主播")
	}
	raw, err := s.request(ctx, http.MethodPost, s.searchURL, url.Values{"searchword": {keyword}}, nil)
	if err != nil {
		return nil, err
	}
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("xiaoshi2: 解析搜索页失败: %w", err)
	}
	works := xiaoShi2FindClass(doc, "list-works")
	if works == nil {
		return []Book{}, nil
	}
	books := make([]Book, 0, 8)
	for _, li := range xiaoShi2FindAll(works, "li") {
		dt := xiaoShi2FindClass(li, "list-book-dt")
		if dt == nil {
			continue
		}
		link := xiaoShi2FindAll(dt, "a")
		if len(link) == 0 {
			continue
		}
		title := strings.ReplaceAll(xiaoShi2Text(link[0]), "-", "")
		fromURL := xiaoShi2Attr(link[0], "href")
		if fromURL == "" {
			continue
		}
		parts := strings.Split(strings.TrimRight(fromURL, "/"), "/")
		id := parts[len(parts)-1]
		if id == "" {
			continue
		}
		author := ""
		if au := xiaoShi2FindClass(li, "book-author"); au != nil {
			if a := xiaoShi2FindAll(au, "a"); len(a) > 0 {
				author = xiaoShi2Text(a[0])
			} else {
				author = xiaoShi2Text(au)
			}
		}
		cover := ""
		if img := xiaoShi2FindAll(li, "img"); len(img) > 0 {
			cover = xiaoShi2Attr(img[0], "data-original")
			if cover == "" {
				cover = xiaoShi2Attr(img[0], "src")
			}
		}
		intro := ""
		if des := xiaoShi2FindClass(li, "list-book-des"); des != nil {
			intro = xiaoShi2Text(des)
		}
		if len(intro) > 1000 {
			intro = intro[:1000]
		}
		books = append(books, Book{
			ID:         id,
			Title:      title,
			Author:     author,
			CoverURL:   cover,
			Intro:      intro,
			SourceID:   xiaoShi2ID,
			SourceName: xiaoShi2Name,
			Free:       true,
			DetailURL:  fromURL,
		})
		if len(books) >= 8 {
			break
		}
	}
	return books, nil
}

func (s *XiaoShi2Source) Detail(ctx context.Context, book Book) ([]Chapter, error) {
	if strings.TrimSpace(book.ID) == "" {
		return nil, errors.New("xiaoshi2: 缺少专辑 ID")
	}
	fromURL := strings.TrimSpace(book.DetailURL)
	if fromURL == "" {
		fromURL = "/" + strings.TrimLeft(book.ID, "/")
	}
	base := strings.TrimRight(s.baseURL, "/")
	pageURL := fromURL
	if !strings.HasPrefix(pageURL, "http") {
		pageURL = base + pageURL
	}
	raw, err := s.request(ctx, http.MethodGet, pageURL, nil, nil)
	if err != nil {
		return nil, err
	}
	if strings.Contains(raw, "小说不存在或者被禁止查看") {
		return nil, errors.New("xiaoshi2: 这本书没有数据，请在搜索页换一个资源")
	}
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("xiaoshi2: 解析专辑页失败: %w", err)
	}
	catalogPath := ""
	for _, a := range xiaoShi2FindAll(doc, "a") {
		if strings.Contains(xiaoShi2Text(a), "全部章节") {
			catalogPath = xiaoShi2Attr(a, "href")
			break
		}
	}
	if catalogPath == "" {
		return nil, errors.New("xiaoshi2: 获取目录地址失败，请稍后重试")
	}
	catalogURL := catalogPath
	if !strings.Contains(catalogURL, "ysts.cc") {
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
		rawPage, err := s.request(ctx, http.MethodGet, fmt.Sprintf("%s%spage=%d&sort=desc", catalogURL, sep, page), nil, nil)
		if err != nil {
			return nil, err
		}
		if strings.Contains(rawPage, "error code: 520") {
			return nil, errors.New("xiaoshi2: 获取目录失败，请稍后重试")
		}
		if strings.Contains(rawPage, "小说不存在或者被禁止查看") {
			return nil, errors.New("xiaoshi2: 这本书没有数据，请在搜索页换一个资源")
		}
		pageDoc, err := html.Parse(strings.NewReader(rawPage))
		if err != nil {
			return nil, fmt.Errorf("xiaoshi2: 解析目录页失败: %w", err)
		}
		if total == 0 {
			if top := xiaoShi2FindClass(pageDoc, "playlist-top"); top != nil {
				if span := xiaoShi2FindAll(top, "span"); len(span) > 0 {
					if n := xiaoShi2DigitsRe.FindString(xiaoShi2Text(span[0])); n != "" {
						total, _ = strconv.Atoi(n)
					}
				}
			}
		}
		list := xiaoShi2FindClass(pageDoc, "play-list")
		if list == nil {
			break
		}
		added := 0
		for _, a := range xiaoShi2FindAll(list, "a") {
			href := xiaoShi2Attr(a, "href")
			title := xiaoShi2AnchorTitle(a)
			if href == "" || title == "" {
				continue
			}
			if seen[href] {
				continue
			}
			seen[href] = true
			digits := strings.ReplaceAll(xiaoShi2AllDigits(href), book.ID, "")
			if digits == "" {
				digits = xiaoShi2AllDigits(href)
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
		return nil, errors.New("xiaoshi2: 该专辑没有可播放章节")
	}
	return chapters, nil
}

type xiaoShi2PlayResp struct {
	Status json.RawMessage `json:"status"`
	Msg    string          `json:"msg"`
	URL    string          `json:"url"`
}

func (s *XiaoShi2Source) Stream(ctx context.Context, book Book, chapter Chapter) (string, error) {
	if strings.TrimSpace(chapter.URL) != "" {
		return chapter.URL, nil
	}
	fromURL := strings.TrimSpace(chapter.Extra)
	if fromURL == "" {
		return "", errors.New("xiaoshi2: 章节缺少播放页面地址")
	}
	base := strings.TrimRight(s.baseURL, "/")
	pageURL := fromURL
	if !strings.HasPrefix(pageURL, "http") {
		pageURL = base + pageURL
	}
	raw, err := s.request(ctx, http.MethodGet, pageURL, nil, map[string]string{
		"User-Agent": "PostmanRuntime-ApipostRuntime/1.1.0",
	})
	if err != nil {
		return "", err
	}
	if strings.Contains(raw, "小说不存在或者被禁止查看") {
		return "", errors.New("xiaoshi2: 这一集没有内容，可以在搜索页换一个资源")
	}
	meta := map[string]string{}
	for _, m := range xiaoShi2MetaRe.FindAllStringSubmatch(raw, -1) {
		meta[m[1]] = m[2]
	}
	sc := meta["_c"]
	if sc == "" {
		return "", errors.New("xiaoshi2: 播放页面缺少必要参数")
	}
	albumID, trackID := xiaoShi2ChapterIDs(fromURL)
	if albumID == "" {
		albumID = strings.TrimSpace(book.ID)
	}
	if trackID == "" {
		trackID = strings.TrimSpace(chapter.ID)
	}
	if albumID == "" || trackID == "" {
		return "", errors.New("xiaoshi2: 无法确定章节参数")
	}
	sc2 := xiaoShiTransform(sc)
	form := url.Values{}
	form.Set("nid", albumID)
	form.Set("cid", trackID)
	headers := map[string]string{
		"Cookie":           "s.cookie",
		"st":               sc2,
		"sc":               sc2,
		"Connection":       "keep-alive",
		"X-Requested-With": "XMLHttpRequest",
		"User-Agent":       "PostmanRuntime-ApipostRuntime/1.1.0",
	}
	rawResp, err := s.request(ctx, http.MethodPost, s.playURL, form, headers)
	if err != nil {
		return "", err
	}
	if strings.Contains(rawResp, "error code: 520") {
		return "", errors.New("xiaoshi2: 获取播放地址失败，请稍后重试")
	}
	var body xiaoShi2PlayResp
	if err := json.Unmarshal([]byte(rawResp), &body); err != nil {
		return "", fmt.Errorf("xiaoshi2: decode: %w", err)
	}
	if flexInt(body.Status) != 200 {
		msg := strings.TrimSpace(body.Msg)
		switch {
		case strings.Contains(msg, "登录"):
			return "", errors.New("xiaoshi2: 需要登录或会话已过期")
		case strings.Contains(msg, "访问过快"):
			return "", errors.New("xiaoshi2: 访问太快，请稍后再试（小十官方有频次控制）")
		case strings.Contains(msg, "资源整理中"):
			return "", errors.New("xiaoshi2: 资源整理中，请稍后再试或换一个资源")
		case flexInt(body.Status) == 400 || flexInt(body.Status) == 206:
			return "", errors.New("xiaoshi2: 这一集没有数据，请更新目录后重试")
		case msg != "":
			return "", fmt.Errorf("xiaoshi2: %s", msg)
		default:
			return "", errors.New("xiaoshi2: 获取播放地址失败")
		}
	}
	if strings.TrimSpace(body.URL) == "" {
		return "", errors.New("xiaoshi2: 该章节没有返回播放地址")
	}
	if strings.Contains(body.URL, "tool/87313.mp3") {
		return "", errors.New("xiaoshi2: 获取失败，请换其他资源试试")
	}
	return body.URL, nil
}

// xiaoShi2ChapterIDs extracts the album/track ids from a chapter path such as
// /tingshu/10923/41966.html.
func xiaoShi2ChapterIDs(raw string) (albumID, trackID string) {
	p := raw
	if u, err := url.Parse(raw); err == nil && u.Path != "" {
		p = u.Path
	}
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) >= 2 {
		albumID = parts[len(parts)-2]
		trackID = strings.TrimSuffix(parts[len(parts)-1], ".html")
	}
	return albumID, trackID
}

func xiaoShi2FindClass(n *html.Node, class string) *html.Node {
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
		if got := xiaoShi2FindClass(c, class); got != nil {
			return got
		}
	}
	return nil
}

func xiaoShi2FindAll(n *html.Node, tag string) []*html.Node {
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

func xiaoShi2Attr(n *html.Node, key string) string {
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

func xiaoShi2AllDigits(s string) string {
	return strings.Join(xiaoShi2DigitsRe.FindAllString(s, -1), "")
}

// xiaoShi2AnchorTitle mirrors Java's jieQu(anchorHTML, "</div>", "</a>"):
// the episode title follows the inner numbering div.
func xiaoShi2AnchorTitle(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "div" {
			return
		}
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	if n != nil {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	return strings.TrimSpace(strings.Join(strings.Fields(b.String()), " "))
}

func xiaoShi2Text(n *html.Node) string {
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
