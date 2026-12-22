package engine

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/rinnki-L/mimao/internal/comic/request"
)

// Pool isolates one goja Host (and therefore one JS global scope) per source
// key. Register/Dispose/Execute are safe to call concurrently; a single host's
// JS execution is serialized by Host.mu.
type Pool struct {
	mu       sync.RWMutex
	hosts    map[string]*Host
	client   request.Client
	kv       KVStore
	timeout  time.Duration
	initErrs map[string]string
}

func NewPool(client request.Client, kv KVStore, timeout time.Duration) *Pool {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Pool{
		hosts:    make(map[string]*Host),
		client:   client,
		kv:       kv,
		timeout:  timeout,
		initErrs: make(map[string]string),
	}
}

// Register loads a source script into its own runtime. On failure the runtime
// is discarded so no half-registered source ever stays in the pool.
func (p *Pool) Register(key, script string) error {
	if key == "" {
		return fmt.Errorf("源 key 不能为空")
	}
	h, err := NewHost(key, p.client, p.kv)
	if err != nil {
		return err
	}
	if err := h.LoadScript(script); err != nil {
		return err
	}
	p.mu.Lock()
	p.hosts[key] = h
	if h.InitError != "" {
		p.initErrs[key] = h.InitError
	} else {
		delete(p.initErrs, key)
	}
	p.mu.Unlock()
	return nil
}

// Contains reports whether key is registered.
func (p *Pool) Contains(key string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	_, ok := p.hosts[key]
	return ok
}

// Keys returns all registered source keys in stable order.
func (p *Pool) Keys() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	keys := make([]string, 0, len(p.hosts))
	for k := range p.hosts {
		keys = append(keys, k)
	}
	return keys
}

// TakeInitError pops the recorded init() error for key, if any.
func (p *Pool) TakeInitError(key string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	err := p.initErrs[key]
	delete(p.initErrs, key)
	return err
}

// Diagnostics returns bridge diagnostics for a registered source.
func (p *Pool) Diagnostics(key string) []string {
	p.mu.RLock()
	h := p.hosts[key]
	p.mu.RUnlock()
	if h == nil {
		return nil
	}
	return h.Bridge.Diagnostics()
}

// Execute evaluates an expression in the named source's runtime.
func (p *Pool) Execute(ctx context.Context, key, expression string) (any, error) {
	p.mu.RLock()
	h := p.hosts[key]
	timeout := p.timeout
	p.mu.RUnlock()
	if h == nil {
		return nil, fmt.Errorf("%w：%s", ErrNoSource, key)
	}
	if ctx != nil {
		if deadline, ok := ctx.Deadline(); ok {
			if d := time.Until(deadline); d < timeout {
				timeout = d
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return h.Execute(expression, timeout)
}

// Dispose removes one host from the pool.
func (p *Pool) Dispose(key string) bool {
	p.mu.Lock()
	_, ok := p.hosts[key]
	delete(p.hosts, key)
	delete(p.initErrs, key)
	p.mu.Unlock()
	return ok
}

// DisposeAll releases all hosts.
func (p *Pool) DisposeAll() {
	p.mu.Lock()
	p.hosts = make(map[string]*Host)
	p.initErrs = make(map[string]string)
	p.mu.Unlock()
}
