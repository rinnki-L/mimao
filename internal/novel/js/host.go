package js

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/dop251/goja"
	"golang.org/x/net/html"
)

// FetchSpec describes one synchronous network call requested by java.ajax/connect.
type FetchSpec struct {
	Kind    string            `json:"kind"` // "body" or "response"
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

// FetchResult is the prefetched response handed back on replay.
type FetchResult struct {
	Body       string
	URL        string
	StatusCode int
}

// FetchFunc performs one prefetch. It must be set for java.ajax to work.
type FetchFunc func(spec FetchSpec) (FetchResult, error)

// Host is a single goja runtime, reused across rules of one book source.
type Host struct {
	mu sync.Mutex
	vm *goja.Runtime

	fetch           FetchFunc
	sourceVariables *SourceVariables
	sourceKey       string
	userAgent       string

	bodyCache     map[string]string
	responseCache map[string]map[string]any
	cookies       map[string]map[string]string
	memory        map[string]any
	logs          []string

	current              *Context
	replayVariables      map[string]string
	committedSideEffects int
	sideEffectCursor     int
	sourceVariable       string
	bookVariables        map[string]string
	closed               bool
}

func NewHost(fetch FetchFunc, vars *SourceVariables, sourceKey, userAgent string) *Host {
	return &Host{
		fetch:           fetch,
		sourceVariables: vars,
		sourceKey:       sourceKey,
		userAgent:       userAgent,
		bodyCache:       make(map[string]string),
		responseCache:   make(map[string]map[string]any),
		cookies:         make(map[string]map[string]string),
		memory:          make(map[string]any),
		bookVariables:   make(map[string]string),
	}
}

// Logs returns a copy of the host's java.log buffer.
func (h *Host) Logs() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.logs...)
}

// Close releases the goja runtime.
func (h *Host) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	h.vm = nil
}

type fetchSignal struct{ specs []FetchSpec }

func (f fetchSignal) Error() string { return "__MIMAO_FETCH__" }

// Run evaluates a JS rule snippet, replaying the whole script for synchronous
// network calls (Rhino semantics). The returned value is plain Go data.
func (h *Host) Run(code string, ctx Context) (any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, errors.New("js host closed")
	}
	if h.vm == nil {
		vm := goja.New()
		if err := h.installJava(vm); err != nil {
			return nil, err
		}
		h.vm = vm
	}
	if strings.TrimSpace(code) == "" {
		return nil, nil
	}
	previous := h.current
	h.current = &ctx
	defer func() { h.current = previous }()

	baseVariables := VisibleVariables(&ctx)
	h.bookVariables = make(map[string]string, len(ctx.Variables))
	for k, v := range ctx.Variables {
		h.bookVariables[k] = v
	}
	h.committedSideEffects = 0
	wrapper := "(function(){\nvar __r = eval(" + strconv.Quote(code) + ");\n" +
		"if (__r === undefined) return null;\n" +
		"if (__r !== null && typeof __r === 'object') { try { return JSON.parse(JSON.stringify(__r)); } catch(e) { return String(__r); } }\n" +
		"return __r;\n})()"

	for attempt := 0; attempt < 30; attempt++ {
		h.sideEffectCursor = 0
		h.replayVariables = make(map[string]string, len(baseVariables))
		for k, v := range baseVariables {
			h.replayVariables[k] = v
		}
		h.bindGlobals(&ctx)
		value, err := h.runWrapper(wrapper)
		if err != nil {
			var sig fetchSignal
			if errors.As(err, &sig) && len(sig.specs) > 0 {
				if err := h.prefetch(sig.specs); err != nil {
					return nil, err
				}
				continue
			}
			return nil, err
		}
		return value, nil
	}
	return nil, errors.New("JS 网络预取次数过多")
}

func (h *Host) runWrapper(wrapper string) (val any, err error) {
	defer func() {
		if p := recover(); p != nil {
			switch v := p.(type) {
			case fetchSignal:
				err = v
			case *goja.Exception:
				err = fmt.Errorf("js: %s", v.Value().String())
			default:
				err = fmt.Errorf("js: %v", p)
			}
		}
	}()
	v, runErr := h.vm.RunString(wrapper)
	if runErr != nil {
		return nil, runErr
	}
	return v.Export(), nil
}

func (h *Host) bindGlobals(ctx *Context) {
	set := func(name string, val any) {
		_ = h.vm.Set(name, val)
	}
	set("baseUrl", ctx.BaseURL)
	set("result", toPlain(ctx.Result))
	set("title", ctx.ChapterTitle)
	set("key", ctx.Key)
	set("page", ctx.Page)
	var content any
	if ctx.Callbacks != nil {
		content = ctx.Callbacks.GetContent()
	}
	set("src", toPlain(content))
	set("chapter", map[string]any{
		"title": ctx.ChapterInfo["title"],
		"index": parseIntOrZero(ctx.ChapterInfo["index"]),
		"url":   ctx.ChapterInfo["url"],
	})
	set("__sourceInfo", toPlain(ctx.SourceInfo))
	set("__bookInfo", toPlain(ctx.BookInfo))
	set("__chapterInfo", toPlain(ctx.ChapterInfo))
	for k, v := range ctx.Variables {
		if k == "gInt" || k == "index" {
			set(k, parseIntOrZero(v))
		}
	}
}

func toPlain(v any) any {
	switch x := v.(type) {
	case nil, string, bool, int, int64, float64:
		return x
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = toPlain(val)
		}
		return out
	case map[string]string:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = val
		}
		return out
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		var out any
		if err := json.Unmarshal(b, &out); err != nil {
			return fmt.Sprint(v)
		}
		return out
	}
}

func parseIntOrZero(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func (h *Host) installJava(vm *goja.Runtime) error {
	java := vm.NewObject()
	methods := map[string]func(goja.FunctionCall) goja.Value{
		"ajax":               h.jAjax,
		"ajaxAll":            h.jAjaxAll,
		"connect":            h.jConnect,
		"post":               h.jPost,
		"head":               h.jHead,
		"webView":            h.jAjax,
		"importScript":       h.jAjax,
		"cacheFile":          h.jAjax,
		"getString":          h.jGetString,
		"getStringList":      h.jGetStringList,
		"getElements":        h.jGetElements,
		"getElement":         h.jGetElement,
		"setContent":         h.jSetContent,
		"put":                h.jPut,
		"get":                h.jGet,
		"source.getVariable": h.jSourceGetVariable,
		"source.setVariable": h.jSourceSetVariable,
		"book.getVariable":   h.jBookGetVariable,
		"book.putVariable":   h.jBookPutVariable,
		"cookie.get":         h.jCookieGet,
		"cookie.set":         h.jCookieSet,
		"cookie.remove":      h.jCookieRemove,
		"cache.get":          h.jCacheGet,
		"cache.put":          h.jCachePut,
		"cache.remove":       h.jCacheRemove,
		"md5Encode":          h.jMD5,
		"md5Encode16":        h.jMD516,
		"base64Encode":       h.jBase64Encode,
		"base64Decode":       h.jBase64Decode,
		"hexEncodeToString":  h.jHexEncode,
		"hexDecodeToString":  h.jHexDecode,
		"encodeURI":          h.jEncodeURI,
		"digestHex":          h.jDigestHex,
		"digestBase64Str":    h.jDigestBase64,
		"hmacHex":            h.jHmacHex,
		"hmacBase64":         h.jHmacBase64,
		"timeFormat":         h.jTimeFormat,
		"t2s":                h.jT2S,
		"s2t":                h.jS2T,
		"toNumChapter":       h.jToNumChapter,
		"randomUUID":         h.jRandomUUID,
		"getWebViewUA":       h.jGetWebViewUA,
		"log":                h.jLog,
		"dom.text":           h.jDomText,
		"dom.ownText":        h.jDomOwnText,
		"dom.attr":           h.jDomAttr,
	}
	for name, fn := range methods {
		if err := java.Set(name, fn); err != nil {
			return err
		}
	}
	return vm.Set("java", java)
}

func arg(c goja.FunctionCall, i int) string {
	if i >= len(c.Arguments) {
		return ""
	}
	v := c.Arguments[i].Export()
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	switch x := v.(type) {
	case int64, float64, bool:
		return fmt.Sprint(x)
	default:
		b, err := json.Marshal(v)
		if err == nil {
			return string(b)
		}
		return fmt.Sprint(v)
	}
}

func rawArg(c goja.FunctionCall, i int) any {
	if i >= len(c.Arguments) {
		return nil
	}
	return c.Arguments[i].Export()
}

func (h *Host) commitOnce() bool {
	idx := h.sideEffectCursor
	h.sideEffectCursor++
	if idx < h.committedSideEffects {
		return false
	}
	h.committedSideEffects = idx + 1
	return true
}

func (h *Host) putVariable(key, value string, commit bool) {
	if commit {
		if h.sourceVariables != nil && h.sourceKey != "" && key != "gInt" && key != "index" {
			h.sourceVariables.Put(h.sourceKey, key, value)
		}
	}
	h.replayVariables[key] = value
}

func (h *Host) getVariable(key string) string {
	ctx := h.current
	if key == "bookName" && ctx != nil && ctx.BookName != "" {
		return ctx.BookName
	}
	if key == "title" && ctx != nil && ctx.ChapterTitle != "" {
		return ctx.ChapterTitle
	}
	return h.replayVariables[key]
}

func (h *Host) cacheKey(method, url, body string) string {
	return method + "\x00" + url + "\x00" + body
}

func (h *Host) request(spec FetchSpec) FetchResult {
	if h.fetch == nil {
		return FetchResult{URL: spec.URL, StatusCode: 500, Body: "ERROR: JS 网络未配置"}
	}
	res, err := h.fetch(spec)
	if err != nil {
		return FetchResult{URL: spec.URL, StatusCode: 500, Body: "ERROR: " + err.Error()}
	}
	if res.URL == "" {
		res.URL = spec.URL
	}
	if res.StatusCode == 0 {
		res.StatusCode = 200
	}
	return res
}

func isFailed(res FetchResult) bool {
	return res.StatusCode >= 500 || strings.HasPrefix(res.Body, "ERROR:")
}

func (h *Host) prefetch(specs []FetchSpec) error {
	for _, spec := range specs {
		if spec.Method == "" {
			spec.Method = "GET"
		}
		key := h.cacheKey(spec.Method, spec.URL, spec.Body)
		if spec.Kind == "response" {
			if _, ok := h.responseCache[key]; ok {
				continue
			}
		} else if body, ok := h.bodyCache[key]; ok && body != "" {
			continue
		}
		res := h.request(spec)
		if isFailed(res) {
			h.logs = append(h.logs, "响应预取失败，不缓存："+spec.URL)
			continue
		}
		if spec.Kind == "response" {
			h.responseCache[key] = map[string]any{
				"body": res.Body, "url": res.URL, "code": res.StatusCode,
			}
		} else {
			h.bodyCache[key] = res.Body
		}
	}
	return nil
}

func (h *Host) jAjax(c goja.FunctionCall) goja.Value {
	url := arg(c, 0)
	if url == "" {
		return h.vm.ToValue("")
	}
	key := h.cacheKey("GET", url, "")
	if body, ok := h.bodyCache[key]; ok && body != "" {
		return h.vm.ToValue(body)
	}
	panic(fetchSignal{[]FetchSpec{{Kind: "body", Method: "GET", URL: url}}})
}

func (h *Host) jAjaxAll(c goja.FunctionCall) goja.Value {
	var urls []string
	if raw := rawArg(c, 0); raw != nil {
		if list, ok := raw.([]any); ok {
			for _, item := range list {
				urls = append(urls, fmt.Sprint(item))
			}
		}
	}
	var specs []FetchSpec
	var results []any
	for _, url := range urls {
		key := h.cacheKey("GET", url, "")
		if body, ok := h.bodyCache[key]; ok && body != "" {
			results = append(results, map[string]any{"body": body, "url": url, "code": 200})
		} else {
			specs = append(specs, FetchSpec{Kind: "body", Method: "GET", URL: url})
		}
	}
	if len(specs) > 0 {
		panic(fetchSignal{specs})
	}
	return h.vm.ToValue(results)
}

func (h *Host) jConnect(c goja.FunctionCall) goja.Value {
	return h.connect(arg(c, 0), arg(c, 1), arg(c, 2), "GET", "")
}

func (h *Host) jPost(c goja.FunctionCall) goja.Value {
	return h.connect(arg(c, 0), arg(c, 2), arg(c, 3), "POST", arg(c, 1))
}

func (h *Host) jHead(c goja.FunctionCall) goja.Value {
	return h.connect(arg(c, 0), arg(c, 1), arg(c, 2), "HEAD", "")
}

func (h *Host) connect(url, headers, timeout, method, body string) goja.Value {
	if url == "" {
		return h.vm.ToValue(map[string]any{"body": "", "url": url, "code": 0})
	}
	hdr := parseHeaders(headers)
	key := h.cacheKey(method, url, body)
	if cached, ok := h.responseCache[key]; ok && !strings.HasPrefix(fmt.Sprint(cached["body"]), "ERROR:") {
		return h.vm.ToValue(cached)
	}
	panic(fetchSignal{[]FetchSpec{{
		Kind: "response", Method: method, URL: url, Headers: hdr, Body: body,
	}}})
}

func parseHeaders(s string) map[string]string {
	out := make(map[string]string)
	if strings.TrimSpace(s) == "" {
		return out
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		return out
	}
	for k, v := range m {
		out[k] = fmt.Sprint(v)
	}
	return out
}

func (h *Host) withContent(content any, fn func(Callbacks) any) any {
	cb := h.current.Callbacks
	if cb == nil {
		return ""
	}
	if content == nil {
		return fn(cb)
	}
	prev := cb.GetContent()
	cb.SetContent(content)
	defer cb.SetContent(prev)
	return fn(cb)
}

func (h *Host) jGetString(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(h.withContent(rawArg(c, 1), func(cb Callbacks) any {
		return cb.GetStringSync(arg(c, 0))
	}))
}

func (h *Host) jGetStringList(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(h.withContent(rawArg(c, 1), func(cb Callbacks) any {
		return cb.GetStringListSync(arg(c, 0))
	}))
}

func (h *Host) jGetElements(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(h.withContent(rawArg(c, 1), func(cb Callbacks) any {
		out := make([]any, 0)
		for _, el := range cb.GetElementsSync(arg(c, 0)) {
			out = append(out, toPlain(el))
		}
		return out
	}))
}

func (h *Host) jGetElement(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(h.withContent(rawArg(c, 1), func(cb Callbacks) any {
		return toPlain(cb.GetElementSync(arg(c, 0)))
	}))
}

func (h *Host) jSetContent(c goja.FunctionCall) goja.Value {
	if h.current.Callbacks != nil {
		h.current.Callbacks.SetContent(rawArg(c, 0))
	}
	return goja.Undefined()
}

func (h *Host) jPut(c goja.FunctionCall) goja.Value {
	k, v := arg(c, 0), arg(c, 1)
	commit := h.commitOnce()
	h.putVariable(k, v, commit)
	if h.current.Callbacks != nil && (h.sourceVariables == nil || h.sourceKey == "") && commit {
		h.current.Callbacks.PutRuleVariable(k, v)
	}
	return c.Arguments[1]
}

func (h *Host) jGet(c goja.FunctionCall) goja.Value {
	k := arg(c, 0)
	if k == "bookName" || k == "title" {
		if h.current.Callbacks != nil {
			return h.vm.ToValue(h.current.Callbacks.GetRuleVariable(k))
		}
		return h.vm.ToValue("")
	}
	if h.sourceVariables != nil && h.sourceKey != "" {
		return h.vm.ToValue(h.getVariable(k))
	}
	if h.current.Callbacks != nil {
		return h.vm.ToValue(h.current.Callbacks.GetRuleVariable(k))
	}
	return h.vm.ToValue("")
}

func (h *Host) jSourceGetVariable(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(h.sourceVariable)
}

func (h *Host) jSourceSetVariable(c goja.FunctionCall) goja.Value {
	if h.commitOnce() {
		h.sourceVariable = arg(c, 0)
	}
	return h.vm.ToValue(h.sourceVariable)
}

func (h *Host) jBookGetVariable(c goja.FunctionCall) goja.Value {
	key := arg(c, 0)
	if key == "" {
		b, _ := json.Marshal(h.bookVariables)
		return h.vm.ToValue(string(b))
	}
	if v := h.bookVariables[key]; v != "" {
		return h.vm.ToValue(v)
	}
	if h.sourceVariables != nil && h.sourceKey != "" {
		return h.vm.ToValue(h.replayVariables[key])
	}
	return h.vm.ToValue("")
}

func (h *Host) jBookPutVariable(c goja.FunctionCall) goja.Value {
	if h.commitOnce() {
		k, v := arg(c, 0), arg(c, 1)
		h.bookVariables[k] = v
		if h.sourceVariables != nil && h.sourceKey != "" {
			h.putVariable(k, v, true)
		} else if h.current.Callbacks != nil {
			h.current.Callbacks.PutRuleVariable(k, v)
		}
	}
	return c.Arguments[1]
}

func (h *Host) cookieJar() map[string]string {
	var tag string
	if h.current != nil {
		tag = h.current.SourceKey
		if tag == "" {
			tag = h.current.BaseURL
		}
	}
	if tag == "" {
		tag = h.sourceKey
	}
	jar, ok := h.cookies[tag]
	if !ok {
		jar = make(map[string]string)
		h.cookies[tag] = jar
	}
	return jar
}

func (h *Host) jCookieGet(c goja.FunctionCall) goja.Value {
	jar := h.cookieJar()
	if key := arg(c, 1); key != "" {
		return h.vm.ToValue(jar[key])
	}
	parts := make([]string, 0, len(jar))
	for k, v := range jar {
		parts = append(parts, k+"="+v)
	}
	return h.vm.ToValue(strings.Join(parts, "; "))
}

func (h *Host) jCookieSet(c goja.FunctionCall) goja.Value {
	if h.commitOnce() {
		jar := h.cookieJar()
		for _, pair := range strings.Split(arg(c, 1), ";") {
			if idx := strings.IndexByte(pair, '='); idx > 0 {
				jar[strings.TrimSpace(pair[:idx])] = strings.TrimSpace(pair[idx+1:])
			}
		}
	}
	return goja.Undefined()
}

func (h *Host) jCookieRemove(c goja.FunctionCall) goja.Value {
	if h.commitOnce() {
		delete(h.cookies, arg(c, 0))
	}
	return goja.Undefined()
}

func (h *Host) jCacheGet(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(h.memory[arg(c, 0)])
}

func (h *Host) jCachePut(c goja.FunctionCall) goja.Value {
	if h.commitOnce() {
		h.memory[arg(c, 0)] = rawArg(c, 1)
	}
	return goja.Undefined()
}

func (h *Host) jCacheRemove(c goja.FunctionCall) goja.Value {
	if h.commitOnce() {
		delete(h.memory, arg(c, 0))
	}
	return goja.Undefined()
}

func (h *Host) jMD5(c goja.FunctionCall) goja.Value   { return h.vm.ToValue(md5Hex(arg(c, 0))) }
func (h *Host) jMD516(c goja.FunctionCall) goja.Value { return h.vm.ToValue(md5Hex16(arg(c, 0))) }
func (h *Host) jBase64Encode(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(base64.StdEncoding.EncodeToString([]byte(arg(c, 0))))
}
func (h *Host) jBase64Decode(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(base64DecodeText(arg(c, 0)))
}
func (h *Host) jHexEncode(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(hex.EncodeToString([]byte(arg(c, 0))))
}
func (h *Host) jHexDecode(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(hexDecodeText(arg(c, 0)))
}
func (h *Host) jEncodeURI(c goja.FunctionCall) goja.Value {
	s := arg(c, 0)
	if charset := strings.ToLower(arg(c, 1)); charset == "escape" {
		return h.vm.ToValue(jsEscape(s))
	}
	return h.vm.ToValue(encodeURIComponent(s))
}
func (h *Host) jDigestHex(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(digestHex(arg(c, 0), arg(c, 1)))
}
func (h *Host) jDigestBase64(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(digestBase64(arg(c, 0), arg(c, 1)))
}
func (h *Host) jHmacHex(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(hmacHex(arg(c, 0), arg(c, 1), arg(c, 2)))
}
func (h *Host) jHmacBase64(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(hmacBase64(arg(c, 0), arg(c, 1), arg(c, 2)))
}
func (h *Host) jTimeFormat(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(formatTime(int64(rawFloat(c.Arguments, 0))))
}
func (h *Host) jT2S(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(convertChinese(arg(c, 0), t2sMap))
}
func (h *Host) jS2T(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(convertChinese(arg(c, 0), s2tMap))
}
func (h *Host) jToNumChapter(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(toNumChapter(arg(c, 0)))
}
func (h *Host) jRandomUUID(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(randomUUID())
}
func (h *Host) jGetWebViewUA(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(h.userAgent)
}
func (h *Host) jLog(c goja.FunctionCall) goja.Value {
	if h.commitOnce() {
		h.logs = append(h.logs, arg(c, 0))
	}
	return goja.Undefined()
}

func rawFloat(args []goja.Value, i int) float64 {
	if i >= len(args) {
		return 0
	}
	return args[i].ToFloat()
}

func (h *Host) jDomText(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(domText(arg(c, 0), false))
}
func (h *Host) jDomOwnText(c goja.FunctionCall) goja.Value {
	return h.vm.ToValue(domText(arg(c, 0), true))
}
func (h *Host) jDomAttr(c goja.FunctionCall) goja.Value {
	doc, err := html.Parse(strings.NewReader(arg(c, 0)))
	if err != nil {
		return h.vm.ToValue("")
	}
	node := firstElement(doc)
	if node == nil {
		return h.vm.ToValue("")
	}
	for _, a := range node.Attr {
		if a.Key == arg(c, 1) {
			return h.vm.ToValue(a.Val)
		}
	}
	return h.vm.ToValue("")
}

func firstElement(n *html.Node) *html.Node {
	if n.Type == html.ElementNode {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if el := firstElement(c); el != nil {
			return el
		}
	}
	return nil
}

func domText(s string, own bool) string {
	doc, err := html.Parse(strings.NewReader(s))
	if err != nil {
		return ""
	}
	node := firstElement(doc)
	if node == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			return
		}
		if own && n != node && n.Type == html.ElementNode {
			return
		}
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style") {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(node)
	return strings.TrimSpace(b.String())
}
