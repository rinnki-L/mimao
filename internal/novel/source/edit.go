package source

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

type FieldKind int

const (
	FieldText FieldKind = iota
	FieldMultiline
	FieldInteger
)

type FieldSpec struct {
	Path  []string
	Label string
	Hint  string
	Kind  FieldKind
}

func (f FieldSpec) Key() string { return strings.Join(f.Path, ".") }

type FieldSection struct {
	Title       string
	Description string
	Fields      []FieldSpec
}

// FieldSections is the editor's field table (order = render order).
var FieldSections = []FieldSection{
	{"基本信息", "书源身份与网络参数。名称与地址是必填项。", []FieldSpec{
		{[]string{"bookSourceName"}, "书源名称", "", FieldText},
		{[]string{"bookSourceUrl"}, "书源地址", "https://example.com", FieldText},
		{[]string{"bookSourceGroup"}, "分组", "多个分组用逗号分隔", FieldText},
		{[]string{"bookSourceType"}, "类型", "0 文本 / 1 音频 / 2 图片 / 3 文件", FieldInteger},
		{[]string{"weight"}, "权重", "越大越优先", FieldInteger},
		{[]string{"bookSourceComment"}, "备注", "", FieldMultiline},
		{[]string{"header"}, "请求头", `JSON 对象，如 {"User-Agent":"…"}`, FieldMultiline},
		{[]string{"loginUrl"}, "登录地址", "", FieldText},
		{[]string{"jsLib"}, "jsLib", "公共 JS 库地址或脚本", FieldMultiline},
	}},
	{"搜索", "搜索地址与结果列表解析规则。", []FieldSpec{
		{[]string{"searchUrl"}, "搜索地址", "/search?q={{key}}&page={{page}}", FieldText},
		{[]string{"ruleSearch", "bookList"}, "结果列表", "列表项选择器；- 前缀表示倒序", FieldMultiline},
		{[]string{"ruleSearch", "name"}, "书名", "", FieldText},
		{[]string{"ruleSearch", "author"}, "作者", "", FieldText},
		{[]string{"ruleSearch", "bookUrl"}, "详情地址", "", FieldText},
		{[]string{"ruleSearch", "coverUrl"}, "封面地址", "", FieldText},
		{[]string{"ruleSearch", "intro"}, "简介", "", FieldMultiline},
		{[]string{"ruleSearch", "kind"}, "分类", "", FieldText},
		{[]string{"ruleSearch", "lastChapter"}, "最新章节", "", FieldText},
		{[]string{"ruleSearch", "wordCount"}, "字数", "", FieldText},
	}},
	{"发现", "发现页分类与列表规则；留空时回落搜索规则。", []FieldSpec{
		{[]string{"exploreUrl"}, "发现地址", "", FieldMultiline},
		{[]string{"ruleExplore", "bookList"}, "结果列表", "", FieldMultiline},
		{[]string{"ruleExplore", "name"}, "书名", "", FieldText},
		{[]string{"ruleExplore", "bookUrl"}, "详情地址", "", FieldText},
		{[]string{"ruleExplore", "coverUrl"}, "封面地址", "", FieldText},
		{[]string{"ruleExplore", "pageParam"}, "翻页参数", "", FieldText},
	}},
	{"详情", "详情页字段；init 用于先定位到详情容器。", []FieldSpec{
		{[]string{"ruleBookInfo", "init"}, "容器规则", "", FieldMultiline},
		{[]string{"ruleBookInfo", "name"}, "书名", "", FieldText},
		{[]string{"ruleBookInfo", "author"}, "作者", "", FieldText},
		{[]string{"ruleBookInfo", "intro"}, "简介", "", FieldMultiline},
		{[]string{"ruleBookInfo", "kind"}, "分类", "", FieldText},
		{[]string{"ruleBookInfo", "lastChapter"}, "最新章节", "", FieldText},
		{[]string{"ruleBookInfo", "coverUrl"}, "封面地址", "", FieldText},
		{[]string{"ruleBookInfo", "tocUrl"}, "目录地址", "", FieldText},
		{[]string{"ruleBookInfo", "wordCount"}, "字数", "", FieldText},
	}},
	{"目录", "目录列表、章节名与地址规则。", []FieldSpec{
		{[]string{"ruleToc", "preUpdateJs"}, "预更新 JS", "", FieldMultiline},
		{[]string{"ruleToc", "chapterList"}, "章节列表", "", FieldMultiline},
		{[]string{"ruleToc", "chapterName"}, "章节名称", "", FieldText},
		{[]string{"ruleToc", "chapterUrl"}, "章节地址", "", FieldText},
		{[]string{"ruleToc", "formatJs"}, "格式化 JS", "", FieldMultiline},
		{[]string{"ruleToc", "isVolume"}, "卷标识", "", FieldText},
		{[]string{"ruleToc", "isVip"}, "VIP 标识", "", FieldText},
		{[]string{"ruleToc", "nextTocUrl"}, "下一页目录", "", FieldText},
	}},
	{"正文", "正文抓取与替换规则。", []FieldSpec{
		{[]string{"ruleContent", "content"}, "正文规则", "", FieldMultiline},
		{[]string{"ruleContent", "title"}, "章节标题", "", FieldText},
		{[]string{"ruleContent", "nextContentUrl"}, "下一页正文", "", FieldText},
		{[]string{"ruleContent", "subContent"}, "补充内容", "", FieldMultiline},
		{[]string{"ruleContent", "replaceRegex"}, "正则替换", "", FieldMultiline},
		{[]string{"ruleContent", "webJs"}, "WebView JS", "", FieldMultiline},
	}},
}

func FieldSpecs() []FieldSpec {
	var out []FieldSpec
	for _, s := range FieldSections {
		out = append(out, s.Fields...)
	}
	return out
}

// ReadField returns the value at path (empty string when absent).
func ReadField(raw map[string]any, path []string) string {
	var cursor any = raw
	for _, key := range path {
		m, ok := cursor.(map[string]any)
		if !ok {
			return ""
		}
		cursor = m[key]
	}
	return jsonString(cursor)
}

// WriteField returns a new raw map with path set; an empty value deletes the key.
func WriteField(raw map[string]any, path []string, value string) map[string]any {
	next := cloneMap(raw)
	if len(path) == 0 {
		return next
	}
	cursor := next
	for _, key := range path[:len(path)-1] {
		child, ok := cursor[key].(map[string]any)
		if !ok {
			child = make(map[string]any)
			cursor[key] = child
		}
		cursor = child
	}
	leaf := path[len(path)-1]
	if strings.TrimSpace(value) == "" {
		delete(cursor, leaf)
	} else {
		cursor[leaf] = strings.TrimSpace(value)
	}
	return next
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if child, ok := v.(map[string]any); ok {
			out[k] = cloneMap(child)
		} else {
			out[k] = v
		}
	}
	return out
}

type IssueSeverity int

const (
	SeverityError IssueSeverity = iota
	SeverityWarning
)

func (s IssueSeverity) Label() string {
	if s == SeverityWarning {
		return "警告"
	}
	return "错误"
}

type Issue struct {
	Field    string
	Message  string
	Severity IssueSeverity
}

func (i Issue) IsError() bool { return i.Severity == SeverityError }

func (i Issue) String() string {
	prefix := ""
	if i.Field != "" {
		prefix = i.Field + "："
	}
	return prefix + i.Severity.Label() + " · " + i.Message
}

// Validate performs offline checks only; real reachability is checked by the debugger.
func Validate(raw map[string]any) []Issue {
	var issues []Issue
	add := func(severity IssueSeverity, field, msg string) {
		issues = append(issues, Issue{Field: field, Message: msg, Severity: severity})
	}
	name := strings.TrimSpace(jsonString(raw["bookSourceName"]))
	if name == "" {
		add(SeverityError, "bookSourceName", "书源名称不能为空")
	}
	u := strings.TrimSpace(jsonString(raw["bookSourceUrl"]))
	if u == "" {
		add(SeverityError, "bookSourceUrl", "书源地址不能为空")
	} else {
		parsed, err := url.Parse(u)
		if err != nil || !parsed.IsAbs() {
			add(SeverityError, "bookSourceUrl", "书源地址必须是完整 URL（含 http/https）")
		} else if parsed.Scheme != "http" && parsed.Scheme != "https" {
			add(SeverityError, "bookSourceUrl", "书源地址只支持 http / https")
		}
	}
	if v, exists := raw["bookSourceType"]; exists {
		if _, ok := v.(float64); !ok {
			if _, ok := v.(int); !ok {
				add(SeverityError, "bookSourceType", "类型必须是数字")
			}
		}
	}
	if v, exists := raw["weight"]; exists {
		if _, ok := v.(float64); !ok {
			if _, ok := v.(int); !ok {
				add(SeverityError, "weight", "权重必须是整数")
			}
		}
	}
	if header := strings.TrimSpace(jsonString(raw["header"])); header != "" {
		var obj map[string]any
		if err := json.Unmarshal([]byte(header), &obj); err != nil {
			add(SeverityError, "header", "请求头不是合法 JSON")
		} else if obj == nil {
			add(SeverityError, "header", "请求头必须是 JSON 对象")
		}
	}
	searchURL := strings.TrimSpace(jsonString(raw["searchUrl"]))
	if searchURL == "" {
		add(SeverityWarning, "searchUrl", "没有搜索地址：本源不会参与在线搜索")
	} else if searchURL != "-" && !strings.HasPrefix(searchURL, "/") &&
		!strings.HasPrefix(searchURL, "http") && !strings.HasPrefix(searchURL, "@js:") &&
		!strings.HasPrefix(searchURL, "<js>") {
		add(SeverityWarning, "searchUrl", "搜索地址既不是路径也不是完整 URL，确认写法")
	}
	searchList := ReadField(raw, []string{"ruleSearch", "bookList"})
	if searchURL != "" && searchURL != "-" && searchList == "" {
		add(SeverityError, "ruleSearch.bookList", "有搜索地址但没有结果列表规则，搜索必然空结果")
	}
	if searchList != "" && !Balanced(searchList) {
		add(SeverityError, "ruleSearch.bookList", "选择器括号不配对")
	}
	for _, spec := range FieldSpecs() {
		if spec.Kind != FieldInteger {
			continue
		}
		v := ReadField(raw, spec.Path)
		if v == "" {
			continue
		}
		if _, err := strconv.Atoi(v); err != nil {
			add(SeverityError, spec.Key(), spec.Label+"必须是整数")
		}
	}
	tocList := ReadField(raw, []string{"ruleToc", "chapterList"})
	if tocList == "" {
		add(SeverityWarning, "ruleToc.chapterList", "没有目录规则：详情页拿不到章节列表")
	} else if !Balanced(tocList) {
		add(SeverityError, "ruleToc.chapterList", "目录规则括号不配对")
	}
	content := ReadField(raw, []string{"ruleContent", "content"})
	if content == "" {
		add(SeverityWarning, "ruleContent.content", "没有正文规则：阅读页拿不到正文")
	} else if !Balanced(content) {
		add(SeverityError, "ruleContent.content", "正文规则括号不配对")
	}
	for _, group := range []string{"ruleSearch", "ruleExplore", "ruleBookInfo"} {
		if v, exists := raw[group]; exists && v != nil {
			if _, ok := v.(map[string]any); !ok {
				add(SeverityError, group, group+" 必须是 JSON 对象")
			}
		}
	}
	return issues
}

// Balanced checks [] / () pairing outside quoted strings.
func Balanced(rule string) bool {
	var stack []byte
	var quote byte
	for i := 0; i < len(rule); i++ {
		c := rule[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '[', '(':
			stack = append(stack, c)
		case ']':
			if len(stack) == 0 || stack[len(stack)-1] != '[' {
				return false
			}
			stack = stack[:len(stack)-1]
		case ')':
			if len(stack) == 0 || stack[len(stack)-1] != '(' {
				return false
			}
			stack = stack[:len(stack)-1]
		}
	}
	return len(stack) == 0 && quote == 0
}

func ExportText(sources []BookSource, pretty bool) (string, error) {
	items := make([]map[string]any, 0, len(sources))
	for _, s := range sources {
		item := cloneMap(s.Raw)
		item["enabled"] = s.Enabled
		items = append(items, item)
	}
	var b []byte
	var err error
	if pretty {
		b, err = json.MarshalIndent(items, "", "  ")
	} else {
		b, err = json.Marshal(items)
	}
	if err != nil {
		return "", fmt.Errorf("export sources: %w", err)
	}
	return string(b) + "\n", nil
}

// RenameGroup replaces group name `from` with `to` in every source's raw JSON.
func RenameGroup(sources []BookSource, from, to string) []BookSource {
	from, to = strings.TrimSpace(from), strings.TrimSpace(to)
	if from == "" {
		return sources
	}
	out := make([]BookSource, len(sources))
	for i, s := range sources {
		out[i] = s
		raw, ok := s.Raw["bookSourceGroup"].(string)
		if !ok {
			continue
		}
		groups := s.Groups()
		var kept []string
		for _, g := range groups {
			if g == from {
				if to != "" {
					kept = append(kept, to)
				}
			} else {
				kept = append(kept, g)
			}
		}
		if raw == strings.Join(groups, ",") && len(kept) == len(groups) {
			// unchanged fast path (keeps original separators/spacing)
			continue
		}
		next := cloneMap(s.Raw)
		if len(kept) == 0 {
			delete(next, "bookSourceGroup")
		} else {
			next["bookSourceGroup"] = strings.Join(kept, ",")
		}
		out[i] = BookSource{
			Key: s.Key, Name: s.Name, URL: s.URL, Type: s.Type, Enabled: s.Enabled, Raw: next,
		}
	}
	return out
}

// GroupNames returns sorted distinct group names of searchable sources.
func GroupNames(sources []BookSource) []string {
	set := make(map[string]bool)
	hasUngrouped := false
	for _, s := range sources {
		if !IsSearchable(s) {
			continue
		}
		g := s.Groups()
		if len(g) == 0 {
			hasUngrouped = true
		}
		for _, name := range g {
			set[name] = true
		}
	}
	names := make([]string, 0, len(set)+1)
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	if hasUngrouped {
		names = append(names, UngroupedLabel)
	}
	return names
}

// IsSearchable mirrors scope.isSearchableNovelSource (needed by source package
// itself for GroupNames without importing search, which would cycle).
func IsSearchable(s BookSource) bool {
	u := strings.TrimSpace(s.SearchURL())
	return s.Enabled && s.Type == 0 && u != "" && u != "-"
}
