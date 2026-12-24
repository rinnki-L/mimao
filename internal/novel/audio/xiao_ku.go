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
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	xiaoKuID   = "xiaoku"
	xiaoKuName = "小库听书"

	xiaoKuSearchURL         = "http://search.kuwo.cn/r.s"
	xiaoKuFallbackSearchURL = "http://tingshu.kuwo.cn/tingshu/api/search/Search"
	xiaoKuDetailURL         = "http://search.kuwo.cn/r.s"
	xiaoKuStreamURL         = "https://mobi.kuwo.cn/mobi.s"

	xiaoKuSearchUA         = "Mozilla/5.0 (Linux; Android 6.0; Nexus 5 Build/MRA58N) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/94.0.4606.71 Mobile Safari/537.36"
	xiaoKuFallbackSearchUA = "Mozilla/5.0 (Linux; Android 6.0; Nexus 5 Build/MRA58N)AppleWebKit/537.36 (KHTML, like Gecko) Chrome/94.0.4606.71 Mobile Safari/537.36"
	xiaoKuDefaultUA        = "Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/573.36 (KHTML, like Gecko) Chrome/109.0.127 Safari/537.36"
)

// XiaoKuSource ports 飞鸟听书's 小库 (酷我) source. Search and album detail read
// Kuwo's public search/albuminfo JSON; stream URLs are resolved through
// mobi.kuwo.cn's convert_url_with_sign endpoint. No account cookie is needed,
// and albums/chapters are not filtered by free/paid status.
type XiaoKuSource struct {
	client            *http.Client
	searchURL         string
	fallbackSearchURL string
	detailURL         string
	streamURL         string
}

// NewXiaoKuSource builds a 小库听书 source.
func NewXiaoKuSource(client *http.Client) *XiaoKuSource {
	if client == nil {
		client = http.DefaultClient
	}
	return &XiaoKuSource{
		client:            client,
		searchURL:         xiaoKuSearchURL,
		fallbackSearchURL: xiaoKuFallbackSearchURL,
		detailURL:         xiaoKuDetailURL,
		streamURL:         xiaoKuStreamURL,
	}
}

func (s *XiaoKuSource) ID() string   { return xiaoKuID }
func (s *XiaoKuSource) Name() string { return xiaoKuName }

func (s *XiaoKuSource) get(ctx context.Context, rawURL, userAgent string, headers map[string]string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	if userAgent == "" {
		userAgent = xiaoKuDefaultUA
	}
	req.Header.Set("User-Agent", userAgent)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	return body, nil
}

var (
	xiaoKuTagRE   = regexp.MustCompile(`<[^>]*>`)
	xiaoKuJunkRE  = regexp.MustCompile(`[群|号|V|v][a-zA-Z0-9：:]+`)
	xiaoKuTitleRE = regexp.MustCompile(`\s+`)
)

// xiaoKuTitleMatches mirrors YeWuUtilFun.titleDuiBi inverted: a title is kept
// only when it contains the keyword (case-insensitive, tags stripped).
func xiaoKuTitleMatches(title, keyword string) bool {
	if strings.TrimSpace(title) == "" || strings.TrimSpace(keyword) == "" {
		return false
	}
	t := strings.ToLower(xiaoKuTitleRE.ReplaceAllString(xiaoKuTagRE.ReplaceAllString(title, ""), " "))
	k := strings.ToLower(xiaoKuTitleRE.ReplaceAllString(xiaoKuTagRE.ReplaceAllString(keyword, ""), " "))
	if k == "" {
		return false
	}
	return strings.Contains(t, k)
}

func xiaoKuHostFilter(raw string) string {
	raw = strings.TrimSpace(raw)
	return strings.ReplaceAll(raw, "主播", "")
}

func xiaoKuTruncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// xiaoKuAmpIndex finds the escaped "&" tail Kuwo sometimes appends to artist
// names. 飞鸟's Java source matches the doubled-backslash form; upstream
// responses also carry the single-backslash form, so both are accepted.
func xiaoKuAmpIndex(s string) int {
	best := -1
	for _, marker := range []string{`\\u0026`, `\u0026`} {
		if i := strings.Index(s, marker); i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	return best
}

func xiaoKuCutBeforeRunes(s, marker string) (string, bool) {
	i := strings.Index(s, marker)
	if i < 0 {
		return s, false
	}
	r := []rune(s[:i])
	if len(r) == 0 {
		return "", true
	}
	return string(r[:len(r)-1]), true
}

// xiaoKuCleanText mirrors YeWuUtilFun.getJianJieGuoLv: trim boilerplate tails
// and remove promotional tags from album/track text.
func xiaoKuCleanText(s string) string {
	if s == "" {
		return ""
	}
	markers := []string{"购买须知", "微博", "粉丝群", "微信", "主播", "公众号"}
	for _, m := range markers {
		i := strings.Index(s, m)
		if i <= 0 {
			continue
		}
		if cut, ok := xiaoKuCutBeforeRunes(s, m); ok {
			s = cut
		}
		break
	}
	replacer := strings.NewReplacer(
		"喜马拉雅", "",
		"喜马", "",
		"正版声明", "",
		`\v`, "",
	)
	s = replacer.Replace(s)
	s = xiaoKuJunkRE.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

type xiaoKuAlbum struct {
	ID       json.RawMessage `json:"id"`
	Name     string          `json:"name"`
	MusicCnt json.RawMessage `json:"musiccnt"`
	Artist   string          `json:"artist"`
	Finished json.RawMessage `json:"finished"`
	Img      string          `json:"img"`
}

type xiaoKuSearchResp struct {
	AlbumList json.RawMessage `json:"albumlist"`
}

type xiaoKuSearchItem struct {
	book   Book
	tracks int
}

func (s *XiaoKuSource) searchPrimary(ctx context.Context, keyword string) ([]Book, error) {
	q := url.Values{}
	q.Set("client", "kt")
	q.Set("all", keyword)
	q.Set("ft", "album")
	q.Set("newsearch", "1")
	q.Set("itemset", "web_2013")
	q.Set("cluster", "0")
	q.Set("pn", "0")
	q.Set("rn", "15")
	q.Set("rformat", "json")
	q.Set("encoding", "utf8")
	q.Set("show_copyright_off", "1")
	q.Set("vipver", "MUSIC_8.0.3.0_BCS75")
	q.Set("show_series_listen", "1")
	q.Set("version", "9.1.8.1")

	body, err := s.get(ctx, s.searchURL+"?"+q.Encode(), xiaoKuSearchUA, nil)
	if err != nil {
		return nil, err
	}
	var resp xiaoKuSearchResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("解析搜索响应失败: %w", err)
	}
	raw := strings.TrimSpace(string(resp.AlbumList))
	if raw == "" || raw == "null" {
		return nil, errors.New("搜索响应缺少 albumlist")
	}
	var albums []xiaoKuAlbum
	if err := json.Unmarshal(resp.AlbumList, &albums); err != nil {
		return nil, fmt.Errorf("解析专辑列表失败: %w", err)
	}

	items := make([]xiaoKuSearchItem, 0, len(albums))
	for _, it := range albums {
		id := flexString(it.ID)
		if id == "" {
			continue
		}
		title := strings.TrimSpace(it.Name)
		if !xiaoKuTitleMatches(title, keyword) {
			continue
		}
		tracks := flexInt(it.MusicCnt)
		if tracks < 11 {
			continue
		}
		author := xiaoKuHostFilter(it.Artist)
		if strings.HasPrefix(author, "Unknown") {
			continue
		}
		if idx := xiaoKuAmpIndex(author); idx != -1 {
			author = author[:idx]
		}
		author = xiaoKuTruncateRunes(author, 8)
		items = append(items, xiaoKuSearchItem{
			tracks: tracks,
			book: Book{
				ID:           id,
				Title:        title,
				Author:       author,
				CoverURL:     it.Img,
				SourceID:     xiaoKuID,
				SourceName:   xiaoKuName,
				ChapterCount: tracks,
			},
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].tracks > items[j].tracks
	})
	books := make([]Book, 0, len(items))
	for _, it := range items {
		books = append(books, it.book)
	}
	return books, nil
}

type xiaoKuFallbackSearchResp struct {
	Code json.RawMessage `json:"code"`
	Msg  string          `json:"msg"`
	Data *struct {
		Data []struct {
			AlbumID    json.RawMessage `json:"albumId"`
			AlbumName  string          `json:"albumName"`
			ArtistName string          `json:"artistName"`
			SongTotal  json.RawMessage `json:"songTotal"`
			Finished   json.RawMessage `json:"finished"`
			CoverImg   string          `json:"coverImg"`
		} `json:"data"`
	} `json:"data"`
}

func (s *XiaoKuSource) searchFallback(ctx context.Context, keyword string) ([]Book, error) {
	q := url.Values{}
	q.Set("pn", "1")
	q.Set("rn", "15")
	q.Set("type", "album")
	q.Set("version", "8.5.6.1")
	q.Set("kweexVersion", "1.0.2")
	q.Set("wd", keyword)

	body, err := s.get(ctx, s.fallbackSearchURL+"?"+q.Encode(), xiaoKuFallbackSearchUA, nil)
	if err != nil {
		return nil, err
	}
	var resp xiaoKuFallbackSearchResp
	if err := json.Unmarshal(body, &resp); err != nil {
		if strings.Contains(string(body), "</html>") {
			return []Book{}, nil
		}
		return nil, fmt.Errorf("解析备用搜索响应失败: %w", err)
	}
	if flexInt(resp.Code) != 200 {
		return nil, fmt.Errorf("备用搜索失败: %s", firstNonEmpty(resp.Msg, "接口返回错误"))
	}
	if resp.Data == nil {
		return []Book{}, nil
	}
	books := make([]Book, 0, len(resp.Data.Data))
	for _, it := range resp.Data.Data {
		id := flexString(it.AlbumID)
		if id == "" {
			continue
		}
		title := strings.TrimSpace(it.AlbumName)
		if !xiaoKuTitleMatches(title, keyword) {
			continue
		}
		tracks := flexInt(it.SongTotal)
		if tracks <= 5 {
			continue
		}
		author := xiaoKuTruncateRunes(xiaoKuHostFilter(it.ArtistName), 8)
		books = append(books, Book{
			ID:           id,
			Title:        title,
			Author:       author,
			CoverURL:     it.CoverImg,
			SourceID:     xiaoKuID,
			SourceName:   xiaoKuName,
			ChapterCount: tracks,
		})
	}
	return books, nil
}

func (s *XiaoKuSource) Search(ctx context.Context, keyword string) ([]Book, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("xiaoku: 请输入书名或主播")
	}
	books, err := s.searchPrimary(ctx, keyword)
	if err == nil {
		return books, nil
	}
	books, err2 := s.searchFallback(ctx, keyword)
	if err2 != nil {
		return nil, fmt.Errorf("xiaoku: 搜索失败（主接口：%v；备用接口：%w）", err, err2)
	}
	return books, nil
}

type xiaoKuDetailResp struct {
	SongNum   json.RawMessage `json:"songnum"`
	Info      string          `json:"info"`
	MusicList json.RawMessage `json:"musiclist"`
}

type xiaoKuTrack struct {
	MusicRid json.RawMessage `json:"musicrid"`
	Name     string          `json:"name"`
	Duration json.RawMessage `json:"duration"`
}

func (s *XiaoKuSource) detailPage(ctx context.Context, albumID string, page int) ([]Chapter, int, bool, error) {
	q := url.Values{}
	q.Set("stype", "albuminfo")
	q.Set("loginUid", "0")
	q.Set("loginSid", "null")
	q.Set("prod", "kwplayer_ar_9.1.7.0")
	q.Set("bkprod", "kwbook_ar_9.1.7.0")
	q.Set("source", "kwplayer_ar_9.1.7.0_t18.apk")
	q.Set("bksource", "kwbook_ar_9.1.7.0_t18.apk")
	q.Set("corp", "kuwo")
	q.Set("albumid", albumID)
	q.Set("pn", strconv.Itoa(page))
	q.Set("rn", "600")
	q.Set("show_copyright_off", "1")
	q.Set("vipver", "MUSIC_8.2.0.0_BCS17")
	q.Set("mobi", "1")
	q.Set("sortby", "3")
	q.Set("iskwbook", "1")

	headers := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	body, err := s.get(ctx, s.detailURL+"?"+q.Encode(), "", headers)
	if err != nil {
		return nil, 0, false, err
	}
	if len(body) < 10 {
		return nil, 0, false, errors.New("专辑接口返回内容过短")
	}
	var resp xiaoKuDetailResp
	if err := json.Unmarshal(body, &resp); err != nil {
		if strings.Contains(string(body), "<title>404") {
			return nil, 0, false, errors.New("专辑接口返回 404，请稍后重试")
		}
		return nil, 0, false, fmt.Errorf("解析专辑响应失败: %w", err)
	}
	raw := strings.TrimSpace(string(resp.MusicList))
	if raw == "" || raw == "null" {
		return nil, 0, false, errors.New("专辑接口缺少 musiclist，请稍后重试")
	}
	var tracks []xiaoKuTrack
	if err := json.Unmarshal(resp.MusicList, &tracks); err != nil {
		return nil, 0, false, fmt.Errorf("解析章节列表失败: %w", err)
	}
	chapters := make([]Chapter, 0, len(tracks))
	for _, it := range tracks {
		trackID := flexString(it.MusicRid)
		if trackID == "" {
			continue
		}
		title := xiaoKuCleanText(it.Name)
		if title == "" {
			title = strings.TrimSpace(it.Name)
		}
		chapters = append(chapters, Chapter{
			ID:       trackID,
			Title:    title,
			Duration: time.Duration(flexInt(it.Duration)) * time.Second,
			Extra:    trackID,
		})
	}
	total := flexInt(resp.SongNum)
	lastPage := total <= 0 || len(tracks) < 600
	return chapters, total, lastPage, nil
}

func (s *XiaoKuSource) Detail(ctx context.Context, book Book) ([]Chapter, error) {
	albumID := strings.TrimSpace(book.ID)
	if albumID == "" {
		return nil, errors.New("xiaoku: 缺少专辑 ID")
	}
	var chapters []Chapter
	total := 0
	for page := 0; page < 50; page++ {
		pageChapters, songNum, lastPage, err := s.detailPage(ctx, albumID, page)
		if err != nil {
			return nil, fmt.Errorf("xiaoku: %w", err)
		}
		if page == 0 {
			total = songNum
		}
		for _, ch := range pageChapters {
			ch.Index = len(chapters) + 1
			chapters = append(chapters, ch)
		}
		if len(chapters) == 0 && page == 0 {
			return nil, errors.New("xiaoku: 该专辑没有数据，请在搜索页面换其它资源")
		}
		if lastPage || (total > 0 && len(chapters) >= total) {
			break
		}
	}
	if len(chapters) == 0 {
		return nil, errors.New("xiaoku: 该专辑没有可播放章节")
	}
	return chapters, nil
}

type xiaoKuStreamResp struct {
	Code json.RawMessage `json:"code"`
	Msg  string          `json:"msg"`
	Data *struct {
		URL string `json:"url"`
	} `json:"data"`
}

func (s *XiaoKuSource) fetchStreamURL(ctx context.Context, trackID, br string) (string, error) {
	q := url.Values{}
	q.Set("f", "web")
	q.Set("user", "0")
	q.Set("source", "kwplayercar_ar_6.0.0.9_B_jiakong_vh.apk")
	q.Set("type", "convert_url_with_sign")
	q.Set("rid", trackID)
	q.Set("br", br)

	body, err := s.get(ctx, s.streamURL+"?"+q.Encode(), "", nil)
	if err != nil {
		return "", err
	}
	if strings.Contains(string(body), "the page you are looking") {
		return "", errors.New("取链接口返回错误页，请稍后重试")
	}
	if strings.Contains(string(body), "<html") {
		return "", errors.New("网络异常，请稍等一分钟再试试")
	}
	var resp xiaoKuStreamResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", fmt.Errorf("解析取链响应失败: %w", err)
	}
	if flexInt(resp.Code) != 200 {
		return "", fmt.Errorf("取链接口报错=%s", firstNonEmpty(resp.Msg, "未知错误"))
	}
	if resp.Data == nil || strings.TrimSpace(resp.Data.URL) == "" {
		return "", errors.New("该章节没有返回播放地址")
	}
	return strings.TrimSpace(resp.Data.URL), nil
}

func xiaoKuCheckStreamURL(rawURL string) error {
	switch {
	case strings.Contains(rawURL, "2015636967.aac"):
		return errors.New("xiaoku: 获取失败，请在搜索页面换个资源")
	case strings.Contains(rawURL, "3759149332"):
		return errors.New("xiaoku: 暂不支持 vip 章节，请在搜索页面换个资源")
	case strings.Contains(rawURL, "3849224618.aac"):
		return errors.New("xiaoku: 该章节无法收听，请跳过这一章，或者在搜索页面换个资源")
	}
	return nil
}

func (s *XiaoKuSource) Stream(ctx context.Context, book Book, chapter Chapter) (string, error) {
	if strings.TrimSpace(chapter.URL) != "" {
		return chapter.URL, nil
	}
	trackID := strings.TrimSpace(chapter.Extra)
	if trackID == "" {
		trackID = strings.TrimSpace(chapter.ID)
	}
	if trackID == "" {
		return "", errors.New("xiaoku: 章节缺少资源 ID")
	}

	rawURL, err := s.fetchStreamURL(ctx, trackID, "320kmp3")
	if err != nil {
		return "", fmt.Errorf("xiaoku: %w", err)
	}
	// 飞鸟遇到 wma 会改用 128kmp3 重试一次；仍为 wma 则明确报错。
	if strings.Contains(rawURL, ".wma") {
		rawURL, err = s.fetchStreamURL(ctx, trackID, "128kmp3")
		if err != nil {
			return "", fmt.Errorf("xiaoku: %w", err)
		}
		if strings.Contains(rawURL, ".wma") {
			return "", errors.New("xiaoku: 安卓系统不支持 wma 格式的音频，无法播放")
		}
	}
	if err := xiaoKuCheckStreamURL(rawURL); err != nil {
		return "", err
	}
	return rawURL, nil
}
