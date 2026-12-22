package novel_test

import (
	"context"
	"strings"
	"testing"

	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/novel"
	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

// TestProjectionAndSourceCRUD verifies the dual-accounting discipline:
// internal tables are authoritative and core.media_entries is projected in the
// same function as each shelf / progress write.
func TestProjectionAndSourceCRUD(t *testing.T) {
	store, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	mod := &novel.Module{}
	if err := mod.Init(core.Deps{Store: store, HTTP: core.NewHTTPClient(), DataDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if mod.ID() != "novel" || mod.Name() != "小说" {
		t.Fatalf("module identity = %q / %q", mod.ID(), mod.Name())
	}
	ctx := context.Background()
	dataStore := mod.Store

	raw := map[string]any{
		"bookSourceName":  "测试源",
		"bookSourceUrl":   "https://source.test",
		"bookSourceGroup": "玄幻,都市,玄幻",
		"weight":          float64(10),
		"searchUrl":       "/search?q={{key}}",
		"ruleSearch":      map[string]any{"bookList": "li"},
		"ruleToc":         map[string]any{"chapterList": "//div[@class=box_con"}, // unbalanced
	}
	src := source.FromLegado(raw)
	if err := dataStore.UpsertSource(ctx, src); err != nil {
		t.Fatal(err)
	}
	sources, err := dataStore.ListSources(ctx)
	if err != nil || len(sources) != 1 || sources[0].Name != "测试源" || sources[0].Weight() != 10 {
		t.Fatalf("sources = %#v, err=%v", sources, err)
	}
	if len(sources[0].Groups()) != 2 {
		t.Fatalf("groups should dedupe: %#v", sources[0].Groups())
	}
	issues := source.Validate(raw)
	hasTocError := false
	for _, issue := range issues {
		if issue.Field == "ruleToc.chapterList" && issue.IsError() {
			hasTocError = true
		}
	}
	if !hasTocError {
		t.Fatalf("expected unbalanced TOC rule error, got %#v", issues)
	}
	exported, err := source.ExportText(sources, true)
	if err != nil || !strings.Contains(exported, "测试源") || !strings.Contains(exported, `"enabled": true`) {
		t.Fatalf("export = %q, err=%v", exported, err)
	}

	book := models.Summary{ID: "b1", Title: "三体", Author: "刘慈欣", CoverURL: "https://img.test/1.jpg", SourceKey: src.Key}
	if err := dataStore.Collect(ctx, book, "科幻", "", ""); err != nil {
		t.Fatal(err)
	}
	entries, err := store.ListMediaEntries(ctx, core.MediaNovel)
	if err != nil || len(entries) != 1 {
		t.Fatalf("projection entries = %#v, err=%v", entries, err)
	}
	e := entries[0]
	if e.ID != "b1" || e.Title != "三体" || !e.Starred || e.ProgressText != models.UnreadText {
		t.Fatalf("initial projection = %+v", e)
	}
	createdAt := e.CreatedAt

	ref := models.Ref{ID: "b1", SourceKey: src.Key}
	if err := dataStore.SaveProgress(ctx, ref, "三体", "https://img.test/1.jpg", 12, 100, nil); err != nil {
		t.Fatal(err)
	}
	entries, err = store.ListMediaEntries(ctx, core.MediaNovel)
	if err != nil || len(entries) != 1 {
		t.Fatalf("projection after progress = %#v, err=%v", entries, err)
	}
	e = entries[0]
	if e.ProgressText != "看到第 12 章 · 12%" || !e.Starred || !e.CreatedAt.Equal(createdAt) {
		t.Fatalf("projection after progress = %+v", e)
	}
	if !strings.Contains(e.Payload, `"chapterIndex":12`) {
		t.Fatalf("payload missing chapterIndex: %q", e.Payload)
	}

	if err := dataStore.Uncollect(ctx, ref); err != nil {
		t.Fatal(err)
	}
	entries, _ = store.ListMediaEntries(ctx, core.MediaNovel)
	if len(entries) != 1 || entries[0].Starred || entries[0].ProgressText != "看到第 12 章 · 12%" {
		t.Fatalf("uncollect projection = %+v", entries)
	}
}
