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
	xaID   = "xa"
	xaName = "喜马拉雅"

	xaSearchURL = "https://m.ximalaya.com/m-revision/page/search"
	xaDetailURL = "http://mobile.ximalaya.com/mobile/others/ca/album/track"
	xaStreamURL = "https://www.ximalaya.com/revision/play/v1/audio"

	xaUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Safari/537.36"
	xaImageBase = "https://imagev2.xmcdn.com/"
)

// XASource ports 飞鸟听书's 喜马拉雅 (XA) source onto Ximalaya's public
// endpoints. Search reads m.ximalaya.com's album search, Detail reads the
// mobile album track list (which already carries playUrl64/playUrl32 for many
// tracks), and Stream falls back to www.ximalaya.com's public play/v1/audio
// endpoint when a track has no direct URL.
//
// 飞鸟原实现 (XAService.neiRong) 对没有直链的章节会走飞鸟私有后端 TsService
// 与 Wp123FenXiangService（网盘分享、AES 签名、123 云盘 token），这些依赖闭源
// 后端和私有凭证，未在此移植。公开接口拿不到地址（多为付费/会员章节）时返回
// 清晰的中文错误。
type XASource struct {
	client    *http.Client
	searchURL string
	detailURL string
	streamURL string
	userAgent string
}

// NewXASource builds a 喜马拉雅 source.
func NewXASource(client *http.Client) *XASource {
	if client == nil {
		client = http.DefaultClient
	}
	return &XASource{
		client:    client,
		searchURL: xaSearchURL,
		detailURL: xaDetailURL,
		streamURL: xaStreamURL,
		userAgent: xaUserAgent,
	}
}

func (s *XASource) ID() string   { return xaID }
func (s *XASource) Name() string { return xaName }

func (s *XASource) getJSON(ctx context.Context, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", s.userAgent)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Referer", "https://www.ximalaya.com/")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("xa: HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("xa: decode: %w", err)
	}
	return nil
}

// xaCoverURL mirrors 飞鸟's cover_path normalization: relative paths live on
// imagev2.xmcdn.com, and the trailing image-resize query is normalized.
func xaCoverURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if i := strings.Index(raw, "!op_type"); i >= 0 {
		raw = raw[:i] + "!op_type=3&columns=200&rows=200"
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = xaImageBase + strings.TrimPrefix(raw, "/")
	}
	return raw
}

type xaSearchResp struct {
	Ret  json.RawMessage `json:"ret"`
	Msg  string          `json:"msg"`
	Data *struct {
		AlbumViews *struct {
			Albums []struct {
				AlbumInfo struct {
					ID          json.RawMessage `json:"id"`
					Title       string          `json:"title"`
					Nickname    string          `json:"nickname"`
					Tracks      json.RawMessage `json:"tracks"`
					CoverPath   string          `json:"cover_path"`
					Intro       string          `json:"intro"`
					IsFinished  json.RawMessage `json:"is_finished"`
					VipFreeType json.RawMessage `json:"vipFreeType"`
				} `json:"albumInfo"`
			} `json:"albums"`
		} `json:"albumViews"`
	} `json:"data"`
}

func (s *XASource) Search(ctx context.Context, keyword string) ([]Book, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("xa: 请输入书名或主播")
	}
	q := url.Values{}
	q.Set("kw", keyword)
	q.Set("core", "album")
	q.Set("page", "1")
	q.Set("rows", "20")
	var body xaSearchResp
	if err := s.getJSON(ctx, s.searchURL+"?"+q.Encode(), &body); err != nil {
		return nil, err
	}
	if flexInt(body.Ret) != 0 {
		return nil, fmt.Errorf("xa: %s", firstNonEmpty(body.Msg, "搜索失败"))
	}
	books := make([]Book, 0)
	if body.Data == nil || body.Data.AlbumViews == nil {
		return books, nil
	}
	for _, it := range body.Data.AlbumViews.Albums {
		info := it.AlbumInfo
		id := flexString(info.ID)
		if id == "" {
			continue
		}
		title := strings.TrimSpace(info.Title)
		if title == "" {
			continue
		}
		books = append(books, Book{
			ID:           id,
			Title:        title,
			Author:       strings.TrimSpace(info.Nickname),
			CoverURL:     xaCoverURL(info.CoverPath),
			Intro:        strings.TrimSpace(info.Intro),
			SourceID:     xaID,
			SourceName:   xaName,
			ChapterCount: flexInt(info.Tracks),
		})
	}
	return books, nil
}

type xaDetailResp struct {
	Ret    json.RawMessage `json:"ret"`
	Msg    string          `json:"msg"`
	Tracks *struct {
		TotalCount json.RawMessage `json:"totalCount"`
		List       []struct {
			TrackID        json.RawMessage `json:"trackId"`
			Title          string          `json:"title"`
			Duration       json.RawMessage `json:"duration"`
			IsFree         json.RawMessage `json:"isFree"`
			PriceTypeID    json.RawMessage `json:"priceTypeId"`
			PlayURL64      string          `json:"playUrl64"`
			PlayPathAAC164 string          `json:"playPathAacv164"`
			PlayURL32      string          `json:"playUrl32"`
			PlayPathAAC224 string          `json:"playPathAacv224"`
		} `json:"list"`
	} `json:"tracks"`
}

// xaTrackURL picks the best playable URL already present in the album track
// list, matching XAService.zhuanJi's preference (64k AAC first, then 32k).
func xaTrackURL(playURL64, playPathAAC164, playURL32, playPathAAC224 string) string {
	for _, v := range []string{playURL64, playPathAAC164, playURL32, playPathAAC224} {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (s *XASource) Detail(ctx context.Context, book Book) ([]Chapter, error) {
	albumID := strings.TrimSpace(book.ID)
	if albumID == "" {
		return nil, errors.New("xa: 缺少专辑 ID")
	}
	const pageSize = 200
	var chapters []Chapter
	for page := 1; page <= 50; page++ {
		rawURL := fmt.Sprintf("%s/%s/false/%d/%d", strings.TrimRight(s.detailURL, "/"), url.PathEscape(albumID), page, pageSize)
		var body xaDetailResp
		if err := s.getJSON(ctx, rawURL, &body); err != nil {
			return nil, err
		}
		if flexInt(body.Ret) != 0 {
			return nil, fmt.Errorf("xa: %s", firstNonEmpty(body.Msg, "读取章节失败"))
		}
		if body.Tracks == nil {
			break
		}
		for _, it := range body.Tracks.List {
			trackID := flexString(it.TrackID)
			if trackID == "" {
				continue
			}
			title := strings.TrimSpace(it.Title)
			if title == "" {
				title = "第" + strconv.Itoa(len(chapters)+1) + "集"
			}
			chapters = append(chapters, Chapter{
				ID:       trackID,
				Title:    title,
				Index:    len(chapters) + 1,
				Duration: time.Duration(flexInt(it.Duration)) * time.Second,
				URL:      xaTrackURL(it.PlayURL64, it.PlayPathAAC164, it.PlayURL32, it.PlayPathAAC224),
				Extra:    trackID,
			})
		}
		total := flexInt(body.Tracks.TotalCount)
		if len(body.Tracks.List) < pageSize || (total > 0 && len(chapters) >= total) {
			break
		}
	}
	if len(chapters) == 0 {
		return nil, errors.New("xa: 该专辑没有可播放章节")
	}
	return chapters, nil
}

type xaStreamResp struct {
	Ret  json.RawMessage `json:"ret"`
	Msg  string          `json:"msg"`
	Data *struct {
		Src         string `json:"src"`
		CanPlay     *bool  `json:"canPlay"`
		IsPaid      *bool  `json:"isPaid"`
		DownloadURL string `json:"downloadUrl"`
	} `json:"data"`
}

func (s *XASource) Stream(ctx context.Context, book Book, chapter Chapter) (string, error) {
	if strings.TrimSpace(chapter.URL) != "" {
		return strings.TrimSpace(chapter.URL), nil
	}
	trackID := strings.TrimSpace(chapter.Extra)
	if trackID == "" {
		trackID = strings.TrimSpace(chapter.ID)
	}
	if trackID == "" {
		return "", errors.New("xa: 章节缺少资源 ID")
	}
	q := url.Values{}
	q.Set("id", trackID)
	q.Set("ptype", "1")
	var body xaStreamResp
	if err := s.getJSON(ctx, s.streamURL+"?"+q.Encode(), &body); err != nil {
		return "", err
	}
	if flexInt(body.Ret) != 200 {
		return "", fmt.Errorf("xa: 获取播放地址失败：%s", firstNonEmpty(body.Msg, "喜马拉雅接口返回错误"))
	}
	if body.Data != nil {
		if src := strings.TrimSpace(body.Data.Src); src != "" {
			return src, nil
		}
		if strings.TrimSpace(body.Data.DownloadURL) != "" {
			return strings.TrimSpace(body.Data.DownloadURL), nil
		}
	}
	// 公开接口通常只返回试听或拒绝付费/会员章节；飞鸟私有后端取链未移植。
	return "", errors.New("xa: 该章节未返回播放地址（可能是付费/会员章节，喜马拉雅公开接口需要登录；飞鸟私有后端取链未移植）")
}
