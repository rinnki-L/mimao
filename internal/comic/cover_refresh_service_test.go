package comic_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/rinnki-L/mimao/internal/comic"
	"github.com/rinnki-L/mimao/internal/comic/data"
	"github.com/rinnki-L/mimao/internal/core"
)

func validPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type coverFixture struct {
	store *core.Store
	db    *data.DB
	svc   *comic.ComicCoverRefreshService
}

func newCoverFixture(t *testing.T, ref data.Ref, oldCover string) coverFixture {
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
	ctx := context.Background()
	// A favorite + history row, both carrying the old cover.
	if err := data.NewCollectService(db).Collect(ctx, ref, "示例漫画", oldCover, "{}", time.UnixMilli(1700000000000)); err != nil {
		t.Fatal(err)
	}
	if _, err := data.NewHistoryService(db).SaveProgress(ctx, data.Progress{
		Ref: ref, Title: "示例漫画", CoverURL: oldCover, ChapterID: "1", Page: 3, PageCount: 10,
	}); err != nil {
		t.Fatal(err)
	}
	return coverFixture{store: store, db: db, svc: &comic.ComicCoverRefreshService{DB: db}}
}

func projCover(t *testing.T, store *core.Store, ref data.Ref) string {
	t.Helper()
	list, err := store.ListMediaEntries(context.Background(), core.MediaComic)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range list {
		if r.ID == ref.ID && r.SourceName == ref.SourceName {
			return r.CoverURL
		}
	}
	return ""
}

func TestCoverRefreshUpdated(t *testing.T) {
	ref := data.Ref{ID: "c1", SourceName: "fixture"}
	fx := newCoverFixture(t, ref, "https://old.invalid/old.png")
	// Seed a read-later row so all three tables are exercised.
	if _, err := fx.db.DB().Exec(`INSERT INTO comic_read_later
		(id, source_name, title, cover_url, detail_url, payload, added_at)
		VALUES (?, ?, ?, ?, '', '{}', ?)`,
		ref.ID, ref.SourceName, "示例漫画", "https://old.invalid/old.png", time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	valid := validPNG(t)
	fx.svc.Fetch = func(ctx context.Context, url string) ([]byte, error) { return valid, nil }

	target := "https://new.invalid/new.png"
	outcome, err := fx.svc.Refresh(context.Background(), ref, target)
	if err != nil {
		t.Fatal(err)
	}
	if outcome != comic.CoverRefreshUpdated {
		t.Fatalf("outcome = %q, want updated", outcome)
	}
	if got := projCover(t, fx.store, ref); got != target {
		t.Fatalf("projection cover = %q, want %q", got, target)
	}
	// Verify each internal row was written back.
	for _, table := range []string{"comic_favorites", "comic_history", "comic_read_later"} {
		var cover string
		if err := fx.db.DB().QueryRow(
			"SELECT cover_url FROM "+table+" WHERE id = ? AND source_name = ?", ref.ID, ref.SourceName).Scan(&cover); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		if cover != target {
			t.Fatalf("%s cover = %q, want %q", table, cover, target)
		}
	}
}

func TestCoverRefreshRejectsBadBytes(t *testing.T) {
	ref := data.Ref{ID: "c1", SourceName: "fixture"}
	fx := newCoverFixture(t, ref, "https://old.invalid/old.png")
	fx.svc.Fetch = func(ctx context.Context, url string) ([]byte, error) {
		return []byte("not an image"), nil
	}
	outcome, err := fx.svc.Refresh(context.Background(), ref, "https://new.invalid/new.png")
	if err != nil {
		t.Fatal(err)
	}
	if outcome != comic.CoverRefreshRejected {
		t.Fatalf("outcome = %q, want rejected", outcome)
	}
	if got := projCover(t, fx.store, ref); got != "https://old.invalid/old.png" {
		t.Fatalf("old cover should be kept, got %q", got)
	}
}

func TestCoverRefreshFetchFailureKeepsOld(t *testing.T) {
	ref := data.Ref{ID: "c1", SourceName: "fixture"}
	fx := newCoverFixture(t, ref, "https://old.invalid/old.png")
	fx.svc.Fetch = func(ctx context.Context, url string) ([]byte, error) {
		return nil, errors.New("network down")
	}
	outcome, _ := fx.svc.Refresh(context.Background(), ref, "https://new.invalid/new.png")
	if outcome != comic.CoverRefreshFailed {
		t.Fatalf("outcome = %q, want failed", outcome)
	}
	if got := projCover(t, fx.store, ref); got != "https://old.invalid/old.png" {
		t.Fatalf("old cover should be kept, got %q", got)
	}
}

func TestCoverRefreshSkipsUntrackedAndLocal(t *testing.T) {
	store, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db, err := data.New(store)
	if err != nil {
		t.Fatal(err)
	}
	svc := &comic.ComicCoverRefreshService{
		DB:    db,
		Fetch: func(ctx context.Context, url string) ([]byte, error) { t.Fatal("must not fetch"); return nil, nil },
	}
	// Untracked comic: no rows → skipped, no fetch.
	if outcome, _ := svc.Refresh(context.Background(), data.Ref{ID: "ghost", SourceName: "fixture"}, "https://x/y.png"); outcome != comic.CoverRefreshSkipped {
		t.Fatalf("untracked outcome = %q", outcome)
	}
	// Local source: skipped regardless of rows.
	if outcome, _ := svc.Refresh(context.Background(), data.Ref{ID: "cbz-1", SourceName: data.LocalSource}, "https://x/y.png"); outcome != comic.CoverRefreshSkipped {
		t.Fatalf("local outcome = %q", outcome)
	}
	// Empty URL: skipped.
	if outcome, _ := svc.Refresh(context.Background(), data.Ref{ID: "ghost", SourceName: "fixture"}, "  "); outcome != comic.CoverRefreshSkipped {
		t.Fatalf("empty outcome = %q", outcome)
	}
}

func TestCoverRefreshUnchangedWhenAlreadyTarget(t *testing.T) {
	ref := data.Ref{ID: "c1", SourceName: "fixture"}
	target := "https://old.invalid/old.png"
	fx := newCoverFixture(t, ref, target)
	fx.svc.Fetch = func(ctx context.Context, url string) ([]byte, error) { t.Fatal("must not fetch"); return nil, nil }
	outcome, err := fx.svc.Refresh(context.Background(), ref, target)
	if err != nil {
		t.Fatal(err)
	}
	if outcome != comic.CoverRefreshUnchanged {
		t.Fatalf("outcome = %q, want unchanged", outcome)
	}
}
