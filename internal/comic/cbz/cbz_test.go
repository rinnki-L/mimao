package cbz_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/rinnki-L/mimao/internal/comic/cbz"
)

func TestCbzRoundTrip(t *testing.T) {
	info := &cbz.ComicInfo{Series: "测试合集", Title: "第 1 卷", Summary: "离线导入导出测试"}
	cover := []byte("COVER-PNG")
	chapters := []cbz.BuildChapter{
		{DirName: "001-第1话", FileName: "0001.jpg", Bytes: []byte("P1")},
		{DirName: "001-第1话", FileName: "0002.jpg", Bytes: []byte("P2")},
		{DirName: "002-第2话", FileName: "0001.png", Bytes: []byte("P3")},
	}
	original, err := cbz.Build(chapters, info, ".png", cover)
	if err != nil {
		t.Fatal(err)
	}
	inspected, err := cbz.Inspect(original, "fallback")
	if err != nil {
		t.Fatal(err)
	}
	if inspected.ComicInfo == nil || inspected.ComicInfo.Series != "测试合集" ||
		len(inspected.Chapters) != 2 || inspected.PageCount() != 3 {
		t.Fatalf("unexpected inspection: %+v", inspected)
	}
	if inspected.Cover() == nil || !bytes.Equal(inspected.Cover().Bytes, cover) {
		t.Fatalf("cover not detected: %+v", inspected.Cover())
	}
	if inspected.Chapters[0].Pages[0].EntryName != "001-第1话/0001.jpg" ||
		!bytes.Equal(inspected.Chapters[1].Pages[0].Bytes, []byte("P3")) {
		t.Fatalf("unexpected chapters: %+v", inspected.Chapters)
	}

	root := t.TempDir()
	imported, err := cbz.ImportFile("合集.cbz", original, root)
	if err != nil {
		t.Fatal(err)
	}
	if imported.Title != "测试合集" || imported.PageCount != 3 || imported.CoverPath == "" {
		t.Fatalf("unexpected import: %+v", imported)
	}
	var manifest cbz.Manifest
	if err := json.Unmarshal([]byte(imported.ManifestJSON), &manifest); err != nil || len(manifest.Chapters) != 2 {
		t.Fatalf("unexpected manifest: %+v %v", manifest, err)
	}
	// Re-import is idempotent: same stable ID and no duplicated chapter folders.
	again, err := cbz.ImportFile("合集.cbz", original, root)
	if err != nil || again.ID != imported.ID {
		t.Fatalf("re-import not idempotent: %+v %v", again, err)
	}
	exported, err := cbz.ExportDir(imported.FolderPath)
	if err != nil {
		t.Fatal(err)
	}
	reInspect, err := cbz.Inspect(exported, "fallback")
	if err != nil {
		t.Fatal(err)
	}
	if reInspect.ComicInfo == nil || reInspect.ComicInfo.Series != "测试合集" ||
		reInspect.PageCount() != 3 || len(reInspect.Chapters) != 2 {
		t.Fatalf("round-trip mismatch: %+v", reInspect)
	}
	var pages [][]byte
	for _, ch := range reInspect.Chapters {
		for _, p := range ch.Pages {
			pages = append(pages, p.Bytes)
		}
	}
	want := [][]byte{[]byte("P1"), []byte("P2"), []byte("P3")}
	for i := range want {
		if !bytes.Equal(pages[i], want[i]) {
			t.Fatalf("page %d bytes = %q, want %q", i, pages[i], want[i])
		}
	}
}

func TestCbzNaturalOrderCoverAndErrors(t *testing.T) {
	// Cover at root and loose root images must not become chapters when folders exist.
	archive, err := cbz.Build([]cbz.BuildChapter{
		{DirName: "chapter", FileName: "page2.jpg", Bytes: []byte("2")},
		{DirName: "chapter", FileName: "page10.jpg", Bytes: []byte("10")},
		{DirName: "chapter", FileName: "page1.jpg", Bytes: []byte("1")},
	}, nil, ".jpg", []byte("COVER"))
	if err != nil {
		t.Fatal(err)
	}
	insp, err := cbz.Inspect(archive, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(insp.Chapters) != 1 || len(insp.Chapters[0].Pages) != 3 ||
		insp.Chapters[0].Pages[0].EntryName != "chapter/page1.jpg" ||
		insp.Chapters[0].Pages[2].EntryName != "chapter/page10.jpg" {
		t.Fatalf("natural sort failed: %+v", insp.Chapters)
	}
	if insp.PageCount() != 3 || insp.Cover() == nil || string(insp.Cover().Bytes) != "COVER" {
		t.Fatalf("cover/page handling wrong: %+v", insp)
	}
	if cbz.CompareNatural("page2.jpg", "page10.jpg") >= 0 {
		t.Fatal("natural compare broken")
	}
	if _, err := cbz.Inspect([]byte("not a zip"), ""); err == nil {
		t.Fatal("expected format error for bad zip")
	}
	empty, _ := cbz.Build([]cbz.BuildChapter{{FileName: "notes.txt", Bytes: []byte("x")}}, nil, "", nil)
	if _, err := cbz.Inspect(empty, ""); err == nil {
		t.Fatal("expected format error for archive with no images")
	}
}
