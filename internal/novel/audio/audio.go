// Package audio implements 飞鸟听书-style online audiobook sources for the
// novel module. Each Source exposes search, album detail and an audio stream
// URL; playback itself lives in Player so the UI can stay thin.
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

// Book is one audiobook album returned by a source.
type Book struct {
	ID           string
	Title        string
	Author       string
	CoverURL     string
	Intro        string
	SourceID     string
	SourceName   string
	ChapterCount int
	Free         bool
	// DetailURL carries the source's album page path when the source's Detail
	// cannot rebuild it from ID alone (for example 小十's HTML lines).
	DetailURL string
}

// Chapter is one playable episode. URL is set when the album endpoint already
// returns a playable file; otherwise Stream resolves it on demand.
type Chapter struct {
	ID       string
	Title    string
	Index    int
	Duration time.Duration
	URL      string
	// Extra carries source-specific resolve data (for example the chapter
	// resource id/section/pay type used by 小兰 to request a stream URL).
	Extra string
}

// Source is one audiobook provider. Sources must return every album they can
// resolve; whether the upstream site marks an album paid or free is metadata,
// not a playback gate. 飞鸟 resolves paid titles through its own backend, and
// the mimao integration follows the same rule so a paid result stays playable.
type Source interface {
	ID() string
	Name() string
	Search(ctx context.Context, keyword string) ([]Book, error)
	Detail(ctx context.Context, book Book) ([]Chapter, error)
	Stream(ctx context.Context, book Book, chapter Chapter) (string, error)
}

// DefaultSources returns the built-in source set for the 听书 entry.
func DefaultSources(client *http.Client) []Source {
	if client == nil {
		client = http.DefaultClient
	}
	return []Source{
		NewXiaoLanSource(client),
		NewXiaoLanErSource(client),
		NewXiaoBoSource(client),
		NewXiaoKuSource(client),
		NewXiaoGouSource(client),
		NewXiaoQingSource(client),
		NewXiaoShiSource(client),
		NewXiaoShi2Source(client),
		NewXiaoShi3Source(client),
		NewXiaoYueSource(client),
		NewXiaoYinSource(client),
		NewXiaoFanSource(client),
		NewSanMaoSource(client),
		NewXASource(client),
	}
}

// --- 小博 (Bookan / 博看有声) ---

const (
	xiaoBoID   = "xiaobo"
	xiaoBoName = "小博听书"

	xiaoBoSearchURL = "https://es.bookan.com.cn/api/v3/voice/book"
	xiaoBoUnitsURL  = "https://api.bookan.com.cn/voice/album/units"
)

// XiaoBoSource reads Bookan's public voice APIs. Search and album units are
// both direct HTTP JSON, and album units include the playable file URL, so no
// account or signature is needed for free albums.
type XiaoBoSource struct {
	client    *http.Client
	searchURL string
	unitsURL  string
}

// NewXiaoBoSource builds a 小博 source.
func NewXiaoBoSource(client *http.Client) *XiaoBoSource {
	return &XiaoBoSource{
		client:    client,
		searchURL: xiaoBoSearchURL,
		unitsURL:  xiaoBoUnitsURL,
	}
}

func (s *XiaoBoSource) ID() string   { return xiaoBoID }
func (s *XiaoBoSource) Name() string { return xiaoBoName }

func (s *XiaoBoSource) getJSON(ctx context.Context, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 9) AppleWebKit/537.36")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("xiaobo: HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("xiaobo: decode: %w", err)
	}
	return nil
}

type xiaoBoSearchResp struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		List []struct {
			ID    json.Number `json:"id"`
			Name  string      `json:"name"`
			Cover string      `json:"cover"`
			Total int         `json:"total"`
			Extra struct {
				Author string `json:"author"`
			} `json:"extra"`
		} `json:"list"`
	} `json:"data"`
}

func (s *XiaoBoSource) Search(ctx context.Context, keyword string) ([]Book, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("xiaobo: 请输入书名或主播")
	}
	q := url.Values{}
	q.Set("instanceId", "25304")
	q.Set("keyword", keyword)
	q.Set("pageNum", "1")
	q.Set("limitNum", "30")
	var body xiaoBoSearchResp
	if err := s.getJSON(ctx, s.searchURL+"?"+q.Encode(), &body); err != nil {
		return nil, err
	}
	if body.Code != 0 {
		return nil, fmt.Errorf("xiaobo: %s", firstNonEmpty(body.Msg, "搜索失败"))
	}
	books := make([]Book, 0, len(body.Data.List))
	for _, it := range body.Data.List {
		books = append(books, Book{
			ID:           it.ID.String(),
			Title:        strings.TrimSpace(it.Name),
			Author:       it.Extra.Author,
			CoverURL:     it.Cover,
			SourceID:     xiaoBoID,
			SourceName:   xiaoBoName,
			ChapterCount: it.Total,
			Free:         true,
		})
	}
	return books, nil
}

type xiaoBoUnitsResp struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		Total int `json:"total"`
		List  []struct {
			ID       json.Number `json:"id"`
			Title    string      `json:"title"`
			Duration int         `json:"duration"`
			File     string      `json:"file"`
		} `json:"list"`
	} `json:"data"`
}

func (s *XiaoBoSource) Detail(ctx context.Context, book Book) ([]Chapter, error) {
	if strings.TrimSpace(book.ID) == "" {
		return nil, errors.New("xiaobo: 缺少专辑 ID")
	}
	const pageSize = 200
	var chapters []Chapter
	for page := 1; page <= 50; page++ {
		q := url.Values{}
		q.Set("album_id", book.ID)
		q.Set("page", strconv.Itoa(page))
		q.Set("num", strconv.Itoa(pageSize))
		q.Set("order", "1")
		var body xiaoBoUnitsResp
		if err := s.getJSON(ctx, s.unitsURL+"?"+q.Encode(), &body); err != nil {
			return nil, err
		}
		if body.Code != 0 {
			return nil, fmt.Errorf("xiaobo: %s", firstNonEmpty(body.Msg, "读取章节失败"))
		}
		for _, it := range body.Data.List {
			chapters = append(chapters, Chapter{
				ID:       it.ID.String(),
				Title:    strings.TrimSpace(it.Title),
				Index:    len(chapters) + 1,
				Duration: time.Duration(it.Duration) * time.Second,
				URL:      it.File,
			})
		}
		if len(body.Data.List) < pageSize || len(chapters) >= body.Data.Total {
			break
		}
	}
	if len(chapters) == 0 {
		return nil, errors.New("xiaobo: 该专辑没有可播放章节")
	}
	return chapters, nil
}

func (s *XiaoBoSource) Stream(ctx context.Context, book Book, chapter Chapter) (string, error) {
	if strings.TrimSpace(chapter.URL) != "" {
		return chapter.URL, nil
	}
	return "", errors.New("xiaobo: 该章节没有音频地址")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
