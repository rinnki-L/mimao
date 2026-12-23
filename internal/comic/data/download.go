package data

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/rinnki-L/mimao/internal/comic/engine"
)

// DownloadState is the per-chapter download state machine. idle is the resting
// state (never started, or cancelled); running is in-flight; done and error are
// terminal outcomes of one run. A finished chapter may be downloaded again (a
// new run resets it to running). There is no separate "cancelled" state: a
// cancelled run returns to idle and cleans its partial files.
type DownloadState string

const (
	DownloadIdle    DownloadState = "idle"
	DownloadRunning DownloadState = "running"
	DownloadDone    DownloadState = "done"
	DownloadError   DownloadState = "error"
)

// DownloadResult is a snapshot of one chapter download task. Files holds the
// on-disk page filenames (relative to the chapter directory) once done.
type DownloadResult struct {
	ComicID   string
	ChapterID string
	Title     string
	State     DownloadState
	Received  int
	Total     int
	Dir       string
	Files     []string
	Err       string
}

// ComicLocalDownloadService downloads a chapter's image bytes to disk using the
// source engine to resolve image URLs and an injected byte fetcher. It owns no
// project-database state: the layout is
//
//	<DataDir>/comic_downloads/<comicId>/<chapterId>/0001.jpg ...
//
// Both engine lookups and byte fetches are injectable so tests run without any
// network. All task state is guarded by a mutex; runs are synchronous and honour
// context cancellation (which returns the chapter to idle and removes partial
// files).
type ComicLocalDownloadService struct {
	DataDir string

	// FetchImages resolves a chapter's ordered image refs. Production wires this
	// to SourceEngine.ImagesWithHeaders (which also attaches per-image headers).
	FetchImages func(ctx context.Context, sourceKey, comicID, chapterID string) ([]engine.ImageRef, error)
	// FetchBytes fetches one image's raw bytes. Production goes through the
	// cookie-jar-backed WebClient so anti-hotlink headers/cookies are honoured.
	FetchBytes func(ctx context.Context, ref engine.ImageRef) ([]byte, error)

	mu     sync.Mutex
	tasks  map[string]*DownloadResult
	cancel map[string]context.CancelFunc
}

// NewComicLocalDownloadService builds a downloader rooted at dataDir. Callers
// must set FetchImages/FetchBytes (Module does in production, tests inject
// fakes) before calling DownloadChapter.
func NewComicLocalDownloadService(dataDir string) *ComicLocalDownloadService {
	return &ComicLocalDownloadService{
		DataDir: dataDir,
		tasks:   make(map[string]*DownloadResult),
		cancel:  make(map[string]context.CancelFunc),
	}
}

func taskKey(comicID, chapterID string) string { return comicID + "\x00" + chapterID }

// ChapterDir is the on-disk directory for one chapter's pages. Segments are
// sanitised so source IDs containing path separators cannot escape the root.
func (s *ComicLocalDownloadService) ChapterDir(comicID, chapterID string) string {
	return filepath.Join(s.DataDir, "comic_downloads", safePathSegment(comicID), safePathSegment(chapterID))
}

// Status returns a copy of the current task snapshot, or an idle result when the
// chapter has never been downloaded.
func (s *ComicLocalDownloadService) Status(comicID, chapterID string) DownloadResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.tasks[taskKey(comicID, chapterID)]; ok {
		return cloneResult(*t)
	}
	return DownloadResult{ComicID: comicID, ChapterID: chapterID, State: DownloadIdle}
}

// DownloadChapter downloads one chapter synchronously, updating the state
// machine idle→running→done/error. On context cancellation it cleans partial
// files and returns to idle. A non-nil error mirrors a terminal error state.
func (s *ComicLocalDownloadService) DownloadChapter(ctx context.Context, sourceKey, comicID, chapterID, title string) (DownloadResult, error) {
	if strings.TrimSpace(comicID) == "" || strings.TrimSpace(chapterID) == "" {
		return DownloadResult{}, errors.New("comic/data: 下载需要 comicId 与 chapterId")
	}
	if s.FetchImages == nil || s.FetchBytes == nil {
		return DownloadResult{}, errors.New("comic/data: 下载服务未注入取图/取字节实现")
	}
	key := taskKey(comicID, chapterID)
	runCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if prev, ok := s.cancel[key]; ok {
		prev()
	}
	s.cancel[key] = cancel
	s.tasks[key] = &DownloadResult{ComicID: comicID, ChapterID: chapterID, Title: title, State: DownloadRunning}
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.cancel, key)
		s.mu.Unlock()
	}()

	refs, err := s.FetchImages(runCtx, sourceKey, comicID, chapterID)
	if err != nil {
		return s.fail(key, fmt.Errorf("取章节图片失败: %w", err))
	}
	if len(refs) == 0 {
		return s.fail(key, errors.New("本章暂无图片"))
	}

	dir := s.ChapterDir(comicID, chapterID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return s.fail(key, err)
	}
	s.setProgress(key, 0, len(refs), dir)

	files := make([]string, 0, len(refs))
	for i, ref := range refs {
		if err := runCtx.Err(); err != nil {
			s.cancelled(key, dir)
			return DownloadResult{}, err
		}
		data, err := s.FetchBytes(runCtx, ref)
		if err != nil {
			if runCtx.Err() != nil {
				s.cancelled(key, dir)
				return DownloadResult{}, runCtx.Err()
			}
			return s.fail(key, fmt.Errorf("第 %d 页下载失败: %w", i+1, err))
		}
		if len(data) == 0 {
			return s.fail(key, fmt.Errorf("第 %d 页图片为空", i+1))
		}
		name := fmt.Sprintf("%04d%s", i+1, imageExt(ref.URL))
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return s.fail(key, err)
		}
		files = append(files, name)
		s.setProgress(key, i+1, len(refs), dir)
	}

	s.mu.Lock()
	t := s.tasks[key]
	t.State = DownloadDone
	t.Files = files
	t.Received = len(refs)
	t.Total = len(refs)
	result := cloneResult(*t)
	s.mu.Unlock()
	return result, nil
}

// DownloadAll downloads every chapter in order. A cancelled context stops the
// loop early; per-chapter results (including any error) are returned so callers
// can render partial progress.
func (s *ComicLocalDownloadService) DownloadAll(ctx context.Context, sourceKey, comicID string, chapters []engine.Chapter) []DownloadResult {
	results := make([]DownloadResult, 0, len(chapters))
	for _, ch := range chapters {
		if err := ctx.Err(); err != nil {
			break
		}
		res, err := s.DownloadChapter(ctx, sourceKey, comicID, ch.ID, ch.Title)
		if err != nil {
			// DownloadChapter already recorded state; keep a snapshot for the reply.
			if res.State == "" {
				res = s.Status(comicID, ch.ID)
			}
			res.Err = err.Error()
		}
		results = append(results, res)
	}
	return results
}

// Cancel asks any running download for this chapter to stop. Returns true if a
// live run was signalled.
func (s *ComicLocalDownloadService) Cancel(comicID, chapterID string) bool {
	s.mu.Lock()
	cancel, ok := s.cancel[taskKey(comicID, chapterID)]
	s.mu.Unlock()
	if ok {
		cancel()
	}
	return ok
}

func (s *ComicLocalDownloadService) fail(key string, err error) (DownloadResult, error) {
	s.mu.Lock()
	t := s.tasks[key]
	if t == nil {
		t = &DownloadResult{}
		s.tasks[key] = t
	}
	t.State = DownloadError
	t.Err = err.Error()
	result := cloneResult(*t)
	s.mu.Unlock()
	return result, err
}

func (s *ComicLocalDownloadService) cancelled(key, dir string) {
	s.mu.Lock()
	t := s.tasks[key]
	if t == nil {
		t = &DownloadResult{}
		s.tasks[key] = t
	}
	t.State = DownloadIdle
	t.Received = 0
	t.Total = 0
	t.Files = nil
	t.Err = ""
	s.mu.Unlock()
	_ = os.RemoveAll(dir)
}

func (s *ComicLocalDownloadService) setProgress(key string, received, total int, dir string) {
	s.mu.Lock()
	if t := s.tasks[key]; t != nil {
		t.Received = received
		t.Total = total
		t.Dir = dir
	}
	s.mu.Unlock()
}

func cloneResult(r DownloadResult) DownloadResult {
	if r.Files != nil {
		r.Files = append([]string(nil), r.Files...)
	}
	return r
}

// imageExt returns a whitelisted lowercase extension for an image URL, defaulting
// to .jpg for unknown extensions (matching the CBZ page convention).
func imageExt(url string) string {
	path := url
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".avif":
		return ext
	default:
		return ".jpg"
	}
}

// safePathSegment makes a source-provided identifier safe to use as a single
// directory segment: path separators and control characters are replaced.
func safePathSegment(seg string) string {
	seg = strings.TrimSpace(seg)
	var b strings.Builder
	for _, r := range seg {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', 0:
			b.WriteByte('_')
		default:
			if r < 0x20 {
				b.WriteByte('_')
			} else {
				b.WriteRune(r)
			}
		}
	}
	out := strings.Trim(b.String(), ". ")
	if out == "" {
		return "_"
	}
	return out
}
