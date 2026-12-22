package cbz

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ManifestChapter is one chapter's on-disk description, mirroring the Flutter
// local_comic_manifest used by the downloader and CBZ importer.
type ManifestChapter struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Dir   string `json:"dir"`
	Pages int    `json:"pages"`
}

// Manifest is persisted alongside extracted CBZ pages.
type Manifest struct {
	SourceTitle  string            `json:"sourceTitle"`
	Description  string            `json:"description"`
	Cover        string            `json:"cover"`
	Chapters     []ManifestChapter `json:"chapters"`
	DownloadedAt time.Time         `json:"downloadedAt"`
}

// ImportedComic is what the importer hands to data.LocalService.Import.
type ImportedComic struct {
	ID           string
	Title        string
	Description  string
	FolderPath   string
	CoverPath    string
	PageCount    int
	ManifestJSON string
}

// ComicID derives a stable local comic id from the CBZ file stem. Re-importing
// the same filename refreshes the same comic instead of creating a duplicate.
func ComicID(fileStem string) string {
	sum := sha256.Sum256([]byte("cbz|" + fileStem))
	return "cbz-" + hex.EncodeToString(sum[:8])
}

// ImportFile extracts a CBZ into <rootDir>/<ComicID>/ with one folder per
// chapter (001-<title>/0001.jpg ...) plus cover.<ext> and manifest.json.
func ImportFile(fileName string, data []byte, rootDir string) (*ImportedComic, error) {
	stem := strings.TrimSpace(strings.TrimSuffix(path.Base(fileName), path.Ext(fileName)))
	if stem == "" {
		return nil, &FormatError{"文件名是空的，没法起标题"}
	}
	inspection, err := Inspect(data, stem)
	if err != nil {
		return nil, err
	}
	id := ComicID(stem)
	comicDir := filepath.Join(rootDir, id)
	if err := os.RemoveAll(comicDir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(comicDir, 0o755); err != nil {
		return nil, err
	}
	info := inspection.ComicInfo
	title := stem
	if info != nil {
		if info.Series != "" {
			title = info.Series
		} else if info.Title != "" {
			title = info.Title
		}
	}
	description := ""
	if info != nil {
		description = info.Summary
	}
	manifest := Manifest{
		SourceTitle:  title,
		Description:  description,
		DownloadedAt: time.Now(),
	}
	for i, plan := range inspection.Chapters {
		dirName := fmt.Sprintf("%03d-%s", i+1, safeDirName(plan.Title))
		dir := filepath.Join(comicDir, dirName)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		for j, page := range plan.Pages {
			name := fmt.Sprintf("%04d%s", j+1, page.Extension())
			if err := os.WriteFile(filepath.Join(dir, name), page.Bytes, 0o644); err != nil {
				return nil, err
			}
		}
		manifest.Chapters = append(manifest.Chapters, ManifestChapter{
			ID: dirName, Title: plan.Title, Dir: dirName, Pages: len(plan.Pages),
		})
	}
	var coverPath string
	if cover := inspection.Cover(); cover != nil && len(cover.Bytes) > 0 {
		coverPath = filepath.Join(comicDir, "cover"+cover.Extension())
		if err := os.WriteFile(coverPath, cover.Bytes, 0o644); err != nil {
			return nil, err
		}
		manifest.Cover = filepath.Base(coverPath)
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(comicDir, "manifest.json"), encoded, 0o644); err != nil {
		return nil, err
	}
	return &ImportedComic{
		ID:           id,
		Title:        title,
		Description:  description,
		FolderPath:   comicDir,
		CoverPath:    coverPath,
		PageCount:    inspection.PageCount(),
		ManifestJSON: string(encoded),
	}, nil
}

// ExportDir rebuilds a CBZ archive from an imported comic directory.
func ExportDir(comicDir string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(comicDir, "manifest.json"))
	if err != nil {
		return nil, err
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("cbz: 读取 manifest.json 失败: %w", err)
	}
	var info *ComicInfo
	if manifest.SourceTitle != "" || manifest.Description != "" {
		info = &ComicInfo{Series: manifest.SourceTitle, Summary: manifest.Description}
	}
	coverExt, coverBytes := "", []byte(nil)
	if manifest.Cover != "" {
		if b, err := os.ReadFile(filepath.Join(comicDir, manifest.Cover)); err == nil {
			coverExt = strings.ToLower(path.Ext(manifest.Cover))
			coverBytes = b
		}
	}
	var chapters []BuildChapter
	for _, ch := range manifest.Chapters {
		dir := ch.Dir
		if dir == "" {
			dir = ch.ID
		}
		entries, err := os.ReadDir(filepath.Join(comicDir, dir))
		if err != nil {
			return nil, err
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() && AllowedExtensions[strings.ToLower(path.Ext(e.Name()))] {
				names = append(names, e.Name())
			}
		}
		sort.Slice(names, func(i, j int) bool { return CompareNatural(names[i], names[j]) < 0 })
		for _, name := range names {
			b, err := os.ReadFile(filepath.Join(comicDir, dir, name))
			if err != nil {
				return nil, err
			}
			// A single-chapter comic exports flat at archive root, matching the
			// single-chapter CBZ layout that Inspect classifies as one chapter.
			dirName := dir
			if len(manifest.Chapters) == 1 {
				dirName = ""
			}
			chapters = append(chapters, BuildChapter{DirName: dirName, FileName: name, Bytes: b})
		}
	}
	if len(chapters) == 0 {
		return nil, errors.New("cbz: 本地漫画目录里没有图片")
	}
	return Build(chapters, info, coverExt, coverBytes)
}

func safeDirName(title string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(title) {
		if r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' ||
			r == '<' || r == '>' || r == '|' || r == 0 {
			b.WriteByte('-')
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "chapter"
	}
	if len(out) > 60 {
		out = strings.TrimSpace(out[:60])
	}
	return out
}
