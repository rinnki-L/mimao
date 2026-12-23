package data_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rinnki-L/mimao/internal/comic/data"
)

func TestImageCacheKeyStable(t *testing.T) {
	// Same URL must map to the same 16-hex key across calls (disk filename
	// stability); different URLs must differ.
	a := data.ImageCacheKey("https://example.invalid/1.jpg")
	b := data.ImageCacheKey("https://example.invalid/1.jpg")
	if a != b {
		t.Fatalf("key not stable: %q vs %q", a, b)
	}
	if len(a) != 16 {
		t.Fatalf("key should be 16 hex chars, got %q", a)
	}
	if a == data.ImageCacheKey("https://example.invalid/2.jpg") {
		t.Fatal("different URLs collided")
	}
}

func TestMemoryByteStoreRoundTripAndEviction(t *testing.T) {
	s := data.NewMemoryByteStore(2)
	if _, ok := s.Get("missing"); ok {
		t.Fatal("empty store returned a hit")
	}
	if err := s.Put("a", []byte("1")); err != nil {
		t.Fatal(err)
	}
	if err := s.Put("b", []byte("2")); err != nil {
		t.Fatal(err)
	}
	// Access "a" so "b" becomes the oldest entry.
	if _, ok := s.Get("a"); !ok {
		t.Fatal("a not present")
	}
	if err := s.Put("c", []byte("3")); err != nil {
		t.Fatal(err)
	}
	if s.Len() != 2 {
		t.Fatalf("expected 2 entries, got %d", s.Len())
	}
	if _, ok := s.Get("b"); ok {
		t.Fatal("b should have been evicted as LRU")
	}
	if _, ok := s.Get("a"); !ok {
		t.Fatal("a should still be cached")
	}
	if _, ok := s.Get("c"); !ok {
		t.Fatal("c should be cached")
	}
	// Returned bytes must be a copy (mutation cannot corrupt the cache).
	got1, _ := s.Get("a")
	got1[0] = 'X'
	got2, _ := s.Get("a")
	if got2[0] != '1' {
		t.Fatal("cache bytes aliased caller slice")
	}
}

func TestDiskByteStoreRoundTripAndCap(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "comic_images")
	s := data.NewDiskByteStore(dir, 2)
	if _, ok := s.Get("nokey"); ok {
		t.Fatal("miss should be false")
	}
	if err := s.Put("k1", []byte("hello")); err != nil {
		t.Fatal(err)
	}
	got, ok := s.Get("k1")
	if !ok || string(got) != "hello" {
		t.Fatalf("roundtrip failed: %q %v", got, ok)
	}
	if _, err := os.Stat(filepath.Join(dir, "k1")); err != nil {
		t.Fatalf("expected file on disk: %v", err)
	}
	// Over capacity evicts down to the cap.
	for _, k := range []string{"k2", "k3"} {
		if err := s.Put(k, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if n := s.Len(); n != 2 {
		t.Fatalf("expected 2 files after cap, got %d", n)
	}
	// Empty payload is rejected, not silently cached.
	if err := s.Put("empty", nil); err == nil {
		t.Fatal("expected error for empty payload")
	}
}
