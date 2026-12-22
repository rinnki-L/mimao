// Package engine implements the four-step Legado pipeline (search / detail /
// toc / content) and the local-file engine behind the same interface.
package engine

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rinnki-L/mimao/internal/novel/js"
	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

// NovelOnlineEngine is the shared contract of the online and local engines.
type NovelOnlineEngine interface {
	SearchSource(ctx context.Context, src source.BookSource, keyword string, page int) ([]models.Summary, error)
	ExploreKinds(ctx context.Context, src source.BookSource) ([]ExploreKind, error)
	ExploreSource(ctx context.Context, src source.BookSource, kind ExploreKind, page int) ([]models.Summary, error)
	BookDetail(ctx context.Context, src source.BookSource, ref models.Ref, titleHint, authorHint string) (models.Detail, error)
	ContentFor(ctx context.Context, src source.BookSource, ref models.Ref, chapter models.Chapter) (models.Content, error)
	Close()
}

// ExploreKind is a discover category (`分类名::地址`).
type ExploreKind struct {
	Name string
	URL  string
}

// EngineError carries the source name for readable UI errors.
type EngineError struct {
	SourceName string
	Message    string
}

func (e *EngineError) Error() string {
	if e.SourceName == "" {
		return e.Message
	}
	return e.SourceName + "：" + e.Message
}

// Request / Response are the transport-agnostic HTTP shapes used by AnalyzeURL.
type Request struct {
	URL       string
	Method    string
	Headers   map[string]string
	Body      string
	Charset   string
	Retry     int
	SourceKey string
	UseCookie bool
	Timeout   time.Duration
	Context   context.Context
}

type Response struct {
	URL        string
	StatusCode int
	Body       string
	Headers    map[string]string
	Charset    string
}

// Transport is injected so tests can use a fake HTTP implementation.
type Transport interface {
	Send(req Request) (Response, error)
}

// ---------------------------------------------------------------------------
// AnalyzeURL: Legado URL rule expansion

var (
	urlJSPattern  = regexp.MustCompile(`(?i)<js>([\s\S]*?)</js>|@js:([\s\S]*)`)
	optionPattern = regexp.MustCompile(`\s*,\s*(\{)`)
	pagePattern   = regexp.MustCompile(`<(.*?)>`)
	escapedQuery  = regexp.MustCompile(`^[A-Za-z0-9_\-.~!$&()*+,/:;=?@\[\]^` + "`" + `{|}\\%]+$`)
)

// AnalyzeURL is the expanded request description of one URL rule.
type AnalyzeURL struct {
	RuleURL     string
	URL         string
	Method      string
	Headers     map[string]string
	Charset     string
	Body        string
	Retry       int
	BodyJS      string
	jsOption    string
	UseWebView  bool
	DataType    string
	DataContent string
	Transport   Transport
	Source      *source.BookSource
	Runner      jsRunner
	SourceInfo  map[string]string
	Variables   map[string]string
	SourceKey   string
	Key         string
	Page        int
	BaseURL     string
	Timeout     time.Duration
}

type jsRunner interface {
	Run(code string, ctx js.Context) (any, error)
}

// ResolveURL expands @js / <js> / {{expr}} / <1,2,3> / ,{options}.
func ResolveURL(ruleURL, baseURL string, opts URLOptions) (*AnalyzeURL, error) {
	a := &AnalyzeURL{
		RuleURL: ruleURL, URL: "", Method: "GET",
		Headers: make(map[string]string), Transport: opts.Transport,
		Source: opts.Source, Runner: opts.Runner, SourceInfo: opts.SourceInfo,
		Variables: opts.Variables, SourceKey: opts.SourceKey, Key: opts.Key,
		Page: opts.Page, BaseURL: baseURL, Timeout: opts.Timeout,
	}
	if opts.Timeout == 0 {
		a.Timeout = 30 * time.Second
	}
	if opts.Source != nil {
		for k, v := range analyzerLenientMap(opts.Source.HeaderRaw()) {
			a.Headers[k] = optionString(v)
		}
	}
	for k, v := range opts.Headers {
		a.Headers[k] = v
	}
	text, err := a.analyzeJS(ruleURL)
	if err != nil {
		return nil, err
	}
	text, err = a.replaceKeyPageJS(text)
	if err != nil {
		return nil, err
	}
	raw := text
	optionText := ""
	if loc := optionPattern.FindStringSubmatchIndex(text); loc != nil {
		raw = text[:loc[0]]
		optionText = text[loc[2]:]
	}
	resolved := absoluteURL(baseURL, strings.TrimSpace(raw))
	if optionText != "" {
		if option := analyzerLenientMap(optionText); option != nil {
			a.applyOptions(option)
		}
	}
	if strings.HasPrefix(resolved, "data:") {
		a.DataContent = decodeDataURI(resolved)
	}
	if a.jsOption != "" {
		v, err := a.evalURLJS(a.jsOption, resolved)
		if err == nil && strings.TrimSpace(v) != "" {
			resolved = strings.TrimSpace(v)
		}
	}
	resolved = normalizeURL(resolved)
	if a.Method == "GET" && a.Charset != "escape" {
		resolved = encodeQuery(resolved, a.Charset)
	}
	a.URL = resolved
	if a.Method == "POST" {
		ct := headerValue(a.Headers, "content-type")
		if a.Body != "" && !looksStructured(a.Body) && ct == "" {
			a.Body = encodeForm(a.Body, a.Charset)
		}
	}
	return a, nil
}

// URLOptions holds expansions for ResolveURL.
type URLOptions struct {
	Transport  Transport
	Source     *source.BookSource
	Runner     jsRunner
	Headers    map[string]string
	SourceInfo map[string]string
	Variables  map[string]string
	SourceKey  string
	Key        string
	Page       int
	Timeout    time.Duration
}

func (a *AnalyzeURL) applyOptions(option map[string]any) {
	if m := strings.ToUpper(optionString(option["method"])); m != "" {
		if m == "POST" || m == "HEAD" {
			a.Method = m
		} else {
			a.Method = "GET"
		}
	}
	if c := strings.ToLower(optionString(option["charset"])); c != "" {
		a.Charset = c
	}
	switch h := option["headers"].(type) {
	case map[string]any:
		for k, v := range h {
			a.Headers[k] = optionString(v)
		}
	case string:
		for k, v := range analyzerLenientMap(h) {
			a.Headers[k] = optionString(v)
		}
	}
	if body, ok := option["body"]; ok {
		if s, ok := body.(string); ok {
			a.Body = s
		} else if b, err := jsonMarshal(body); err == nil {
			a.Body = b
		}
	}
	if r := optionString(option["retry"]); r != "" {
		a.Retry, _ = strconv.Atoi(r)
	}
	if v := optionString(option["webView"]); strings.EqualFold(v, "true") || option["webView"] == true {
		a.UseWebView = true
	}
	if s := strings.TrimSpace(optionString(option["bodyJs"])); s != "" {
		a.BodyJS = s
	}
	if s := strings.TrimSpace(optionString(option["js"])); s != "" {
		a.jsOption = s
	}
	if s := strings.TrimSpace(optionString(option["type"])); s != "" {
		a.DataType = s
	}
}

func (a *AnalyzeURL) analyzeJS(rule string) (string, error) {
	var b strings.Builder
	start := 0
	for _, loc := range urlJSPattern.FindAllStringSubmatchIndex(rule, -1) {
		if loc[0] > start {
			b.WriteString(strings.ReplaceAll(strings.TrimSpace(rule[start:loc[0]]), "@result", rule))
		}
		var script string
		if loc[4] >= 0 {
			script = rule[loc[4]:loc[5]]
		} else if loc[2] >= 0 {
			script = rule[loc[2]:loc[3]]
		}
		// Strip ## notes before eval (LESSON §八).
		script = strings.TrimSpace(strings.Split(script, "##")[0])
		val, err := a.evalURLJS(script, rule)
		if err != nil {
			return "", err
		}
		rule = val
		b.WriteString(val)
		start = loc[1]
	}
	if start < len(rule) {
		b.WriteString(strings.ReplaceAll(strings.TrimSpace(rule[start:]), "@result", rule))
	}
	return b.String(), nil
}

func (a *AnalyzeURL) replaceKeyPageJS(rule string) (string, error) {
	if strings.Contains(rule, "{{") && strings.Contains(rule, "}}") {
		var b strings.Builder
		for i := 0; i < len(rule); {
			start := strings.Index(rule[i:], "{{")
			if start < 0 {
				b.WriteString(rule[i:])
				break
			}
			start += i
			b.WriteString(rule[i:start])
			end, ok := findDoubleBraceEnd(rule, start+2)
			if !ok {
				b.WriteString(rule[start:])
				break
			}
			expr := strings.TrimSpace(rule[start+2 : end])
			val, err := a.evalURLJS(expr, "")
			if err != nil {
				return "", err
			}
			b.WriteString(val)
			i = end + 2
		}
		rule = b.String()
	}
	if a.Page > 0 {
		rule = pagePattern.ReplaceAllStringFunc(rule, func(token string) string {
			pages := strings.Split(token[1:len(token)-1], ",")
			idx := a.Page - 1
			if idx < 0 {
				idx = 0
			}
			if idx >= len(pages) {
				idx = len(pages) - 1
			}
			return strings.TrimSpace(pages[idx])
		})
	}
	return rule, nil
}

func findDoubleBraceEnd(s string, start int) (int, bool) {
	depth := 1
	var quote byte
	for i := start; i < len(s); {
		if quote != 0 {
			if s[i] == '\\' {
				i += 2
				continue
			}
			if s[i] == quote {
				quote = 0
			}
			i++
			continue
		}
		if s[i] == '\'' || s[i] == '"' {
			quote = s[i]
			i++
			continue
		}
		if strings.HasPrefix(s[i:], "{{") {
			depth++
			i += 2
			continue
		}
		if strings.HasPrefix(s[i:], "}}") {
			depth--
			if depth == 0 {
				return i, true
			}
			i += 2
			continue
		}
		i++
	}
	return 0, false
}

func (a *AnalyzeURL) evalURLJS(script string, result any) (string, error) {
	if a.Runner == nil {
		return "", nil
	}
	ctx := js.Context{
		Callbacks: nil, Result: result, BaseURL: a.BaseURL, Key: a.Key,
		Page: a.Page, SourceKey: a.SourceKey, Variables: a.Variables,
		SourceInfo: a.SourceInfo,
	}
	val, err := a.Runner.Run(script, ctx)
	if err != nil {
		return "", err
	}
	return analyzerValueToString(val), nil
}

// Fetch sends the request through Transport and applies bodyJs.
func (a *AnalyzeURL) Fetch(ctx context.Context) (Response, error) {
	if a.DataContent != "" || strings.HasPrefix(a.RuleURL, "data:") {
		return Response{URL: a.RuleURL, StatusCode: 200, Body: a.DataContent}, nil
	}
	if a.Transport == nil {
		return Response{}, fmt.Errorf("novel/engine: HTTP transport not configured")
	}
	reqURL := a.URL
	if a.Method == "POST" {
		if idx := strings.IndexByte(reqURL, '?'); idx >= 0 {
			reqURL = reqURL[:idx]
		}
	}
	resp, err := a.Transport.Send(Request{
		URL: reqURL, Method: a.Method, Headers: a.Headers, Body: a.Body,
		Charset: a.Charset, Retry: a.Retry, SourceKey: a.SourceKey,
		UseCookie: a.Source == nil || a.Source.EnabledCookieJar(),
		Timeout:   a.Timeout, Context: ctx,
	})
	if err != nil {
		return Response{}, err
	}
	if a.BodyJS != "" && a.Runner != nil {
		val, err := a.evalURLJS(a.BodyJS, resp.Body)
		if err == nil && val != "" {
			resp.Body = val
		}
	}
	return resp, nil
}

func absoluteURL(base, raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return ""
	}
	if u, err := url.Parse(t); err == nil && u.IsAbs() {
		return t
	}
	b, err := url.Parse(base)
	if err != nil {
		return t
	}
	ref, err := url.Parse(t)
	if err != nil {
		return t
	}
	return b.ResolveReference(ref).String()
}

func normalizeURL(u string) string {
	if idx := strings.IndexByte(u, '#'); idx > 0 && strings.HasPrefix(u, "http") {
		return u[:idx]
	}
	return u
}

func encodeQuery(u, charset string) string {
	idx := strings.IndexByte(u, '?')
	if idx < 0 || idx == len(u)-1 {
		return u
	}
	query := u[idx+1:]
	if charset != "escape" && escapedQuery.MatchString(query) {
		return u
	}
	if charset == "escape" {
		var b strings.Builder
		for i, pair := range strings.Split(query, "&") {
			if i > 0 {
				b.WriteByte('&')
			}
			if eq := strings.IndexByte(pair, '='); eq >= 0 {
				b.WriteString(jsEscape(pair[:eq]))
				b.WriteByte('=')
				b.WriteString(jsEscape(pair[eq+1:]))
			} else {
				b.WriteString(jsEscape(pair))
			}
		}
		return u[:idx+1] + b.String()
	}
	var b strings.Builder
	for _, r := range query {
		if r < 0x80 && ((r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') ||
			(r >= '0' && r <= '9') || strings.ContainsRune("_.-~!$&()*+,/:;=?@[]^`{|}\\%", r)) {
			b.WriteRune(r)
			continue
		}
		var buf [utf8.UTFMax]byte
		n := utf8.EncodeRune(buf[:], r)
		for _, x := range buf[:n] {
			fmt.Fprintf(&b, "%%%02X", x)
		}
	}
	return u[:idx+1] + b.String()
}

func encodeForm(body, charset string) string {
	var b strings.Builder
	checkEncoded := strings.TrimSpace(charset) == ""
	for i, pair := range strings.Split(body, "&") {
		if i > 0 {
			b.WriteByte('&')
		}
		if eq := strings.IndexByte(pair, '='); eq >= 0 {
			b.WriteString(encodeFormValue(pair[:eq], charset, checkEncoded))
			b.WriteByte('=')
			b.WriteString(encodeFormValue(pair[eq+1:], charset, checkEncoded))
		} else {
			b.WriteString(encodeFormValue(pair, charset, checkEncoded))
		}
	}
	return b.String()
}

func encodeFormValue(v, charset string, checkEncoded bool) string {
	if checkEncoded && escapedQuery.MatchString(v) {
		return v
	}
	if charset == "escape" {
		return jsEscape(v)
	}
	var b strings.Builder
	for _, r := range v {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') ||
			strings.ContainsRune("*-._", r) {
			b.WriteRune(r)
		} else if r == ' ' {
			b.WriteByte('+')
		} else {
			var buf [4]byte
			n := utf8.EncodeRune(buf[:], r)
			for _, x := range buf[:n] {
				fmt.Fprintf(&b, "%%%02X", x)
			}
		}
	}
	return b.String()
}

func decodeDataURI(uri string) string {
	idx := strings.IndexByte(uri, ',')
	if idx < 0 {
		return ""
	}
	header, body := uri[:idx], uri[idx+1:]
	if strings.Contains(strings.ToLower(header), "base64") {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(body))
		if err != nil {
			return ""
		}
		return string(decoded)
	}
	if unescaped, err := url.PathUnescape(body); err == nil {
		return unescaped
	}
	return body
}

func headerValue(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

func looksStructured(s string) bool {
	t := strings.TrimLeft(s, " \t\r\n")
	return strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") || strings.HasPrefix(t, "<")
}

// SupportsPageSelection conservatively detects whether a URL rule supports page selection.
func SupportsPageSelection(rule string) bool {
	if strings.TrimSpace(rule) == "" {
		return false
	}
	if regexp.MustCompile(`<[^<>]*,\s*[^<>]*>`).MatchString(rule) {
		return true
	}
	hasBarePage := false
	_ = regexp.MustCompile(`\{\{[\s\S]*?\}\}`).ReplaceAllStringFunc(rule, func(m string) string {
		if regexp.MustCompile(`(?m)(^|[^A-Za-z0-9_$])page([^A-Za-z0-9_$]|$)`).MatchString(m) {
			hasBarePage = true
		}
		return ""
	})
	if hasBarePage {
		return true
	}
	for _, loc := range urlJSPattern.FindAllStringSubmatchIndex(rule, -1) {
		script := ""
		if loc[4] >= 0 {
			script = rule[loc[4]:loc[5]]
		} else if loc[2] >= 0 {
			script = rule[loc[2]:loc[3]]
		}
		if jsReferencesPage(script) {
			return true
		}
	}
	return false
}

func jsReferencesPage(script string) bool {
	s := regexp.MustCompile(`'(?:\\.|[^'\\])*'`).ReplaceAllString(script, "''")
	s = regexp.MustCompile(`"(?:\\.|[^"\\])*"`).ReplaceAllString(s, `""`)
	s = regexp.MustCompile("`(?:\\\\.|[^`\\\\])*`").ReplaceAllString(s, "``")
	s = regexp.MustCompile(`/\*[\s\S]*?\*/`).ReplaceAllString(s, " ")
	s = regexp.MustCompile(`//[^\n]*`).ReplaceAllString(s, " ")
	for _, loc := range regexp.MustCompile(`(^|[^A-Za-z0-9_$.])page([^A-Za-z0-9_$]|$)`).FindAllStringIndex(s, -1) {
		start := loc[0]
		if start < len(s) && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n') {
			start++
		}
		after := s[loc[1]:]
		if strings.HasPrefix(strings.TrimLeft(after, " \t"), ":") {
			continue
		}
		before := strings.TrimRight(s[:start], " \t")
		if regexp.MustCompile(`\b(var|let|const)$`).MatchString(before) {
			continue
		}
		return true
	}
	return false
}

// ApplyExplorePageParam appends ?<pageParam>=N when the URL has no page placeholder.
func ApplyExplorePageParam(rawURL, pageParam string, page int) string {
	if page <= 0 {
		page = 1
	}
	if strings.Contains(rawURL, "{{page}}") || strings.Contains(rawURL, "<") ||
		strings.Contains(rawURL, "@js:") || strings.Contains(rawURL, "<js>") {
		return rawURL
	}
	key := strings.TrimSpace(pageParam)
	if key == "" {
		key = "page"
	}
	sep := "?"
	if strings.Contains(rawURL, "?") {
		sep = "&"
	}
	return rawURL + sep + key + "=" + strconv.Itoa(page)
}
