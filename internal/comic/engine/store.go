package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rinnki-L/mimao/internal/comic/request"
)

// SourceRepository persists source scripts and manifests. Both the file-based
// store below and the SQLite-backed store in data implement it.
type SourceRepository interface {
	List() ([]SourceScript, error)
	Save(SourceScript) error
	Delete(key string) error
}

// FileSourceStore stores one `<encoded-key>.js` per source plus manifest.json,
// matching the Flutter ComicSourceStore layout under `<DataDir>/comic_sources`.
type FileSourceStore struct {
	Dir string
}

const manifestFileName = "manifest.json"

func (s *FileSourceStore) List() ([]SourceScript, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	manifest := make(map[string]Manifest)
	if raw, err := os.ReadFile(filepath.Join(s.Dir, manifestFileName)); err == nil {
		var list []map[string]any
		if json.Unmarshal(raw, &list) == nil {
			for _, entry := range list {
				m := manifestFromMap(entry)
				if m.Key != "" {
					manifest[m.Key] = m
				}
			}
		}
	}
	keys := make([]string, 0, len(manifest))
	for k := range manifest {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []SourceScript
	var failures []string
	indexed := make(map[string]bool, len(keys))
	for _, key := range keys {
		script, err := os.ReadFile(s.scriptPath(key))
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s：清单存在但脚本缺失", key))
			continue
		}
		m := manifest[key]
		out = append(out, SourceScript{Manifest: m, Script: string(script)})
		indexed[key] = true
	}
	// Backwards compatibility: orphan .js files are adopted using their header.
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".js") {
			continue
		}
		key := strings.TrimSuffix(entry.Name(), ".js")
		if indexed[key] {
			continue
		}
		script, err := os.ReadFile(filepath.Join(s.Dir, entry.Name()))
		if err != nil {
			continue
		}
		m := ParseManifest(string(script), key)
		out = append(out, SourceScript{Manifest: m, Script: string(script)})
	}
	_ = failures
	return out, nil
}

func manifestFromMap(entry map[string]any) Manifest {
	m := Manifest{
		Key:           asString(entry["key"]),
		Name:          asString(entry["name"]),
		Version:       asString(entry["version"]),
		MinAppVersion: asString(entry["minAppVersion"]),
		URL:           asString(entry["url"]),
		Enabled:       true,
	}
	if v, ok := entry["enabled"].(bool); ok {
		m.Enabled = v
	}
	return m
}

func (s *FileSourceStore) Save(src SourceScript) error {
	if strings.TrimSpace(src.Key) == "" || strings.TrimSpace(src.Script) == "" {
		return errors.New("源 key/正文不能为空")
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(s.scriptPath(src.Key), []byte(src.Script), 0o644); err != nil {
		return err
	}
	manifest, err := s.readManifest()
	if err != nil {
		return err
	}
	updated := make([]Manifest, 0, len(manifest)+1)
	for _, m := range manifest {
		if m.Key != src.Key {
			updated = append(updated, m)
		}
	}
	updated = append(updated, src.Manifest)
	sort.Slice(updated, func(i, j int) bool { return updated[i].Key < updated[j].Key })
	data, err := json.MarshalIndent(updated, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.Dir, manifestFileName), append(data, '\n'), 0o644)
}

func (s *FileSourceStore) Delete(key string) error {
	if err := os.Remove(s.scriptPath(key)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	manifest, err := s.readManifest()
	if err != nil {
		return err
	}
	updated := make([]Manifest, 0, len(manifest))
	for _, m := range manifest {
		if m.Key != key {
			updated = append(updated, m)
		}
	}
	if len(updated) == len(manifest) {
		return nil
	}
	data, err := json.MarshalIndent(updated, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.Dir, manifestFileName), append(data, '\n'), 0o644)
}

func (s *FileSourceStore) readManifest() ([]Manifest, error) {
	raw, err := os.ReadFile(filepath.Join(s.Dir, manifestFileName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Manifest
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func (s *FileSourceStore) scriptPath(key string) string {
	encoded := urlPathEscape(key)
	return filepath.Join(s.Dir, encoded+".js")
}

// urlPathEscape encodes a key as a single filename component, mirroring
// Uri.encodeComponent + '*' escaping in the Flutter source store.
func urlPathEscape(key string) string {
	const upper = "0123456789ABCDEF"
	var b strings.Builder
	for _, r := range key {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.' || r == '~' {
			b.WriteRune(r)
			continue
		}
		for _, c := range []byte(string(r)) {
			b.WriteByte('%')
			b.WriteByte(upper[c>>4])
			b.WriteByte(upper[c&0x0f])
		}
	}
	out := b.String()
	if out == "." || out == ".." {
		return strings.ReplaceAll(out, ".", "%2E")
	}
	return out
}

// SourceManager coordinates the pool and the persistent repository.
type SourceManager struct {
	Pool   *Pool
	Repo   SourceRepository
	Client request.Client
}

// Reload loads all persisted sources and registers them in the pool. A broken
// script does not prevent other sources from loading; its failure is returned.
func (m *SourceManager) Reload() ([]SourceScript, []string) {
	sources, err := m.Repo.List()
	if err != nil {
		return nil, []string{"读取源仓库失败：" + err.Error()}
	}
	var failures []string
	for _, src := range sources {
		if err := m.Pool.Register(src.Key, src.Script); err != nil {
			failures = append(failures, fmt.Sprintf("%s：脚本注册失败（%v）", src.Key, err))
		}
	}
	return sources, failures
}

// SyncPool reconciles the pool with the repository without any network access.
func (m *SourceManager) SyncPool() error {
	sources, err := m.Repo.List()
	if err != nil {
		return err
	}
	keep := make(map[string]bool, len(sources))
	for _, src := range sources {
		keep[src.Key] = true
		if m.Pool.Contains(src.Key) {
			continue
		}
		if err := m.Pool.Register(src.Key, src.Script); err != nil {
			return fmt.Errorf("%s：%w", src.Key, err)
		}
	}
	for _, key := range m.Pool.Keys() {
		if !keep[key] {
			m.Pool.Dispose(key)
		}
	}
	return nil
}

// ImportSource executes the Flutter order exactly: fetch → parse →
// pool.register → repo.save. The import URL always overrides the script's own
// `url` field; a script's `key` takes precedence over the URL-derived key.
// On repository failure the pool entry is rolled back.
func (m *SourceManager) ImportSource(ctx context.Context, rawURL string) (SourceScript, error) {
	trimmed := strings.TrimSpace(rawURL)
	if _, err := request.ParseAbsoluteURL(trimmed); err != nil {
		return SourceScript{}, err
	}
	resp, err := m.Client.Fetch(ctx, trimmed, request.Options{})
	if err != nil {
		return SourceScript{}, fmt.Errorf("下载源脚本失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SourceScript{}, fmt.Errorf("下载源脚本失败：HTTP %d", resp.StatusCode)
	}
	if strings.TrimSpace(resp.Text()) == "" {
		return SourceScript{}, errors.New("源脚本内容为空")
	}
	parsed, err := ParseSourceScript(resp.Text(), DeriveSourceKeyFromURL(trimmed))
	if err != nil {
		return SourceScript{}, err
	}
	parsed.URL = trimmed
	// Re-importing an existing source keeps the user's enabled choice.
	if existing, err := m.Repo.List(); err == nil {
		for _, s := range existing {
			if s.Key == parsed.Key {
				parsed.Enabled = s.Enabled
				break
			}
		}
	}
	if err := m.Pool.Register(parsed.Key, parsed.Script); err != nil {
		return SourceScript{}, fmt.Errorf("%s：脚本无法注册（%w）", parsed.Key, err)
	}
	if err := m.Repo.Save(parsed); err != nil {
		m.Pool.Dispose(parsed.Key)
		return SourceScript{}, err
	}
	return parsed, nil
}
