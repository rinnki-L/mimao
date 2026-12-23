package core

import (
	"sync"

	"github.com/egoist/mygo/ui"
)

// ImageStore loads cover/avatar pixels off the UI thread and caches the
// decoded bitmaps, so lists can show real network images without blocking a
// frame. Call Cover during a build: it returns the cached image, or nil while
// it starts a one-time background load and calls invalidate when done (to
// request the next frame). Key by URL (or a stable id) so each image loads
// once.
type ImageStore struct {
	mu       sync.Mutex
	cache    map[string]ui.ImageSource
	inflight map[string]bool
}

// NewImageStore returns an empty store.
func NewImageStore() *ImageStore {
	return &ImageStore{cache: map[string]ui.ImageSource{}, inflight: map[string]bool{}}
}

// Cover returns the decoded image for key, or nil if it is not loaded yet.
// On a miss it starts load once in a goroutine and calls invalidate after the
// image is decoded, so the caller redraws once with the real picture.
func (s *ImageStore) Cover(key string, load func() ([]byte, error), invalidate func()) ui.ImageSource {
	if key == "" {
		return nil
	}
	s.mu.Lock()
	if src, ok := s.cache[key]; ok {
		s.mu.Unlock()
		return src
	}
	if s.inflight[key] {
		s.mu.Unlock()
		return nil
	}
	s.inflight[key] = true
	s.mu.Unlock()

	go func() {
		var src ui.ImageSource
		if data, err := load(); err == nil && len(data) > 0 {
			if b, derr := ui.DecodeBitmapScaled(data, 1024); derr == nil {
				src = b
			}
		}
		s.mu.Lock()
		delete(s.inflight, key)
		if src != nil {
			s.cache[key] = src
		}
		s.mu.Unlock()
		if src != nil && invalidate != nil {
			invalidate()
		}
	}()
	return nil
}
