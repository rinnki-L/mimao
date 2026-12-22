package core

import (
	"context"
	"testing"
	"time"
)

func TestStoreSettingsAndProjection(t *testing.T) {
	s, err := OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if _, ok, err := s.GetSetting("theme"); err != nil || ok {
		t.Fatalf("unexpected initial setting: ok=%v err=%v", ok, err)
	}
	if err := s.SetSetting("theme", "violet"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := s.GetSetting("theme"); err != nil || !ok || v != "violet" {
		t.Fatalf("theme = %q, %v, %v", v, ok, err)
	}
	if err := s.SetSetting("theme", "green"); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := s.GetSetting("theme"); v != "green" {
		t.Fatalf("theme not updated: %q", v)
	}

	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)
	ref := MediaRef{
		ID: "c1", MediaType: MediaComic, SourceName: "bilimanga",
		Title: "示例漫画", CoverURL: "https://example.invalid/c.png",
		LastOpenedAt: now, CreatedAt: now, ProgressText: "第 2 话", Starred: true,
		Payload: `{"chapterId":"ep2"}`,
	}
	if err := s.SyncMediaEntry(ctx, ref); err != nil {
		t.Fatal(err)
	}
	ref.Title = "示例漫画（改名）"
	ref.ProgressText = "第 3 话"
	if err := s.SyncMediaEntry(ctx, ref); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListMediaEntries(ctx, MediaComic)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("want 1 entry, got %d", len(got))
	}
	if got[0].Title != "示例漫画（改名）" || got[0].ProgressText != "第 3 话" || !got[0].Starred {
		t.Fatalf("unexpected projection: %+v", got[0])
	}
	if err := s.DeleteMediaEntry(ctx, "c1", MediaComic, "bilimanga"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.ListMediaEntries(ctx, MediaComic)
	if len(got) != 0 {
		t.Fatalf("entry not deleted: %+v", got)
	}
}
