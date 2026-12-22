package data_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/rinnki-L/mimao/internal/comic/data"
	"github.com/rinnki-L/mimao/internal/core"
)

func newDB(t *testing.T) (*data.DB, *core.Store) {
	t.Helper()
	store, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	db, err := data.New(store)
	if err != nil {
		t.Fatal(err)
	}
	return db, store
}

func projectionOf(t *testing.T, store *core.Store, ref data.Ref) core.MediaRef {
	t.Helper()
	list, err := store.ListMediaEntries(context.Background(), core.MediaComic)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range list {
		if r.ID == ref.ID && r.SourceName == ref.SourceName {
			return r
		}
	}
	t.Fatalf("no projection for %+v", ref)
	return core.MediaRef{}
}

func TestDoubleEntryAndProgressCorrection(t *testing.T) {
	db, store := newDB(t)
	ctx := context.Background()
	ref := data.Ref{ID: "c1", SourceName: "bilimanga"}
	collect := data.NewCollectService(db)
	history := data.NewHistoryService(db)
	at := time.UnixMilli(1700000000000)

	// W1: collect writes the authority row + projection.
	if err := collect.Collect(ctx, ref, "示例漫画", "https://example.invalid/c.png", "{}", at); err != nil {
		t.Fatal(err)
	}
	p := projectionOf(t, store, ref)
	if p.Title != "示例漫画" || p.CoverURL != "https://example.invalid/c.png" ||
		!p.Starred || p.ProgressText != data.UnreadText || !p.CreatedAt.Equal(at) {
		t.Fatalf("unexpected W1 projection: %+v", p)
	}

	// W3: the sole ProgressRecorder chain → HistoryService.SaveProgress → projection.
	rec := &data.LibraryProgressRecorder{
		History: history, Ref: ref, Title: "示例漫画", CoverURL: "https://example.invalid/c.png",
		Now: func() time.Time { return at.Add(time.Minute) },
	}
	if err := rec.Persist(ctx, data.Progress{ChapterID: "12", Page: 5, PageCount: 10}); err != nil {
		t.Fatal(err)
	}
	p = projectionOf(t, store, ref)
	if p.ProgressText != "第 12 章 · 第 5 页 · 50%" || !p.Starred ||
		p.CoverURL != "https://example.invalid/c.png" || !p.CreatedAt.Equal(at) ||
		!p.LastOpenedAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("unexpected W3 projection: %+v", p)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(p.Payload), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["chapterId"] != "12" || payload["page"] != float64(5) || payload["pageCount"] != float64(10) {
		t.Fatalf("unexpected payload: %+v", payload)
	}

	// Forked projection (internal ep12/page5 vs stale shelf ep4/page1): Open corrects it.
	if err := store.SyncMediaEntry(ctx, core.MediaRef{
		ID: ref.ID, MediaType: core.MediaComic, SourceName: ref.SourceName,
		Title: "旧标题", ProgressText: "第 4 章 · 第 1 页 · 10%", Starred: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := history.Open(ctx, ref); err != nil {
		t.Fatal(err)
	}
	p = projectionOf(t, store, ref)
	if p.Title != "示例漫画" || p.ProgressText != "第 12 章 · 第 5 页 · 50%" {
		t.Fatalf("open point did not correct projection: %+v", p)
	}

	// W2: uncollect keeps starred=false while history stays authoritative.
	if err := collect.Remove(ctx, ref); err != nil {
		t.Fatal(err)
	}
	p = projectionOf(t, store, ref)
	if p.Starred || p.Title != "示例漫画" || p.ProgressText != "第 12 章 · 第 5 页 · 50%" {
		t.Fatalf("unexpected W2 projection: %+v", p)
	}
	// Remove history: no internal rows remain → projection row deleted.
	if err := history.Remove(ctx, ref); err != nil {
		t.Fatal(err)
	}
	list, _ := store.ListMediaEntries(ctx, core.MediaComic)
	if len(list) != 0 {
		t.Fatalf("ghost projection left behind: %+v", list)
	}
	// Open on an unknown comic must not create a phantom shelf entry.
	if err := history.Open(ctx, data.Ref{ID: "never", SourceName: "x"}); err != nil {
		t.Fatal(err)
	}
	list, _ = store.ListMediaEntries(ctx, core.MediaComic)
	if len(list) != 0 {
		t.Fatalf("phantom entry created: %+v", list)
	}
}

func TestEpisodeURLSingleDecode(t *testing.T) {
	// Literal '%' and '/' and Chinese characters must survive exactly one decode.
	src, cid, ep := "fixture", "漫画/100%", "ep%20literal/100%"
	encoded := data.EncodeEpisodeURL(src, cid, ep)
	got, err := data.ParseEpisodeURL(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if got.SourceKey != src || got.ComicID != cid || got.EpisodeID != ep {
		t.Fatalf("round-trip mismatch: %+v", got)
	}
	// A second decode would turn "%20" into " " and "%li" into an error; ensure
	// our parser does not do that.
	if got.EpisodeID != "ep%20literal/100%" {
		t.Fatalf("double-decoded episode id: %q", got.EpisodeID)
	}
	for _, bad := range []string{"https://example.invalid/a/b/c", "mimao-ep:///only/two", "mimao-ep:///a/b/c/d", "mimao-ep://host/a/b/c"} {
		if _, err := data.ParseEpisodeURL(bad); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestProgressTextAndAuxiliaryTables(t *testing.T) {
	db, store := newDB(t)
	ctx := context.Background()
	if got := data.ComicProgressText("3", 2, 8); got != "第 3 章 · 第 2 页 · 25%" {
		t.Fatalf("progress text = %q", got)
	}
	if got := data.ComicProgressText("ep-special", 0, 8); got != data.UnreadText {
		t.Fatalf("unread text = %q", got)
	}
	if got := data.ComicProgressText("ep-special", 4, 0); got != "ep-special · 看到第 4 页" {
		t.Fatalf("progress text = %q", got)
	}

	// Image favorites are idempotent on {source, comic, chapter, page}.
	favs := data.NewImageFavoriteService(db)
	f := data.ImageFavorite{
		SourceName: "fixture", ComicID: "c1", ChapterID: "ep1", Page: 3,
		ComicTitle: "示例", ImageURL: "https://example.invalid/3.png",
	}
	if err := favs.Save(f); err != nil {
		t.Fatal(err)
	}
	if err := favs.Save(f); err != nil {
		t.Fatal(err)
	}
	all, err := favs.All(ctx)
	if err != nil || len(all) != 1 {
		t.Fatalf("image favorites: %+v %v", all, err)
	}
	if err := favs.Remove("fixture", "c1", "ep1", 3); err != nil {
		t.Fatal(err)
	}

	// Chapter cache.
	cache := data.NewChapterCacheService(db)
	if err := cache.Save(data.ChapterCache{
		CacheKey: "fixture|c1|ep1", Ref: data.Ref{ID: "c1", SourceName: "fixture"},
		ChapterID: "ep1", ImagesJSON: `["https://example.invalid/1.png"]`,
	}); err != nil {
		t.Fatal(err)
	}
	got, err := cache.Find("fixture|c1|ep1")
	if err != nil || got == nil || got.ImagesJSON != `["https://example.invalid/1.png"]` {
		t.Fatalf("chapter cache: %+v %v", got, err)
	}

	// Local comic projection never leaks coverPath into the public cover_url.
	local := data.NewLocalService(db)
	if err := local.Import(ctx, data.LocalComic{
		Ref: data.Ref{ID: "cbz-1"}, Title: "本地漫画", FolderPath: "/tmp/cbz-1",
		CoverPath: "/tmp/cbz-1/cover.png", PageCount: 12,
	}); err != nil {
		t.Fatal(err)
	}
	p := projectionOf(t, store, data.Ref{ID: "cbz-1", SourceName: data.LocalSource})
	if p.CoverURL != "" || p.Title != "本地漫画" || p.Starred {
		t.Fatalf("unexpected local projection: %+v", p)
	}

	// Search history is internal-only and never projected.
	sh := data.NewSearchHistoryService(db)
	if err := sh.Record("海贼"); err != nil {
		t.Fatal(err)
	}
	terms, _ := sh.Recent(10)
	if len(terms) != 1 || terms[0] != "海贼" {
		t.Fatalf("search terms = %v", terms)
	}
	list, _ := store.ListMediaEntries(ctx, core.MediaComic)
	if len(list) != 1 {
		t.Fatalf("search history should not be projected: %+v", list)
	}
}
