package data_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rinnki-L/mimao/internal/comic/data"
	"github.com/rinnki-L/mimao/internal/comic/engine"
)

func fakeDownloader(t *testing.T, images map[string][]string, bytes map[string][]byte) *data.ComicLocalDownloadService {
	t.Helper()
	svc := data.NewComicLocalDownloadService(t.TempDir())
	svc.FetchImages = func(ctx context.Context, sourceKey, comicID, chapterID string) ([]engine.ImageRef, error) {
		urls, ok := images[chapterID]
		if !ok {
			return nil, errors.New("no such chapter")
		}
		refs := make([]engine.ImageRef, 0, len(urls))
		for _, u := range urls {
			refs = append(refs, engine.ImageRef{URL: u})
		}
		return refs, nil
	}
	svc.FetchBytes = func(ctx context.Context, ref engine.ImageRef) ([]byte, error) {
		b, ok := bytes[ref.URL]
		if !ok {
			return nil, errors.New("missing bytes for " + ref.URL)
		}
		return b, nil
	}
	return svc
}

func TestDownloadChapterSingleChapter(t *testing.T) {
	svc := fakeDownloader(t,
		map[string][]string{"ep1": {"https://x/a.jpg", "https://x/b.png"}},
		map[string][]byte{
			"https://x/a.jpg": []byte("AAA"),
			"https://x/b.png": []byte("BBB"),
		},
	)
	if got := svc.Status("c1", "ep1").State; got != data.DownloadIdle {
		t.Fatalf("initial state = %q, want idle", got)
	}
	res, err := svc.DownloadChapter(context.Background(), "fixture", "c1", "ep1", "第1话")
	if err != nil {
		t.Fatal(err)
	}
	if res.State != data.DownloadDone || res.Received != 2 || res.Total != 2 {
		t.Fatalf("unexpected result: %+v", res)
	}
	// Files land under <dataDir>/comic_downloads/<comicId>/<chapterId>/ with
	// zero-padded page numbers and the source extension.
	dir := svc.ChapterDir("c1", "ep1")
	for name, want := range map[string]string{"0001.jpg": "AAA", "0002.png": "BBB"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if string(got) != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}
	if svc.Status("c1", "ep1").State != data.DownloadDone {
		t.Fatal("status not persisted as done")
	}
}

func TestDownloadChapterError(t *testing.T) {
	svc := data.NewComicLocalDownloadService(t.TempDir())
	svc.FetchImages = func(ctx context.Context, sourceKey, comicID, chapterID string) ([]engine.ImageRef, error) {
		return []engine.ImageRef{{URL: "https://x/a.jpg"}}, nil
	}
	svc.FetchBytes = func(ctx context.Context, ref engine.ImageRef) ([]byte, error) {
		return nil, errors.New("boom")
	}
	res, err := svc.DownloadChapter(context.Background(), "fixture", "c1", "ep1", "第1话")
	if err == nil {
		t.Fatal("expected error")
	}
	if res.State != data.DownloadError {
		t.Fatalf("state = %q, want error", res.State)
	}
	if svc.Status("c1", "ep1").State != data.DownloadError {
		t.Fatal("status not persisted as error")
	}
}

func TestDownloadChapterCancellationCleansUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	dataDir := t.TempDir()
	svc := data.NewComicLocalDownloadService(dataDir)
	svc.FetchImages = func(ctx context.Context, sourceKey, comicID, chapterID string) ([]engine.ImageRef, error) {
		return []engine.ImageRef{{URL: "https://x/1.jpg"}, {URL: "https://x/2.jpg"}}, nil
	}
	calls := 0
	svc.FetchBytes = func(ctx context.Context, ref engine.ImageRef) ([]byte, error) {
		calls++
		if calls == 2 {
			cancel() // cancel mid-chapter
			return nil, errors.New("cancelled")
		}
		return []byte("ok"), nil
	}
	_, err := svc.DownloadChapter(ctx, "fixture", "c1", "ep1", "第1话")
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	if got := svc.Status("c1", "ep1").State; got != data.DownloadIdle {
		t.Fatalf("state = %q, want idle after cancel", got)
	}
	if _, statErr := os.Stat(svc.ChapterDir("c1", "ep1")); !os.IsNotExist(statErr) {
		t.Fatalf("partial chapter dir should be removed, stat err = %v", statErr)
	}
}

func TestDownloadAllIteratesChapters(t *testing.T) {
	svc := fakeDownloader(t,
		map[string][]string{
			"ep1": {"https://x/1.jpg"},
			"ep2": {"https://x/2.jpg"},
		},
		map[string][]byte{
			"https://x/1.jpg": []byte("1"),
			"https://x/2.jpg": []byte("2"),
		},
	)
	chapters := []engine.Chapter{{ID: "ep1", Title: "第1话"}, {ID: "ep2", Title: "第2话"}}
	results := svc.DownloadAll(context.Background(), "fixture", "c1", chapters)
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	for _, r := range results {
		if r.State != data.DownloadDone {
			t.Fatalf("chapter %s not done: %+v", r.ChapterID, r)
		}
	}
}
