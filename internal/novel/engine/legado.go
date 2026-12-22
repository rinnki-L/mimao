package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"regexp"
	"strings"
	"sync"

	"github.com/rinnki-L/mimao/internal/novel/analyzer"
	"github.com/rinnki-L/mimao/internal/novel/js"
	"github.com/rinnki-L/mimao/internal/novel/local"
	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

// LegadoEngine executes the Legado search / detail+toc / content chain.
// One js.Host and one SourceVariables table are kept per source key.
type LegadoEngine struct {
	Transport Transport
	UserAgent string
	Vars      *js.SourceVariables

	mu         sync.Mutex
	hosts      map[string]*js.Host
	loadedLibs map[string]bool
}

func NewLegadoEngine(tr Transport, userAgent string) *LegadoEngine {
	return &LegadoEngine{
		Transport:  tr,
		UserAgent:  userAgent,
		Vars:       js.NewSourceVariables(),
		hosts:      make(map[string]*js.Host),
		loadedLibs: make(map[string]bool),
	}
}

func (e *LegadoEngine) host(src source.BookSource) *js.Host {
	e.mu.Lock()
	defer e.mu.Unlock()
	if h, ok := e.hosts[src.Key]; ok {
		return h
	}
	fetch := func(spec js.FetchSpec) (js.FetchResult, error) {
		resp, err := e.fetch(context.Background(), src, spec.URL, src.URL, "", 0, spec)
		if err != nil {
			return js.FetchResult{}, err
		}
		return js.FetchResult{Body: resp.Body, URL: resp.URL, StatusCode: resp.StatusCode}, nil
	}
	h := js.NewHost(fetch, e.Vars, src.Key, e.UserAgent)
	e.hosts[src.Key] = h
	return h
}

func (e *LegadoEngine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, h := range e.hosts {
		h.Close()
	}
	clear(e.hosts)
}

func (e *LegadoEngine) sourceInfo(src source.BookSource) map[string]string {
	return map[string]string{
		"bookSourceUrl":     src.URL,
		"bookSourceName":    src.Name,
		"bookSourceComment": optionString(src.Raw["bookSourceComment"]),
		"bookSourceGroup":   optionString(src.Raw["bookSourceGroup"]),
		"bookSourceType":    fmt.Sprint(src.Type),
		"key":               src.Key,
	}
}

func (e *LegadoEngine) analyzer(src source.BookSource, content any, baseURL, redirect string, book, chapter models.Summary) *analyzer.RuleAnalyzer {
	a := analyzer.NewRuleAnalyzer(content)
	a.BaseURL = baseURL
	a.RedirectURL = redirect
	a.SourceKey = src.Key
	a.SourceVariables = e.Vars
	a.JSRunner = e.host(src)
	a.SourceInfo = e.sourceInfo(src)
	a.BookInfo = map[string]string{
		"name": book.Title, "author": book.Author, "bookUrl": book.BookURL,
		"tocUrl": book.BookURL, "intro": book.Intro, "kind": book.Kind,
	}
	a.ChapterInfo = map[string]string{}
	return a
}

func (e *LegadoEngine) fetch(ctx context.Context, src source.BookSource, ruleURL, baseURL, key string,
	page int, override js.FetchSpec) (Response, error) {
	host := e.host(src)
	var hdr map[string]string
	var method, body string
	if override.URL != "" {
		hdr, method, body = override.Headers, override.Method, override.Body
	}
	u, err := ResolveURL(ruleURL, baseURL, URLOptions{
		Transport: e.Transport, Source: &src, Runner: host,
		Headers: hdr, SourceInfo: e.sourceInfo(src),
		Variables: e.Vars.Snapshot(src.Key), SourceKey: src.Key, Key: key, Page: page,
	})
	if err != nil {
		return Response{}, &EngineError{SourceName: src.Name, Message: "地址解析失败：" + err.Error()}
	}
	if method != "" {
		u.Method = method
	}
	if body != "" {
		u.Body = body
	}
	resp, err := u.Fetch(ctx)
	if err != nil {
		return Response{}, &EngineError{SourceName: src.Name, Message: "请求失败：" + err.Error()}
	}
	if resp.URL == "" {
		resp.URL = u.URL
	}
	return resp, nil
}

func bookID(src source.BookSource, bookURL string) string {
	return src.Key + "::" + bookURL
}

// ---------------------------------------------------------------------------
// 1. Search

func (e *LegadoEngine) SearchSource(ctx context.Context, src source.BookSource, keyword string, page int) ([]models.Summary, error) {
	if page <= 0 {
		page = 1
	}
	if strings.TrimSpace(src.SearchURL()) == "" {
		return nil, &EngineError{SourceName: src.Name, Message: "书源没有搜索地址"}
	}
	if err := e.loadLibrary(src); err != nil {
		return nil, &EngineError{SourceName: src.Name, Message: err.Error()}
	}
	resp, err := e.fetch(ctx, src, src.SearchURL(), src.URL, keyword, page, js.FetchSpec{})
	if err != nil {
		return nil, err
	}
	a := e.analyzer(src, resp.Body, resp.URL, resp.URL, models.Summary{}, models.Summary{})
	a.Key, a.Page = keyword, page
	rules := src.Rules()
	listRule, reversed := stripListOrder(rules.SearchBookList())
	books, err := e.parseBookList(a, src, rules, listRule, resp.URL, true, false)
	if err != nil {
		return nil, &EngineError{SourceName: src.Name, Message: "搜索失败：" + err.Error()}
	}
	if reversed {
		reverseSummaries(books)
	}
	return books, nil
}

func stripListOrder(rule string) (string, bool) {
	reversed := false
	if strings.HasPrefix(rule, "-") {
		reversed = true
		rule = rule[1:]
	}
	if strings.HasPrefix(rule, "+") {
		rule = rule[1:]
	}
	return rule, reversed
}

func (e *LegadoEngine) parseBookList(a *analyzer.RuleAnalyzer, src source.BookSource, rules source.Rules,
	listRule, baseURL string, isSearch, reversed bool) ([]models.Summary, error) {
	var elements []any
	if listRule != "" {
		var err error
		elements, err = a.GetElements(listRule, nil)
		if err != nil {
			return nil, err
		}
	}
	if len(elements) == 0 {
		// Search with a single book URL can fall back to the detail page rules;
		// discover must not invent ghost books.
		if !isSearch || rules.InfoName() == "" {
			return nil, nil
		}
		title := models.CleanTitle(a.GetStringSync(rules.InfoName()))
		if title == "" {
			return nil, nil
		}
		if pattern := src.BookURLPattern(); pattern != "" {
			if re, err := regexp.Compile(pattern); err != nil || !re.MatchString(baseURL) {
				return nil, nil
			}
		}
		cover := analyzer.AbsoluteURL(baseURL, baseURL, a.GetStringSync(rules.InfoCoverURL()))
		return []models.Summary{{
			ID: bookID(src, baseURL), Title: title, Author: models.CleanTitle(a.GetStringSync(rules.InfoAuthor())),
			CoverURL: cover, SourceName: models.SourceName, SourceKey: src.Key, BookURL: baseURL,
			Intro: htmlToText(a.GetStringSync(rules.InfoIntro())), Kind: a.GetStringSync(rules.InfoKind()),
			Type: src.Type,
		}}, nil
	}
	nameRule, authorRule, kindRule, introRule := rules.SearchName(), rules.SearchAuthor(), rules.SearchKind(), rules.SearchIntro()
	latestRule, updateRule, wcRule, coverRule, urlRule := rules.SearchLastChapter(), rules.SearchUpdateTime(),
		rules.SearchWordCount(), rules.SearchCoverURL(), rules.SearchBookURL()
	if !isSearch {
		nameRule = orElse(rules.ExploreName(), nameRule)
		authorRule = orElse(rules.ExploreAuthor(), authorRule)
		kindRule = orElse(rules.ExploreKind(), kindRule)
		introRule = orElse(rules.ExploreIntro(), introRule)
		latestRule = orElse(rules.ExploreLastChapter(), latestRule)
		updateRule = orElse(rules.ExploreUpdateTime(), updateRule)
		wcRule = orElse(rules.ExploreWordCount(), wcRule)
		coverRule = orElse(rules.ExploreCoverURL(), coverRule)
		urlRule = orElse(rules.ExploreBookURL(), urlRule)
	}
	var books []models.Summary
	seen := map[string]bool{}
	get := func(rule string, isURL bool) string {
		if rule == "" {
			return ""
		}
		v, err := a.GetString(rule, nil, isURL, true)
		if err != nil {
			return ""
		}
		return v
	}
	for _, el := range elements {
		a.SetContent(el)
		title := models.CleanTitle(get(nameRule, false))
		if title == "" {
			continue
		}
		urlVal := get(urlRule, true)
		if urlVal == "" {
			urlVal = baseURL
		}
		id := bookID(src, urlVal)
		if seen[id] {
			continue
		}
		seen[id] = true
		books = append(books, models.Summary{
			ID: id, Title: title, Author: models.CleanTitle(get(authorRule, false)),
			CoverURL:   analyzer.AbsoluteURL(baseURL, baseURL, get(coverRule, false)),
			SourceName: models.SourceName, SourceKey: src.Key, BookURL: urlVal,
			Intro: htmlToText(get(introRule, false)), Kind: get(kindRule, false),
			LatestChapter: models.CleanTitle(get(latestRule, false)),
			WordCount:     models.CleanTitle(get(wcRule, false)),
			UpdateTime:    models.CleanTitle(get(updateRule, false)), Type: src.Type,
		})
	}
	if reversed {
		reverseSummaries(books)
	}
	return books, nil
}

// ---------------------------------------------------------------------------
// 2. Discover

func ParseExploreKinds(exploreURL string) []ExploreKind {
	var out []ExploreKind
	for _, line := range strings.Split(exploreURL, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "::", 2)
		if len(parts) < 2 {
			continue
		}
		out = append(out, ExploreKind{Name: strings.TrimSpace(parts[0]), URL: strings.TrimSpace(parts[1])})
	}
	return out
}

func (e *LegadoEngine) ExploreKinds(ctx context.Context, src source.BookSource) ([]ExploreKind, error) {
	return ParseExploreKinds(src.ExploreURL()), nil
}

func (e *LegadoEngine) ExploreSource(ctx context.Context, src source.BookSource, kind ExploreKind, page int) ([]models.Summary, error) {
	if page <= 0 {
		page = 1
	}
	if err := e.loadLibrary(src); err != nil {
		return nil, &EngineError{SourceName: src.Name, Message: err.Error()}
	}
	ruleURL := ApplyExplorePageParam(kind.URL, src.Rules().ExplorePageParam(), page)
	resp, err := e.fetch(ctx, src, ruleURL, src.URL, "", page, js.FetchSpec{})
	if err != nil {
		return nil, err
	}
	a := e.analyzer(src, resp.Body, resp.URL, resp.URL, models.Summary{}, models.Summary{})
	a.Page = page
	rules := src.Rules()
	listRule, reversed := stripListOrder(orElse(rules.ExploreBookList(), rules.SearchBookList()))
	books, err := e.parseBookList(a, src, rules, listRule, resp.URL, false, reversed)
	if err != nil {
		return nil, &EngineError{SourceName: src.Name, Message: "发现列表失败：" + err.Error()}
	}
	var textBooks []models.Summary
	for _, b := range books {
		if b.Type == 0 {
			textBooks = append(textBooks, b)
		}
	}
	return textBooks, nil
}

// ---------------------------------------------------------------------------
// 3. Detail + TOC

func (e *LegadoEngine) BookDetail(ctx context.Context, src source.BookSource, ref models.Ref,
	titleHint, authorHint string) (models.Detail, error) {
	bookURL := ref.BookURL
	if bookURL == "" {
		return models.Detail{}, &EngineError{SourceName: src.Name, Message: "缺少详情页地址"}
	}
	if err := e.loadLibrary(src); err != nil {
		return models.Detail{}, &EngineError{SourceName: src.Name, Message: err.Error()}
	}
	resp, err := e.fetch(ctx, src, bookURL, bookURL, "", 0, js.FetchSpec{})
	if err != nil {
		return models.Detail{}, err
	}
	rules := src.Rules()
	a := e.analyzer(src, resp.Body, bookURL, resp.URL, models.Summary{}, models.Summary{})
	if rules.InfoInit() != "" {
		if init, err := a.GetElement(rules.InfoInit(), nil); err == nil && init != nil {
			a.SetContent(init)
		}
	}
	get := func(rule string) string {
		if rule == "" {
			return ""
		}
		v, _ := a.GetString(rule, nil, false, true)
		return v
	}
	name := models.CleanTitle(get(rules.InfoName()))
	if name == "" {
		name = titleHint
	}
	author := models.CleanTitle(get(rules.InfoAuthor()))
	if author == "" {
		author = authorHint
	}
	kindList, _ := a.GetStringList(rules.InfoKind(), nil, false)
	cover := analyzer.AbsoluteURL(resp.URL, bookURL, get(rules.InfoCoverURL()))
	tocURL := get(rules.InfoTocURL())
	if tocURL == "" {
		tocURL = resp.URL
	} else {
		tocURL = analyzer.AbsoluteURL(resp.URL, bookURL, tocURL)
	}
	detail := models.Detail{
		Ref:   models.Ref{ID: ref.ID, SourceName: models.SourceName, SourceKey: src.Key, BookURL: bookURL},
		Title: name, Author: author, CoverURL: cover,
		Intro: htmlToText(get(rules.InfoIntro())), Kind: strings.Join(kindList, ","),
		LatestChapter: models.CleanTitle(get(rules.InfoLastChapter())),
		WordCount:     models.CleanTitle(get(rules.InfoWordCount())),
		UpdateTime:    models.CleanTitle(get(rules.InfoUpdateTime())),
	}
	if a.BookName == "" {
		a.BookName = detail.Title
	}
	if tocURL == resp.URL || tocURL == bookURL {
		detail.Chapters, err = e.parseTOC(ctx, src, rules, detail, resp.Body, resp.URL, resp.URL)
	} else {
		tocResp, ferr := e.fetch(ctx, src, tocURL, bookURL, "", 0, js.FetchSpec{})
		if ferr != nil {
			return detail, ferr
		}
		detail.Chapters, err = e.parseTOC(ctx, src, rules, detail, tocResp.Body, tocResp.URL, tocResp.URL)
	}
	if err != nil {
		return detail, &EngineError{SourceName: src.Name, Message: "目录失败：" + err.Error()}
	}
	return detail, nil
}

func (e *LegadoEngine) parseTOC(ctx context.Context, src source.BookSource, rules source.Rules,
	detail models.Detail, body, pageURL, redirect string) ([]models.Chapter, error) {
	a := e.analyzer(src, body, pageURL, redirect, detail.Summary(), models.Summary{})
	if pre := rules.TocPreUpdateJS(); pre != "" {
		_, _ = a.EvalJS(pre, body)
	}
	listRule, reversed := stripListOrder(rules.TocChapterList())
	nextList, _ := a.GetStringList(rules.TocNextURL(), nil, true)
	var chapters []models.Chapter
	visited := map[string]bool{redirect: true}
	parsePage := func(analyzerPage *analyzer.RuleAnalyzer, pageBody, currentURL string) {
		items, err := analyzerPage.GetElements(listRule, nil)
		if err != nil {
			return
		}
		for _, item := range items {
			analyzerPage.SetContent(item)
			title := models.CleanTitle(analyzerPage.GetStringSync(rules.TocChapterName()))
			if title == "" {
				continue
			}
			urlVal, _ := analyzerPage.GetString(rules.TocChapterURL(), nil, true, true)
			isVolume := truthy(analyzerPage.GetStringSync(rules.TocIsVolume()))
			if urlVal == "" {
				if isVolume {
					urlVal = fmt.Sprintf("%s%d", title, len(chapters))
				} else {
					urlVal = currentURL
				}
			}
			id := urlVal
			if id == "" {
				id = currentURL + "#" + title
			}
			chapters = append(chapters, models.Chapter{
				ID: id, Title: title, Index: len(chapters), URL: urlVal,
				IsVolume: isVolume, IsVip: truthy(analyzerPage.GetStringSync(rules.TocIsVip())),
				Tag: analyzerPage.GetStringSync(rules.TocUpdateTime()),
			})
		}
	}
	parsePage(a, body, redirect)
	for i, next := range nextList {
		if next == "" || visited[next] || i > 40 {
			continue
		}
		visited[next] = true
		fetched, err := e.fetch(ctx, src, next, pageURL, "", 0, js.FetchSpec{})
		if err != nil {
			continue
		}
		nextA := e.analyzer(src, fetched.Body, fetched.URL, fetched.URL, detail.Summary(), models.Summary{})
		parsePage(nextA, fetched.Body, fetched.URL)
	}
	seen := map[string]bool{}
	var unique []models.Chapter
	for _, ch := range chapters {
		if seen[ch.ID] {
			continue
		}
		seen[ch.ID] = true
		unique = append(unique, ch)
	}
	if reversed {
		for i, j := 0, len(unique)-1; i < j; i, j = i+1, j-1 {
			unique[i], unique[j] = unique[j], unique[i]
		}
	}
	for i := range unique {
		unique[i].Index = i
	}
	e.applyTOCFormatJS(src, rules.TocFormatJS(), unique)
	return unique, nil
}

func (e *LegadoEngine) applyTOCFormatJS(src source.BookSource, formatJS string, chapters []models.Chapter) {
	if strings.TrimSpace(formatJS) == "" {
		return
	}
	host := e.host(src)
	for i := range chapters {
		ch := chapters[i]
		ctx := js.Context{
			Result: ch.Title, BaseURL: src.URL, ChapterTitle: ch.Title, Page: i + 1,
			SourceKey:   src.Key,
			Variables:   map[string]string{"gInt": "0", "index": fmt.Sprint(i + 1)},
			SourceInfo:  e.sourceInfo(src),
			ChapterInfo: map[string]string{"title": ch.Title, "index": fmt.Sprint(i + 1), "url": ch.URL},
		}
		val, err := host.Run(formatJS, ctx)
		if err != nil {
			continue
		}
		text := strings.TrimSpace(analyzer.ValueToString(val))
		if text != "" && text != ch.Title {
			chapters[i].Title = text
		}
	}
}

// ---------------------------------------------------------------------------
// 4. Content

func (e *LegadoEngine) ContentFor(ctx context.Context, src source.BookSource, ref models.Ref, chapter models.Chapter) (models.Content, error) {
	rules := src.Rules()
	if rules.ContentRule() == "" {
		msg := "书源没有正文规则"
		if rules.ContentWebJS() != "" {
			msg = "书源正文依赖 WebView（webJs），桌面端暂不支持执行"
		}
		return models.Content{}, &EngineError{SourceName: src.Name, Message: msg}
	}
	chapterURL := orElse(chapter.URL, ref.BookURL)
	if chapterURL == "" {
		return models.Content{}, &EngineError{SourceName: src.Name, Message: "章节缺少地址"}
	}
	if err := e.loadLibrary(src); err != nil {
		return models.Content{}, &EngineError{SourceName: src.Name, Message: err.Error()}
	}
	resp, err := e.fetch(ctx, src, chapterURL, ref.BookURL, "", 0, js.FetchSpec{})
	if err != nil {
		return models.Content{}, err
	}
	book := models.Summary{ID: ref.ID, Title: chapter.Title, BookURL: ref.BookURL, SourceKey: src.Key, SourceName: models.SourceName}
	a := e.analyzer(src, resp.Body, resp.URL, resp.URL, book, book)
	text, err := a.GetString(rules.ContentRule(), nil, false, false)
	if err != nil {
		return models.Content{}, &EngineError{SourceName: src.Name, Message: "正文抓取失败：" + err.Error()}
	}
	// Chained next-content pages (bounded, visited-guarded).
	visited := map[string]bool{resp.URL: true}
	currentBody, currentURL := resp.Body, resp.URL
	for i := 0; i < 20; i++ {
		a.SetContent(currentBody)
		a.BaseURL = currentURL
		a.RedirectURL = currentURL
		nexts, _ := a.GetStringList(rules.ContentNextURL(), nil, true)
		var next string
		for _, n := range nexts {
			if n != "" && n != currentURL && !visited[n] {
				next = n
				break
			}
		}
		if next == "" {
			break
		}
		visited[next] = true
		fetched, ferr := e.fetch(ctx, src, next, currentURL, "", 0, js.FetchSpec{})
		if ferr != nil {
			break
		}
		a.SetContent(fetched.Body)
		a.BaseURL = fetched.URL
		a.RedirectURL = fetched.URL
		more, gerr := a.GetString(rules.ContentRule(), nil, false, false)
		if gerr == nil && strings.TrimSpace(more) != "" {
			text += "\n" + more
		}
		currentBody, currentURL = fetched.Body, fetched.URL
		visited[currentURL] = true
	}
	if rules.ContentTitle() != "" {
		a.SetContent(resp.Body)
		if t, err := a.GetString(rules.ContentTitle(), nil, false, true); err == nil {
			if t = models.CleanTitle(t); t != "" {
				chapter.Title = t
			}
		}
	}
	if rules.ContentReplaceRegex() != "" {
		normalized := strings.Join(strings.Fields(text), "\n")
		if replaced, err := a.GetString(rules.ContentReplaceRegex(), normalized, false, false); err == nil && strings.TrimSpace(replaced) != "" {
			text = replaced
		}
	}
	paragraphs := htmlToParagraphs(text)
	if len(paragraphs) == 0 {
		return models.Content{}, &EngineError{SourceName: src.Name, Message: "正文为空（可能需登录或书源已失效）"}
	}
	return models.Content{ChapterID: chapter.ID, Title: chapter.Title, Paragraphs: paragraphs}, nil
}

func (e *LegadoEngine) loadLibrary(src source.BookSource) error {
	code := strings.TrimSpace(src.JSLib())
	if code == "" {
		return nil
	}
	e.mu.Lock()
	if e.loadedLibs[src.Key] {
		e.mu.Unlock()
		return nil
	}
	e.mu.Unlock()
	if _, err := e.host(src).Run(code, js.Context{BaseURL: src.URL, SourceKey: src.Key}); err != nil {
		return fmt.Errorf("jsLib 加载失败：%w", err)
	}
	e.mu.Lock()
	e.loadedLibs[src.Key] = true
	e.mu.Unlock()
	return nil
}

func truthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes", "是":
		return true
	}
	return false
}

func orElse(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func reverseSummaries(b []models.Summary) {
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
}

var htmlTagRE = regexp.MustCompile(`<[^>]+>`)
var htmlBreakRE = regexp.MustCompile(`(?i)</?(?:p|div|br|li|h[1-6]|tr|blockquote)\s*/?>`)

func htmlToText(s string) string {
	s = htmlTagRE.ReplaceAllString(s, " ")
	return strings.TrimSpace(html.UnescapeString(strings.Join(strings.Fields(s), " ")))
}

// htmlToParagraphs converts Legado chapter HTML into reader paragraphs.
func htmlToParagraphs(s string) []string {
	withBreaks := htmlBreakRE.ReplaceAllString(s, "\n")
	plain := html.UnescapeString(htmlTagRE.ReplaceAllString(withBreaks, ""))
	return local.ParagraphsFromText(plain)
}

func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}
