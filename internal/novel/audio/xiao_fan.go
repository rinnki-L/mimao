package audio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	xiaoFanID   = "xiaofan"
	xiaoFanName = "小番听书"

	// 番茄免费小说/番茄听书的公开接口。搜索需要 a_bogus 签名，目录接口直接
	// 按 bookId 返回章节；播放地址由飞鸟后端的 TsApi/neiRong 换取网关后再
	// POST 内容接口，因此 contentURL 默认留空，见 Stream 的 TODO。
	xiaoFanSearchURL    = "https://fanqienovel.com/api/author/search/search_book/v1"
	xiaoFanDirectoryURL = "https://fanqienovel.com/api/reader/directory/detail"

	xiaoFanWebUA     = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/138.0.0.0 Safari/537.36"
	xiaoFanContentUA = "com.xs.fm/632 (Linux; U; Android 15; zh_CN; 25053RT47C; Build/AQ3A.240912.001)"
)

// XiaoFanSource ports 飞鸟听书's 小番线路 (番茄免费小说 / 番茄听书).
// Search and Detail talk to fanqienovel.com directly; Stream posts the same
// plaintext content request 飞鸟 uses, but needs the gateway URL that 飞鸟's
// TsApi/neiRong normally hands out.
type XiaoFanSource struct {
	client       *http.Client
	searchURL    string
	directoryURL string
	contentURL   string
	userAgent    string

	// ABogus 生成器的进程内状态，对应 ABogusUtil 的 LOAD_TIME / callCount。
	loadTime  int64
	callCount int
}

// NewXiaoFanSource builds a 小番听书 source.
func NewXiaoFanSource(client *http.Client) *XiaoFanSource {
	if client == nil {
		client = http.DefaultClient
	}
	return &XiaoFanSource{
		client:       client,
		searchURL:    xiaoFanSearchURL,
		directoryURL: xiaoFanDirectoryURL,
		userAgent:    xiaoFanWebUA,
		loadTime:     time.Now().UnixMilli(),
	}
}

func (s *XiaoFanSource) ID() string   { return xiaoFanID }
func (s *XiaoFanSource) Name() string { return xiaoFanName }

func (s *XiaoFanSource) get(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", s.userAgent)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("xiaofan: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("xiaofan: read: %w", err)
	}
	return body, nil
}

type xiaoFanSearchResp struct {
	Code    json.RawMessage `json:"code"`
	Message string          `json:"message"`
	Data    *struct {
		SearchBookDataList []struct {
			BookID         json.RawMessage `json:"book_id"`
			BookName       string          `json:"book_name"`
			Author         string          `json:"author"`
			ThumbURL       string          `json:"thumb_url"`
			LastChapter    string          `json:"last_chapter_title"`
			BookAbstract   string          `json:"book_abstract"`
			CreationStatus json.RawMessage `json:"creation_status"`
		} `json:"search_book_data_list"`
	} `json:"data"`
}

func (s *XiaoFanSource) Search(ctx context.Context, keyword string) ([]Book, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("xiaofan: 请输入书名或关键词")
	}
	msToken := xiaoFanRandomMsToken()
	// 参数顺序与 XiaoFan2Service.souSuo 保持一致，ABogus 的签名输入是这串
	// 已编码的 query（不含 a_bogus）。
	query := strings.Join([]string{
		"filter=127,127,127,127",
		"page_count=10",
		"page_index=0",
		"query_type=0",
		"query_word=" + xiaoFanURLEncode(keyword),
		"msToken=" + xiaoFanURLEncode(msToken),
	}, "&")
	aBogus := s.genABogus(query, s.userAgent)
	rawURL := s.searchURL + "?" + query + "&a_bogus=" + aBogus
	body, err := s.get(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, errors.New("xiaofan: 搜索返回为空，可能被风控拦截")
	}
	var resp xiaoFanSearchResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("xiaofan: decode: %w", err)
	}
	if code := flexString(resp.Code); code != "0" {
		msg := strings.TrimSpace(resp.Message)
		if strings.Contains(msg, "搜索词为空或非法") || strings.Contains(msg, "服务器开小差") {
			return []Book{}, nil
		}
		return nil, fmt.Errorf("xiaofan: 搜索失败：%s", firstNonEmpty(msg, "上游返回错误"))
	}
	if resp.Data == nil {
		return []Book{}, nil
	}
	books := make([]Book, 0, len(resp.Data.SearchBookDataList))
	for _, it := range resp.Data.SearchBookDataList {
		id := flexString(it.BookID)
		if id == "" {
			continue
		}
		title := xiaoFanDecodeFont(it.BookName)
		author := xiaoFanDecodeFont(strings.TrimSpace(it.Author))
		if author == "" {
			author = "AI朗读"
		}
		intro := xiaoFanDecodeFont(xiaoFanFilterIntro(it.BookAbstract))
		books = append(books, Book{
			ID:         id,
			Title:      title,
			Author:     author,
			CoverURL:   it.ThumbURL,
			Intro:      intro,
			SourceID:   xiaoFanID,
			SourceName: xiaoFanName,
			// 不按免费/付费过滤；番茄有声内容统一按可解析结果返回。
			Free: true,
		})
	}
	return books, nil
}

type xiaoFanDirectoryResp struct {
	Data *struct {
		ChapterListWithVolume [][]struct {
			Title  string          `json:"title"`
			ItemID json.RawMessage `json:"itemId"`
		} `json:"chapterListWithVolume"`
	} `json:"data"`
}

func (s *XiaoFanSource) Detail(ctx context.Context, book Book) ([]Chapter, error) {
	bookID := xiaoFanStripPrefix(strings.TrimSpace(book.ID))
	if bookID == "" {
		return nil, errors.New("xiaofan: 缺少专辑 ID")
	}
	rawURL := s.directoryURL + "?bookId=" + url.QueryEscape(bookID)
	body, err := s.get(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	var resp xiaoFanDirectoryResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("xiaofan: decode: %w", err)
	}
	if resp.Data == nil {
		return nil, errors.New("xiaofan: 目录为空，请稍后重试")
	}
	var chapters []Chapter
	for _, volume := range resp.Data.ChapterListWithVolume {
		for _, it := range volume {
			trackID := flexString(it.ItemID)
			if trackID == "" {
				continue
			}
			chapters = append(chapters, Chapter{
				ID:    trackID,
				Title: strings.TrimSpace(it.Title),
				Index: len(chapters) + 1,
				Extra: trackID,
			})
		}
	}
	if len(chapters) == 0 {
		return nil, errors.New("xiaofan: 该专辑没有可播放章节")
	}
	return chapters, nil
}

type xiaoFanContentReq struct {
	AudioType              int      `json:"audio_type"`
	BgmUsed                int      `json:"bgm_used"`
	BookID                 string   `json:"book_id"`
	DeviceScore            int      `json:"device_score"`
	ItemIDs                []string `json:"item_ids"`
	MultiShift             bool     `json:"multi_shift"`
	Source                 string   `json:"source"`
	ToneID                 int      `json:"tone_id"`
	UserSelectStartPara    int      `json:"user_select_start_para"`
	UserSelectStartParaOff int      `json:"user_select_start_para_off"`
}

type xiaoFanContentResp struct {
	Code    json.RawMessage `json:"code"`
	Message string          `json:"message"`
	Data    *struct {
		VideoModelDatas []struct {
			VideoModel json.RawMessage `json:"video_model"`
		} `json:"video_model_datas"`
	} `json:"data"`
}

type xiaoFanVideoModel struct {
	VideoList []struct {
		MainURL     string `json:"main_url"`
		EncryptInfo *struct {
			Encrypt string `json:"encrypt"`
			SpadeA  string `json:"spade_a"`
		} `json:"encrypt_info"`
	} `json:"video_list"`
}

func (s *XiaoFanSource) Stream(ctx context.Context, book Book, chapter Chapter) (string, error) {
	if strings.TrimSpace(chapter.URL) != "" {
		return chapter.URL, nil
	}
	bookID := xiaoFanStripPrefix(strings.TrimSpace(book.ID))
	trackID := strings.TrimSpace(chapter.ID)
	if trackID == "" {
		trackID = strings.TrimSpace(chapter.Extra)
	}
	if bookID == "" {
		return "", errors.New("xiaofan: 缺少专辑 ID")
	}
	if trackID == "" {
		return "", errors.New("xiaofan: 章节缺少音频 ID")
	}
	// TODO: 飞鸟的 XiaoFanService.neiRong 先调用 TsApi/neiRong（带 tingShu
	// 令牌与动态 Jar 签名）拿到真实内容网关 URL 和 headerMapStr，再把下面
	// 的明文 JSON POST 过去。该后端与 AesUtil.passwordCeShi 不在开源侧，
	// 因此这里不伪造网关地址；调用方可注入 contentURL（测试或自建网关）。
	if strings.TrimSpace(s.contentURL) == "" {
		return "", errors.New("xiaofan: 缺少番茄内容网关地址，无法获取播放地址（飞鸟后端 TsApi/neiRong 未移植）")
	}
	payload := xiaoFanContentReq{
		BookID:  bookID,
		ItemIDs: []string{trackID},
		Source:  "default",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("xiaofan: encode: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.contentURL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", xiaoFanContentUA)
	req.Header.Set("sdk-version", "2")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("xiaofan: 内容接口 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("xiaofan: read: %w", err)
	}
	var out xiaoFanContentResp
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("xiaofan: decode: %w", err)
	}
	if code := flexString(out.Code); code != "0" {
		return "", fmt.Errorf("xiaofan: 获取播放地址失败：%s", firstNonEmpty(out.Message, "上游返回错误"))
	}
	if out.Data == nil || len(out.Data.VideoModelDatas) == 0 {
		return "", errors.New("xiaofan: 该章节没有返回音频数据")
	}
	vmRaw := out.Data.VideoModelDatas[0].VideoModel
	if len(bytes.TrimSpace(vmRaw)) == 0 || string(bytes.TrimSpace(vmRaw)) == "null" || string(bytes.TrimSpace(vmRaw)) == `""` {
		return "", errors.New("xiaofan: 这集正在审核中，请先听下一集")
	}
	var vmJSON []byte
	if vmRaw[0] == '"' {
		var s string
		if err := json.Unmarshal(vmRaw, &s); err != nil {
			return "", fmt.Errorf("xiaofan: decode video_model: %w", err)
		}
		vmJSON = []byte(s)
	} else {
		vmJSON = vmRaw
	}
	var vm xiaoFanVideoModel
	if err := json.Unmarshal(vmJSON, &vm); err != nil {
		return "", fmt.Errorf("xiaofan: decode video_model: %w", err)
	}
	if len(vm.VideoList) == 0 || strings.TrimSpace(vm.VideoList[0].MainURL) == "" {
		return "", errors.New("xiaofan: 该章节没有返回播放地址")
	}
	urlOut := vm.VideoList[0].MainURL
	if enc := vm.VideoList[0].EncryptInfo; enc != nil && enc.Encrypt == "true" {
		urlOut += "@jieMiParam@=" + enc.SpadeA
	}
	return urlOut, nil
}

func xiaoFanStripPrefix(id string) string {
	for _, prefix := range []string{"xiaoFan2", "xiaofan", "xiaoFan"} {
		if strings.HasPrefix(id, prefix) {
			return strings.TrimPrefix(id, prefix)
		}
	}
	return id
}

// xiaoFanFilterIntro 对应 YeWuUtilFun.getJianJieGuoLv：在第一个营销词处截断。
func xiaoFanFilterIntro(intro string) string {
	if strings.TrimSpace(intro) == "" {
		return ""
	}
	markers := []string{"购买须知", "微博", "粉丝群", "微信", "主播", "公众号"}
	rs := []rune(intro)
	for _, m := range markers {
		if idx := indexRunes(rs, []rune(m)); idx > 0 {
			intro = string(rs[:idx-1])
			break
		}
	}
	intro = strings.NewReplacer("喜马拉雅", "", "喜马", "", "正版声明", "", `\v`, "").Replace(intro)
	return intro
}

func indexRunes(haystack, needle []rune) int {
	if len(needle) == 0 {
		return 0
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// xiaoFanURLEncode 对应 XiaoFan2Service.urlEncode（URLEncoder + 空格换 %20）。
func xiaoFanURLEncode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			c == '.', c == '-', c == '*', c == '_':
			b.WriteByte(c)
		case c == ' ':
			b.WriteString("%20")
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// --- 番茄字体混淆解码 (FanQieFontUtil) ---

const xiaoFanHomoglyph = "\u0391A\u0392B\u0395E\u0396Z\u0397H\u0399I\u039aK\u039cM\u039dN\u039fO\u03a1P\u03a4T\u03a5Y\u03a7X\u03b1a\u03b5e\u03bfo\u03c1p\u03c5y\u03c7x\u0410A\u0412B\u0415E\u041aK\u041cM\u041dN\u041eO\u0420P\u0421C\u0422T\u0425X\u0430a\u0435e\u043eo\u0440p\u0441c\u0443y\u0445x"

const xiaoFanFontTable = "\ue3e9s\ue3eb\u4f5c\ue3ec\u53e3\ue3ed\u5728\ue3ee\u4ed6\ue3ef\u80fd\ue3f0\u5e76\ue3f1\u0412\ue3f2\u58eb\ue3f34\ue3f4U\ue3f5\u514b\ue3f6\u624d\ue3f7\u6b63\ue3f8\u4eec\ue3f9\u5b57\ue3fa\u58f0\ue3fb\u9ad8\ue3fc\u5168\ue3fd\u5c14\ue3fe\u6d3b\ue3ff\u8005\ue400\u52a8\ue401\u5176\ue402\u4e3b\ue403\u62a5\ue404\u591a\ue405\u671b\ue406\u653e\ue407h\ue408w\ue409\u6b21\ue40a\u5e74\ue40c\u4e2d\ue40d3\ue40e\u7279\ue40f\u4e8e\ue410\u5341\ue411\u5165\ue412\u8981\ue413\u7537\ue414\u540c\ue415G\ue416\u9762\ue417\u5206\ue418\u65b9\ue419\u039a\ue41a\u4ec0\ue41b\u518d\ue41c\u6559\ue41d\u672c\ue41e\u5df1\ue41f\u7ed3\ue4201\ue421\u7b49\ue422\u4e16\ue423\u039d\ue425\u8bf4\ue426g\ue427u\ue428\u671f\ue429\u0396\ue42a\u5916\ue42b\u7f8e\ue42c\u041c\ue42d\u884c\ue42e\u7ed9\ue42f9\ue430\u6587\ue431\u5c06\ue432\u4e24\ue433\u8bb8\ue434\u5f20\ue435\u53cb\ue4360\ue437\u82f1\ue438\u5e94\ue439\u5411\ue43a\u50cf\ue43b\u6b64\ue43c\u767d\ue43d\u5b89\ue43e\u5c11\ue43f\u4f55\ue440\u6253\ue441\u6c14\ue442\u5e38\ue443\u5b9a\ue444\u95f4\ue445\u82b1\ue446\u89c1\ue447\u5b69\ue448\u5b83\ue449\u76f4\ue44a\u98ce\ue44b\u6570\ue44c\u4f7f\ue44d\u9053\ue44e\u7b2c\ue44f\u6c34\ue450\u5df2\ue451\u5973\ue452\u5c71\ue453\u89e3\ue454d\ue455\u0420\ue456\u7684\ue457\u901a\ue458\u5173\ue459\u6027\ue45a\u53eb\ue45b\u513f\ue45cL\ue45d\u5988\ue45e\u95ee\ue45f\u56de\ue460\u795e\ue461\u6765\ue462S\ue464\u56db\ue465\u91cc\ue466\u524d\ue467\u56fd\ue468\u4e9b\ue469\u041e\ue46av\ue46bl\ue46c\u0410\ue46d\u5fc3\ue46e\u5e73\ue46f\u81ea\ue470\u65e0\ue471\u519b\ue472\u5149\ue473\u4ee3\ue474\u662f\ue475\u597d\ue476\u5374\ue477\u0441\ue478\u5f97\ue479\u79cd\ue47a\u5c31\ue47b\u610f\ue47c\u5148\ue47d\u7acb\ue47ez\ue47f\u5b50\ue480\u8fc7\ue481\u03a5\ue482j\ue483\u8868\ue485\u4e48\ue486\u6240\ue487\u63a5\ue488\u4e86\ue489\u540d\ue48a\u91d1\ue48b\u53d7\ue48cJ\ue48d\u6ee1\ue48e\u773c\ue48f\u6ca1\ue490\u90e8\ue491\u90a3\ue492m\ue493\u6bcf\ue494\u8f66\ue495\u5ea6\ue496\u53ef\ue497R\ue498\u65af\ue499\u7ecf\ue49a\u73b0\ue49b\u95e8\ue49c\u660e\ue49dV\ue49e\u5982\ue49f\u8d70\ue4a0\u547d\ue4a1\u0443\ue4a26\ue4a3\u0415\ue4a4\u6218\ue4a5\u5f88\ue4a6\u4e0a\ue4a7f\ue4a8\u6708\ue4a9\u897f\ue4aa7\ue4ab\u957f\ue4ac\u592b\ue4ad\u60f3\ue4ae\u8bdd\ue4af\u53d8\ue4b0\u6d77\ue4b1\u673a\ue4b2\u0445\ue4b3\u5230\ue4b4W\ue4b5\u4e00\ue4b6\u6210\ue4b7\u751f\ue4b8\u4fe1\ue4b9\u7b11\ue4ba\u4f46\ue4bb\u7236\ue4bc\u5f00\ue4bd\u5185\ue4be\u4e1c\ue4bf\u9a6c\ue4c0\u65e5\ue4c1\u5c0f\ue4c2\u800c\ue4c3\u540e\ue4c4\u5e26\ue4c5\u4ee5\ue4c6\u4e09\ue4c7\u51e0\ue4c8\u4e3a\ue4c9\u8ba4\ue4ca\u0425\ue4cb\u6b7b\ue4cc\u5458\ue4cd\u76ee\ue4ce\u4f4d\ue4cf\u4e4b\ue4d0\u5b66\ue4d1\u8fdc\ue4d2\u4eba\ue4d3\u97f3\ue4d4\u5462\ue4d5\u6211\ue4d6q\ue4d7\u4e50\ue4d8\u8c61\ue4d9\u91cd\ue4da\u5bf9\ue4db\u4e2a\ue4dc\u88ab\ue4dd\u522b\ue4deF\ue4df\u4e5f\ue4e0\u4e66\ue4e1\u7a1c\ue4e2D\ue4e3\u5199\ue4e4\u8fd8\ue4e5\u56e0\ue4e6\u5bb6\ue4e7\u53d1\ue4e8\u65f6\ue4e9i\ue4ea\u6216\ue4eb\u4f4f\ue4ec\u5fb7\ue4ed\u5f53\ue4ee\u043e\ue4ef\u0399\ue4f0\u6bd4\ue4f1\u89c9\ue4f2\u7136\ue4f3\u5403\ue4f4\u53bb\ue4f5\u516c\ue4f6\u0430\ue4f7\u8001\ue4f8\u4eb2\ue4f9\u60c5\ue4fa\u4f53\ue4fb\u592a\ue4fcb\ue4fd\u4e07\ue4fe\u0421\ue4ff\u7535\ue500\u7406\ue502\u5931\ue503\u529b\ue504\u66f4\ue505\u62c9\ue506\u7269\ue507\u7740\ue508\u539f\ue509\u5979\ue50a\u5de5\ue50b\u5b9e\ue50c\u8272\ue50d\u611f\ue50e\u8bb0\ue50f\u770b\ue510\u51fa\ue511\u76f8\ue512\u8def\ue513\u5927\ue514\u4f60\ue515\u5019\ue5162\ue517\u548c\ue519\u4e0e\ue51a\u0440\ue51b\u6837\ue51c\u65b0\ue51d\u53ea\ue51e\u4fbf\ue51f\u6700\ue520\u4e0d\ue521\u8fdb\ue522\u0422\ue523r\ue524\u505a\ue525\u683c\ue526\u6bcd\ue527\u603b\ue528\u7231\ue529\u8eab\ue52a\u5e08\ue52b\u8f7b\ue52c\u77e5\ue52d\u5f80\ue52e\u52a0\ue52f\u4ece\ue531\u5929\ue532\u0435\ue533\u041d\ue535\u542c\ue536\u573a\ue537\u7531\ue538\u5feb\ue539\u8fb9\ue53a\u8ba9\ue53b\u628a\ue53c\u4efb\ue53d8\ue53e\u6761\ue53f\u5934\ue540\u4e8b\ue541\u81f3\ue542\u8d77\ue543\u70b9\ue544\u771f\ue545\u624b\ue546\u8fd9\ue547\u96be\ue548\u90fd\ue549\u754c\ue54a\u7528\ue54b\u6cd5\ue54cn\ue54d\u5904\ue54e\u4e0b\ue54f\u53c8\ue550Q\ue551\u544a\ue552\u5730\ue5535\ue554k\ue555t\ue556\u5c81\ue557\u6709\ue558\u4f1a\ue559\u679c\ue55a\u5229\ue55b\u6c11"

var (
	xiaoFanFontMap  = buildXiaoFanMap(xiaoFanFontTable)
	xiaoFanLatinMap = buildXiaoFanMap(xiaoFanHomoglyph)
)

func buildXiaoFanMap(table string) map[rune]rune {
	m := make(map[rune]rune, len(table)/2)
	rs := []rune(table)
	for i := 0; i+1 < len(rs); i += 2 {
		m[rs[i]] = rs[i+1]
	}
	return m
}

func xiaoFanDecodeFont(text string) string {
	if text == "" {
		return text
	}
	rs := []rune(text)
	changed := false
	for i, r := range rs {
		if real, ok := xiaoFanFontMap[r]; ok {
			if latin, ok := xiaoFanLatinMap[real]; ok {
				real = latin
			}
			rs[i] = real
			changed = true
		}
	}
	if !changed {
		return text
	}
	return string(rs)
}

// --- ABogusUtil 移植 ---

const (
	xiaoFanB64S3        = "ckdp1h4ZKsUB80/Mfvw36XIgR25+WQAlEi7NLboqYTOPuzmFjJnryx9HVGDaStCe"
	xiaoFanB64S4        = "Dkdpgh2ZmsQB80/MfvV36XI1R45-WUAlEixNLwoqYTOPuzKFjJnry79HbGcaStCe"
	xiaoFanEnvString    = "1080|1239|1080|1832|1080|1920|1080|1920|MacIntel"
	xiaoFanMsTokenAlpha = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_-"
	xiaoFanSalt         = "dhzx"
)

var (
	xiaoFanVersionParts = [4]int{1, 0, 1, 0}
	xiaoFanNR           = [5]int{0, 0, 0, 0, 129}
)

func xiaoFanRandomMsToken() string {
	var b strings.Builder
	b.Grow(107)
	for i := 0; i < 107; i++ {
		b.WriteByte(xiaoFanMsTokenAlpha[rand.Intn(len(xiaoFanMsTokenAlpha))])
	}
	return b.String()
}

func (s *XiaoFanSource) genABogus(queryString, userAgent string) string {
	s.callCount++
	v1 := time.Now().UnixMilli()
	hq := xiaoFanSM3(xiaoFanSM3([]byte(queryString + xiaoFanSalt)))
	hb := xiaoFanSM3(xiaoFanSM3([]byte(xiaoFanSalt)))
	uaRc4 := xiaoFanRC4([]byte{0, 1, 14}, []byte(strings.TrimSpace(userAgent)))
	hu := xiaoFanSM3([]byte(xiaoFanBase64Like(uaRc4, xiaoFanB64S3)))
	v8 := time.Now().UnixMilli()
	v10ms := time.Now().UnixMilli()
	big, _ := strconv.ParseFloat(fmt.Sprintf("%d1721836800000", v10ms), 64)
	v11 := xiaoFanJavaDoubleToInt(((((float64(v10ms) - big) / 1000.0) / 60.0) / 60.0) / 24.0 / 14.0)
	v10 := xiaoFanM729(s.callCount)
	v12 := int((v1 - s.loadTime + 3) & 255)
	v13 := int(v1 & 255)
	v14 := int((v1 >> 8) & 255)
	v15 := int((v1 >> 16) & 255)
	v16 := int((v1 >> 24) & 255)
	v17 := int((v1 >> 32) & 255)
	v18 := int((v1 >> 40) & 255)
	v21 := xiaoFanNR[4] & 255
	v22 := (xiaoFanNR[4] >> 8) & 255
	v23, v24, v25, v26 := xiaoFanNR[0], xiaoFanNR[1], xiaoFanNR[2], xiaoFanNR[3]
	v4 := int(hq[9])
	v31 := int(hq[18])
	v32 := 3
	v33 := int(hq[3])
	for v33 == 11 {
		next := v32 + 1
		if next < len(hb) {
			v33 = int(hq[next])
		} else {
			v33 = 12
		}
		v32 = next
	}
	v34 := v33
	if xiaoFanNR[4]&2 != 0 {
		v34 = 11
	}
	v35 := int(hb[10])
	v36 := int(hb[19])
	v37 := 4
	v38 := int(hb[4])
	for v38 == 8 {
		next := v37 + 1
		if next < len(hb) {
			v38 = int(hb[next])
		} else {
			v38 = 9
		}
		v37 = next
	}
	v39 := v38
	if xiaoFanNR[4]&4 != 0 {
		v39 = 8
	}
	v40 := int(hu[11])
	v41 := int(hu[21])
	v42 := 5
	v43 := int(hu[5])
	for v43 == 12 {
		next := v42 + 1
		if next < len(hu) {
			v43 = int(hu[next])
		} else {
			v43 = 13
		}
		v42 = next
	}
	v44 := v43
	if xiaoFanNR[4]&8 != 0 {
		v44 = 12
	}
	v45 := int(v8 & 255)
	v46 := int((v8 >> 8) & 255)
	v47 := int((v8 >> 16) & 255)
	v48 := int((v8 >> 24) & 255)
	v49 := int((v8 >> 32) & 255)
	v50 := int((v8 >> 40) & 255)
	v51, v52, v53, v54 := 1, 0, 0, 0
	v55 := 1967 & 255
	v56 := 7 & 255
	v57, v58 := 0, 0
	envBytes := xiaoFanM732(xiaoFanEnvString)
	v61 := len(envBytes) & 255
	v62 := (len(envBytes) >> 8) & 255
	commaBytes := xiaoFanM732(fmt.Sprintf("%d,", (3+v1)&255))
	v64 := len(commaBytes) & 255
	v65 := (len(commaBytes) >> 8) & 255
	ver := xiaoFanM733(xiaoFanVersionParts, userAgent)
	v63ver := (((ver[0] ^ ver[1]) ^ ver[2]) ^ ver[3]) ^ ver[4] ^ ver[5]
	v67 := ((((ver[6] ^ v63ver) ^ ver[7]) ^ 41) ^ v11) ^ v10 ^ v12
	v66 := (((((((v67 ^ v13) ^ v14) ^ v15) ^ v16) ^ v17) ^ v18) ^ 1) ^ 0
	v68 := (((((((v66 ^ v21) ^ v22) ^ v23) ^ v24) ^ v25) ^ v26) ^ 14) ^ 0
	v69 := (((((((v68 ^ 0) ^ 0) ^ v4) ^ v31) ^ v34) ^ v35) ^ v36) ^ v39
	v610 := (((((((v69 ^ v40) ^ v41) ^ v44) ^ v45) ^ v46) ^ v47) ^ v48) ^ v49
	v611 := (((((((v610 ^ v50) ^ 3) ^ 1) ^ 0) ^ 0) ^ 0) ^ 175) ^ 7
	arr := []int{v18, 14, v40, v46, v57, v13, v54, 0, 1, v31, v21, 3, v34, v52, v12, v4, v49, 0, v14, v55, v11, v39, v15, v53, v44, v23, v47, v48, v10, v56, v24, v58, v41, v35, v25, v22, v17, v51, v36, v26, v50, 0, 0, 41, v45, v16, v61, v62, v64, v65}
	checksum := (((((v611 ^ 0) ^ 0) ^ v61) ^ v62) ^ v64) ^ v65
	payload := make([]int, 0, len(arr)+len(envBytes)+len(commaBytes)+1)
	for _, v := range arr {
		payload = append(payload, v&255)
	}
	for _, b := range envBytes {
		payload = append(payload, int(b)&255)
	}
	for _, b := range commaBytes {
		payload = append(payload, int(b)&255)
	}
	payload = append(payload, checksum&255)
	interleaved := xiaoFanM735(payload)
	plain := make([]byte, 0, len(ver)+len(interleaved))
	for _, v := range ver {
		plain = append(plain, byte(v&255))
	}
	for _, v := range interleaved {
		plain = append(plain, byte(v&255))
	}
	cipher := xiaoFanRC4([]byte{211}, plain)
	prefix := xiaoFanM718([]int{3, 82}, 1)
	raw := make([]byte, 0, len(prefix)+len(cipher))
	for _, v := range prefix {
		raw = append(raw, byte(v&255))
	}
	raw = append(raw, cipher...)
	return xiaoFanBase64Like(raw, xiaoFanB64S4)
}

func xiaoFanJavaDoubleToInt(v float64) int {
	if math.IsNaN(v) {
		return 0
	}
	if v >= float64(math.MaxInt32) {
		return math.MaxInt32
	}
	if v <= float64(math.MinInt32) {
		return math.MinInt32
	}
	return int(v)
}

func xiaoFanM729(callCount int) int {
	switch {
	case callCount > 10745:
		return 3
	case callCount > 1283:
		return 4
	case callCount > 139:
		return 5
	default:
		return 6
	}
}

func xiaoFanM733(parts [4]int, userAgent string) []int {
	a := xiaoFanM718([]int{parts[0], parts[1]}, 0)
	b := xiaoFanM718([]int{parts[2], parts[3]}, 2)
	return append(a, b...)
}

func xiaoFanM718(a []int, mode int) []int {
	var v2, v3 int
	r := int(rand.Float64() * 65535.0)
	if mode == 2 {
		v2 = xiaoFanM716()
		v3 = 179
	} else {
		v2 = r & 255
		if mode == 1 {
			v3 = 0
		} else {
			v3 = (r >> 8) & 255
		}
	}
	return []int{
		(v2 & 170) | (a[0] & 85),
		(a[0] & 170) | (v2 & 85),
		(v3 & 170) | (a[1] & 85),
		(v3 & 85) | (a[1] & 170),
	}
}

func xiaoFanM716() int {
	if xiaoFanNR[4]&64 != 0 {
		v0 := int(rand.Float64() * 109.0)
		return v0 + 110 + (v0 % 2)
	}
	v1 := int(rand.Float64() * 240.0)
	if v1 > 109 {
		return (v1 % 2) + v1 + 1
	}
	return v1
}

func xiaoFanM735(a []int) []int {
	out := make([]int, 0, len(a)+len(a)/3+2)
	for i := 0; i < len(a); i += 3 {
		if i+2 < len(a) {
			v4 := rand.Intn(1000) & 255
			v2 := (a[i] & 145) | (a[i+1] & 66) | (a[i+2] & 44)
			out = append(out,
				(v4&145)|(a[i]&110),
				(v4&66)|(a[i+1]&189),
				(v4&44)|(a[i+2]&211),
				v2,
			)
		} else {
			out = append(out, a[i]&255)
			if i+1 < len(a) && a[i+1] != 0 {
				out = append(out, a[i+1]&255)
			}
		}
	}
	return out
}

// xiaoFanM732 模拟 Java 按 char 展开：非 ASCII 码点拆成高/低字节。
func xiaoFanM732(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, c := range s {
		if c&0xff00 != 0 {
			out = append(out, byte((c>>8)&255), byte(c&255))
		} else {
			out = append(out, byte(c))
		}
	}
	return out
}

func xiaoFanRC4(key, data []byte) []byte {
	var s [256]int
	for i := 0; i < 256; i++ {
		s[255-i] = i
	}
	j := 0
	for i := 0; i < 256; i++ {
		j = ((s[i] * j) + j + int(key[i%len(key)])) % 256
		s[i], s[j] = s[j], s[i]
	}
	a, b := 0, 0
	out := make([]byte, len(data))
	for i := 0; i < len(data); i++ {
		a = (a + 1) % 256
		b = (s[a] + b) % 256
		s[a], s[b] = s[b], s[a]
		k := s[(s[a]+s[b])%256]
		out[i] = data[i] ^ byte(k)
	}
	return out
}

func xiaoFanBase64Like(data []byte, table string) string {
	out := make([]byte, 0, (len(data)/3+1)*4)
	i := 0
	for len(data) >= i+3 {
		c := int(data[i])<<16 | int(data[i+1])<<8 | int(data[i+2])
		out = append(out,
			table[(c&16515072)>>18],
			table[(c&258048)>>12],
			table[(c&4032)>>6],
			table[c&63],
		)
		i += 3
	}
	if len(data)-i > 0 {
		c2 := int(data[i]) << 16
		if len(data) > i+1 {
			c2 |= int(data[i+1]) << 8
		}
		out = append(out, table[(c2&16515072)>>18], table[(c2&258048)>>12])
		if len(data) > i+1 {
			out = append(out, table[(c2&4032)>>6])
		} else {
			out = append(out, '=')
		}
		out = append(out, '=')
	}
	return string(out)
}

func xiaoFanSM3(data []byte) []byte {
	reg := [8]uint32{
		0x7380166f, 0x4914b2b9, 0x172442d7, 0xda8a0600,
		0xa96f30bc, 0x163138aa, 0xe38dee4d, 0xb0fb0e4e,
	}
	bitLen := uint64(len(data)) * 8
	chunk := make([]byte, 0, len(data)+72)
	chunk = append(chunk, data...)
	chunk = append(chunk, 0x80)
	for len(chunk)%64 != 56 {
		chunk = append(chunk, 0)
	}
	for e := 7; e >= 0; e-- {
		chunk = append(chunk, byte(bitLen>>(uint(e)*8)))
	}
	for off := 0; off < len(chunk); off += 64 {
		xiaoFanSM3Compress(&reg, chunk[off:off+64])
	}
	out := make([]byte, 32)
	for i := 0; i < 8; i++ {
		out[i*4] = byte(reg[i] >> 24)
		out[i*4+1] = byte(reg[i] >> 16)
		out[i*4+2] = byte(reg[i] >> 8)
		out[i*4+3] = byte(reg[i])
	}
	return out
}

func xiaoFanSM3Compress(reg *[8]uint32, block []byte) {
	var w [132]uint32
	for i := 0; i < 16; i++ {
		w[i] = uint32(block[i*4])<<24 | uint32(block[i*4+1])<<16 | uint32(block[i*4+2])<<8 | uint32(block[i*4+3])
	}
	for n := 16; n < 68; n++ {
		o := w[n-16] ^ w[n-9] ^ bits.RotateLeft32(w[n-3], 15)
		w[n] = (bits.RotateLeft32(w[n-13], 7) ^ ((bits.RotateLeft32(o, 15) ^ o) ^ bits.RotateLeft32(o, 23))) ^ w[n-6]
	}
	for n := 0; n < 64; n++ {
		w[n+68] = w[n] ^ w[n+4]
	}
	e := *reg
	for n := 0; n < 64; n++ {
		o2 := bits.RotateLeft32(bits.RotateLeft32(e[0], 12)+e[4]+bits.RotateLeft32(xiaoFanTJ(n), n), 7)
		i2 := o2 ^ bits.RotateLeft32(e[0], 12)
		u := xiaoFanFF(n, e[0], e[1], e[2])
		u2 := e[3] + u + i2 + w[n+68]
		s := e[7] + xiaoFanGG(n, e[4], e[5], e[6]) + o2 + w[n]
		e[3] = e[2]
		e[2] = bits.RotateLeft32(e[1], 9)
		e[1] = e[0]
		e[0] = u2
		e[7] = e[6]
		e[6] = bits.RotateLeft32(e[5], 19)
		e[5] = e[4]
		e[4] = (bits.RotateLeft32(s, 9) ^ s) ^ bits.RotateLeft32(s, 17)
	}
	for c := 0; c < 8; c++ {
		reg[c] ^= e[c]
	}
}

func xiaoFanTJ(j int) uint32 {
	if j < 16 {
		return 2043430169
	}
	return 2055708042
}

func xiaoFanFF(j int, x, y, z uint32) uint32 {
	if j < 16 {
		return x ^ y ^ z
	}
	return (x & y) | (x & z) | (y & z)
}

func xiaoFanGG(j int, x, y, z uint32) uint32 {
	if j < 16 {
		return x ^ y ^ z
	}
	return (x & y) | (^x & z)
}
