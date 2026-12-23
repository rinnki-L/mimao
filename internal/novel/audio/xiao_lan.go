package audio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	xiaoLanID   = "xiaolan"
	xiaoLanName = "小兰听书"

	xiaoLanSearchURL = "https://m.lrts.me/ajax/searchBook"
	xiaoLanMenuURL   = "https://m.lrts.me/ajax/getBookMenu"
	xiaoLanPlayURL   = "https://m.lrts.me/ajax/getPlayPath"

	// 飞鸟听书内置的懒人听书会话。菜单接口需要它，含会员章节的播放地址也
	// 依赖它；因此小兰线路可以照常播放飞鸟里“付费/会员”的专辑，而不按
	// 免费/付费过滤。若上游会话过期，仅需替换这两个常量。
	xiaoLanCookie   = "Hm_lvt_ada61571fd48bb3f905f5fd1d6ef0ec4=1764315164; token=be1ca742b077755327aec6d55e02c86055c2af969821938a66d1c05d5f4e0388cdc0ab06ff9fa6d4c1e95e9309a5d7f37c6c1864731738f6a1c1a8fb7b309aece8e065902d2ee414a7b09c5c645198f05b4c360c83db44557a7cf2573f5b1246; token.sig=tPAcKLHmgcedrS18Dv8NMJOhPHw"
	xiaoLanCookiePC = "wsid=b4fa77e31b074680e8913259ca23a0e81f47bc8f0a1af69c393f3985f6d4fd2e5d5237261825e14f7364ad3be4f68abe40fd0f4871bc4b5db8fe2d82b149ab7b54b4deb51bc499de8a389ef7ab1f09c9"
)

// XiaoLanSource reads 懒人听书 (lrts) through 飞鸟听书's bundled session and
// resolves both free and member/paid chapters.
type XiaoLanSource struct {
	client    *http.Client
	searchURL string
	menuURL   string
	playURL   string
	cookie    string
	cookiePC  string
	userAgent string
}

// NewXiaoLanSource builds a 小兰听书 source.
func NewXiaoLanSource(client *http.Client) *XiaoLanSource {
	return &XiaoLanSource{
		client:    client,
		searchURL: xiaoLanSearchURL,
		menuURL:   xiaoLanMenuURL,
		playURL:   xiaoLanPlayURL,
		cookie:    xiaoLanCookie,
		cookiePC:  xiaoLanCookiePC,
		userAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 16_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148",
	}
}

func (s *XiaoLanSource) ID() string   { return xiaoLanID }
func (s *XiaoLanSource) Name() string { return xiaoLanName }

func (s *XiaoLanSource) request(ctx context.Context, rawURL, cookie string) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", s.userAgent)
	req.Header.Set("Referer", "https://m.lrts.me/")
	req.Header.Set("xweb_xhr", "1")
	req.Header.Set("X-Custom-Info", "weapp")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("xiaolan: HTTP %d", resp.StatusCode)
	}
	var buf json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&buf); err != nil {
		return nil, fmt.Errorf("xiaolan: decode: %w", err)
	}
	return buf, nil
}

func flexString(v json.RawMessage) string {
	s := strings.TrimSpace(string(v))
	if s == "" || s == "null" {
		return ""
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var out string
		if err := json.Unmarshal(v, &out); err == nil {
			return out
		}
	}
	return s
}

func flexInt(v json.RawMessage) int {
	n, _ := strconv.Atoi(flexString(v))
	return n
}

type xiaoLanSearchResp struct {
	Status    json.RawMessage `json:"status"`
	APIStatus json.RawMessage `json:"apiStatus"`
	Msg       string          `json:"msg"`
	List      []struct {
		ID        json.RawMessage `json:"id"`
		Name      string          `json:"name"`
		Announcer string          `json:"announcer"`
		NickName  string          `json:"nickName"`
		Cover     string          `json:"cover"`
		Desc      string          `json:"desc"`
		Sections  json.RawMessage `json:"sections"`
	} `json:"list"`
}

func (s *XiaoLanSource) Search(ctx context.Context, keyword string) ([]Book, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("xiaolan: 请输入书名或主播")
	}
	q := url.Values{}
	q.Set("keyWord", keyword)
	q.Set("pageSize", "30")
	q.Set("pageNum", "1")
	raw, err := s.request(ctx, s.searchURL+"?"+q.Encode(), s.cookie)
	if err != nil {
		return nil, err
	}
	var body xiaoLanSearchResp
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("xiaolan: decode: %w", err)
	}
	if flexInt(body.Status) != 0 {
		return nil, fmt.Errorf("xiaolan: %s", firstNonEmpty(body.Msg, "搜索失败"))
	}
	books := make([]Book, 0, len(body.List))
	for _, it := range body.List {
		id := flexString(it.ID)
		if id == "" {
			continue
		}
		author := strings.TrimSpace(it.Announcer)
		if author == "" {
			author = strings.TrimSpace(it.NickName)
		}
		books = append(books, Book{
			ID:           id,
			Title:        strings.TrimSpace(it.Name),
			Author:       strings.TrimPrefix(author, "主播"),
			CoverURL:     it.Cover,
			Intro:        it.Desc,
			SourceID:     xiaoLanID,
			SourceName:   xiaoLanName,
			ChapterCount: flexInt(it.Sections),
		})
	}
	return books, nil
}

type xiaoLanMenuResp struct {
	Status   json.RawMessage `json:"status"`
	Msg      string          `json:"msg"`
	Sections int             `json:"sections"`
	List     []struct {
		ID      json.RawMessage `json:"id"`
		Section int             `json:"section"`
		Name    string          `json:"name"`
		PayType json.RawMessage `json:"payType"`
		Length  int             `json:"length"`
	} `json:"list"`
}

func (s *XiaoLanSource) Detail(ctx context.Context, book Book) ([]Chapter, error) {
	if strings.TrimSpace(book.ID) == "" {
		return nil, errors.New("xiaolan: 缺少专辑 ID")
	}
	const pageSize = 60
	var chapters []Chapter
	for page := 1; page <= 50; page++ {
		q := url.Values{}
		q.Set("bookId", book.ID)
		q.Set("pageNum", strconv.Itoa(page))
		q.Set("pageSize", strconv.Itoa(pageSize))
		q.Set("sortType", "0")
		raw, err := s.request(ctx, s.menuURL+"?"+q.Encode(), s.cookie)
		if err != nil {
			return nil, err
		}
		var body xiaoLanMenuResp
		if err := json.Unmarshal(raw, &body); err != nil {
			return nil, fmt.Errorf("xiaolan: decode: %w", err)
		}
		if flexInt(body.Status) != 0 {
			return nil, fmt.Errorf("xiaolan: %s", firstNonEmpty(body.Msg, "读取章节失败"))
		}
		for _, it := range body.List {
			id := flexString(it.ID)
			if id == "" || it.Section <= 0 {
				continue
			}
			payType := flexString(it.PayType)
			chapters = append(chapters, Chapter{
				ID:       fmt.Sprintf("%s__%d", id, it.Section),
				Title:    strings.TrimSpace(it.Name),
				Index:    it.Section,
				Duration: time.Duration(it.Length) * time.Second,
				Extra:    fmt.Sprintf("%s__%d__%s", id, it.Section, payType),
			})
		}
		if len(body.List) < pageSize || (body.Sections > 0 && len(chapters) >= body.Sections) {
			break
		}
	}
	if len(chapters) == 0 {
		return nil, errors.New("xiaolan: 该专辑没有可播放章节")
	}
	return chapters, nil
}

type xiaoLanPlayResp struct {
	Status json.RawMessage `json:"status"`
	Msg    string          `json:"msg"`
	List   []struct {
		Path string `json:"path"`
	} `json:"list"`
	Data *struct {
		Path string `json:"path"`
	} `json:"data"`
}

func (s *XiaoLanSource) Stream(ctx context.Context, book Book, chapter Chapter) (string, error) {
	if strings.TrimSpace(chapter.URL) != "" {
		return chapter.URL, nil
	}
	parts := strings.Split(chapter.Extra, "__")
	if len(parts) < 3 {
		parts = strings.Split(chapter.ID, "__")
		if len(parts) < 2 {
			return "", errors.New("xiaolan: 章节缺少资源 ID")
		}
		parts = append(parts, "0")
	}
	resID := parts[0]
	section, err := strconv.Atoi(parts[1])
	if err != nil || section <= 0 {
		return "", errors.New("xiaolan: 章节序号无效")
	}
	payType := parts[2]
	q := url.Values{}
	q.Set("entityId", book.ID)
	q.Set("entityType", "3")
	q.Set("opType", "1")
	q.Set("sections", fmt.Sprintf("[%d]", section))
	q.Set("type", "0")
	q.Set("section", strconv.Itoa(section))
	q.Set("id", resID)
	// 免费章节无需会话；付费/会员章节用飞鸟内置会话换取播放地址。
	cookie := s.cookie
	if payType == "0" {
		cookie = ""
	}
	raw, err := s.request(ctx, s.playURL+"?"+q.Encode(), cookie)
	if err != nil {
		return "", err
	}
	var body xiaoLanPlayResp
	if err := json.Unmarshal(raw, &body); err != nil {
		return "", fmt.Errorf("xiaolan: decode: %w", err)
	}
	if flexInt(body.Status) != 0 {
		return "", fmt.Errorf("xiaolan: %s", firstNonEmpty(body.Msg, "获取播放地址失败"))
	}
	if len(body.List) > 0 && strings.TrimSpace(body.List[0].Path) != "" {
		return body.List[0].Path, nil
	}
	if body.Data != nil && strings.TrimSpace(body.Data.Path) != "" {
		return body.Data.Path, nil
	}
	return "", errors.New("xiaolan: 该章节没有返回播放地址")
}
