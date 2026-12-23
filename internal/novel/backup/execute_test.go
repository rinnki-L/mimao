package backup_test

import (
	"context"
	"testing"
	"time"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel/backup"
	"github.com/rinnki-L/mimao/internal/novel/data"
	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

func newNovelStore(t *testing.T) (*data.Store, *core.Store) {
	t.Helper()
	coreStore, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = coreStore.Close() })
	st, err := data.New(coreStore)
	if err != nil {
		t.Fatalf("data.New: %v", err)
	}
	return st, coreStore
}

// seedLocal writes a shelf book with progress and a bookmark; it returns the
// matching local backup document and the bookmark used.
func seedLocal(t *testing.T, st *data.Store, now time.Time) (backup.Document, backup.Bookmark) {
	t.Helper()
	ctx := context.Background()
	b1 := models.Summary{ID: "b1", Title: "三体", Author: "刘慈欣", SourceName: models.SourceName}
	if err := st.Collect(ctx, b1, "科幻", "", ""); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if err := st.SaveProgress(ctx, b1.Ref(), "三体", "https://img.test/1.jpg", 5, 100, nil); err != nil {
		t.Fatalf("SaveProgress: %v", err)
	}
	bm := backup.Bookmark{BookID: "b1", SourceKey: "", ChapterIndex: 3, Paragraph: 2, CharOffset: 8,
		BookTitle: "三体", ChapterName: "第三章", Excerpt: "旧书签", CreatedAt: now.Add(-2 * time.Hour)}
	if err := st.UpsertBookmark(ctx, data.Bookmark{BookID: bm.BookID, SourceKey: bm.SourceKey,
		ChapterIndex: bm.ChapterIndex, Paragraph: bm.Paragraph, CharOffset: bm.CharOffset,
		BookTitle: bm.BookTitle, ChapterName: bm.ChapterName, Excerpt: bm.Excerpt, CreatedAt: bm.CreatedAt}); err != nil {
		t.Fatalf("UpsertBookmark: %v", err)
	}

	hist, err := st.History(ctx, b1.Ref())
	if err != nil || hist == nil {
		t.Fatalf("History: %v", err)
	}
	opened := hist.OpenedAt
	local := backup.NewDocument()
	local.Collects = []backup.Collect{{Book: b1, GroupName: "科幻"}}
	local.Histories = []backup.History{{Book: b1, ChapterIndex: hist.ChapterIndex,
		ChapterCount: hist.ChapterCount, ReadCount: hist.ReadCount, OpenedAt: &opened}}
	local.Progress = []backup.Progress{{BookID: "b1", ChapterIndex: hist.ChapterIndex,
		ChapterCount: hist.ChapterCount, ReadCount: hist.ReadCount, UpdatedAt: &opened}}
	local.Bookmarks = []backup.Bookmark{bm}
	return local, bm
}

func TestApplyUndoRoundTrip(t *testing.T) {
	st, _ := newNovelStore(t)
	ctx := context.Background()
	now := time.Now()

	local, oldBookmark := seedLocal(t, st, now)

	src := source.BookSource{Key: source.KeyFor("https://src.test"), Name: "测试源",
		URL: "https://src.test", Enabled: true,
		Raw: map[string]any{"bookSourceUrl": "https://src.test", "bookSourceName": "测试源"}}

	remote := backup.NewDocument()
	remote.DeviceID = "dev-remote"
	remote.Progress = []backup.Progress{{BookID: "b1", ChapterIndex: 12, ChapterCount: 100,
		UpdatedAt: timePtr(now.Add(time.Hour))}}
	remote.Collects = []backup.Collect{{Book: models.Summary{ID: "b2", Title: "球状闪电",
		SourceName: models.SourceName}, GroupName: "科幻"}}
	remote.Bookmarks = []backup.Bookmark{{BookID: "b2", ChapterIndex: 1, Paragraph: 0, CharOffset: 0,
		BookTitle: "球状闪电", ChapterName: "第一章", Excerpt: "新书签", CreatedAt: now}}
	remote.Markings = []backup.Marking{{BookID: "b1", ChapterIndex: 3, Paragraph: 1, StartOffset: 2,
		EndOffset: 6, BookTitle: "三体", StyleJSON: `{"color":"red"}`, Note: "重点", CreatedAt: now, UpdatedAt: now}}
	remote.ReadRecords = []backup.ReadRecord{{DeviceID: "dev-remote", BookID: "b1", ChapterIndex: 5,
		Day: "2026-12-20", Seconds: 600, FirstReadAt: now.Add(-time.Hour), LastReadAt: now}}
	remote.Series = []backup.Series{{Name: "三体宇宙"}}
	remote.SearchKeywords = []string{"三体"}
	remote.Sources = []source.BookSource{src}
	remote.Prefs = map[string]string{"reader_font_size": "20"}
	// Remote tombstone deletes the existing local bookmark.
	remote.Tombstones = []backup.Tombstone{{Kind: backup.TombstoneBookmark, Key: oldBookmark.Key(),
		DeviceID: "dev-remote", DeletedAt: oldBookmark.CreatedAt.Add(time.Hour)}}

	plan := backup.PlanRestore(local, remote, "dev-local", now)
	if len(plan.Ops) == 0 {
		t.Fatal("plan produced no ops")
	}
	journal, err := backup.Apply(ctx, st, plan)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(journal.Entries) != len(plan.Ops) {
		t.Fatalf("journal entries = %d, ops = %d", len(journal.Entries), len(plan.Ops))
	}

	// Verify applied state.
	hist, _ := st.History(ctx, models.Ref{ID: "b1"})
	if hist == nil || hist.ChapterIndex != 12 {
		t.Fatalf("progress not applied: %+v", hist)
	}
	if row, _ := st.ShelfRowFor(ctx, models.Ref{ID: "b2"}); row == nil {
		t.Fatal("collect b2 not applied")
	}
	if bm, _ := st.FindBookmark(ctx, data.Bookmark{BookID: "b2", ChapterIndex: 1}); bm == nil {
		t.Fatal("bookmark b2 not applied")
	}
	if bm, _ := st.FindBookmark(ctx, data.Bookmark{BookID: "b1", ChapterIndex: 3, Paragraph: 2, CharOffset: 8}); bm != nil {
		t.Fatal("old bookmark should have been deleted by tombstone")
	}
	if h, _ := st.FindHighlight(ctx, data.Highlight{BookID: "b1", ChapterIndex: 3, Paragraph: 1, StartOffset: 2, EndOffset: 6}); h == nil {
		t.Fatal("marking not applied")
	}
	if r, _ := st.FindReadRecord(ctx, data.ReadRecord{DeviceID: "dev-remote", BookID: "b1", ChapterIndex: 5, Day: "2026-12-20"}); r == nil || r.Seconds != 600 {
		t.Fatalf("read record not applied: %+v", r)
	}
	if _, ok, _ := st.SeriesCreatedAt(ctx, "三体宇宙"); !ok {
		t.Fatal("series not applied")
	}
	if ok, _ := st.HasSearchKeyword(ctx, "三体"); !ok {
		t.Fatal("keyword not applied")
	}
	if s, _ := st.Source(ctx, src.Key); s == nil {
		t.Fatal("source not applied")
	}
	if v, ok, _ := st.GetSetting("reader_font_size"); !ok || v != "20" {
		t.Fatalf("pref not applied: %q %v", v, ok)
	}
	if ts, _ := st.FindTombstone(ctx, backup.TombstoneBookmark, oldBookmark.Key()); ts == nil {
		t.Fatal("tombstone not inserted")
	}

	// Undo and verify full restoration.
	if err := backup.Undo(ctx, st, journal); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	hist, _ = st.History(ctx, models.Ref{ID: "b1"})
	if hist == nil || hist.ChapterIndex != 5 || hist.ReadCount != 1 {
		t.Fatalf("progress not restored: %+v", hist)
	}
	if row, _ := st.ShelfRowFor(ctx, models.Ref{ID: "b2"}); row != nil {
		t.Fatal("collect b2 should be gone after undo")
	}
	if bm, _ := st.FindBookmark(ctx, data.Bookmark{BookID: "b2", ChapterIndex: 1}); bm != nil {
		t.Fatal("bookmark b2 should be gone after undo")
	}
	if bm, _ := st.FindBookmark(ctx, data.Bookmark{BookID: "b1", ChapterIndex: 3, Paragraph: 2, CharOffset: 8}); bm == nil {
		t.Fatal("old bookmark should be restored after undo")
	}
	if h, _ := st.FindHighlight(ctx, data.Highlight{BookID: "b1", ChapterIndex: 3, Paragraph: 1, StartOffset: 2, EndOffset: 6}); h != nil {
		t.Fatal("marking should be gone after undo")
	}
	if r, _ := st.FindReadRecord(ctx, data.ReadRecord{DeviceID: "dev-remote", BookID: "b1", ChapterIndex: 5, Day: "2026-12-20"}); r != nil {
		t.Fatal("read record should be gone after undo")
	}
	if _, ok, _ := st.SeriesCreatedAt(ctx, "三体宇宙"); ok {
		t.Fatal("series should be gone after undo")
	}
	if ok, _ := st.HasSearchKeyword(ctx, "三体"); ok {
		t.Fatal("keyword should be gone after undo")
	}
	if s, _ := st.Source(ctx, src.Key); s != nil {
		t.Fatal("source should be gone after undo")
	}
	if _, ok, _ := st.GetSetting("reader_font_size"); ok {
		t.Fatal("pref should be removed after undo")
	}
	if ts, _ := st.FindTombstone(ctx, backup.TombstoneBookmark, oldBookmark.Key()); ts != nil {
		t.Fatal("tombstone should be gone after undo")
	}
}

func TestUndoSkipsExternallyChangedRow(t *testing.T) {
	st, _ := newNovelStore(t)
	ctx := context.Background()
	now := time.Now()
	local, _ := seedLocal(t, st, now)

	remote := backup.NewDocument()
	remote.Progress = []backup.Progress{{BookID: "b1", ChapterIndex: 12, ChapterCount: 100,
		UpdatedAt: timePtr(now.Add(time.Hour))}}
	remote.Collects = []backup.Collect{{Book: models.Summary{ID: "b2", Title: "球状闪电",
		SourceName: models.SourceName}}}

	plan := backup.PlanRestore(local, remote, "dev-local", now)
	journal, err := backup.Apply(ctx, st, plan)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	// Simulate another writer changing b1 progress after Apply.
	if err := st.RestoreProgress(ctx, models.Ref{ID: "b1"}, "三体", "", 99, 100, 1, nil, now); err != nil {
		t.Fatalf("external change: %v", err)
	}

	restored, skipped, err := backup.UndoCounts(ctx, st, journal)
	if err != nil {
		t.Fatalf("UndoCounts: %v", err)
	}
	if skipped != 1 {
		t.Fatalf("expected 1 skipped (externally changed) row, got %d (restored=%d)", skipped, restored)
	}
	// The externally changed progress value must survive.
	if hist, _ := st.History(ctx, models.Ref{ID: "b1"}); hist == nil || hist.ChapterIndex != 99 {
		t.Fatalf("externally changed progress should survive undo: %+v", hist)
	}
	// Unrelated insert (b2) is still rolled back.
	if row, _ := st.ShelfRowFor(ctx, models.Ref{ID: "b2"}); row != nil {
		t.Fatal("unrelated collect should still be undone")
	}
}

func timePtr(t time.Time) *time.Time { return &t }
