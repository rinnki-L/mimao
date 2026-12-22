package comic_test

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rinnki-L/mimao/internal/comic"
	"github.com/rinnki-L/mimao/internal/comic/data"
	"github.com/rinnki-L/mimao/internal/core"
)

type fixtureTransport struct{ script string }

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body, ct string
	switch {
	case req.URL.Path == "/sources/fixture.js":
		body, ct = f.script, "application/javascript"
	case req.URL.Path == "/search":
		body = `<ul><li class="comic" data-id="c1"><a class="title">测试漫画</a><img src="https://fixture.invalid/c1.png"></li></ul>`
		ct = "text/html; charset=utf-8"
	case req.URL.Path == "/detail/c1":
		body = `{"title":"测试漫画","cover":"https://fixture.invalid/c1.png","chapters":[{"id":"ep1","title":"第1话"},{"id":"ep2","title":"第2话"}]}`
		ct = "application/json"
	case req.URL.Path == "/images/c1/ep1":
		body = `{"images":["https://fixture.invalid/1.png","https://fixture.invalid/2.png"]}`
		ct = "application/json"
	default:
		return &http.Response{
			StatusCode: 404, Header: http.Header{},
			Body: io.NopCloser(strings.NewReader("missing")), Request: req,
		}, nil
	}
	return &http.Response{
		StatusCode: 200, Header: http.Header{"Content-Type": []string{ct}},
		Body: io.NopCloser(strings.NewReader(body)), Request: req,
	}, nil
}

func TestModulePipelineEndToEnd(t *testing.T) {
	script, err := os.ReadFile("engine/testdata/fixture_source.js")
	if err != nil {
		t.Fatal(err)
	}
	store, err := core.OpenStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	m := comic.NewModule()
	if m.ID() != "comic" || m.Name() != "漫画" {
		t.Fatalf("unexpected module identity: %s %s", m.ID(), m.Name())
	}
	httpClient := &http.Client{Transport: fixtureTransport{script: string(script)}}
	if err := m.Init(core.Deps{Store: store, HTTP: httpClient, DataDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// URL import: fetch → parse → pool.register → store.save, key from script.
	src, err := m.SourceManager.ImportSource(ctx, "https://scripts.invalid/sources/fixture.js")
	if err != nil {
		t.Fatal(err)
	}
	if src.Key != "fixture" || !m.Pool.Contains("fixture") {
		t.Fatalf("source not registered: %+v", src.Manifest)
	}

	// Search → detail → chapter URL → images through the real goja engine.
	found := m.Engine.Search(ctx, "fixture", "测试", 1, nil)
	if len(found.Diagnostics) != 0 || len(found.Items) != 1 {
		t.Fatalf("search: %+v", found)
	}
	item := found.Items[0]
	detailRes := m.Engine.Detail(ctx, "fixture", item.ID)
	if len(detailRes.Items) != 1 || len(detailRes.Items[0].Chapters) != 2 {
		t.Fatalf("detail: %+v", detailRes)
	}
	ep := data.EncodeEpisodeURL("fixture", item.ID, detailRes.Items[0].Chapters[0].ID)
	epRef, err := data.ParseEpisodeURL(ep)
	if err != nil || epRef.SourceKey != "fixture" || epRef.EpisodeID != "ep1" {
		t.Fatalf("chapter URL: %+v %v", epRef, err)
	}
	images := m.Engine.Images(ctx, epRef.SourceKey, epRef.ComicID, epRef.EpisodeID)
	if len(images.Diagnostics) != 0 || len(images.Items) != 2 ||
		images.Items[0].URL != "https://fixture.invalid/1.png" {
		t.Fatalf("images: %+v", images)
	}

	// Collect + reader progress → double-entry projection.
	ref := data.Ref{ID: item.ID, SourceName: src.Key}
	if err := m.Collect.Collect(ctx, ref, item.Title, item.Cover, "{}", time.Time{}); err != nil {
		t.Fatal(err)
	}
	rec := m.NewRecorder(ref, item.Title, item.Cover)
	if err := rec.Persist(ctx, data.Progress{
		ChapterID: epRef.EpisodeID, Page: 2, PageCount: len(images.Items),
	}); err != nil {
		t.Fatal(err)
	}
	entries, err := store.ListMediaEntries(ctx, core.MediaComic)
	if err != nil || len(entries) != 1 {
		t.Fatalf("projection: %+v %v", entries, err)
	}
	if entries[0].ProgressText != "ep1 · 第 2 页 · 100%" || !entries[0].Starred {
		t.Fatalf("unexpected shelf entry: %+v", entries[0])
	}

	// Fork the projection and verify the open-point correction.
	if err := store.SyncMediaEntry(ctx, core.MediaRef{
		ID: ref.ID, MediaType: core.MediaComic, SourceName: ref.SourceName,
		Title: "旧标题", ProgressText: "看到第 1 页", Starred: false,
	}); err != nil {
		t.Fatal(err)
	}
	if err := m.OpenCorrectsProjection(ctx, ref); err != nil {
		t.Fatal(err)
	}
	entries, _ = store.ListMediaEntries(ctx, core.MediaComic)
	if entries[0].Title != "测试漫画" || entries[0].ProgressText != "ep1 · 第 2 页 · 100%" ||
		!entries[0].Starred {
		t.Fatalf("open correction failed: %+v", entries[0])
	}

	// Pool reconciliation after deleting the stored source (zero network).
	if err := m.Sources.Delete(src.Key); err != nil {
		t.Fatal(err)
	}
	if err := m.SourceManager.SyncPool(); err != nil {
		t.Fatal(err)
	}
	if m.Pool.Contains(src.Key) {
		t.Fatal("disposed source still in pool")
	}
}
