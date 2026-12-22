package engine

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"

	"github.com/rinnki-L/mimao/internal/comic/request"
)

var (
	ErrTimeout     = errors.New("源执行超时")
	ErrNoSource    = errors.New("源未注册")
	ErrPending     = errors.New("源返回未决 Promise（goja 宿主不支持外部异步事件）")
	errSourceClass = errors.New("脚本中找不到 extends ComicSource 的类")
)

// Host is one isolated goja runtime per registered source key. All JS calls are
// serialized by mu because goja.Runtime is not goroutine-safe.
type Host struct {
	mu        sync.Mutex
	VM        *goja.Runtime
	Bridge    *Bridge
	Key       string
	Script    string
	InitError string
}

func NewHost(key string, client request.Client, kv KVStore) (*Host, error) {
	vm := goja.New()
	b := NewBridge(client)
	if kv != nil {
		b.KV = kv
	}
	h := &Host{VM: vm, Bridge: b, Key: key}
	b.attach(vm)
	if _, err := vm.RunString(initJS); err != nil {
		return nil, fmt.Errorf("注入 Venera init.js 失败: %w", err)
	}
	return h, nil
}

// LoadScript runs the source script, instantiates the class extending
// ComicSource as `source`, snapshots `source.settings` defaults, and calls the
// optional `init()` (ignoring its result, recording any error).
func (h *Host) LoadScript(script string) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	if _, err := h.VM.RunString(script); err != nil {
		return fmt.Errorf("执行源脚本失败: %w", err)
	}
	className := FindSourceClassName(script)
	if className == "" {
		return errSourceClass
	}
	initExpr := fmt.Sprintf(
		`source = new %s(); source.key = %s; ComicSource.sources[%s] = source;`,
		className, jsQuote(h.Key), jsQuote(h.Key),
	)
	if _, err := h.VM.RunString(initExpr); err != nil {
		return fmt.Errorf("实例化源 %s 失败: %w", className, err)
	}
	if _, err := h.VM.RunString(captureSettingDefaultsJS); err != nil {
		return fmt.Errorf("快照 source.settings 失败: %w", err)
	}
	if _, err := h.VM.RunString(initSourceJS); err != nil {
		h.InitError = err.Error()
	}
	h.Script = script
	return nil
}

// Execute runs an expression inside the host and returns its exported Go value.
// A returned fulfilled Promise is unwrapped; a rejected Promise becomes an error.
func (h *Host) Execute(expression string, timeout time.Duration) (any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	done := make(chan struct{})
	timer := time.AfterFunc(timeout, func() {
		select {
		case <-done:
		default:
			h.VM.Interrupt(ErrTimeout)
		}
	})
	defer func() {
		close(done)
		timer.Stop()
		h.VM.ClearInterrupt()
	}()

	// Wrap the expression so both synchronous values and Promises settle in one
	// RunString call (goja drains queued promise jobs when leaving the runtime).
	wrapped := "(async () => { try { const v = await (" + expression +
		"); return {__mimao_ok: true, value: v}; } catch (e) { return {__mimao_ok: false, error: String(e)}; } })()"
	v, err := h.VM.RunString(wrapped)
	if err != nil {
		var interrupted *goja.InterruptedError
		if errors.As(err, &interrupted) {
			if _, ok := interrupted.Value().(error); ok {
				return nil, ErrTimeout
			}
		}
		return nil, err
	}
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil, nil
	}
	exported := v.Export()
	// goja exports Promise objects as *goja.Promise. Because every awaited
	// bridge call resolves synchronously, promise jobs have already been drained
	// by RunString, so the outer Promise is fulfilled here.
	if p, ok := exported.(*goja.Promise); ok {
		switch p.State() {
		case goja.PromiseStateFulfilled:
			exported = p.Result().Export()
		case goja.PromiseStateRejected:
			return nil, fmt.Errorf("源脚本 Promise reject: %v", p.Result().Export())
		default:
			return nil, ErrPending
		}
	}
	result := asMap(exported)
	if result == nil {
		return exported, nil
	}
	if succeeded, hasMarker := result["__mimao_ok"].(bool); hasMarker {
		if !succeeded {
			return nil, fmt.Errorf("%v", result["error"])
		}
		return result["value"], nil
	}
	return exported, nil
}

func jsQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\r", `\r`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, "\t", `\t`)
	s = strings.ReplaceAll(s, "\u2028", `\u2028`)
	s = strings.ReplaceAll(s, "\u2029", `\u2029`)
	return `"` + s + `"`
}

const captureSettingDefaultsJS = `
(() => {
  const defaults = {};
  const settings = (typeof source !== 'undefined' && source) ? source.settings : null;
  if (settings && typeof settings === 'object') {
    for (const key of Object.keys(settings)) {
      const definition = settings[key];
      if (definition && typeof definition === 'object' &&
          Object.prototype.hasOwnProperty.call(definition, 'default')) {
        defaults[key] = definition.default;
      }
    }
  }
  __sourceSettingDefaults = defaults;
})()
`

const initSourceJS = `
(() => {
  if (typeof source === 'undefined' || !source || typeof source.init !== 'function') {
    return undefined;
  }
  const result = source.init();
  return result && typeof result.then === 'function' ? result.then(() => undefined) : undefined;
})()
`
