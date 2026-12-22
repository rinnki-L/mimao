package player_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
	"github.com/rinnki-L/mimao/internal/music/player"
)

type fakeEngine struct {
	opens        []string
	startAt      time.Duration
	playCalls    int
	pauseCalls   int
	seekCalls    int
	disposeCalls int
	sub          func(player.Snapshot)
	speed        float64
	volume       float64
}

func (e *fakeEngine) Subscribe(fn func(player.Snapshot)) func() {
	e.sub = fn
	return func() { e.sub = nil }
}
func (e *fakeEngine) Open(_ context.Context, url string, startAt time.Duration) error {
	e.opens = append(e.opens, url)
	e.startAt = startAt
	return nil
}
func (e *fakeEngine) Play(context.Context) error  { e.playCalls++; return nil }
func (e *fakeEngine) Pause(context.Context) error { e.pauseCalls++; return nil }
func (e *fakeEngine) Seek(_ context.Context, pos time.Duration) error {
	e.seekCalls++
	return nil
}
func (e *fakeEngine) SetSpeed(_ context.Context, s float64) error  { e.speed = s; return nil }
func (e *fakeEngine) SetVolume(_ context.Context, v float64) error { e.volume = v; return nil }
func (e *fakeEngine) Dispose() error                               { e.disposeCalls++; return nil }
func (e *fakeEngine) emit(s player.Snapshot) {
	if e.sub != nil {
		e.sub(s)
	}
}

type fakeResolver struct {
	err error
}

func (r fakeResolver) ResolvePlayback(_ context.Context, song models.Song, quality models.Quality, _ string) (models.PlaybackSource, error) {
	if r.err != nil {
		return models.PlaybackSource{}, r.err
	}
	return models.PlaybackSource{URLs: []string{"https://cdn.kugou.com/" + song.ID}}, nil
}

func makeSong(id, title string) models.Song {
	return models.Song{ID: id, Hash: "test-hash", Title: title, AlbumID: "321"}
}

func TestPlaybackBoundariesAndProgressThrottle(t *testing.T) {
	now := time.Unix(1700000000, 0)
	clock := func() time.Time { return now }
	engine := &fakeEngine{}
	var writes []string
	sink := func(song models.Song, position, duration time.Duration) {
		writes = append(writes, song.ID+"@"+position.String()+"/"+duration.String())
	}
	store := player.NewStore(player.Options{
		Resolver:      fakeResolver{},
		EngineFactory: func() player.Engine { return engine },
		ProgressSink:  sink,
		Clock:         clock,
	})
	ctx := context.Background()
	songs := []models.Song{makeSong("1", "第一首"), makeSong("2", "第二首"), makeSong("3", "第三首")}
	if err := store.PlayList(ctx, songs, 0, 0); err != nil {
		t.Fatalf("PlayList: %v", err)
	}
	if len(engine.opens) != 1 || engine.opens[0] != "https://cdn.kugou.com/1" || engine.playCalls != 1 {
		t.Fatalf("engine open/play sequence wrong: opens=%v play=%d", engine.opens, engine.playCalls)
	}
	if st := store.State(); st.Index != 0 || !st.Snapshot.Playing {
		t.Fatalf("state after PlayList = %+v", st)
	}

	// First playing snapshot forces a progress write; subsequent snapshots within
	// 10 seconds are throttled.
	engine.emit(player.Snapshot{Playing: true, Position: 0, Duration: 200 * time.Second})
	if len(writes) != 1 {
		t.Fatalf("expected first progress write, got %v", writes)
	}
	now = now.Add(9 * time.Second)
	engine.emit(player.Snapshot{Playing: true, Position: 9 * time.Second, Duration: 200 * time.Second})
	if len(writes) != 1 {
		t.Fatalf("progress should be throttled before 10s: %v", writes)
	}
	now = now.Add(2 * time.Second)
	engine.emit(player.Snapshot{Playing: true, Position: 11 * time.Second, Duration: 200 * time.Second})
	if len(writes) != 2 {
		t.Fatalf("progress should be written after 10s: %v", writes)
	}

	// Pause and seek force progress writes.
	if err := store.Toggle(ctx); err != nil {
		t.Fatal(err)
	}
	if engine.pauseCalls != 1 || len(writes) != 3 {
		t.Fatalf("pause should force progress write: pause=%d writes=%v", engine.pauseCalls, writes)
	}
	if err := store.SeekTo(ctx, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if engine.seekCalls != 1 || len(writes) != 4 {
		t.Fatalf("seek should force progress write: seek=%d writes=%v", engine.seekCalls, writes)
	}
	if err := store.Toggle(ctx); err != nil {
		t.Fatal(err)
	}
	if engine.playCalls != 2 {
		t.Fatalf("resume did not call play: %d", engine.playCalls)
	}

	// Next advances to tail and must NOT wrap.
	if err := store.Next(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.Next(ctx); err != nil {
		t.Fatal(err)
	}
	if st := store.State(); st.Index != 2 || len(engine.opens) != 3 {
		t.Fatalf("should be at tail: %+v opens=%v", st, engine.opens)
	}
	if err := store.Next(ctx); err != nil {
		t.Fatal(err)
	}
	st := store.State()
	if st.Index != 2 || !st.Snapshot.Completed || st.Snapshot.Playing {
		t.Fatalf("next at tail must stop without wrap: %+v", st)
	}

	// Previous steps back; at head it must NOT retreat to tail.
	if err := store.Previous(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.Previous(ctx); err != nil {
		t.Fatal(err)
	}
	if st := store.State(); st.Index != 0 {
		t.Fatalf("expected index 0, got %d", st.Index)
	}
	beforeSeek := engine.seekCalls
	if err := store.Previous(ctx); err != nil {
		t.Fatal(err)
	}
	if st := store.State(); st.Index != 0 || engine.seekCalls != beforeSeek+1 || len(engine.opens) != 5 {
		t.Fatalf("previous at head must not wrap: st=%+v seek=%d opens=%d", st, engine.seekCalls, len(engine.opens))
	}

	if err := store.Dispose(); err != nil || engine.disposeCalls != 1 {
		t.Fatalf("Dispose: %v, disposeCalls=%d", err, engine.disposeCalls)
	}
}

func TestPlaybackErrorClassification(t *testing.T) {
	ctx := context.Background()
	authErr := client.NewAPIErrorWithCode(client.KindAuthentication, "auth", 35002)
	store := player.NewStore(player.Options{
		Resolver:      fakeResolver{err: authErr},
		EngineFactory: func() player.Engine { return &fakeEngine{} },
	})
	if err := store.PlaySong(ctx, makeSong("1", "晴天"), 0); err == nil {
		t.Fatal("expected authentication error")
	}
	if got := store.State().Error; got != "请先登录酷狗账号后播放" {
		t.Fatalf("authentication message = %q", got)
	}

	businessErr := client.NewAPIErrorWithCode(client.KindBusiness, "denied", 35002)
	store2 := player.NewStore(player.Options{
		Resolver:      fakeResolver{err: businessErr},
		EngineFactory: func() player.Engine { return &fakeEngine{} },
	})
	_ = store2.PlaySong(ctx, makeSong("1", "晴天"), 0)
	if got := store2.State().Error; !strings.Contains(got, "该曲目暂不可播") || !strings.Contains(got, "35002") {
		t.Fatalf("business message = %q", got)
	}

	store3 := player.NewStore(player.Options{Resolver: fakeResolver{}})
	_ = store3.PlaySong(ctx, makeSong("1", "晴天"), 0)
	if got := store3.State().Error; got != "播放未配置" {
		t.Fatalf("missing engine message = %q", got)
	}
}

func TestPlayModeAndVolume(t *testing.T) {
	ctx := context.Background()
	engine := &fakeEngine{}
	store := player.NewStore(player.Options{
		Resolver:      fakeResolver{},
		EngineFactory: func() player.Engine { return engine },
	})
	store.SetPlayMode(player.PlayModeRepeatOne)
	store.CyclePlayMode()
	if got := store.State().PlayMode; got != player.PlayModeShuffle {
		t.Fatalf("cycle mode = %q", got)
	}
	if err := store.SetPlaybackSpeed(ctx, 3.0); err != nil || store.State().PlaybackSpeed != 2.0 {
		t.Fatalf("speed clamp = %v, %v", store.State().PlaybackSpeed, err)
	}
	// Engine is created lazily; speed is applied on creation.
	if err := store.PlaySong(ctx, makeSong("1", "晴天"), 0); err != nil {
		t.Fatal(err)
	}
	if engine.speed != 2.0 {
		t.Fatalf("lazy engine speed = %v, want 2.0", engine.speed)
	}
	if err := store.AdjustVolume(ctx, 0.5); err != nil || engine.volume != 1.0 {
		t.Fatalf("volume clamp = %v, %v", engine.volume, err)
	}
	if err := store.ToggleMute(ctx); err != nil || engine.volume != 0 || !store.State().Muted {
		t.Fatalf("mute = %v, %+v", err, store.State())
	}
	if err := store.ToggleMute(ctx); err != nil || engine.volume != 1.0 || store.State().Muted {
		t.Fatalf("unmute = %v, %+v", err, store.State())
	}
}
