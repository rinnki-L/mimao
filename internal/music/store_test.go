package music_test

import (
	"context"
	"testing"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/music"
	"github.com/rinnki-L/mimao/internal/music/models"
)

func TestMusicStoreDualBookkeepingProjection(t *testing.T) {
	coreStore, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer coreStore.Close()
	store, err := music.NewStore(coreStore)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	song := models.Song{
		ID: "998877", Hash: "test-hash-value",
		Title: "晴天", CoverURL: "https://img/240/cover.jpg", AlbumID: "321",
	}
	ref, err := models.MusicRefOf(song)
	if err != nil {
		t.Fatal(err)
	}

	// W1: collect → projection row with starred=true and "尚未播放".
	if err := store.Collect(ctx, song); err != nil {
		t.Fatal(err)
	}
	entries, err := coreStore.ListMediaEntries(ctx, core.MediaMusic)
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %+v, %v", entries, err)
	}
	e := entries[0]
	if e.ID != "998877" || e.Title != "晴天" || e.SourceName != models.KugouSourceName ||
		!e.Starred || e.ProgressText != music.MusicUnplayedText || e.CoverURL != song.CoverURL {
		t.Fatalf("collect projection wrong: %+v", e)
	}
	created := e.CreatedAt

	// W2: play progress → "已听 45%", starred and createdAt preserved.
	if err := store.RecordPlay(ctx, song, 90000, 200000); err != nil {
		t.Fatal(err)
	}
	entries, _ = coreStore.ListMediaEntries(ctx, core.MediaMusic)
	e = entries[0]
	if !e.Starred || e.ProgressText != "已听 45%" || !e.CreatedAt.Equal(created) {
		t.Fatalf("play projection wrong: %+v", e)
	}
	history, err := store.HistoryRow(ctx, ref)
	if err != nil || history == nil || history.PlayCount != 1 || history.PositionMs != 90000 {
		t.Fatalf("history row = %+v, %v", history, err)
	}

	// Explicit progress write (player persistence point) → "已听 25%".
	if err := store.SaveProgress(ctx, ref, 50000, 200000); err != nil {
		t.Fatal(err)
	}
	entries, _ = coreStore.ListMediaEntries(ctx, core.MediaMusic)
	if entries[0].ProgressText != "已听 25%" {
		t.Fatalf("SaveProgress projection = %+v", entries[0])
	}

	// Playlist cache and search terms must not appear in media_entries.
	if err := store.CachePlaylist(ctx, models.UserPlaylist{
		CloudListID: intPtr(200), GlobalID: "gid-200", Title: "我喜欢的音乐", SongCount: intPtr(3),
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordSearchTerm(ctx, "晴天"); err != nil {
		t.Fatal(err)
	}
	cached, err := store.ListCachedPlaylists(ctx)
	if err != nil || len(cached) != 1 || cached[0].Title != "我喜欢的音乐" {
		t.Fatalf("cached playlists = %+v, %v", cached, err)
	}
	entries, _ = coreStore.ListMediaEntries(ctx, core.MediaMusic)
	if len(entries) != 1 {
		t.Fatalf("non-authoritative writes polluted media_entries: %+v", entries)
	}

	// W3: uncollect keeps history row and flips starred to false.
	if err := store.Uncollect(ctx, ref); err != nil {
		t.Fatal(err)
	}
	collect, err := store.CollectRow(ctx, ref)
	if err != nil || collect != nil {
		t.Fatalf("collect row should be gone: %+v, %v", collect, err)
	}
	entries, _ = coreStore.ListMediaEntries(ctx, core.MediaMusic)
	if len(entries) != 1 || entries[0].Starred || entries[0].Title != "晴天" {
		t.Fatalf("uncollect projection wrong: %+v", entries)
	}

	if got := music.MusicProgressText(100, 200); got != "已听 50%" {
		t.Fatalf("progress text = %q", got)
	}
	if got := music.MusicProgressText(50, 0); got != music.MusicPlayedText {
		t.Fatalf("progress text without duration = %q", got)
	}
	if got := music.MusicProgressText(1000, 100); got != "已听 100%" {
		t.Fatalf("progress text clamp = %q", got)
	}
}

func TestModuleInit(t *testing.T) {
	coreStore, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer coreStore.Close()
	m := &music.Module{}
	if m.ID() != "music" || m.Name() != "音乐" {
		t.Fatalf("module identity = %s / %s", m.ID(), m.Name())
	}
	if err := m.Init(core.Deps{Store: coreStore, DataDir: t.TempDir()}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if m.Store == nil || m.API == nil || m.Player == nil || m.Client == nil {
		t.Fatal("module components not wired")
	}
	if err := m.Init(core.Deps{DataDir: t.TempDir()}); err == nil {
		t.Fatal("Init without core store must fail")
	}
}

func intPtr(v int) *int { return &v }
