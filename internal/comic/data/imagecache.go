package data

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// ImageCache is the byte-store contract used by the comic image pipeline. It is
// deliberately narrow (Get/Put only) so the reader/loader can be handed either a
// disk-backed store in production or an in-memory one in tests without touching
// the network or filesystem.
//
// A cache miss is (nil, false), never an error: corrupt/absent files are treated
// as "not cached" so the caller re-fetches and overwrites.
type ImageCache interface {
	Get(key string) ([]byte, bool)
	Put(key string, data []byte) error
}

// ImageCacheKey derives the stable on-disk key for an image URL. It mirrors the
// Flutter reader cache's FNV-1a (63-bit, masked non-negative) so a URL maps to
// the same 16-hex filename across runs. String.hashCode is deliberately not
// used: it is not stable across processes.
func ImageCacheKey(url string) string {
	var hash uint64 = 0xcbf29ce484222325
	const prime uint64 = 0x100000001b3
	const mask uint64 = 0x7fffffffffffffff
	for i := 0; i < len(url); i++ {
		hash = ((hash ^ uint64(url[i])) * prime) & mask
	}
	return fmt.Sprintf("%016x", hash)
}

// DiskByteStore is the production ImageCache: one file per key under Dir,
// bounded by MaxEntries (oldest by modification time evicted first). It is safe
// for concurrent use.
type DiskByteStore struct {
	Dir        string
	MaxEntries int

	mu      sync.Mutex
	count   int
	counted bool
}

// NewDiskByteStore builds a disk cache rooted at dir. A non-positive maxEntries
// falls back to 200, matching the Flutter disk cache default.
func NewDiskByteStore(dir string, maxEntries int) *DiskByteStore {
	if maxEntries <= 0 {
		maxEntries = 200
	}
	return &DiskByteStore{Dir: dir, MaxEntries: maxEntries}
}

func (s *DiskByteStore) file(key string) string { return filepath.Join(s.Dir, key) }

// Get returns the bytes for key. Missing/corrupt files read as a clean miss.
func (s *DiskByteStore) Get(key string) ([]byte, bool) {
	if key == "" {
		return nil, false
	}
	data, err := os.ReadFile(s.file(key))
	if err != nil || len(data) == 0 {
		return nil, false
	}
	// Touch mtime so LRU-ish eviction keeps recently read entries.
	now := time.Now()
	_ = os.Chtimes(s.file(key), now, now)
	return data, true
}

// Put writes bytes for key and evicts the oldest entries when over capacity.
func (s *DiskByteStore) Put(key string, data []byte) error {
	if key == "" {
		return errors.New("comic/data: 图片缓存键不能为空")
	}
	if len(data) == 0 {
		return errors.New("comic/data: 图片字节为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	existed := fileExists(s.file(key))
	// No fsync: an image cache may lose one file on power loss; the read side
	// treats a truncated file as a miss and refetches.
	if err := os.WriteFile(s.file(key), data, 0o644); err != nil {
		return err
	}
	if !existed {
		if s.counted {
			s.count++
		} else {
			s.count = countFiles(s.Dir)
			s.counted = true
		}
	}
	if s.count > s.MaxEntries {
		s.evictLocked()
	}
	return nil
}

// Remove deletes one cached file, if present.
func (s *DiskByteStore) Remove(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.file(key)); err == nil {
		if s.counted && s.count > 0 {
			s.count--
		}
	}
}

// Len reports the current file count (best-effort; lazily re-scanned).
func (s *DiskByteStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.counted {
		s.count = countFiles(s.Dir)
		s.counted = true
	}
	return s.count
}

func (s *DiskByteStore) evictLocked() {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		s.count = 0
		return
	}
	type fileAge struct {
		name string
		mod  int64
	}
	files := make([]fileAge, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, fileAge{name: e.Name(), mod: info.ModTime().UnixNano()})
	}
	if len(files) <= s.MaxEntries {
		s.count = len(files)
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod < files[j].mod })
	overflow := len(files) - s.MaxEntries
	for _, f := range files[:overflow] {
		_ = os.Remove(filepath.Join(s.Dir, f.name))
	}
	s.count = s.MaxEntries
}

// MemoryByteStore is a bounded, concurrency-safe in-memory ImageCache used in
// tests (and as a deterministic stand-in for the disk store). It evicts in
// insertion/LRU order once over capacity.
type MemoryByteStore struct {
	MaxEntries int

	mu    sync.Mutex
	order []string
	data  map[string][]byte
}

// NewMemoryByteStore builds an in-memory store. A non-positive maxEntries
// defaults to 1000.
func NewMemoryByteStore(maxEntries int) *MemoryByteStore {
	if maxEntries <= 0 {
		maxEntries = 1000
	}
	return &MemoryByteStore{MaxEntries: maxEntries, data: make(map[string][]byte)}
}

func (s *MemoryByteStore) Get(key string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.data[key]
	if !ok {
		return nil, false
	}
	// Move to most-recently-used position (skip if already at the end).
	if !s.touchLocked(key) {
		for i, k := range s.order {
			if k == key {
				s.order = append(s.order[:i], s.order[i+1:]...)
				break
			}
		}
		s.order = append(s.order, key)
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	return cp, true
}

func (s *MemoryByteStore) Put(key string, data []byte) error {
	if key == "" {
		return errors.New("comic/data: 图片缓存键不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]byte, len(data))
	copy(cp, data)
	if _, ok := s.data[key]; ok {
		for i, k := range s.order {
			if k == key {
				s.order = append(s.order[:i], s.order[i+1:]...)
				break
			}
		}
	}
	s.data[key] = cp
	s.order = append(s.order, key)
	for len(s.order) > s.MaxEntries {
		oldest := s.order[0]
		s.order = s.order[1:]
		delete(s.data, oldest)
	}
	return nil
}

func (s *MemoryByteStore) touchLocked(key string) bool {
	return len(s.order) > 0 && s.order[len(s.order)-1] == key
}

// Len reports the number of cached entries.
func (s *MemoryByteStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.data)
}

// Clear empties the store (tests / "clear cache" entry points).
func (s *MemoryByteStore) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.order = nil
	s.data = make(map[string][]byte)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func countFiles(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() {
			n++
		}
	}
	return n
}

// compile-time checks
var (
	_ ImageCache = (*DiskByteStore)(nil)
	_ ImageCache = (*MemoryByteStore)(nil)
)
