// Package analyzer implements Legado's address and rule parsing: CSS / XPath /
// JSONPath / regex / @js segments, @put / @get interpolation, ## replacement,
// source-scoped java.put/get variables and encoding sniffing.
package analyzer

import (
	"encoding/json"
	stdhtml "html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/net/html"

	"github.com/rinnki-L/mimao/internal/novel/js"
)

type htmlNode = html.Node

// JSRunner executes a JS snippet with the given context (production: js.Host).
type JSRunner interface {
	Run(code string, ctx js.Context) (any, error)
}

var (
	jsPattern     = regexp.MustCompile(`(?i)<js>([\s\S]*?)</js>|@js:([\s\S]*)`)
	webJSPattern  = regexp.MustCompile(`(?i)@webjs:([\s\S]{5,})`)
	entityPattern = regexp.MustCompile(`&(#x?[0-9a-fA-F]+|[a-zA-Z][a-zA-Z0-9]+);`)
)

var htmlEntities = map[string]string{
	"amp": "&", "lt": "<", "gt": ">", "quot": `"`, "apos": "'",
	"nbsp": "\u00a0", "hellip": "…", "mdash": "—", "ndash": "–",
	"ldquo": "“", "rdquo": "”", "lsquo": "‘", "rsquo": "’",
	"middot": "·", "bull": "•", "copy": "©", "reg": "®",
	"trade": "™", "times": "×", "divide": "÷", "deg": "°",
	"plusmn": "±", "laquo": "«", "raquo": "»", "ensp": "\u2002",
	"emsp": "\u2003", "thinsp": "\u2009", "zwj": "\u200d", "zwnj": "\u200c",
}

// HTMLUnescape reverses HTML4 named and numeric entities.
func HTMLUnescape(s string) string {
	return entityPattern.ReplaceAllStringFunc(s, func(token string) string {
		body := token[1 : len(token)-1]
		var code int64
		var err error
		switch {
		case strings.HasPrefix(body, "#x"), strings.HasPrefix(body, "#X"):
			code, err = strconv.ParseInt(body[2:], 16, 32)
		case strings.HasPrefix(body, "#"):
			code, err = strconv.ParseInt(body[1:], 10, 32)
		default:
			if v, ok := htmlEntities[strings.ToLower(body)]; ok {
				return v
			}
			return token
		}
		if err != nil || code < 0 || code > 0x10FFFF {
			return token
		}
		return stdhtml.UnescapeString("&#" + strconv.FormatInt(code, 10) + ";")
	})
}

// RuleAnalyzer binds one content value and a set of context variables, and can
// evaluate many rules against it (mirrors legado AnalyzeRule).
type RuleAnalyzer struct {
	mu sync.Mutex

	content         any
	isJSON          bool
	BaseURL         string
	RedirectURL     string
	BookName        string
	ChapterTitle    string
	Page            int
	Key             string
	SourceKey       string
	Variables       map[string]string
	SourceInfo      map[string]string
	BookInfo        map[string]string
	ChapterInfo     map[string]string
	JSRunner        JSRunner
	SourceVariables *js.SourceVariables
	TraceRule       func(rule string, summary string)
}

func NewRuleAnalyzer(content any) *RuleAnalyzer {
	a := &RuleAnalyzer{
		Variables:   make(map[string]string),
		SourceInfo:  make(map[string]string),
		BookInfo:    make(map[string]string),
		ChapterInfo: make(map[string]string),
	}
	a.SetContent(content)
	return a
}

func (a *RuleAnalyzer) SetContent(content any) {
	a.content = content
	_, a.isJSON = content.(map[string]any)
	if a.isJSON {
		return
	}
	if s, ok := content.(string); ok {
		t := strings.TrimSpace(s)
		a.isJSON = strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")
	}
}

func (a *RuleAnalyzer) GetContent() any { return a.content }

func (a *RuleAnalyzer) SetRedirectURL(raw string) {
	if raw == "" || strings.HasPrefix(raw, "data:") {
		return
	}
	a.RedirectURL = raw
}

// GetRuleVariable / PutRuleVariable implement source-scoped java.put/get.
// gInt and index are local counters and never enter the source variable table.
func (a *RuleAnalyzer) GetRuleVariable(key string) string {
	if key == "bookName" && a.BookName != "" {
		return a.BookName
	}
	if key == "title" && a.ChapterTitle != "" {
		return a.ChapterTitle
	}
	if a.SourceVariables != nil && a.SourceKey != "" {
		if local := a.Variables[key]; local != "" {
			return local
		}
		return a.SourceVariables.Get(a.SourceKey, key)
	}
	return a.Variables[key]
}

func (a *RuleAnalyzer) PutRuleVariable(key, value string) {
	if a.SourceVariables != nil && a.SourceKey != "" {
		if key == "gInt" || key == "index" {
			a.Variables[key] = value
			return
		}
		a.SourceVariables.Put(a.SourceKey, key, value)
		return
	}
	a.Variables[key] = value
}

func (a *RuleAnalyzer) VisibleVariables() map[string]string {
	if a.SourceVariables != nil && a.SourceKey != "" {
		out := a.SourceVariables.Snapshot(a.SourceKey)
		for k, v := range a.Variables {
			out[k] = v
		}
		return out
	}
	out := make(map[string]string, len(a.Variables))
	for k, v := range a.Variables {
		out[k] = v
	}
	return out
}

func (a *RuleAnalyzer) jsContext(result any) js.Context {
	return js.Context{
		Callbacks:       a,
		Result:          result,
		BaseURL:         a.BaseURL,
		BookName:        a.BookName,
		ChapterTitle:    a.ChapterTitle,
		Key:             a.Key,
		SourceKey:       a.SourceKey,
		Page:            a.Page,
		Variables:       a.VisibleVariables(),
		SourceInfo:      a.SourceInfo,
		BookInfo:        a.BookInfo,
		ChapterInfo:     a.ChapterInfo,
		SourceVariables: a.SourceVariables,
	}
}

func (a *RuleAnalyzer) EvalJS(snippet string, result any) (any, error) {
	if a.JSRunner == nil {
		return nil, nil
	}
	return a.JSRunner.Run(snippet, a.jsContext(result))
}

func (a *RuleAnalyzer) EvalRule(rule string, result any) (any, error) {
	content := a.content
	if content == nil {
		return nil, nil
	}
	if rule == "" {
		return nil, nil
	}
	if strings.HasPrefix(rule, "@.") {
		rule = "$" + rule[1:]
	}
	if strings.HasPrefix(rule, "$.") || strings.HasPrefix(rule, "$[") || a.isJSON {
		vals := JSONPathQuery(content, rule)
		if len(vals) == 0 {
			return nil, nil
		}
		return vals[0], nil
	}
	root, err := parseHTML(content)
	if err != nil {
		return nil, err
	}
	nodes := CSSSelect(root, rule)
	if len(nodes) == 0 {
		return nil, nil
	}
	return NodeText(nodes[0]), nil
}

func (a *RuleAnalyzer) trace(rule string, result any) {
	if a.TraceRule == nil || rule == "" {
		return
	}
	a.TraceRule(rule, ValueToString(result))
}

// SplitSourceRule splits @js: / <js> / @webjs: segments into SourceRules.
func (a *RuleAnalyzer) SplitSourceRule(ruleStr string, allInOne bool) []*SourceRule {
	if ruleStr == "" {
		return nil
	}
	mode := ModeDefault
	start := 0
	if allInOne && strings.HasPrefix(ruleStr, ":") {
		mode = ModeRegex
		start = 1
	}
	var result []*SourceRule
	for _, loc := range jsPattern.FindAllStringSubmatchIndex(ruleStr, -1) {
		if loc[0] > start {
			if text := strings.TrimSpace(ruleStr[start:loc[0]]); text != "" {
				result = append(result, NewSourceRule(text, mode, a.isJSON))
			}
		}
		var script string
		if loc[4] >= 0 {
			script = ruleStr[loc[4]:loc[5]]
		} else if loc[2] >= 0 {
			script = ruleStr[loc[2]:loc[3]]
		}
		result = append(result, NewSourceRule(script, ModeJS, false))
		start = loc[1]
	}
	for _, loc := range webJSPattern.FindAllStringSubmatchIndex(ruleStr, -1) {
		if loc[0] > start {
			if text := strings.TrimSpace(ruleStr[start:loc[0]]); text != "" {
				result = append(result, NewSourceRule(text, mode, a.isJSON))
			}
		}
		result = append(result, NewSourceRule(ruleStr[loc[2]:loc[3]], ModeWebJS, false))
		start = loc[1]
	}
	if start < len(ruleStr) {
		if text := strings.TrimSpace(ruleStr[start:]); text != "" {
			result = append(result, NewSourceRule(text, mode, a.isJSON))
		}
	}
	return result
}

// GetString extracts one joined string from a rule chain.
func (a *RuleAnalyzer) GetString(ruleStr string, content any, isURL, unescape bool) (string, error) {
	if ruleStr == "" {
		return "", nil
	}
	rules := a.SplitSourceRule(ruleStr, false)
	result := content
	if result == nil {
		result = a.content
	}
	for _, sr := range rules {
		for k, v := range sr.PutMap {
			val, err := a.GetString(v, nil, false, true)
			if err != nil {
				return "", err
			}
			a.PutRuleVariable(k, val)
		}
		if err := sr.MakeUpRule(a, result); err != nil {
			return "", err
		}
		if result == nil {
			continue
		}
		if m, ok := result.(map[string]any); ok && sr.Mode == ModeDefault {
			result = m[sr.Rule]
		} else if sr.Rule != "" || sr.ReplaceRegex == "" {
			var err error
			result, err = a.applyModeToString(sr, result, isURL)
			if err != nil {
				return "", err
			}
		}
		if result != nil && sr.ReplaceRegex != "" {
			result = sr.ApplyRegex(ValueToString(result))
		}
	}
	a.trace(ruleStr, result)
	text := ValueToString(result)
	if unescape && strings.Contains(text, "&") {
		text = HTMLUnescape(text)
	}
	if !isURL {
		return text, nil
	}
	if strings.TrimSpace(text) == "" {
		return a.BaseURL, nil
	}
	return AbsoluteURL(a.RedirectURL, a.BaseURL, text), nil
}

func (a *RuleAnalyzer) applyModeToString(sr *SourceRule, result any, isURL bool) (any, error) {
	switch sr.Mode {
	case ModeJS:
		return a.EvalJS(sr.Rule, result)
	case ModeJSON:
		return JSONPathString(result, sr.Rule), nil
	case ModeXPath:
		vals := XPathQuery(queryRoot(result), sr.Rule)
		var parts []string
		for _, v := range vals {
			if n, ok := v.(*htmlNode); ok {
				if t := NodeText(n); t != "" {
					parts = append(parts, t)
				}
			} else if s := JSONStringify(v); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n"), nil
	case ModeDefault:
		root, err := parseHTML(result)
		if err != nil {
			return nil, err
		}
		if isURL {
			return JsoupString0(root, sr.Rule), nil
		}
		return JsoupString(root, sr.Rule), nil
	default:
		return sr.Rule, nil
	}
}

// GetStringList extracts a list of strings from a rule chain.
func (a *RuleAnalyzer) GetStringList(ruleStr string, content any, isURL bool) ([]string, error) {
	if ruleStr == "" {
		return nil, nil
	}
	rules := a.SplitSourceRule(ruleStr, false)
	result := content
	if result == nil {
		result = a.content
	}
	for _, sr := range rules {
		for k, v := range sr.PutMap {
			val, err := a.GetString(v, nil, false, true)
			if err != nil {
				return nil, err
			}
			a.PutRuleVariable(k, val)
		}
		if err := sr.MakeUpRule(a, result); err != nil {
			return nil, err
		}
		if result == nil {
			continue
		}
		if m, ok := result.(map[string]any); ok && sr.Mode == ModeDefault {
			result = m[sr.Rule]
		} else if sr.Rule != "" {
			var err error
			result, err = a.applyModeToList(sr, result)
			if err != nil {
				return nil, err
			}
		}
		if result != nil && sr.ReplaceRegex != "" {
			if list, ok := result.([]any); ok {
				out := make([]any, 0, len(list))
				for _, item := range list {
					out = append(out, sr.ApplyRegex(ValueToString(item)))
				}
				result = out
			} else {
				result = sr.ApplyRegex(ValueToString(result))
			}
		}
	}
	if result == nil {
		return nil, nil
	}
	a.trace(ruleStr, result)
	var list []string
	switch x := result.(type) {
	case []string:
		list = x
	case []any:
		for _, item := range x {
			list = append(list, ValueToString(item))
		}
	default:
		list = strings.Split(ValueToString(result), "\n")
	}
	if !isURL {
		return list, nil
	}
	var urls []string
	for _, u := range list {
		abs := AbsoluteURL(a.RedirectURL, a.BaseURL, u)
		if abs != "" && !containsString(urls, abs) {
			urls = append(urls, abs)
		}
	}
	return urls, nil
}

func (a *RuleAnalyzer) applyModeToList(sr *SourceRule, result any) (any, error) {
	switch sr.Mode {
	case ModeJS:
		return a.EvalJS(sr.Rule, result)
	case ModeJSON:
		return JSONPathStringList(result, sr.Rule), nil
	case ModeXPath:
		var out []string
		for _, v := range XPathQuery(queryRoot(result), sr.Rule) {
			if n, ok := v.(*htmlNode); ok {
				if t := NodeText(n); t != "" {
					out = append(out, t)
				}
			} else if s := JSONStringify(v); s != "" {
				out = append(out, s)
			}
		}
		return out, nil
	case ModeDefault:
		root, err := parseHTML(result)
		if err != nil {
			return nil, err
		}
		return JsoupStringList(root, sr.Rule), nil
	default:
		return sr.Rule, nil
	}
}

// GetElements extracts element objects (book list / chapter list).
func (a *RuleAnalyzer) GetElements(ruleStr string, content any) ([]any, error) {
	if ruleStr == "" {
		return nil, nil
	}
	rules := a.SplitSourceRule(ruleStr, true)
	result := content
	if result == nil {
		result = a.content
	}
	for _, sr := range rules {
		for k, v := range sr.PutMap {
			val, err := a.GetString(v, nil, false, true)
			if err != nil {
				return nil, err
			}
			a.PutRuleVariable(k, val)
		}
		if err := sr.MakeUpRule(a, result); err != nil {
			return nil, err
		}
		if result == nil {
			continue
		}
		switch sr.Mode {
		case ModeJS:
			var err error
			result, err = a.EvalJS(sr.Rule, result)
			if err != nil {
				return nil, err
			}
		case ModeJSON:
			result = JSONPathList(result, sr.Rule)
		case ModeXPath:
			result = XPathQuery(queryRoot(result), sr.Rule)
		case ModeRegex:
			result = regexElements(ValueToString(result), strings.Split(sr.Rule, "&&"))
		case ModeDefault:
			root, err := parseHTML(result)
			if err != nil {
				return nil, err
			}
			nodes := JsoupElements(root, sr.Rule)
			items := make([]any, 0, len(nodes))
			for _, n := range nodes {
				items = append(items, n)
			}
			result = items
		case ModeWebJS:
			result = []any{}
		}
	}
	a.trace(ruleStr, result)
	if list, ok := result.([]any); ok {
		return list, nil
	}
	if list, ok := result.([]string); ok {
		out := make([]any, 0, len(list))
		for _, s := range list {
			out = append(out, s)
		}
		return out, nil
	}
	return nil, nil
}

// GetElement extracts a single element (ruleBookInfo.init).
func (a *RuleAnalyzer) GetElement(ruleStr string, content any) (any, error) {
	if ruleStr == "" {
		return nil, nil
	}
	list, err := a.GetElements(ruleStr, content)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// Synchronous callbacks for java.getString / java.getStringList etc.
func (a *RuleAnalyzer) GetStringSync(rule string) string {
	defer func() { _ = recover() }()
	rules := a.SplitSourceRule(rule, false)
	result := a.content
	for _, sr := range rules {
		if sr.Mode == ModeJS {
			return ""
		}
		for k, v := range sr.PutMap {
			a.PutRuleVariable(k, a.GetStringSync(v))
		}
		sr.MakeUpRuleSync(a, result)
		if result == nil {
			continue
		}
		switch sr.Mode {
		case ModeJSON:
			result = JSONPathString(result, sr.Rule)
		case ModeXPath:
			var parts []string
			for _, v := range XPathQuery(queryRoot(result), sr.Rule) {
				if n, ok := v.(*htmlNode); ok {
					parts = append(parts, NodeText(n))
				} else {
					parts = append(parts, JSONStringify(v))
				}
			}
			result = strings.Join(parts, "\n")
		case ModeDefault:
			root, err := parseHTML(result)
			if err != nil {
				return ""
			}
			result = JsoupString(root, sr.Rule)
		default:
			result = sr.Rule
		}
		if sr.ReplaceRegex != "" {
			result = sr.ApplyRegex(ValueToString(result))
		}
	}
	text := ValueToString(result)
	if strings.Contains(text, "&") {
		text = HTMLUnescape(text)
	}
	return text
}

func (a *RuleAnalyzer) GetStringListSync(rule string) []string {
	text := a.GetStringSync(rule)
	if text == "" {
		return []string{}
	}
	return strings.Split(text, "\n")
}

func (a *RuleAnalyzer) GetElementsSync(rule string) []any {
	defer func() { _ = recover() }()
	rules := a.SplitSourceRule(rule, true)
	result := a.content
	for _, sr := range rules {
		if sr.Mode == ModeJS {
			return nil
		}
		sr.MakeUpRuleSync(a, result)
		if result == nil {
			continue
		}
		switch sr.Mode {
		case ModeJSON:
			result = JSONPathList(result, sr.Rule)
		case ModeXPath:
			result = XPathQuery(queryRoot(result), sr.Rule)
		case ModeDefault:
			root, err := parseHTML(result)
			if err != nil {
				return nil
			}
			nodes := JsoupElements(root, sr.Rule)
			items := make([]any, 0, len(nodes))
			for _, n := range nodes {
				items = append(items, n)
			}
			result = items
		default:
			result = []any{}
		}
	}
	if list, ok := result.([]any); ok {
		return list
	}
	return nil
}

func (a *RuleAnalyzer) GetElementSync(rule string) any {
	list := a.GetElementsSync(rule)
	if len(list) == 0 {
		return nil
	}
	return list[0]
}

func regexElements(content string, patterns []string) [][]string {
	if len(patterns) == 0 {
		return nil
	}
	re, err := regexp.Compile("(?m)" + patterns[0])
	if err != nil {
		return nil
	}
	matches := re.FindAllStringSubmatch(content, -1)
	if len(patterns) == 1 {
		return matches
	}
	var joined strings.Builder
	for _, m := range matches {
		if len(m) > 0 {
			joined.WriteString(m[0])
		}
	}
	return regexElements(joined.String(), patterns[1:])
}

// AbsoluteURL resolves a relative URL against redirect or base.
func AbsoluteURL(redirect, base, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if u, err := url.Parse(trimmed); err == nil && u.IsAbs() {
		return trimmed
	}
	for _, candidate := range []string{redirect, base} {
		if candidate == "" {
			continue
		}
		b, err := url.Parse(candidate)
		if err != nil {
			continue
		}
		if ref, err := url.Parse(trimmed); err == nil {
			return b.ResolveReference(ref).String()
		}
	}
	return trimmed
}

// ParseDocument parses HTML bytes/text into a root *html.Node.
func ParseDocument(s string) (*htmlNode, error) {
	return html.Parse(strings.NewReader(s))
}

func parseHTML(content any) (*htmlNode, error) {
	if content == nil {
		return ParseDocument("")
	}
	switch x := content.(type) {
	case *htmlNode:
		return x, nil
	case string:
		return ParseDocument(x)
	case []byte:
		return ParseDocument(string(x))
	case map[string]any, []any:
		b, err := json.Marshal(x)
		if err != nil {
			return ParseDocument("")
		}
		return ParseDocument(string(b))
	default:
		return ParseDocument(ValueToString(x))
	}
}

// queryRoot normalizes content for XPath evaluation.
func queryRoot(content any) *htmlNode {
	root, err := parseHTML(content)
	if err != nil {
		return nil
	}
	return root
}

// LenientJSONMap parses a JSON object or lenient single-quoted / unquoted-key map.
func LenientJSONMap(s string) map[string]any {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(s), &out); err == nil {
		return out
	}
	normalized := strings.ReplaceAll(s, "'", `"`)
	normalized = regexp.MustCompile(`,\s*}`).ReplaceAllString(normalized, "}")
	if err := json.Unmarshal([]byte(normalized), &out); err == nil {
		return out
	}
	return nil
}

var _ js.Callbacks = (*RuleAnalyzer)(nil)
var _ js.VariableView = (*RuleAnalyzer)(nil)
var _ SourceRuleHost = (*RuleAnalyzer)(nil)
