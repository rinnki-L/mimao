package comicui

import (
	"context"
	"reflect"

	"github.com/rinnki-L/mimao/internal/comic/data"
	"github.com/rinnki-L/mimao/internal/comic/engine"
	"github.com/rinnki-L/mimao/internal/comic/request"
	"github.com/rinnki-L/mimao/internal/core"
)

// Package comic imports comicui for Module.View, so comicui must not import
// package comic. Every field of *comic.Module that the UI needs is exported
// and typed with sibling packages (data, engine, request), which lets the
// accessors below read them with strict type assertions and no unsafe code.
type moduleAccess struct {
	raw any // *comic.Module
}

type recorderFactory interface {
	NewRecorder(data.Ref, string, string) data.ProgressRecorder
}

type projectionOpener interface {
	OpenCorrectsProjection(context.Context, data.Ref) error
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

func (a moduleAccess) dataDir() string {
	s, _ := a.field("DataDir").(string)
	return s
}

func (a moduleAccess) loadFailures() []string {
	s, _ := a.field("LoadFailures").([]string)
	return append([]string(nil), s...)
}

func (a moduleAccess) client() *request.WebClient {
	v, _ := a.field("Client").(*request.WebClient)
	return v
}

func (a moduleAccess) pool() *engine.Pool {
	v, _ := a.field("Pool").(*engine.Pool)
	return v
}

func (a moduleAccess) engine() *engine.SourceEngine {
	v, _ := a.field("Engine").(*engine.SourceEngine)
	return v
}

func (a moduleAccess) sources() *data.SourceService {
	v, _ := a.field("Sources").(*data.SourceService)
	return v
}

func (a moduleAccess) sourceManager() *engine.SourceManager {
	v, _ := a.field("SourceManager").(*engine.SourceManager)
	return v
}

func (a moduleAccess) collect() *data.CollectService {
	v, _ := a.field("Collect").(*data.CollectService)
	return v
}

func (a moduleAccess) history() *data.HistoryService {
	v, _ := a.field("History").(*data.HistoryService)
	return v
}

func (a moduleAccess) chapterCache() *data.ChapterCacheService {
	v, _ := a.field("ChapterCache").(*data.ChapterCacheService)
	return v
}

func (a moduleAccess) imageFavs() *data.ImageFavoriteService {
	v, _ := a.field("ImageFavs").(*data.ImageFavoriteService)
	return v
}

func (a moduleAccess) local() *data.LocalService {
	v, _ := a.field("Local").(*data.LocalService)
	return v
}

func (a moduleAccess) searchHistory() *data.SearchHistoryService {
	v, _ := a.field("SearchHistory").(*data.SearchHistoryService)
	return v
}

func (a moduleAccess) db() *data.DB {
	v, _ := a.field("DB").(*data.DB)
	return v
}

func (a moduleAccess) store() *core.Store {
	v, _ := a.field("Store").(*core.Store)
	return v
}

func (a moduleAccess) newRecorder(ref data.Ref, title, cover string) data.ProgressRecorder {
	f, ok := a.raw.(recorderFactory)
	if !ok {
		return nil
	}
	return f.NewRecorder(ref, title, cover)
}

func (a moduleAccess) openCorrectsProjection(ctx context.Context, ref data.Ref) error {
	f, ok := a.raw.(projectionOpener)
	if !ok {
		return nil
	}
	return f.OpenCorrectsProjection(ctx, ref)
}
