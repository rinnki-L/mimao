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
	xiaoLanErID   = "xiaolaner"
	xiaoLanErName = "小兰听书·备用"

	xiaoLanErSearchURL = "https://m.lrts.me/ajax/search"
	xiaoLanErMenuURL   = "https://m.lrts.me/ajax/getBookMenu"
	xiaoLanErPlayURL   = "https://m.lanrentingshu.com/ajax/getListenPath"
)

// XiaoLanErSource is 飞鸟's second 懒人 line (xiaoLanEr). It uses the album
// audio list and the lanrentingshu listen endpoint instead of the m.lrts.me
// menu/play pair used by XiaoLanSource.
type XiaoLanErSource struct {
	client    *http.Client
	searchURL string
	menuURL   string
	playURL   string
	cookie    string
}

// NewXiaoLanErSource builds the backup 小兰 source.
func NewXiaoLanErSource(client *http.Client) *XiaoLanErSource {
	if client == nil {
		client = http.DefaultClient
	}
	return &XiaoLanErSource{
		client:    client,
		searchURL: xiaoLanErSearchURL,
		menuURL:   xiaoLanErMenuURL,
		playURL:   xiaoLanErPlayURL,
		cookie:    xiaoLanCookie,
	}
}

func (s *XiaoLanErSource) ID() string   { return xiaoLanErID }
func (s *XiaoLanErSource) Name() string { return xiaoLanErName }

func (s *XiaoLanErSource) getJSON(ctx context.Context, rawURL, cookie string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 16_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148")
	req.Header.Set("Referer", "https://m.lrts.me/")
	req.Header.Set("xweb_xhr", "1")
	req.Header.Set("X-Custom-Info", "weapp")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("xiaolaner: HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("xiaolaner: decode: %w", err)
	}
	return nil
}

type xiaoLanErSearchItem struct {
	ID        json.RawMessage `json:"id"`
	Name      string          `json:"name"`
	Announcer string          `json:"announcer"`
	NickName  string          `json:"nickName"`
	Cover     string          `json:"cover"`
	Desc      string          `json:"desc"`
	Sections  int             `json:"sections"`
}

type xiaoLanErSearchResp struct {
	Status    json.RawMessage       `json:"status"`
	APIStatus json.RawMessage       `json:"apiStatus"`
	Msg       string                `json:"msg"`
	List      []xiaoLanErSearchItem `json:"list"`
	Data      *struct {
		BookResult *struct {
			List []xiaoLanErSearchItem `json:"list"`
		} `json:"bookResult"`
		AlbumResult *struct {
			List []xiaoLanErSearchItem `json:"list"`
		} `json:"albumResult"`
	} `json:"data"`
}

func (s *XiaoLanErSource) Search(ctx context.Context, keyword string) ([]Book, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("xiaolaner: 请输入书名或主播")
	}
	q := url.Values{}
	q.Set("pageSize", "10")
	q.Set("keyWord", keyword)
	q.Set("pageNum", "1")
	q.Set("searchOption", "1、2、4")
	var body xiaoLanErSearchResp
	if err := s.getJSON(ctx, s.searchURL+"?"+q.Encode(), s.cookie, &body); err != nil {
		return nil, err
	}
	if flexInt(body.Status) != 0 {
		msg := firstNonEmpty(body.Msg, "搜索失败")
		if strings.Contains(msg, "书籍已下线") {
			return nil, errors.New("xiaolaner: 主播已在所有平台下架这本书了")
		}
		if strings.Contains(msg, "服务器繁忙") {
			return nil, nil
		}
		return nil, fmt.Errorf("xiaolaner: %s", msg)
	}
	items := body.List
	if len(items) == 0 && body.Data != nil {
		if body.Data.BookResult != nil && len(body.Data.BookResult.List) > 0 {
			items = body.Data.BookResult.List
		} else if body.Data.AlbumResult != nil {
			items = body.Data.AlbumResult.List
		}
	}
	books := make([]Book, 0, len(items))
	for _, it := range items {
		id := flexString(it.ID)
		if id == "" {
			continue
		}
		author := strings.TrimSpace(it.Announcer)
		if author == "" {
			author = strings.TrimSpace(it.NickName)
		}
		author = strings.TrimPrefix(author, "主播")
		if len(author) > 8 {
			author = author[:8]
		}
		books = append(books, Book{
			ID:           id,
			Title:        strings.TrimSpace(it.Name),
			Author:       author,
			CoverURL:     strings.Replace(it.Cover, "https", "http", 1),
			Intro:        it.Desc,
			SourceID:     xiaoLanErID,
			SourceName:   xiaoLanErName,
			ChapterCount: it.Sections,
		})
	}
	if len(books) > 3 {
		books = books[:3]
	}
	return books, nil
}

type xiaoLanErMenuResp struct {
	Status   json.RawMessage `json:"status"`
	Msg      string          `json:"msg"`
	Sections int             `json:"sections"`
	List     []struct {
		ID        json.RawMessage `json:"id"`
		SectionID json.RawMessage `json:"sectionId"`
		Section   int             `json:"section"`
		Name      string          `json:"name"`
		Length    int             `json:"length"`
		PayType   json.RawMessage `json:"payType"`
		TmeID     string          `json:"tmeId"`
	} `json:"list"`
}

func (s *XiaoLanErSource) Detail(ctx context.Context, book Book) ([]Chapter, error) {
	if strings.TrimSpace(book.ID) == "" {
		return nil, errors.New("xiaolaner: 缺少专辑 ID")
	}
	const pageSize = 60
	var chapters []Chapter
	for page := 1; page <= 50; page++ {
		q := url.Values{}
		q.Set("bookId", book.ID)
		q.Set("pageNum", strconv.Itoa(page))
		q.Set("pageSize", strconv.Itoa(pageSize))
		q.Set("sortType", "0")
		var body xiaoLanErMenuResp
		if err := s.getJSON(ctx, s.menuURL+"?"+q.Encode(), s.cookie, &body); err != nil {
			return nil, err
		}
		if flexInt(body.Status) != 0 {
			return nil, fmt.Errorf("xiaolaner: %s", firstNonEmpty(body.Msg, "读取章节失败"))
		}
		for _, it := range body.List {
			resID := flexString(it.SectionID)
			if resID == "" {
				resID = flexString(it.ID)
			}
			if resID == "" || it.Section <= 0 {
				continue
			}
			chapters = append(chapters, Chapter{
				ID:       fmt.Sprintf("%s__%d", resID, it.Section),
				Title:    strings.TrimSpace(it.Name),
				Index:    it.Section,
				Duration: time.Duration(it.Length) * time.Second,
				Extra:    fmt.Sprintf("%s__%d__%s", resID, it.Section, flexString(it.PayType)),
			})
		}
		if len(body.List) < pageSize || (body.Sections > 0 && len(chapters) >= body.Sections) {
			break
		}
	}
	if len(chapters) == 0 {
		return nil, errors.New("xiaolaner: 该专辑没有可播放章节")
	}
	return chapters, nil
}

type xiaoLanErPlayResp struct {
	Status json.RawMessage `json:"status"`
	Msg    string          `json:"msg"`
	Data   *struct {
		Path string `json:"path"`
	} `json:"data"`
}

func (s *XiaoLanErSource) Stream(ctx context.Context, book Book, chapter Chapter) (string, error) {
	if strings.TrimSpace(chapter.URL) != "" {
		return chapter.URL, nil
	}
	parts := strings.Split(chapter.ID, "__")
	if len(parts) < 2 {
		return "", errors.New("xiaolaner: 章节缺少资源 ID")
	}
	section, err := strconv.Atoi(parts[1])
	if err != nil || section <= 0 {
		return "", errors.New("xiaolaner: 章节序号无效")
	}
	q := url.Values{}
	q.Set("entityId", book.ID)
	q.Set("entityType", "3")
	q.Set("section", strconv.Itoa(section))
	q.Set("resId", parts[0])
	q.Set("opType", "1")
	q.Set("quality", "1")
	q.Set("_source", "")
	var body xiaoLanErPlayResp
	if err := s.getJSON(ctx, s.playURL+"?"+q.Encode(), s.cookie, &body); err != nil {
		return "", err
	}
	if flexInt(body.Status) != 0 {
		return "", fmt.Errorf("xiaolaner: %s", firstNonEmpty(body.Msg, "获取播放地址失败"))
	}
	if body.Data == nil || strings.TrimSpace(body.Data.Path) == "" {
		return "", errors.New("xiaolaner: 该章节没有返回播放地址")
	}
	return body.Data.Path, nil
}
