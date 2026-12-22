package api

import (
	"context"
	"math/rand"
	"time"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// KugouAPI is the single data-entry facade used by the music module
// (counterpart of KugouMusicApi in lib/music/api/music_api.dart). Endpoint
// functions remain in one-endpoint-per-file units for isolated testing.
type KugouAPI struct {
	Session      *Session
	ListenCache  *ListenReportSessionCache
}

func NewKugouAPI(s *Session) *KugouAPI {
	return &KugouAPI{Session: s, ListenCache: NewListenReportSessionCache()}
}

// SearchSongs wraps the basic search capability (MusicApi.searchSongs).
func (a *KugouAPI) SearchSongs(ctx context.Context, q SearchQuery) (models.Page[models.Song], error) {
	return SearchSongs(ctx, a.Session, q)
}

// ResolvePlayback resolves a playable URL set (MusicPlaybackApi).
func (a *KugouAPI) ResolvePlayback(ctx context.Context, song models.Song, quality models.Quality, authorization string) (models.PlaybackSource, error) {
	return ResolvePlayback(ctx, a.Session, song, quality, authorization)
}

// ListenReport keeps the CSCC session cache bound to this API instance.
func (a *KugouAPI) ListenReport(ctx context.Context, q models.ListenReportQuery, clock func() time.Time, r *rand.Rand) (models.ListenReportAcceptance, error) {
	return FetchListenReport(ctx, a.Session, q, a.ListenCache, clock, r, "")
}

// SaveIdentity is the single account/device write point.
func (a *KugouAPI) SaveIdentity(id client.Identity) error {
	return a.Session.SaveIdentity(id)
}

// LoadIdentity reads identity without network or registration.
func (a *KugouAPI) LoadIdentity() (client.Identity, error) {
	return a.Session.LoadIdentity()
}

// EnsureDevice bootstraps mid/dfid on first use.
func (a *KugouAPI) EnsureDevice(ctx context.Context) (client.Identity, error) {
	return a.Session.EnsureDevice(ctx)
}
