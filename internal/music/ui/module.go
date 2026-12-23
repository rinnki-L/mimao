// Package musicui renders the MyGo native UI of the music module.
//
// Package music imports musicui for Module.View, so musicui must not import
// package music. The accessors in this file read the exported fields of
// *music.Module with strict type checks and expose only the sibling contracts
// (api, client, player, models) plus the shared database.
package musicui

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"unsafe"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/music/api"
	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
	"github.com/rinnki-L/mimao/internal/music/player"
)

// localStore is the subset of *music.Store used by the UI. Its signatures
// mention only sibling packages, so *music.Store satisfies it structurally.
type localStore interface {
	Collect(context.Context, models.Song) error
	Uncollect(context.Context, models.MusicRef) error
	RecordPlay(context.Context, models.Song, int, int) error
	SaveProgress(context.Context, models.MusicRef, int, int) error
	CachePlaylist(context.Context, models.UserPlaylist) error
	RecordSearchTerm(context.Context, string) error
}

type moduleAccess struct {
	raw any
}

func exportedField(v reflect.Value, name string) reflect.Value {
	for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}
	if !v.IsValid() || v.Kind() != reflect.Struct {
		return reflect.Value{}
	}
	return v.FieldByName(name)
}

func (a moduleAccess) api() *api.KugouAPI {
	v := exportedField(reflect.ValueOf(a.raw), "API")
	if !v.IsValid() || !v.CanInterface() {
		return nil
	}
	got, _ := v.Interface().(*api.KugouAPI)
	return got
}

func (a moduleAccess) client() *client.Client {
	if f := a.api(); f != nil && f.Session != nil {
		return f.Session.Client
	}
	v := exportedField(reflect.ValueOf(a.raw), "Client")
	if !v.IsValid() || !v.CanInterface() {
		return nil
	}
	got, _ := v.Interface().(*client.Client)
	return got
}

func (a moduleAccess) player() *player.Store {
	v := exportedField(reflect.ValueOf(a.raw), "Player")
	if !v.IsValid() || !v.CanInterface() {
		return nil
	}
	got, _ := v.Interface().(*player.Store)
	return got
}

func (a moduleAccess) store() localStore {
	v := exportedField(reflect.ValueOf(a.raw), "Store")
	if !v.IsValid() || !v.CanInterface() {
		return nil
	}
	got, _ := v.Interface().(localStore)
	return got
}

// db reaches the shared core.Store through the module's unexported coreStore
// field so the UI can read its own authoritative music_* tables. The single
// unsafe read is confined to this function; without it the UI could not show
// persisted favorites/history without widening package music's API.
type settingsProvider interface {
	CoreStore() *core.Store
}

func (a moduleAccess) coreStore() *core.Store {
	if sp, ok := a.raw.(settingsProvider); ok {
		return sp.CoreStore()
	}
	return nil
}

func (a moduleAccess) db() *sql.DB {
	v := exportedField(reflect.ValueOf(a.raw), "coreStore")
	if !v.IsValid() || !v.CanAddr() || v.Type() != reflect.TypeOf((*core.Store)(nil)) {
		return nil
	}
	ptr := reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem().Interface().(*core.Store)
	if ptr == nil {
		return nil
	}
	return ptr.DB()
}

// libraryRows loads the authoritative rows behind「我喜欢」and「播放历史」.
func (a moduleAccess) libraryRows() (favorites, history []models.Song, err error) {
	db := a.db()
	if db == nil {
		return nil, nil, nil
	}
	favorites, err = querySongs(db, `SELECT payload FROM music_collect ORDER BY collected_at DESC LIMIT 300`)
	if err != nil {
		return nil, nil, err
	}
	history, err = querySongs(db, `SELECT payload FROM music_history ORDER BY opened_at DESC LIMIT 300`)
	return favorites, history, err
}

func querySongs(db *sql.DB, query string) ([]models.Song, error) {
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Song
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		var song models.Song
		if err := json.Unmarshal([]byte(payload), &song); err != nil {
			continue
		}
		out = append(out, song)
	}
	return out, rows.Err()
}

// cachedPlaylist is a plain mirror of music.CachedPlaylist (which cannot be
// named here without importing package music).
type cachedPlaylist struct {
	CloudListID int
	GlobalID    string
	Title       string
	CoverURL    string
	SongCount   int
}

func (a moduleAccess) cachedPlaylists() ([]cachedPlaylist, error) {
	db := a.db()
	if db == nil {
		return nil, nil
	}
	rows, err := db.Query(`SELECT cloud_list_id, global_id, title, cover_url, song_count
		FROM music_playlist_cache ORDER BY updated_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []cachedPlaylist
	for rows.Next() {
		var p cachedPlaylist
		if err := rows.Scan(&p.CloudListID, &p.GlobalID, &p.Title, &p.CoverURL, &p.SongCount); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
