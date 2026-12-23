package comicui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/comic/cbz"
	"github.com/rinnki-L/mimao/internal/comic/data"
	"github.com/rinnki-L/mimao/internal/comic/engine"
	"github.com/rinnki-L/mimao/internal/comic/request"
	"github.com/rinnki-L/mimao/internal/core"
)

func (p *Page) confirmUnfavorite(ref data.Ref, title string, svc ui.Services) func() {
	return func() {
		p.mu.Lock()
		p.confirm = &confirmState{
			title:  "取消收藏「" + title + "」？",
			detail: "会从收藏列表移除，阅读历史与进度仍保留。",
			action: func() { p.removeFavorite(ref, svc) },
		}
		p.mu.Unlock()
	}
}

func (p *Page) confirmRemoveHistory(ref data.Ref, title string, svc ui.Services) func() {
	return func() {
		p.mu.Lock()
		p.confirm = &confirmState{
			title:  "删除「" + title + "」的阅读记录？",
			detail: "会移除该作品的阅读进度记录并同步统一书架投影，收藏不受影响。",
			action: func() { p.removeHistory(ref, svc) },
		}
		p.mu.Unlock()
	}
}

// --- Actions ---------------------------------------------------------------

func (p *Page) openDetailFromHit(hit searchHit, svc ui.Services) {
	p.openDetail(data.Ref{ID: hit.ID, SourceName: hit.SourceKey},
		hit.SourceKey, hit.ID, hit.Title, hit.Cover, false, svc)
}

func (p *Page) openDetailRef(ref data.Ref, title, cover, chapterID string, svc ui.Services) {
	p.openDetail(ref, ref.SourceName, ref.ID, title, cover, false, svc)
}

func (p *Page) openLocalDetail(loc data.LocalComic, svc ui.Services) {
	p.openDetail(loc.Ref, data.LocalSource, loc.Ref.ID, loc.Title, loc.CoverPath, true, svc)
}

func (p *Page) openDetail(ref data.Ref, sourceKey, comicID, title, cover string, isLocal bool, svc ui.Services) {
	m := p.m
	p.mu.Lock()
	p.detailRef = ref
	p.detailSourceKey = sourceKey
	p.detailComicID = comicID
	p.detailTitle = title
	p.detailCover = cover
	p.detailLocal = isLocal
	p.detail = nil
	p.detailErr = ""
	p.detailFav = false
	p.detailProgress = nil
	p.detailCoverSrc = nil
	p.detailManifest = nil
	p.screen = screenDetail
	p.confirm = nil
	p.status = "正在加载「" + title + "」详情…"
	p.bumpJobLocked()
	p.deferAction(func() {
		p.runJob(svc, func(ctx context.Context) jobResult {
			_ = m.openCorrectsProjection(ctx, ref)
			fav, _ := m.collect().IsCollected(ctx, ref)
			prog, _ := m.history().Latest(ctx, ref)
			res := jobResult{kind: jobDetail, detailFav: fav, progress: prog}
			if isLocal {
				manifest, err := loadLocalManifest(ref.ID, m.dataDir())
				if err != nil {
					res.err = "读取本地漫画清单失败：" + err.Error()
					return res
				}
				res.manifest = manifest
				detail := &engine.Detail{Title: title, Cover: cover, Description: manifest.Description}
				for _, ch := range manifest.Chapters {
					detail.Chapters = append(detail.Chapters, engine.Chapter{ID: ch.ID, Title: ch.Title})
				}
				res.detail = detail
				res.coverSrc = decodeLocalImage(manifest, cover)
				return res
			}
			dr := m.engine().Detail(ctx, sourceKey, comicID)
			if len(dr.Items) > 0 {
				res.detail = &dr.Items[0]
			}
			if len(dr.Diagnostics) > 0 {
				res.err = strings.Join(dr.Diagnostics, "；")
			}
			res.coverSrc = decodeRemoteImage(ctx, m, cover, nil)
			return res
		})
	})
	p.mu.Unlock()
}

func (p *Page) reloadDetail(svc ui.Services) {
	p.mu.Lock()
	ref, src, id, title, cover := p.detailRef, p.detailSourceKey, p.detailComicID, p.detailTitle, p.detailCover
	isLocal := p.detailLocal
	p.detail = nil
	p.detailErr = ""
	p.mu.Unlock()
	p.openDetail(ref, src, id, title, cover, isLocal, svc)
}

func (p *Page) backToDetail(svc ui.Services) {
	p.mu.Lock()
	p.screen = screenDetail
	p.reader = nil
	p.imageSrc = nil
	p.confirm = nil
	p.status = "已返回详情"
	p.bumpJobLocked()
	p.mu.Unlock()
}

func (p *Page) collectSearchHit(hit searchHit, svc ui.Services) {
	m := p.m
	ref := data.Ref{ID: hit.ID, SourceName: hit.SourceKey}
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.collect().Collect(ctx, ref, hit.Title, hit.Cover, "{}", time.Time{})
		res := p.librarySnapshot(ctx)
		if err != nil {
			res.status = "收藏失败：" + err.Error()
		} else {
			res.status = "已收藏：" + hit.Title
		}
		return res
	})
}

func (p *Page) toggleDetailFavorite(svc ui.Services) {
	m := p.m
	p.mu.Lock()
	ref, title, cover, fav := p.detailRef, p.detailTitle, p.detailCover, p.detailFav
	p.mu.Unlock()
	p.runJob(svc, func(ctx context.Context) jobResult {
		var err error
		if fav {
			err = m.collect().Remove(ctx, ref)
		} else {
			err = m.collect().Collect(ctx, ref, title, cover, "{}", time.Time{})
		}
		out := jobResult{kind: jobDetailFavorite, detailFav: !fav}
		if now, ferr := m.collect().IsCollected(ctx, ref); ferr == nil {
			out.detailFav = now
		}
		if h, herr := m.history().Latest(ctx, ref); herr == nil {
			out.progress = h
		}
		if err != nil {
			out.status = "收藏操作失败：" + err.Error()
		} else if fav {
			out.status = "已取消收藏"
		} else {
			out.status = "已收藏"
		}
		return out
	})
}

func (p *Page) openReader(chapterIndex int, svc ui.Services) {
	m := p.m
	p.mu.Lock()
	det := p.detail
	ref := p.detailRef
	title := p.detailTitle
	cover := p.detailCover
	src := p.detailSourceKey
	comicID := p.detailComicID
	isLocal := p.detailLocal
	if det == nil || len(det.Chapters) == 0 {
		p.status = "详情还没有章节，无法开始阅读"
		p.mu.Unlock()
		return
	}
	if chapterIndex < 0 {
		chapterIndex = 0
		// Resume from authoritative history when its chapter matches.
		if h := p.detailProgress; h != nil {
			for i, ch := range det.Chapters {
				if ch.ID == h.ChapterID {
					chapterIndex = i
					break
				}
			}
		}
	}
	chapters := append([]engine.Chapter(nil), det.Chapters...)
	rec := m.newRecorder(ref, title, cover)
	startPage := 0
	if h := p.detailProgress; h != nil && h.ChapterID == chapters[chapterIndex].ID && h.Page > 0 {
		startPage = h.Page - 1
	}
	p.reader = &readerState{
		ref:          ref,
		sourceKey:    src,
		comicID:      comicID,
		title:        title,
		cover:        cover,
		chapters:     chapters,
		chapterIndex: chapterIndex,
		pageIndex:    startPage,
		recorder:     rec,
		isLocal:      isLocal,
	}
	p.screen = screenReader
	p.imageSrc = nil
	p.imageErr = ""
	p.progressErr = ""
	p.status = "正在加载章节…"
	p.bumpJobLocked()
	p.deferAction(func() { p.startReaderPage(svc) })
	p.mu.Unlock()
}

func (p *Page) startReaderPage(svc ui.Services) {
	m := p.m
	p.mu.Lock()
	if p.screen != screenReader || p.reader == nil {
		p.mu.Unlock()
		return
	}
	r := *p.reader // immutable copy for the goroutine
	ch, ok := r.currentChapter()
	if !ok {
		p.mu.Unlock()
		return
	}
	manifest := p.detailManifest
	p.imageSrc = nil
	p.imageErr = ""
	p.status = fmt.Sprintf("正在加载 %s · 第 %d 页…", ch.Title, r.pageIndex+1)
	p.mu.Unlock()

	p.runJob(svc, func(ctx context.Context) jobResult {
		res := jobResult{kind: jobReaderPage}
		_ = m.openCorrectsProjection(ctx, r.ref)
		var pages []engine.ImageRef
		var diag []string
		if r.isLocal {
			pages = localChapterPages(manifest, ch, m.dataDir())
			if len(pages) == 0 {
				diag = append(diag, "本地章节目录中没有图片")
			}
		} else {
			loaded := m.engine().ImagesWithHeaders(ctx, r.sourceKey, r.comicID, ch.ID)
			pages = loaded.Items
			diag = loaded.Diagnostics
		}
		res.readerPages = pages
		if len(diag) > 0 {
			res.imageErr = strings.Join(diag, "；")
		}
		pageNum := r.pageIndex + 1
		if pageNum < 1 {
			pageNum = 1
		}
		if pageNum > len(pages) {
			pageNum = len(pages)
		}
		if r.recorder != nil && len(pages) > 0 {
			p.readerMu.Lock()
			err := r.recorder.Persist(ctx, data.Progress{
				ChapterID: ch.ID,
				Page:      pageNum,
				PageCount: len(pages),
			})
			p.readerMu.Unlock()
			if err != nil {
				res.progressErr = err.Error()
			}
		}
		if len(pages) > 0 {
			idx := r.pageIndex
			if idx < 0 {
				idx = 0
			}
			if idx >= len(pages) {
				idx = len(pages) - 1
			}
			img := pages[idx]
			src, err := fetchPageImage(ctx, m, img)
			if err != nil {
				res.imageErr = err.Error()
			} else {
				res.imageSrc = src
			}
		}
		favs, err := m.imageFavs().All(ctx)
		if err == nil && len(pages) > 0 && r.pageIndex >= 0 && r.pageIndex < len(pages) {
			url := pages[r.pageIndex].URL
			for _, f := range favs {
				if f.SourceName == r.ref.SourceName && f.ComicID == r.ref.ID &&
					f.ChapterID == ch.ID && f.Page == pageNum && f.ImageURL == url {
					res.imageFavored = true
					break
				}
			}
		}
		return res
	})
}

func (p *Page) stepPage(delta int, svc ui.Services) {
	p.mu.Lock()
	if p.reader == nil {
		p.mu.Unlock()
		return
	}
	next := p.reader.pageIndex + delta
	if next < 0 || next >= len(p.reader.pages) {
		p.mu.Unlock()
		return
	}
	p.reader.pageIndex = next
	p.bumpJobLocked()
	p.deferAction(func() { p.startReaderPage(svc) })
	p.mu.Unlock()
}

func (p *Page) stepChapter(delta int, svc ui.Services) {
	p.mu.Lock()
	if p.reader == nil {
		p.mu.Unlock()
		return
	}
	next := p.reader.chapterIndex + delta
	if next < 0 || next >= len(p.reader.chapters) {
		p.mu.Unlock()
		return
	}
	p.reader.chapterIndex = next
	p.reader.pageIndex = 0
	p.reader.pages = nil
	p.imageSrc = nil
	p.imageErr = ""
	p.bumpJobLocked()
	p.deferAction(func() { p.startReaderPage(svc) })
	p.mu.Unlock()
}

func (p *Page) toggleImageFavorite(svc ui.Services) {
	m := p.m
	p.mu.Lock()
	r := p.reader
	favored := p.imageFavored
	if r == nil {
		p.mu.Unlock()
		return
	}
	ch, ok := r.currentChapter()
	img, hasImg := r.currentPage()
	if !ok || !hasImg {
		p.status = "当前页没有图片可收藏"
		p.mu.Unlock()
		return
	}
	page := r.pageIndex + 1
	comicTitle, chapterTitle, cover, sourceKey, comicID, chapterID := r.title, ch.Title, r.cover, r.ref.SourceName, r.ref.ID, ch.ID
	p.mu.Unlock()
	p.runJob(svc, func(ctx context.Context) jobResult {
		var err error
		if favored {
			err = m.imageFavs().Remove(sourceKey, comicID, chapterID, page)
		} else {
			err = m.imageFavs().Save(data.ImageFavorite{
				SourceName:   sourceKey,
				ComicID:      comicID,
				ChapterID:    chapterID,
				Page:         page,
				ComicTitle:   comicTitle,
				ChapterTitle: chapterTitle,
				ImageURL:     img.URL,
				CoverURL:     cover,
				PageCount:    page,
			})
		}
		out := jobResult{kind: jobImageFavorite, imageFavored: favored}
		if err != nil {
			out.status = "图片收藏失败：" + err.Error()
		} else {
			out.imageFavored = !favored
			if favored {
				out.status = "已取消收藏本页图片"
			} else {
				out.status = "已收藏本页图片"
			}
		}
		return out
	})
}

func (p *Page) removeImageFavorite(fav data.ImageFavorite, svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.imageFavs().Remove(fav.SourceName, fav.ComicID, fav.ChapterID, fav.Page)
		res := p.librarySnapshot(ctx)
		if err != nil {
			res.status = "删除图片收藏失败：" + err.Error()
		} else {
			res.status = "已删除图片收藏"
		}
		return res
	})
}

func (p *Page) selectCategoryItem(item engine.CategoryItem, svc ui.Services) {
	m := p.m
	p.mu.Lock()
	p.catSelected = &item
	p.catComics = nil
	p.catErr = ""
	key := p.currentBrowseKeyLocked()
	p.bumpJobLocked()
	p.deferAction(func() {
		p.runJob(svc, func(ctx context.Context) jobResult {
			res := m.engine().CategoryComics(ctx, key, item, 1)
			out := jobResult{kind: jobCategoryComics}
			for _, g := range res.Items {
				out.catComics = append(out.catComics, g.Comics...)
			}
			if len(res.Diagnostics) > 0 {
				out.err = strings.Join(res.Diagnostics, "；")
			}
			return out
		})
	})
	p.mu.Unlock()
}

func (p *Page) importSource(svc ui.Services) {
	m := p.m
	p.mu.Lock()
	rawURL := strings.TrimSpace(p.sourceURL)
	if rawURL == "" {
		p.sourceErr = "请先填入源脚本 URL"
		p.status = "源 URL 不能为空"
		p.mu.Unlock()
		return
	}
	p.sourceErr = ""
	p.status = "正在导入源脚本…"
	p.mu.Unlock()
	p.runJob(svc, func(ctx context.Context) jobResult {
		src, err := m.sourceManager().ImportSource(ctx, rawURL)
		sources, lerr := m.sources().List()
		diag := sourceDiagnostics(m, sources)
		out := jobResult{kind: jobSourceImport, sources: sources, sourceDiag: diag}
		if err != nil {
			out.err = err.Error()
			out.status = "源导入失败"
			return out
		}
		out.status = "已导入源：" + src.Key
		_ = lerr
		return out
	})
}

func (p *Page) toggleSourceEnabled(key string, enabled bool, svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.sources().SetEnabled(key, enabled)
		if err == nil {
			err = m.sourceManager().SyncPool()
		}
		sources, lerr := m.sources().List()
		out := jobResult{kind: jobSources, sources: sources, sourceDiag: sourceDiagnostics(m, sources)}
		if lerr != nil {
			out.err = lerr.Error()
		}
		if err != nil {
			out.status = "切换源状态失败：" + err.Error()
		} else if enabled {
			out.status = "已启用源：" + key
		} else {
			out.status = "已禁用源：" + key
		}
		return out
	})
}

func (p *Page) deleteSource(key string, svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.sources().Delete(key)
		if err == nil {
			err = m.sourceManager().SyncPool()
		}
		sources, lerr := m.sources().List()
		out := jobResult{kind: jobSources, sources: sources, sourceDiag: sourceDiagnostics(m, sources)}
		if lerr != nil {
			out.err = lerr.Error()
		}
		if err != nil {
			out.status = "删除源失败：" + err.Error()
		} else {
			out.status = "已删除源：" + key
		}
		return out
	})
}

func (p *Page) syncPool(svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.sourceManager().SyncPool()
		sources, lerr := m.sources().List()
		out := jobResult{kind: jobSources, sources: sources}
		if lerr != nil {
			out.err = lerr.Error()
		}
		if err != nil {
			out.err = "重新对账失败：" + err.Error()
		} else {
			out.status = "源运行时已对账"
		}
		out.sourceDiag = sourceDiagnostics(m, sources)
		return out
	})
}

func (p *Page) importCBZ(svc ui.Services) {
	m := p.m
	p.mu.Lock()
	path := strings.TrimSpace(p.cbzPath)
	if path == "" {
		p.cbzErr = "请填写 .cbz 文件路径"
		p.mu.Unlock()
		return
	}
	p.cbzErr = ""
	p.status = "正在导入 CBZ…"
	p.mu.Unlock()
	p.runJob(svc, func(ctx context.Context) jobResult {
		fail := func(msg string) jobResult {
			res := p.librarySnapshot(ctx)
			res.kind = jobCBZImport
			res.hasSnapshot = true
			res.err = msg
			res.status = "CBZ 导入失败"
			return res
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return fail(err.Error())
		}
		root := filepath.Join(m.dataDir(), "comic_local")
		imported, err := cbz.ImportFile(filepath.Base(path), raw, root)
		if err != nil {
			return fail(err.Error())
		}
		loc := data.LocalComic{
			Ref:        data.Ref{ID: imported.ID, SourceName: data.LocalSource},
			Title:      imported.Title,
			FolderPath: imported.FolderPath,
			CoverPath:  imported.CoverPath,
			PageCount:  imported.PageCount,
			Payload:    imported.ManifestJSON,
		}
		if err := m.local().Import(ctx, loc); err != nil {
			return fail(err.Error())
		}
		res := p.librarySnapshot(ctx)
		res.kind = jobCBZImport
		res.hasSnapshot = true
		res.imported = &loc
		res.status = "CBZ 已导入：" + loc.Title
		return res
	})
}

func (p *Page) removeFavorite(ref data.Ref, svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.collect().Remove(ctx, ref)
		res := p.librarySnapshot(ctx)
		if err != nil {
			res.status = "取消收藏失败：" + err.Error()
		} else {
			res.status = "已取消收藏"
		}
		return res
	})
}

func (p *Page) removeHistory(ref data.Ref, svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.history().Remove(ctx, ref)
		res := p.librarySnapshot(ctx)
		if err != nil {
			res.status = "删除阅读记录失败：" + err.Error()
		} else {
			res.status = "已删除阅读记录"
		}
		return res
	})
}

func (p *Page) clearHistory(svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		err := m.history().Clear(ctx)
		res := p.librarySnapshot(ctx)
		if err != nil {
			res.status = "清空历史失败：" + err.Error()
		} else {
			res.status = "已清空阅读历史"
		}
		return res
	})
}

func (p *Page) clearSearchHistory(svc ui.Services) {
	m := p.m
	p.runJob(svc, func(ctx context.Context) jobResult {
		_, err := m.db().DB().ExecContext(ctx, `DELETE FROM comic_search_term`)
		res := p.librarySnapshot(ctx)
		if err != nil {
			res.status = "清空搜索历史失败：" + err.Error()
		} else {
			res.status = "已清空搜索历史"
		}
		return res
	})
}

// --- Helpers ---------------------------------------------------------------

func sourceDiagnostics(m moduleAccess, sources []engine.SourceScript) map[string][]string {
	diag := make(map[string][]string)
	for _, s := range sources {
		var lines []string
		if initErr := m.pool().TakeInitError(s.Key); initErr != "" {
			lines = append(lines, "初始化错误："+initErr)
		}
		lines = append(lines, m.pool().Diagnostics(s.Key)...)
		if len(lines) > 0 {
			diag[s.Key] = lines
		}
	}
	return diag
}

func loadLocalManifest(comicID, dataDir string) (*cbz.Manifest, error) {
	path := filepath.Join(dataDir, "comic_local", comicID, "manifest.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var manifest cbz.Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, err
	}
	return &manifest, nil
}

func localChapterPages(manifest *cbz.Manifest, ch engine.Chapter, dataDir string) []engine.ImageRef {
	if manifest == nil {
		return nil
	}
	for _, mc := range manifest.Chapters {
		if mc.ID != ch.ID {
			continue
		}
		dir := mc.Dir
		if dir == "" {
			dir = mc.ID
		}
		entries, err := os.ReadDir(filepath.Join(dataDir, "comic_local", mc.ID, dir))
		if err != nil {
			return nil
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() && cbz.AllowedExtensions[strings.ToLower(filepath.Ext(e.Name()))] {
				names = append(names, e.Name())
			}
		}
		sort.Slice(names, func(i, j int) bool { return cbz.CompareNatural(names[i], names[j]) < 0 })
		var out []engine.ImageRef
		for _, n := range names {
			out = append(out, engine.ImageRef{URL: filepath.Join(dataDir, "comic_local", mc.ID, dir, n)})
		}
		return out
	}
	return nil
}

func decodeLocalImage(manifest *cbz.Manifest, coverPath string) ui.ImageSource {
	if manifest == nil || coverPath == "" {
		return nil
	}
	raw, err := os.ReadFile(coverPath)
	if err != nil {
		return nil
	}
	bmp, err := ui.DecodeBitmapScaled(raw, 480)
	if err != nil {
		return nil
	}
	return bmp
}

func decodeRemoteImage(ctx context.Context, m moduleAccess, rawURL string, headers map[string]string) ui.ImageSource {
	img := engine.ImageRef{URL: rawURL, Headers: headers}
	src, _ := fetchPageImage(ctx, m, img)
	return src
}

func fetchPageImage(ctx context.Context, m moduleAccess, img engine.ImageRef) (ui.ImageSource, error) {
	raw, err := fetchImageBytes(ctx, m, img)
	if err != nil {
		return nil, err
	}
	return ui.DecodeBitmapScaled(raw, 2048)
}

// fetchImageBytes fetches an image's raw bytes through the module's shared
// cookie-jar client (http/https) or reads it from disk (local files).
func fetchImageBytes(ctx context.Context, m moduleAccess, img engine.ImageRef) ([]byte, error) {
	var raw []byte
	var err error
	if strings.HasPrefix(img.URL, "http://") || strings.HasPrefix(img.URL, "https://") {
		resp, ferr := m.client().Fetch(ctx, img.URL, request.Options{Headers: img.Headers})
		if ferr != nil {
			return nil, ferr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		raw = resp.Body
	} else {
		raw, err = os.ReadFile(img.URL)
		if err != nil {
			return nil, err
		}
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("图片内容为空")
	}
	return raw, nil
}

// coverStore returns the lazily-created cover image cache.
func (p *Page) coverStore() *core.ImageStore {
	p.coversOnce.Do(func() { p.covers = core.NewImageStore() })
	return p.covers
}

// cover resolves a real cover image for url through the off-thread ImageStore.
// It returns the cached bitmap, or nil while a one-time background load runs
// (which calls svc.Invalidate when done). Empty url yields nil so callers keep
// the gradient placeholder.
func (p *Page) cover(c *ui.Context, svc ui.Services, url string) ui.ImageSource {
	if url == "" {
		return nil
	}
	cs := p.coverStore()
	return cs.Cover(url, func() ([]byte, error) {
		return fetchImageBytes(context.Background(), p.m, engine.ImageRef{URL: url})
	}, svc.Invalidate)
}
