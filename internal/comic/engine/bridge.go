package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"

	"github.com/rinnki-L/mimao/internal/comic/request"
)

// LogEntry is a console.log/warn/error captured from a source script.
type LogEntry struct {
	Level   string
	Title   string
	Content string
}

// KVStore backs Venera's loadData/saveData/deleteData/loadSetting/isLogged.
// Keys are isolated by source key; nil means an in-memory store is used.
type KVStore interface {
	Load(key, dataKey string) any
	Save(key, dataKey string, data any)
	Delete(key, dataKey string)
	LoadSetting(key, settingKey string) any
	IsLogged(key string) bool
}

// MemoryKVStore is the default in-process KV store (same as the Flutter bridge).
type MemoryKVStore struct {
	mu    sync.Mutex
	store map[string]any
}

func NewMemoryKVStore() *MemoryKVStore {
	return &MemoryKVStore{store: make(map[string]any)}
}

func kvKey(key, dataKey string) string { return key + "\x00" + dataKey }

func (m *MemoryKVStore) Load(key, dataKey string) any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.store[kvKey(key, dataKey)]
}

func (m *MemoryKVStore) Save(key, dataKey string, data any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store[kvKey(key, dataKey)] = data
}

func (m *MemoryKVStore) Delete(key, dataKey string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.store, kvKey(key, dataKey))
}

func (m *MemoryKVStore) LoadSetting(key, settingKey string) any {
	return m.Load(key+".setting", settingKey)
}

func (m *MemoryKVStore) IsLogged(string) bool { return false }

// Bridge implements Venera's sendMessage({method, ...}).
type Bridge struct {
	Client request.Client
	DOM    *DOM
	KV     KVStore

	mu          sync.Mutex
	logs        []LogEntry
	diagnostics []string
	vm          *goja.Runtime
}

func NewBridge(client request.Client) *Bridge {
	return &Bridge{
		Client: client,
		DOM:    NewDOM(),
		KV:     NewMemoryKVStore(),
	}
}

func (b *Bridge) attach(vm *goja.Runtime) {
	b.vm = vm
	_ = vm.Set("sendMessage", b.SendMessage)
}

// Logs returns a snapshot of captured console output.
func (b *Bridge) Logs() []LogEntry {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]LogEntry, len(b.logs))
	copy(out, b.logs)
	return out
}

// Diagnostics returns readable errors for unsupported or malformed bridge calls.
func (b *Bridge) Diagnostics() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, len(b.diagnostics))
	copy(out, b.diagnostics)
	return out
}

func (b *Bridge) addDiagnostic(format string, args ...any) {
	b.mu.Lock()
	b.diagnostics = append(b.diagnostics, fmt.Sprintf(format, args...))
	if len(b.diagnostics) > 200 {
		b.diagnostics = b.diagnostics[len(b.diagnostics)-200:]
	}
	b.mu.Unlock()
}

// SendMessage is the single entry point injected into goja as `sendMessage`.
// http/delay return a resolved Promise so `await` and `.then` both work; all
// other methods return plain values synchronously (matching Venera init.js).
func (b *Bridge) SendMessage(call goja.FunctionCall) goja.Value {
	if call.Argument(0) == nil || goja.IsNull(call.Argument(0)) || goja.IsUndefined(call.Argument(0)) {
		return goja.Undefined()
	}
	msg, ok := call.Argument(0).Export().(map[string]any)
	if !ok {
		return goja.Undefined()
	}
	method := asString(msg["method"])
	switch method {
	case "http", "delay":
		val, err := b.asyncMessage(msg)
		promise, resolve, reject := b.vm.NewPromise()
		if err != nil {
			_ = reject(err.Error())
		} else {
			_ = resolve(toJS(b.vm, val))
		}
		return b.vm.ToValue(promise)
	default:
		val, err := b.syncMessage(msg)
		if err != nil {
			b.addDiagnostic("%s: %v", method, err)
		}
		return toJS(b.vm, val)
	}
}

func (b *Bridge) asyncMessage(msg map[string]any) (any, error) {
	switch asString(msg["method"]) {
	case "delay":
		ms := asInt(msg["time"])
		if ms < 0 {
			ms = 0
		}
		if ms > 5000 {
			ms = 5000 // setTimeout is a yield, not an unbounded sleep.
		}
		if ms > 0 {
			time.Sleep(time.Duration(ms) * time.Millisecond)
		}
		return nil, nil
	case "http":
		return b.http(msg)
	default:
		return nil, fmt.Errorf("不支持的异步消息 %q", msg["method"])
	}
}

func (b *Bridge) http(msg map[string]any) (any, error) {
	if b.Client == nil {
		return map[string]any{"error": "桥未配置 HTTP 客户端"}, nil
	}
	rawURL := asString(msg["url"])
	method := strings.ToUpper(asString(msg["http_method"]))
	if method == "" {
		method = "GET"
	}
	headers := make(map[string]string)
	if m, ok := msg["headers"].(map[string]any); ok {
		for k, v := range m {
			headers[k] = asString(v)
		}
	}
	var body []byte
	if data := msg["data"]; data != nil {
		switch v := data.(type) {
		case string:
			body = []byte(v)
		case []byte:
			body = v
		default:
			encoded, err := json.Marshal(data)
			if err != nil {
				return map[string]any{"error": err.Error()}, nil
			}
			body = encoded
		}
	}
	resp, err := b.Client.Fetch(context.Background(), rawURL, request.Options{
		Method:  method,
		Headers: headers,
		Body:    body,
	})
	if err != nil {
		return map[string]any{"error": err.Error()}, nil
	}
	respHeaders := make(map[string]string, len(resp.Header))
	for k, v := range resp.Header {
		respHeaders[k] = strings.Join(v, ", ")
	}
	// Venera contract (see the legacy js_bridge.dart): `Network.get/post` (no
	// bytes flag) return `body` as a decoded String, while `fetchBytes` (bytes
	// flag) returns the raw byte list. Community sources rely on
	// `JSON.parse(res.body)` / `new HtmlDocument(res.body)` treating body as text.
	var bodyOut any = resp.Body
	if msg["bytes"] != true {
		bodyOut = resp.Text()
	}
	return map[string]any{
		"status":  resp.StatusCode,
		"headers": respHeaders,
		"body":    bodyOut,
		"url":     resp.URL,
	}, nil
}

func (b *Bridge) syncMessage(msg map[string]any) (any, error) {
	switch asString(msg["method"]) {
	case "log":
		b.mu.Lock()
		b.logs = append(b.logs, LogEntry{
			Level:   asString(msg["level"]),
			Title:   asString(msg["title"]),
			Content: asString(msg["content"]),
		})
		if len(b.logs) > 200 {
			b.logs = b.logs[len(b.logs)-200:]
		}
		b.mu.Unlock()
		return nil, nil
	case "html":
		return b.DOM.dispatch(msg)
	case "convert":
		return convert(msg)
	case "cookie":
		return b.cookie(msg)
	case "uuid":
		return newUUID(), nil
	case "random":
		return randomValue(msg), nil
	case "load_data":
		return b.KV.Load(asString(msg["key"]), asString(msg["data_key"])), nil
	case "save_data":
		b.KV.Save(asString(msg["key"]), asString(msg["data_key"]), msg["data"])
		return nil, nil
	case "delete_data":
		b.KV.Delete(asString(msg["key"]), asString(msg["data_key"]))
		return nil, nil
	case "load_setting":
		return b.KV.LoadSetting(asString(msg["key"]), asString(msg["setting_key"])), nil
	case "isLogged":
		return b.KV.IsLogged(asString(msg["key"])), nil
	case "getLocale":
		return "zh_CN", nil
	case "getPlatform":
		return "windows", nil
	default:
		return nil, fmt.Errorf("不支持的桥消息 %q", asString(msg["method"]))
	}
}

func (b *Bridge) cookie(msg map[string]any) (any, error) {
	if b.Client == nil {
		return nil, nil
	}
	rawURL := asString(msg["url"])
	switch asString(msg["function"]) {
	case "set":
		cookies := make(map[string]string)
		if list, ok := msg["cookies"].([]any); ok {
			for _, item := range list {
				if m, ok := item.(map[string]any); ok {
					name := asString(m["name"])
					if name != "" {
						cookies[name] = asString(m["value"])
					}
				}
			}
		}
		return nil, b.Client.SetCookies(rawURL, cookies)
	case "get":
		return b.Client.GetCookies(rawURL), nil
	case "delete":
		return nil, b.Client.DeleteCookies(rawURL)
	default:
		return nil, fmt.Errorf("不支持的 Cookie 操作 %q", asString(msg["function"]))
	}
}

// toJS recursively converts Go values into native JS objects/arrays so source
// scripts can use Object.keys, Array.isArray, JSON.stringify, etc.
func toJS(vm *goja.Runtime, v any) goja.Value {
	if v == nil {
		return goja.Null()
	}
	switch x := v.(type) {
	case goja.Value:
		return x
	case []byte:
		return byteArrayToJS(vm, x)
	case []any:
		arr := vm.NewArray()
		for i, item := range x {
			_ = arr.Set(strconv.Itoa(i), toJS(vm, item))
		}
		return arr
	case []string:
		arr := vm.NewArray()
		for i, item := range x {
			_ = arr.Set(strconv.Itoa(i), vm.ToValue(item))
		}
		return arr
	case []int:
		arr := vm.NewArray()
		for i, item := range x {
			_ = arr.Set(strconv.Itoa(i), vm.ToValue(item))
		}
		return arr
	case map[string]any:
		obj := vm.NewObject()
		for k, item := range x {
			_ = obj.Set(k, toJS(vm, item))
		}
		return obj
	case map[string]string:
		obj := vm.NewObject()
		for k, item := range x {
			_ = obj.Set(k, vm.ToValue(item))
		}
		return obj
	default:
		return vm.ToValue(v)
	}
}

func byteArrayToJS(vm *goja.Runtime, b []byte) goja.Value {
	arr := vm.NewArray()
	for i, item := range b {
		_ = arr.Set(strconv.Itoa(i), vm.ToValue(int(item)))
	}
	return arr
}

func asString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprint(int64(x))
		}
		return fmt.Sprint(x)
	default:
		return fmt.Sprint(v)
	}
}

func asInt(v any) int {
	return int(asFloat(v))
}

func asFloat(v any) float64 {
	switch x := v.(type) {
	case nil:
		return 0
	case float64:
		return x
	case float32:
		return float64(x)
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case uint64:
		return float64(x)
	case string:
		var f float64
		_, _ = fmt.Sscanf(strings.TrimSpace(x), "%f", &f)
		return f
	default:
		return 0
	}
}
