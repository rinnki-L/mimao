// Package source owns Legado book-source JSON as the single authoritative form.
// Editing never introduces a second model: all changes are written back into Raw.
package source

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const (
	UngroupedLabel = "未分组"
	SiteURL        = "https://yuedu.miaogongzi.net/gx.html"
)

// BookSource wraps one Legado book source JSON object.
type BookSource struct {
	Key     string         `json:"key"`
	Name    string         `json:"name"`
	URL     string         `json:"url"`
	Type    int            `json:"type"`
	Enabled bool           `json:"enabled"`
	Raw     map[string]any `json:"raw"`
}

func KeyFor(rawURL string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.ToLower(strings.TrimSpace(rawURL))))
}

func FromLegado(raw map[string]any) BookSource {
	u := strings.TrimSpace(jsonString(raw["bookSourceUrl"]))
	name := strings.TrimSpace(jsonString(raw["bookSourceName"]))
	t := 0
	if n, ok := jsonInt(raw["bookSourceType"]); ok {
		t = n
	}
	enabled := true
	if v, ok := raw["enabled"].(bool); ok {
		enabled = v
	}
	if name == "" {
		name = u
	}
	return BookSource{
		Key:     KeyFor(u),
		Name:    name,
		URL:     u,
		Type:    t,
		Enabled: enabled,
		Raw:     raw,
	}
}

func ruleString(raw map[string]any, group, key string) string {
	if raw == nil {
		return ""
	}
	g, ok := raw[group]
	if !ok {
		return ""
	}
	m, ok := g.(map[string]any)
	if !ok {
		return ""
	}
	return jsonString(m[key])
}

// Rules returns a stable view of the five Legado rule groups.
type Rules struct {
	raw map[string]any
}

func (s BookSource) Rules() Rules { return Rules{raw: s.Raw} }

func (r Rules) get(group, key string) string { return ruleString(r.raw, group, key) }

func (r Rules) SearchBookList() string     { return r.get("ruleSearch", "bookList") }
func (r Rules) SearchName() string         { return r.get("ruleSearch", "name") }
func (r Rules) SearchAuthor() string       { return r.get("ruleSearch", "author") }
func (r Rules) SearchIntro() string        { return r.get("ruleSearch", "intro") }
func (r Rules) SearchKind() string         { return r.get("ruleSearch", "kind") }
func (r Rules) SearchLastChapter() string  { return r.get("ruleSearch", "lastChapter") }
func (r Rules) SearchWordCount() string    { return r.get("ruleSearch", "wordCount") }
func (r Rules) SearchUpdateTime() string   { return r.get("ruleSearch", "updateTime") }
func (r Rules) SearchBookURL() string      { return r.get("ruleSearch", "bookUrl") }
func (r Rules) SearchCoverURL() string     { return r.get("ruleSearch", "coverUrl") }
func (r Rules) SearchCheckKeyword() string { return r.get("ruleSearch", "checkKeyWord") }

func (r Rules) ExploreBookList() string    { return r.get("ruleExplore", "bookList") }
func (r Rules) ExploreName() string        { return r.get("ruleExplore", "name") }
func (r Rules) ExploreAuthor() string      { return r.get("ruleExplore", "author") }
func (r Rules) ExploreIntro() string       { return r.get("ruleExplore", "intro") }
func (r Rules) ExploreKind() string        { return r.get("ruleExplore", "kind") }
func (r Rules) ExploreLastChapter() string { return r.get("ruleExplore", "lastChapter") }
func (r Rules) ExploreWordCount() string   { return r.get("ruleExplore", "wordCount") }
func (r Rules) ExploreUpdateTime() string  { return r.get("ruleExplore", "updateTime") }
func (r Rules) ExploreBookURL() string     { return r.get("ruleExplore", "bookUrl") }
func (r Rules) ExploreCoverURL() string    { return r.get("ruleExplore", "coverUrl") }
func (r Rules) ExplorePageParam() string   { return r.get("ruleExplore", "pageParam") }

func (r Rules) InfoInit() string         { return r.get("ruleBookInfo", "init") }
func (r Rules) InfoName() string         { return r.get("ruleBookInfo", "name") }
func (r Rules) InfoAuthor() string       { return r.get("ruleBookInfo", "author") }
func (r Rules) InfoIntro() string        { return r.get("ruleBookInfo", "intro") }
func (r Rules) InfoKind() string         { return r.get("ruleBookInfo", "kind") }
func (r Rules) InfoLastChapter() string  { return r.get("ruleBookInfo", "lastChapter") }
func (r Rules) InfoUpdateTime() string   { return r.get("ruleBookInfo", "updateTime") }
func (r Rules) InfoCoverURL() string     { return r.get("ruleBookInfo", "coverUrl") }
func (r Rules) InfoTocURL() string       { return r.get("ruleBookInfo", "tocUrl") }
func (r Rules) InfoWordCount() string    { return r.get("ruleBookInfo", "wordCount") }
func (r Rules) InfoCanRename() string    { return r.get("ruleBookInfo", "canReName") }
func (r Rules) InfoRelatedBooks() string { return r.get("ruleBookInfo", "relatedBooks") }

func (r Rules) TocPreUpdateJS() string { return r.get("ruleToc", "preUpdateJs") }
func (r Rules) TocChapterList() string { return r.get("ruleToc", "chapterList") }
func (r Rules) TocChapterName() string { return r.get("ruleToc", "chapterName") }
func (r Rules) TocChapterURL() string  { return r.get("ruleToc", "chapterUrl") }
func (r Rules) TocFormatJS() string    { return r.get("ruleToc", "formatJs") }
func (r Rules) TocIsVolume() string    { return r.get("ruleToc", "isVolume") }
func (r Rules) TocIsVip() string       { return r.get("ruleToc", "isVip") }
func (r Rules) TocIsPay() string       { return r.get("ruleToc", "isPay") }
func (r Rules) TocUpdateTime() string  { return r.get("ruleToc", "updateTime") }
func (r Rules) TocNextURL() string     { return r.get("ruleToc", "nextTocUrl") }

func (r Rules) ContentRule() string         { return r.get("ruleContent", "content") }
func (r Rules) ContentSubContent() string   { return r.get("ruleContent", "subContent") }
func (r Rules) ContentTitle() string        { return r.get("ruleContent", "title") }
func (r Rules) ContentNextURL() string      { return r.get("ruleContent", "nextContentUrl") }
func (r Rules) ContentWebJS() string        { return r.get("ruleContent", "webJs") }
func (r Rules) ContentSourceRegex() string  { return r.get("ruleContent", "sourceRegex") }
func (r Rules) ContentReplaceRegex() string { return r.get("ruleContent", "replaceRegex") }
func (r Rules) ContentImageStyle() string   { return r.get("ruleContent", "imageStyle") }
func (r Rules) ContentPayAction() string    { return r.get("ruleContent", "payAction") }

func (s BookSource) SearchURL() string      { return jsonString(s.Raw["searchUrl"]) }
func (s BookSource) ExploreURL() string     { return jsonString(s.Raw["exploreUrl"]) }
func (s BookSource) HeaderRaw() string      { return jsonString(s.Raw["header"]) }
func (s BookSource) JSLib() string          { return jsonString(s.Raw["jsLib"]) }
func (s BookSource) LoginURL() string       { return jsonString(s.Raw["loginUrl"]) }
func (s BookSource) LoginCheckJS() string   { return jsonString(s.Raw["loginCheckJs"]) }
func (s BookSource) CoverDecodeJS() string  { return jsonString(s.Raw["coverDecodeJs"]) }
func (s BookSource) BookURLPattern() string { return jsonString(s.Raw["bookUrlPattern"]) }
func (s BookSource) Weight() int {
	n, _ := jsonInt(s.Raw["weight"])
	return n
}
func (s BookSource) CustomOrder() int {
	n, _ := jsonInt(s.Raw["customOrder"])
	return n
}
func (s BookSource) EnabledExplore() bool {
	if v, ok := s.Raw["enabledExplore"].(bool); ok {
		return v
	}
	return true
}
func (s BookSource) EnabledCookieJar() bool {
	if v, ok := s.Raw["enabledCookieJar"].(bool); ok {
		return v
	}
	return true
}

// Groups splits bookSourceGroup on commas / Chinese separators, deduped in order.
func (s BookSource) Groups() []string {
	raw := jsonString(s.Raw["bookSourceGroup"])
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	seen := make(map[string]bool)
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return strings.ContainsRune(",，、;；", r)
	}) {
		name := strings.TrimSpace(part)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func (s BookSource) GroupLabel() string {
	g := s.Groups()
	if len(g) == 0 {
		return UngroupedLabel
	}
	return strings.Join(g, " · ")
}

func (s BookSource) TypeLabel() string {
	switch s.Type {
	case 0:
		return "文本"
	case 1:
		return "音频"
	case 2:
		return "图片"
	case 3:
		return "文件"
	default:
		return "其他"
	}
}

// ParseLegadoSources accepts either a JSON array or a single JSON object.
func ParseLegadoSources(text string) ([]map[string]any, error) {
	body := strings.TrimPrefix(text, "\ufeff")
	var decoded any
	if err := json.Unmarshal([]byte(body), &decoded); err != nil {
		return nil, fmt.Errorf("书源 JSON 解析失败：%w", err)
	}
	var items []any
	switch x := decoded.(type) {
	case []any:
		items = x
	case map[string]any:
		items = []any{x}
	default:
		return nil, fmt.Errorf("书源 JSON 必须是数组或对象")
	}
	var out []map[string]any
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out, nil
}

// RuleLink is the parsed yuedu:// deep link.
type RuleLink struct {
	URL  string
	Kind string
}

// ParseRuleLink parses yuedu://booksource/importonline?src=... and
// yuedu://import/booksource/importonline?src=... links.
func ParseRuleLink(link string) *RuleLink {
	u, err := url.Parse(link)
	if err != nil || !strings.EqualFold(u.Scheme, "yuedu") {
		return nil
	}
	host := strings.ToLower(u.Host)
	kind := ""
	if host == "booksource" || host == "rsssource" {
		kind = host
		if !strings.HasSuffix(strings.ToLower(u.Path), "/importonline") {
			return nil
		}
	} else if host == "import" {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) == 0 {
			return nil
		}
		kind = strings.ToLower(parts[0])
		if kind != "booksource" && kind != "rsssource" {
			return nil
		}
	} else {
		return nil
	}
	src := u.Query().Get("src")
	if src == "" {
		if idx := strings.Index(link, "src="); idx >= 0 {
			src = link[idx+4:]
			if amp := strings.IndexByte(src, '&'); amp >= 0 {
				src = src[:amp]
			}
			if hash := strings.IndexByte(src, '#'); hash >= 0 {
				src = src[:hash]
			}
		}
	}
	src = strings.TrimSpace(src)
	if src == "" {
		return nil
	}
	return &RuleLink{URL: src, Kind: kind}
}

func ParseImportSourceURL(link string) string {
	p := ParseRuleLink(link)
	if p == nil || p.Kind != "booksource" {
		return ""
	}
	return p.URL
}

func IsFetchableSourceURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.IsAbs() && (u.Scheme == "http" || u.Scheme == "https")
}

func jsonString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	switch x := v.(type) {
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprintf("%d", int64(x))
		}
		return fmt.Sprintf("%v", x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(b)
	}
}

func jsonInt(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		return int(x), true
	case int:
		return x, true
	case int64:
		return int(x), true
	case json.Number:
		n, err := x.Int64()
		return int(n), err == nil
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	}
	return 0, false
}
