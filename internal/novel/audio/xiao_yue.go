package audio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

const (
	xiaoYueID   = "xiaoyue"
	xiaoYueName = "小悦听书"

	xiaoYueBaseURL   = "http://www.yuetingba.cn"
	xiaoYueSearchURL = xiaoYueBaseURL + "/Search"
	xiaoYueDetailURL = xiaoYueBaseURL + "/book/detail"
	xiaoYuePlayURL   = xiaoYueBaseURL + "/api/app/docs-listen"
)

// XiaoYueSource reads 阅听吧 (yuetingba.cn), the site behind 飞鸟听书's 小悦
// line. Search and album pages are server-rendered HTML; stream URLs are
// resolved per track through the site's play-info JSON API. The upstream site
// exposes no free/paid marker on these pages, so every result is kept.
type XiaoYueSource struct {
	client    *http.Client
	baseURL   string
	searchURL string
	detailURL string
	playURL   string
}

// NewXiaoYueSource builds a 小悦听书 source.
func NewXiaoYueSource(client *http.Client) *XiaoYueSource {
	if client == nil {
		client = http.DefaultClient
	}
	return &XiaoYueSource{
		client:    client,
		baseURL:   xiaoYueBaseURL,
		searchURL: xiaoYueSearchURL,
		detailURL: xiaoYueDetailURL,
		playURL:   xiaoYuePlayURL,
	}
}

func (s *XiaoYueSource) ID() string   { return xiaoYueID }
func (s *XiaoYueSource) Name() string { return xiaoYueName }

func (s *XiaoYueSource) fetch(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	if s.baseURL != "" {
		req.Header.Set("Referer", strings.TrimRight(s.baseURL, "/")+"/")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("xiaoyue: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("xiaoyue: read: %w", err)
	}
	return body, nil
}

func (s *XiaoYueSource) resolveURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw
	}
	if strings.HasPrefix(raw, "//") {
		return "http:" + raw
	}
	base := strings.TrimRight(s.baseURL, "/")
	if base == "" {
		base = xiaoYueBaseURL
	}
	return base + "/" + strings.TrimLeft(raw, "/")
}

func xiaoYueParse(body []byte) (*html.Node, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("xiaoyue: parse HTML: %w", err)
	}
	return doc, nil
}

func xiaoYueAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func xiaoYueHasClass(n *html.Node, class string) bool {
	if n == nil || n.Type != html.ElementNode {
		return false
	}
	for _, c := range strings.Fields(xiaoYueAttr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}

func xiaoYueHasClasses(n *html.Node, classes ...string) bool {
	if n == nil || n.Type != html.ElementNode {
		return false
	}
	tokens := strings.Fields(xiaoYueAttr(n, "class"))
	for _, want := range classes {
		found := false
		for _, tok := range tokens {
			if tok == want {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func xiaoYueFind(n *html.Node, match func(*html.Node) bool) *html.Node {
	if n == nil {
		return nil
	}
	if n.Type == html.ElementNode && match(n) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if got := xiaoYueFind(c, match); got != nil {
			return got
		}
	}
	return nil
}

func xiaoYueFindAll(root *html.Node, match func(*html.Node) bool) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n == nil {
			return
		}
		if n.Type == html.ElementNode && match(n) {
			out = append(out, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return out
}

func xiaoYueByClass(root *html.Node, class string) *html.Node {
	return xiaoYueFind(root, func(n *html.Node) bool {
		return xiaoYueHasClass(n, class)
	})
}

func xiaoYueAllByClass(root *html.Node, class string) []*html.Node {
	return xiaoYueFindAll(root, func(n *html.Node) bool {
		return xiaoYueHasClass(n, class)
	})
}

func xiaoYueFirstTag(root *html.Node, tag string) *html.Node {
	return xiaoYueFind(root, func(n *html.Node) bool {
		return n.Data == tag
	})
}

func xiaoYueAllTags(root *html.Node, tag string) []*html.Node {
	return xiaoYueFindAll(root, func(n *html.Node) bool {
		return n.Data == tag
	})
}

func xiaoYueText(n *html.Node) string {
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
	return strings.Join(strings.Fields(b.String()), " ")
}

func xiaoYueTrimRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func xiaoYueAlbumID(fromURL string) string {
	idx := strings.Index(fromURL, "detail/")
	if idx < 0 {
		return ""
	}
	rest := fromURL[idx+len("detail/"):]
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

func xiaoYueTrackID(href string) string {
	href = strings.TrimSpace(href)
	if idx := strings.Index(href, "/book/ting/"); idx >= 0 {
		rest := href[idx+len("/book/ting/"):]
		if end := strings.IndexAny(rest, "?#"); end >= 0 {
			rest = rest[:end]
		}
		return rest
	}
	return strings.TrimPrefix(href, "/book/ting/")
}

func (s *XiaoYueSource) Search(ctx context.Context, keyword string) ([]Book, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("xiaoyue: 请输入书名或主播")
	}
	q := url.Values{}
	q.Set("type", "1")
	q.Set("name", keyword)
	body, err := s.fetch(ctx, s.searchURL+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	doc, err := xiaoYueParse(body)
	if err != nil {
		return nil, err
	}
	items := xiaoYueAllByClass(doc, "section-box-list-item")
	books := make([]Book, 0, len(items))
	for _, item := range items {
		titleBox := xiaoYueByClass(item, "box-list-item-text-title")
		link := xiaoYueFirstTag(titleBox, "a")
		if link == nil {
			continue
		}
		title := strings.TrimSpace(xiaoYueText(link))
		fromURL := s.resolveURL(xiaoYueAttr(link, "href"))
		id := xiaoYueAlbumID(fromURL)
		if id == "" {
			continue
		}
		author := ""
		if speaker := xiaoYueByClass(item, "box-list-item-text-autspeaker"); speaker != nil {
			links := xiaoYueAllTags(speaker, "a")
			if len(links) >= 2 {
				author = xiaoYueText(links[1])
			} else if len(links) == 1 {
				author = xiaoYueText(links[0])
			}
		}
		cover := ""
		if img := xiaoYueFirstTag(item, "img"); img != nil {
			cover = s.resolveURL(xiaoYueAttr(img, "src"))
		}
		intro := ""
		if introNode := xiaoYueByClass(item, "box-list-item-text-intro"); introNode != nil {
			intro = xiaoYueTrimRunes(xiaoYueText(introNode), 1000)
		}
		books = append(books, Book{
			ID:         id,
			Title:      title,
			Author:     strings.TrimSpace(author),
			CoverURL:   cover,
			Intro:      intro,
			SourceID:   xiaoYueID,
			SourceName: xiaoYueName,
		})
	}
	return books, nil
}

func xiaoYueTotalCount(doc *html.Node) int {
	tabs := xiaoYueByClass(doc, "nav-tabs")
	if tabs == nil {
		return 0
	}
	links := xiaoYueAllTags(tabs, "a")
	if len(links) == 0 {
		return 0
	}
	text := xiaoYueText(links[len(links)-1])
	parts := strings.Split(text, "-")
	if len(parts) < 2 {
		return 0
	}
	raw := strings.ReplaceAll(parts[1], " ", "")
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func (s *XiaoYueSource) Detail(ctx context.Context, book Book) ([]Chapter, error) {
	bookID := strings.TrimSpace(book.ID)
	if bookID == "" {
		return nil, errors.New("xiaoyue: 缺少专辑 ID")
	}
	const pageSize = 200
	var chapters []Chapter
	for page := 1; page <= 50; page++ {
		offset := (page - 1) * pageSize
		pageURL := fmt.Sprintf("%s/%s/%d", s.detailURL, url.PathEscape(bookID), offset)
		body, err := s.fetch(ctx, pageURL)
		if err != nil {
			return nil, err
		}
		doc, err := xiaoYueParse(body)
		if err != nil {
			return nil, err
		}
		items := xiaoYueFindAll(doc, func(n *html.Node) bool {
			return xiaoYueHasClasses(n, "col-md-10", "col-xs-10")
		})
		for _, item := range items {
			link := xiaoYueFirstTag(item, "a")
			if link == nil {
				continue
			}
			title := strings.TrimSpace(xiaoYueText(link))
			trackID := xiaoYueTrackID(xiaoYueAttr(link, "href"))
			if trackID == "" {
				continue
			}
			index := offset + len(chapters) + 1
			chapters = append(chapters, Chapter{
				ID:    trackID,
				Title: title,
				Index: index,
				Extra: trackID,
			})
		}
		total := xiaoYueTotalCount(doc)
		if len(items) < pageSize || (total > 0 && len(chapters) >= total) {
			break
		}
	}
	if len(chapters) == 0 {
		return nil, errors.New("xiaoyue: 该专辑没有可播放章节")
	}
	return chapters, nil
}

type xiaoYuePlayInfo struct {
	Message  string `json:"message"`
	AudioURL string `json:"audioUrl"`
}

func (s *XiaoYueSource) Stream(ctx context.Context, book Book, chapter Chapter) (string, error) {
	if strings.TrimSpace(chapter.URL) != "" {
		return chapter.URL, nil
	}
	trackID := strings.TrimSpace(chapter.Extra)
	if trackID == "" {
		trackID = strings.TrimSpace(chapter.ID)
	}
	if trackID == "" {
		return "", errors.New("xiaoyue: 章节缺少资源 ID")
	}
	playURL := fmt.Sprintf("%s/%s/play-info", s.playURL, url.PathEscape(trackID))
	body, err := s.fetch(ctx, playURL)
	if err != nil {
		return "", err
	}
	var info xiaoYuePlayInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return "", fmt.Errorf("xiaoyue: decode: %w", err)
	}
	if info.Message == "msg!" {
		return "", errors.New("xiaoyue: 该资源访问太快，请稍等一会再试，或在搜索页换其它资源")
	}
	if audioURL := strings.TrimSpace(info.AudioURL); audioURL != "" {
		return audioURL, nil
	}
	if msg := strings.TrimSpace(info.Message); msg != "" {
		return "", fmt.Errorf("xiaoyue: 未获取到音频地址：%s", msg)
	}
	return "", errors.New("xiaoyue: 未获取到音频地址，请稍后重试或换其它资源")
}
