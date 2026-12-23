// Package novelui renders the MyGo native UI of the novel module.
//
// Package novel imports novelui for Module.View, so novelui must not import
// package novel. The accessors here read the exported fields of *novel.Module
// with strict type assertions and expose only the sibling contracts (data,
// engine, local, search, source) plus the shared backup package.
package novelui

import (
	"context"
	"net/http"
	"reflect"
	"sync"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/audio"
	"github.com/rinnki-L/mimao/internal/novel/data"
	"github.com/rinnki-L/mimao/internal/novel/engine"
	"github.com/rinnki-L/mimao/internal/novel/local"
	"github.com/rinnki-L/mimao/internal/novel/search"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

type sourceLister interface {
	SourceList(context.Context) ([]source.BookSource, error)
}

type moduleAccess struct {
	raw any // *novel.Module
}

func exportedField(v reflect.Value, name string) any {
	for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	if !v.IsValid() || v.Kind() != reflect.Struct {
		return nil
	}
	f := v.FieldByName(name)
	if !f.IsValid() || !f.CanInterface() {
		return nil
	}
	return f.Interface()
}

func (a moduleAccess) field(name string) any { return exportedField(reflect.ValueOf(a.raw), name) }

func (a moduleAccess) store() *data.Store {
	v, _ := a.field("Store").(*data.Store)
	return v
}

func (a moduleAccess) local() *local.Service {
	v, _ := a.field("Local").(*local.Service)
	return v
}

func (a moduleAccess) engine() engine.NovelOnlineEngine {
	v, _ := a.field("Engine").(engine.NovelOnlineEngine)
	return v
}

func (a moduleAccess) search() *search.Session {
	v, _ := a.field("Search").(*search.Session)
	return v
}

func (a moduleAccess) audioPlayer() *audio.Player {
	v, _ := a.field("Audio").(*audio.Player)
	return v
}

func (a moduleAccess) audioSources() []audio.Source {
	v, _ := a.field("Sources").([]audio.Source)
	return v
}

// coverHTTP is the lazily-created fallback client used only for cover images
// when the module is a test double that does not expose a Deps.HTTP field.
var (
	coverHTTPOnce sync.Once
	coverHTTP     *http.Client
)

// httpClient returns the module's injected HTTP client when it exports one
// (production *novel.Module may add it later), otherwise a shared fallback.
func (a moduleAccess) httpClient() *http.Client {
	if c, ok := a.field("HTTP").(*http.Client); ok && c != nil {
		return c
	}
	coverHTTPOnce.Do(func() { coverHTTP = core.NewHTTPClient() })
	return coverHTTP
}

func (a moduleAccess) sourceList(ctx context.Context) ([]source.BookSource, error) {
	if f, ok := a.raw.(sourceLister); ok {
		return f.SourceList(ctx)
	}
	if st := a.store(); st != nil {
		return st.ListSources(ctx)
	}
	return nil, nil
}
