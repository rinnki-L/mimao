package local

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// FileMissing signals a moved, deleted or unreadable local file. Callers must
// distinguish it from a format error to show "relocate file".
type FileMissing struct {
	Path string
	Err  error
}

func (e *FileMissing) Error() string {
	return fmt.Sprintf("本地文件已不可读：%s", e.Path)
}

func (e *FileMissing) Unwrap() error { return e.Err }

// Bytes is the byte source abstraction shared by real files and memory files.
type Bytes interface {
	Path() string
	Length() (int64, error)
	Read(start int64, length int) ([]byte, error)
	ReadAll() ([]byte, error)
}

// File reads a real file by seeking to each requested range.
type File struct{ path string }

func NewFile(path string) *File { return &File{path: path} }

func (f *File) Path() string { return f.path }

func (f *File) Length() (int64, error) {
	st, err := os.Stat(f.path)
	if err != nil {
		return 0, &FileMissing{Path: f.path, Err: err}
	}
	return st.Size(), nil
}

func (f *File) Read(start int64, length int) ([]byte, error) {
	if length <= 0 {
		return nil, nil
	}
	handle, err := os.Open(f.path)
	if err != nil {
		return nil, &FileMissing{Path: f.path, Err: err}
	}
	defer handle.Close()
	total, err := handle.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, &FileMissing{Path: f.path, Err: err}
	}
	if start >= total {
		return nil, nil
	}
	if _, err := handle.Seek(start, io.SeekStart); err != nil {
		return nil, &FileMissing{Path: f.path, Err: err}
	}
	want := int64(length)
	if remain := total - start; remain < want {
		want = remain
	}
	buf := make([]byte, want)
	n, err := io.ReadFull(handle, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, &FileMissing{Path: f.path, Err: err}
	}
	return buf[:n], nil
}

func (f *File) ReadAll() ([]byte, error) {
	b, err := os.ReadFile(f.path)
	if err != nil {
		return nil, &FileMissing{Path: f.path, Err: err}
	}
	return b, nil
}

// MemoryFile is an in-memory Bytes implementation for tests and previews.
type MemoryFile struct {
	path  string
	bytes []byte
}

func NewMemoryFile(path string, data []byte) *MemoryFile {
	return &MemoryFile{path: path, bytes: data}
}

func MemoryFileText(name, text string) *MemoryFile {
	return &MemoryFile{path: name, bytes: []byte(text)}
}

func (m *MemoryFile) Path() string           { return m.path }
func (m *MemoryFile) Length() (int64, error) { return int64(len(m.bytes)), nil }

func (m *MemoryFile) Read(start int64, length int) ([]byte, error) {
	if length <= 0 || start < 0 || start >= int64(len(m.bytes)) {
		return nil, nil
	}
	end := start + int64(length)
	if end > int64(len(m.bytes)) {
		end = int64(len(m.bytes))
	}
	return m.bytes[start:end], nil
}

func (m *MemoryFile) ReadAll() ([]byte, error) { return m.bytes, nil }

// BookIDFromPath derives a stable ID from the normalized path.
func BookIDFromPath(path string) string {
	normalized := strings.ToLower(filepath.Clean(path))
	sum := sha256.Sum256([]byte(normalized))
	return BookIDPrefix + hex.EncodeToString(sum[:8])
}

// TitleFromPath strips the extension and replaces underscores with spaces.
func TitleFromPath(path string, hint string) string {
	if s := strings.TrimSpace(hint); s != "" {
		return s
	}
	cleaned := strings.TrimPrefix(path, "memory:")
	base := filepath.Base(cleaned)
	ext := filepath.Ext(base)
	return strings.ReplaceAll(strings.TrimSpace(base[:len(base)-len(ext)]), "_", " ")
}
