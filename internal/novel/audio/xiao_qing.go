package audio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	xiaoQingID   = "xiaoqing"
	xiaoQingName = "小蜻听书"

	xiaoQingSearchURL   = "https://webapi.qtfm.cn/api/mobile/search/keyword/"
	xiaoQingChannelURL  = "https://webapi.qtfm.cn/api/mobile/channels/"
	xiaoQingProgramsURL = "https://webapi.qtfm.cn/api/mobile/channels/"
	xiaoQingProgramURL  = "https://webapi.qtfm.cn/api/mobile/channels/"
)

// XiaoQingSource reads 蜻蜓FM (qtfm) through the same mobile endpoints used by
// 飞鸟听书's 小蜻 source. Search and album/program lists are public JSON;
// playback resolves each program through the channel's program detail endpoint.
// Like the upstream app, paid albums (neither monthly-VIP nor free) are
// rejected with an explicit message instead of being silently skipped.
type XiaoQingSource struct {
	client      *http.Client
	searchURL   string
	channelURL  string
	programsURL string
	programURL  string
	userAgent   string
}

// NewXiaoQingSource builds a 小蜻听书 source.
func NewXiaoQingSource(client *http.Client) *XiaoQingSource {
	if client == nil {
		client = http.DefaultClient
	}
	return &XiaoQingSource{
		client:      client,
		searchURL:   xiaoQingSearchURL,
		channelURL:  xiaoQingChannelURL,
		programsURL: xiaoQingProgramsURL,
		programURL:  xiaoQingProgramURL,
		userAgent:   "Mozilla/5.0 (Linux; Android 9) AppleWebKit/537.36",
	}
}

func (s *XiaoQingSource) ID() string   { return xiaoQingID }
func (s *XiaoQingSource) Name() string { return xiaoQingName }

func (s *XiaoQingSource) get(ctx context.Context, rawURL string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", s.userAgent)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("xiaoqing: read: %w", err)
	}
	return body, resp.StatusCode, nil
}

// xiaoQingBookID strips the Java-side "xiaoQing" core prefix when present so
// callers may pass either a raw channel id or the prefixed album id.
func xiaoQingBookID(id string) string {
	id = strings.TrimSpace(id)
	return strings.TrimPrefix(id, "xiaoQing")
}

type xiaoQingSearchResp struct {
	Channels struct {
		Data []struct {
			ID           json.RawMessage `json:"id"`
			Title        string          `json:"title"`
			Podcaster    string          `json:"podcaster"`
			Cover        string          `json:"cover"`
			Description  string          `json:"description"`
			ProgramCount json.RawMessage `json:"program_count"`
		} `json:"data"`
	} `json:"channels"`
}

func (s *XiaoQingSource) Search(ctx context.Context, keyword string) ([]Book, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("小蜻听书: 请输入书名或主播")
	}
	body, status, err := s.get(ctx, s.searchURL+url.PathEscape(keyword))
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("小蜻听书: HTTP %d", status)
	}
	var resp xiaoQingSearchResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("小蜻听书: 解析搜索结果失败: %w", err)
	}
	books := make([]Book, 0, len(resp.Channels.Data))
	for _, it := range resp.Channels.Data {
		id := flexString(it.ID)
		if id == "" {
			continue
		}
		books = append(books, Book{
			ID:           id,
			Title:        strings.TrimSpace(it.Title),
			Author:       strings.TrimSpace(it.Podcaster),
			CoverURL:     it.Cover,
			Intro:        strings.TrimSpace(it.Description),
			SourceID:     xiaoQingID,
			SourceName:   xiaoQingName,
			ChapterCount: flexInt(it.ProgramCount),
		})
	}
	return books, nil
}

type xiaoQingChannelResp struct {
	Channel struct {
		V               string `json:"v"`
		NovelMonthlyVIP bool   `json:"novel_monthly_vip"`
		ChannelType     string `json:"channelType"`
		Finished        int    `json:"finished"`
		Title           string `json:"title"`
		ProgramCount    int    `json:"program_count"`
	} `json:"channel"`
}

type xiaoQingProgramsResp struct {
	Total    int `json:"total"`
	PageSize int `json:"pageSize"`
	Programs []struct {
		ProgramID  json.RawMessage `json:"programId"`
		Title      string          `json:"title"`
		Duration   int             `json:"duration"`
		IsFree     bool            `json:"isFree"`
		SaleStatus string          `json:"saleStatus"`
		UpdateTime string          `json:"updateTime"`
	} `json:"programs"`
}

func (s *XiaoQingSource) Detail(ctx context.Context, book Book) ([]Chapter, error) {
	bookID := xiaoQingBookID(book.ID)
	if bookID == "" {
		return nil, errors.New("小蜻听书: 缺少专辑 ID")
	}
	body, status, err := s.get(ctx, s.channelURL+url.PathEscape(bookID))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(body)) == "Not Found" {
		return nil, errors.New("小蜻听书: 该专辑没有数据，请换个资源")
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("小蜻听书: HTTP %d", status)
	}
	var channel xiaoQingChannelResp
	if err := json.Unmarshal(body, &channel); err != nil {
		return nil, fmt.Errorf("小蜻听书: 解析专辑失败: %w", err)
	}
	// 与飞鸟听书 XiaoQingService.zhuanJi 一致：既不是会员专辑也不是免费
	// 专辑的付费作品不支持收听。
	if !channel.Channel.NovelMonthlyVIP && channel.Channel.ChannelType != "free" {
		return nil, errors.New("小蜻听书: 付费作品不支持收听，请在搜索页面换个资源")
	}

	const pageSize = 30
	var chapters []Chapter
	for page := 1; page <= 1000; page++ {
		q := url.Values{}
		q.Set("version", channel.Channel.V)
		q.Set("page_index", strconv.Itoa(page))
		rawURL := s.programsURL + url.PathEscape(bookID) + "/programs?" + q.Encode()
		raw, st, err := s.get(ctx, rawURL)
		if err != nil {
			return nil, err
		}
		trimmed := strings.TrimSpace(string(raw))
		if strings.Contains(trimmed, "Not Found") {
			break
		}
		if st < 200 || st >= 300 {
			return nil, fmt.Errorf("小蜻听书: HTTP %d", st)
		}
		var resp xiaoQingProgramsResp
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, fmt.Errorf("小蜻听书: 解析节目列表失败: %w", err)
		}
		if len(resp.Programs) == 0 {
			break
		}
		for _, it := range resp.Programs {
			id := flexString(it.ProgramID)
			if id == "" {
				continue
			}
			chapters = append(chapters, Chapter{
				ID:       id,
				Title:    strings.TrimSpace(it.Title),
				Index:    len(chapters) + 1,
				Duration: time.Duration(it.Duration) * time.Second,
				Extra:    it.SaleStatus,
			})
		}
		if len(resp.Programs) < pageSize {
			break
		}
		if resp.Total > 0 && len(chapters) >= resp.Total {
			break
		}
	}
	if len(chapters) == 0 {
		return nil, errors.New("小蜻听书: 该专辑没有可播放章节")
	}
	return chapters, nil
}

type xiaoQingProgramResp struct {
	ProgramInfo struct {
		ProgramID  json.RawMessage `json:"programId"`
		Title      string          `json:"title"`
		AudioURL   string          `json:"audioUrl"`
		SaleStatus string          `json:"saleStatus"`
		Duration   int             `json:"duration"`
	} `json:"programInfo"`
}

func (s *XiaoQingSource) Stream(ctx context.Context, book Book, chapter Chapter) (string, error) {
	if strings.TrimSpace(chapter.URL) != "" {
		return chapter.URL, nil
	}
	bookID := xiaoQingBookID(book.ID)
	if bookID == "" {
		return "", errors.New("小蜻听书: 缺少专辑 ID")
	}
	programID := strings.TrimSpace(chapter.ID)
	if programID == "" {
		return "", errors.New("小蜻听书: 章节缺少节目 ID")
	}
	rawURL := s.programURL + url.PathEscape(bookID) + "/programs/" + url.PathEscape(programID)
	body, status, err := s.get(ctx, rawURL)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(body)) == "Not Found" {
		return "", errors.New("小蜻听书: 该章节不存在或已下架")
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("小蜻听书: HTTP %d", status)
	}
	var resp xiaoQingProgramResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", fmt.Errorf("小蜻听书: 解析播放地址失败: %w", err)
	}
	if audioURL := strings.TrimSpace(resp.ProgramInfo.AudioURL); audioURL != "" {
		return audioURL, nil
	}
	saleStatus := firstNonEmpty(resp.ProgramInfo.SaleStatus, chapter.Extra)
	if saleStatus != "" && saleStatus != "free" {
		return "", errors.New("小蜻听书: 该章节为付费节目，当前接口不提供播放地址，请换一个免费章节")
	}
	return "", errors.New("小蜻听书: 该章节没有返回播放地址")
}
