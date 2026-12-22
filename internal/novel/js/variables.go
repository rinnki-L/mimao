// Package js hosts Legado's Rhino-style synchronous JavaScript rules on goja.
// It deliberately does not import analyzer: rule callbacks cross the boundary
// through the Callbacks interface.
package js

import "sync"

// SourceVariables is the source-scoped java.put / java.get table.
// It persists across search -> detail -> toc -> content within a LegadoEngine
// instance, isolated by sourceKey, and never touches disk.
type SourceVariables struct {
	mu       sync.RWMutex
	bySource map[string]map[string]string
}

func NewSourceVariables() *SourceVariables {
	return &SourceVariables{bySource: make(map[string]map[string]string)}
}

// Get returns "" when the key is absent (matches legado's get semantics).
func (v *SourceVariables) Get(sourceKey, key string) string {
	if v == nil || sourceKey == "" || key == "" {
		return ""
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.bySource[sourceKey][key]
}

// Put writes one variable; writing the same value is idempotent (safe on replay).
func (v *SourceVariables) Put(sourceKey, key, value string) {
	if v == nil || sourceKey == "" || key == "" {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	table, ok := v.bySource[sourceKey]
	if !ok {
		table = make(map[string]string)
		v.bySource[sourceKey] = table
	}
	table[key] = value
}

// Snapshot returns a copy of one source's variables (replay baseline).
func (v *SourceVariables) Snapshot(sourceKey string) map[string]string {
	out := make(map[string]string)
	if v == nil || sourceKey == "" {
		return out
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	for k, val := range v.bySource[sourceKey] {
		out[k] = val
	}
	return out
}

func (v *SourceVariables) Clear(sourceKey string) {
	if v == nil {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.bySource, sourceKey)
}

func (v *SourceVariables) ClearAll() {
	if v == nil {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	clear(v.bySource)
}

// Callbacks is the synchronous rule surface exposed to java.getString etc.
type Callbacks interface {
	GetStringSync(rule string) string
	GetStringListSync(rule string) []string
	GetElementsSync(rule string) []any
	GetElementSync(rule string) any
	SetContent(content any)
	GetContent() any
	GetRuleVariable(key string) string
	PutRuleVariable(key, value string)
}

// VariableView is an optional capability exposing local variable overrides
// (gInt/index) that take precedence over the persistent source table.
type VariableView interface {
	VisibleVariables() map[string]string
}

// Context is the environment of one JS evaluation.
type Context struct {
	Callbacks       Callbacks
	Result          any
	BaseURL         string
	BookName        string
	ChapterTitle    string
	Key             string
	SourceKey       string
	Page            int
	Variables       map[string]string
	SourceInfo      map[string]string
	BookInfo        map[string]string
	ChapterInfo     map[string]string
	SourceVariables *SourceVariables
}

// VisibleVariables returns the variable snapshot seen by java.get at the start
// of an evaluation: source variables first, then local overrides.
func VisibleVariables(ctx *Context) map[string]string {
	out := make(map[string]string)
	if ctx == nil {
		return out
	}
	if ctx.SourceVariables != nil && ctx.SourceKey != "" {
		for k, v := range ctx.SourceVariables.Snapshot(ctx.SourceKey) {
			out[k] = v
		}
	}
	for k, v := range ctx.Variables {
		out[k] = v
	}
	if ctx.Callbacks != nil {
		if view, ok := ctx.Callbacks.(VariableView); ok {
			for k, v := range view.VisibleVariables() {
				out[k] = v
			}
		}
	}
	return out
}
