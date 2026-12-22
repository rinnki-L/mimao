// Package cbz imports and exports CBZ (Comic Book ZIP) archives with natural
// image ordering, ComicInfo.xml metadata and chapter folder layout.
package cbz

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"path"
	"sort"
	"strings"
)

// AllowedExtensions is the set of image extensions recognized as pages.
var AllowedExtensions = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true,
	".webp": true, ".gif": true, ".bmp": true, ".avif": true,
}

// FormatError is returned for invalid CBZ archives. Its message is user-facing.
type FormatError struct{ Message string }

func (e *FormatError) Error() string { return e.Message }

// ComicInfo is the minimal ComicRack ComicInfo.xml subset.
type ComicInfo struct {
	Series  string
	Title   string
	Summary string
}

func ParseComicInfo(data []byte) *ComicInfo {
	type xmlInfo struct {
		Series  string `xml:"Series"`
		Title   string `xml:"Title"`
		Summary string `xml:"Summary"`
	}
	var v xmlInfo
	if err := xml.Unmarshal(data, &v); err != nil {
		return nil
	}
	clean := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	info := &ComicInfo{Series: clean(v.Series), Title: clean(v.Title), Summary: clean(v.Summary)}
	if info.Series == "" && info.Title == "" && info.Summary == "" {
		return nil
	}
	return info
}

func (c ComicInfo) ToXML() ([]byte, error) {
	type xmlInfo struct {
		XMLName xml.Name `xml:"ComicInfo"`
		Series  string   `xml:"Series"`
		Title   string   `xml:"Title"`
		Summary string   `xml:"Summary"`
	}
	data, err := xml.MarshalIndent(xmlInfo{
		Series: c.Series, Title: c.Title, Summary: c.Summary,
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(data, '\n')...), nil
}

// PageEntry is one image inside a CBZ.
type PageEntry struct {
	EntryName string
	Bytes     []byte
}

func (p PageEntry) Extension() string {
	ext := strings.ToLower(path.Ext(p.EntryName))
	if !AllowedExtensions[ext] {
		return ".jpg"
	}
	return ext
}

// ChapterPlan is one chapter detected inside a CBZ.
type ChapterPlan struct {
	Title string
	Pages []PageEntry
}

// Inspection is the result of inspecting a CBZ.
type Inspection struct {
	Chapters        []ChapterPlan
	CoverCandidates []PageEntry
	ComicInfo       *ComicInfo
}

func (i *Inspection) PageCount() int {
	total := 0
	for _, c := range i.Chapters {
		total += len(c.Pages)
	}
	return total
}

// Cover returns the cover candidate (cover.* first), else the first page.
func (i *Inspection) Cover() *PageEntry {
	if len(i.CoverCandidates) > 0 {
		p := i.CoverCandidates[0]
		return &p
	}
	for _, c := range i.Chapters {
		if len(c.Pages) > 0 {
			p := c.Pages[0]
			return &p
		}
	}
	return nil
}

// Inspect opens and classifies a CBZ archive. Bad zip or no images is an error.
func Inspect(data []byte, fallbackTitle string) (*Inspection, error) {
	if len(data) == 0 {
		return nil, &FormatError{"文件是空的，不是有效的 CBZ。"}
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, &FormatError{"不是有效的 CBZ（zip 解不开）：" + err.Error()}
	}
	var rootPages []PageEntry
	folders := make(map[string][]PageEntry)
	var covers []PageEntry
	var info *ComicInfo

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := strings.ReplaceAll(f.Name, `\`, "/")
		name = strings.TrimPrefix(name, "/")
		base := path.Base(name)
		if base == "" || base == "." || strings.HasPrefix(base, ".") {
			continue
		}
		lower := strings.ToLower(name)
		if strings.HasPrefix(lower, "__macosx/") {
			continue
		}
		if strings.EqualFold(base, "comicinfo.xml") {
			if info == nil {
				if rc, err := f.Open(); err == nil {
					raw, _ := io.ReadAll(io.LimitReader(rc, 1<<20))
					_ = rc.Close()
					info = ParseComicInfo(raw)
				}
			}
			continue
		}
		if !AllowedExtensions[strings.ToLower(path.Ext(base))] {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		raw, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			continue
		}
		page := PageEntry{EntryName: name, Bytes: raw}
		if isCoverName(base) {
			covers = append(covers, page)
			continue
		}
		if slash := strings.IndexByte(name, '/'); slash < 0 {
			rootPages = append(rootPages, page)
		} else {
			folder := name[:slash]
			if folder == "" {
				rootPages = append(rootPages, page)
			} else {
				folders[folder] = append(folders[folder], page)
			}
		}
	}
	sort.SliceStable(covers, func(i, j int) bool {
		return CompareNatural(covers[i].EntryName, covers[j].EntryName) < 0
	})
	var chapters []ChapterPlan
	if len(folders) == 0 {
		if len(rootPages) > 0 {
			sortPages(rootPages)
			chapters = append(chapters, ChapterPlan{
				Title: chapterTitle(fallbackTitle, info),
				Pages: rootPages,
			})
		}
	} else {
		// Root-level loose images alongside chapter folders are cover candidates,
		// not an extra chapter (a common community packaging layout).
		covers = append(covers, rootPages...)
		sort.SliceStable(covers, func(i, j int) bool {
			return CompareNatural(covers[i].EntryName, covers[j].EntryName) < 0
		})
		names := make([]string, 0, len(folders))
		for name := range folders {
			names = append(names, name)
		}
		sort.Slice(names, func(i, j int) bool {
			return CompareNatural(names[i], names[j]) < 0
		})
		for _, name := range names {
			pages := folders[name]
			sortPages(pages)
			if len(pages) > 0 {
				chapters = append(chapters, ChapterPlan{Title: name, Pages: pages})
			}
		}
	}
	if len(chapters) == 0 {
		return nil, &FormatError{"CBZ 里没有找到任何图片。"}
	}
	return &Inspection{Chapters: chapters, CoverCandidates: covers, ComicInfo: info}, nil
}

func isCoverName(base string) bool {
	return strings.EqualFold(strings.TrimSuffix(base, path.Ext(base)), "cover")
}

func chapterTitle(fallback string, info *ComicInfo) string {
	if fallback != "" {
		return fallback
	}
	if info != nil {
		if info.Series != "" {
			return info.Series
		}
		return info.Title
	}
	return ""
}

func sortPages(pages []PageEntry) {
	sort.SliceStable(pages, func(i, j int) bool {
		return CompareNatural(pages[i].EntryName, pages[j].EntryName) < 0
	})
}

// BuildChapter describes one image to write into a CBZ.
type BuildChapter struct {
	DirName  string // empty = flat root (single chapter)
	FileName string
	Bytes    []byte
}

// Build packs chapters, an optional ComicInfo.xml and an optional cover into a CBZ.
func Build(chapters []BuildChapter, info *ComicInfo, coverExt string, coverBytes []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if info != nil {
		xmlData, err := info.ToXML()
		if err != nil {
			return nil, err
		}
		w, err := zw.Create("ComicInfo.xml")
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(xmlData); err != nil {
			return nil, err
		}
	}
	if coverExt != "" && len(coverBytes) > 0 {
		if !strings.HasPrefix(coverExt, ".") {
			coverExt = "." + coverExt
		}
		w, err := zw.Create("cover" + strings.ToLower(coverExt))
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(coverBytes); err != nil {
			return nil, err
		}
	}
	for _, ch := range chapters {
		name := strings.TrimPrefix(ch.FileName, "/")
		if ch.DirName != "" {
			name = strings.Trim(ch.DirName, "/") + "/" + name
		}
		w, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(ch.Bytes); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// CompareNatural compares strings so embedded numbers sort numerically
// ("page2.jpg" < "page10.jpg"), mirroring the Flutter local comic comparator.
func CompareNatural(a, b string) int {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		da := a[ia] >= '0' && a[ia] <= '9'
		db := b[ib] >= '0' && b[ib] <= '9'
		if da && db {
			ja, jb := ia, ib
			for ja < len(a) && a[ja] >= '0' && a[ja] <= '9' {
				ja++
			}
			for jb < len(b) && b[jb] >= '0' && b[jb] <= '9' {
				jb++
			}
			na := strings.TrimLeft(a[ia:ja], "0")
			nb := strings.TrimLeft(b[ib:jb], "0")
			if len(na) != len(nb) {
				if len(na) < len(nb) {
					return -1
				}
				return 1
			}
			if na != nb {
				if na < nb {
					return -1
				}
				return 1
			}
			ia, ib = ja, jb
			continue
		}
		if a[ia] != b[ib] {
			if a[ia] < b[ib] {
				return -1
			}
			return 1
		}
		ia++
		ib++
	}
	if ia < len(a) {
		return 1
	}
	if ib < len(b) {
		return -1
	}
	return 0
}
