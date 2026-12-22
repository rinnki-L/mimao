// Package engine executes Venera community JavaScript comic sources using
// goja and a minimal Venera-compatible bridge (DOM, HTTP, Convert, KV).
package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// Manifest is the metadata header of a Venera source script. Enabled defaults
// to true when absent (backwards compatibility with older sources).
type Manifest struct {
	Key           string `json:"key"`
	Name          string `json:"name"`
	Version       string `json:"version"`
	MinAppVersion string `json:"minAppVersion"`
	URL           string `json:"url"`
	Enabled       bool   `json:"enabled"`
}

// SourceScript is a manifest plus the verbatim script text. We never rewrite
// community source scripts.
type SourceScript struct {
	Manifest
	Script string `json:"script"`
}

var (
	sourceClassRe = regexp.MustCompile(`(?m)^\s*class\s+([a-zA-Z_$][a-zA-Z0-9_$]*)\s+extends\s+ComicSource\b`)
	fieldReCache  sync.Map
)

var errNotSource = errors.New("不是 Venera 源脚本：找不到 extends ComicSource 的类")

// FindSourceClassName returns the class extending ComicSource, if any.
func FindSourceClassName(script string) string {
	m := sourceClassRe.FindStringSubmatch(strings.TrimPrefix(script, "\uFEFF"))
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

func fieldPattern(name string) *regexp.Regexp {
	key := "str:" + name
	if cached, ok := fieldReCache.Load(key); ok {
		return cached.(*regexp.Regexp)
	}
	re := regexp.MustCompile(`(?m)(?:this\.)?\b` + regexp.QuoteMeta(name) + `\s*[:=]\s*["'` + "`" + `]([^"'` + "`" + `]+)["'` + "`" + `]`)
	fieldReCache.Store(key, re)
	return re
}

func boolFieldPattern(name string) *regexp.Regexp {
	key := "bool:" + name
	if cached, ok := fieldReCache.Load(key); ok {
		return cached.(*regexp.Regexp)
	}
	re := regexp.MustCompile(`(?m)(?:this\.)?\b` + regexp.QuoteMeta(name) + `\s*[:=]\s*(true|false)\b`)
	fieldReCache.Store(key, re)
	return re
}

// ParseManifest reads the loose Venera metadata header (key = "x", key: 'x',
// this.key = "x", ...) from script text. enabled missing => true.
func ParseManifest(script string, fallbackKey string) Manifest {
	text := strings.TrimPrefix(script, "\uFEFF")
	get := func(name string) string {
		m := fieldPattern(name).FindStringSubmatch(text)
		if len(m) < 2 {
			return ""
		}
		return strings.TrimSpace(m[1])
	}
	enabled := true
	if m := boolFieldPattern("enabled").FindStringSubmatch(text); len(m) >= 2 {
		enabled = m[1] == "true"
	}
	key := strings.TrimSpace(get("key"))
	if key == "" {
		key = strings.TrimSpace(fallbackKey)
	}
	return Manifest{
		Key:           key,
		Name:          get("name"),
		Version:       get("version"),
		MinAppVersion: get("minAppVersion"),
		URL:           get("url"),
		Enabled:       enabled,
	}
}

// ParseSourceScript validates a single script and returns its manifest.
func ParseSourceScript(script, fallbackKey string) (SourceScript, error) {
	if strings.TrimSpace(script) == "" {
		return SourceScript{}, errors.New("导入内容为空")
	}
	if FindSourceClassName(script) == "" {
		return SourceScript{}, errNotSource
	}
	m := ParseManifest(script, fallbackKey)
	if m.Key == "" {
		return SourceScript{}, errors.New("源缺少 key 字段")
	}
	return SourceScript{Manifest: m, Script: script}, nil
}

// ImportResult is the outcome of a (possibly bulk) source import.
type ImportResult struct {
	Sources        []SourceScript
	Failures       []string
	DuplicateCount int
}

// ParseImport accepts a single Venera script or a JSON array of
// {key, name, script, version, minAppVersion, url, enabled} objects/strings.
func ParseImport(input, fallbackKey string) ImportResult {
	text := strings.TrimSpace(input)
	if text == "" {
		return ImportResult{Failures: []string{"导入内容为空"}}
	}
	var decoded any
	if err := json.Unmarshal([]byte(text), &decoded); err != nil {
		single, err := ParseSourceScript(text, fallbackKey)
		if err != nil {
			return ImportResult{Failures: []string{err.Error()}}
		}
		return ImportResult{Sources: []SourceScript{single}}
	}
	entries, ok := decoded.([]any)
	if !ok {
		entries = []any{decoded}
	}
	byKey := make(map[string]SourceScript)
	var failures []string
	duplicates := 0
	for i, entry := range entries {
		label := fmt.Sprintf("第 %d 条", i+1)
		switch v := entry.(type) {
		case string:
			src, err := ParseSourceScript(v, fmt.Sprintf("source_%d", i+1))
			if err != nil {
				failures = append(failures, label+"："+err.Error())
				continue
			}
			if _, exists := byKey[src.Key]; exists {
				duplicates++
			}
			byKey[src.Key] = src
		case map[string]any:
			script, _ := v["script"].(string)
			fb := strings.TrimSpace(jsonString(v["key"]))
			if fb == "" {
				fb = fmt.Sprintf("source_%d", i+1)
			}
			src, err := ParseSourceScript(script, fb)
			if err != nil {
				failures = append(failures, label+"："+err.Error())
				continue
			}
			if k := jsonString(v["key"]); k != "" {
				src.Key = k
			}
			if n := jsonString(v["name"]); n != "" {
				src.Name = n
			}
			if ver := jsonString(v["version"]); ver != "" {
				src.Version = ver
			}
			if min := jsonString(v["minAppVersion"]); min != "" {
				src.MinAppVersion = min
			}
			if u := jsonString(v["url"]); u != "" {
				src.URL = u
			}
			if e, ok := v["enabled"].(bool); ok {
				src.Enabled = e
			}
			if _, exists := byKey[src.Key]; exists {
				duplicates++
			}
			byKey[src.Key] = src
		default:
			failures = append(failures, label+"不是脚本对象")
		}
	}
	out := make([]SourceScript, 0, len(byKey))
	for _, src := range byKey {
		out = append(out, src)
	}
	return ImportResult{Sources: out, Failures: failures, DuplicateCount: duplicates}
}

func jsonString(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// CompareVersion compares dotted/numeric version segments like the Flutter
// ComicSourceScript.compareVersion (non-numeric segments count as 0).
func CompareVersion(a, b string) int {
	la, lb := versionSegments(a), versionSegments(b)
	n := len(la)
	if len(lb) > n {
		n = len(lb)
	}
	for i := 0; i < n; i++ {
		var x, y int
		if i < len(la) {
			x = la[i]
		}
		if i < len(lb) {
			y = lb[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func versionSegments(v string) []int {
	parts := strings.FieldsFunc(strings.TrimSpace(v), func(r rune) bool {
		return r == '.' || r == '-' || r == '_' || r == '+'
	})
	out := make([]int, 0, len(parts))
	for _, part := range parts {
		n, _ := strconv.Atoi(part)
		out = append(out, n)
	}
	return out
}

var invalidKeyChars = regexp.MustCompile(`[^\w\x{4e00}-\x{9fa5}-]+`)

// DeriveSourceKeyFromURL derives a source key from the URL's basename:
// strip extension, replace illegal characters with '-', trim '-', empty => "source".
// A script's own key field always takes precedence over this value.
func DeriveSourceKeyFromURL(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	file := ""
	if err == nil {
		file = path.Base(parsed.Path)
	}
	if file == "." || file == "/" {
		file = ""
	}
	if dot := strings.LastIndex(file, "."); dot > 0 {
		file = file[:dot]
	}
	key := strings.Trim(invalidKeyChars.ReplaceAllString(file, "-"), "-")
	if key == "" {
		return "source"
	}
	return key
}
