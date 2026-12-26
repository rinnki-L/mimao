package request

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

//go:embed helper/cf_helper.cjs
var cfHelperSource string

// Browser is an optional external fetcher used when a plain Go request is
// rejected (Cloudflare/gatekeeper challenge) or reset (TLS/region blocking).
// A headless Chromium solves the gate and performs the request with real
// browser cookies, then the decoded body is returned as a normal Response.
type Browser interface {
	Fetch(ctx context.Context, rawURL string, opts Options) (*Response, error)
	Close() error
}

// BrowserConfig locates the runtime pieces. Empty fields are auto-detected.
type BrowserConfig struct {
	NodePath       string // node executable
	PlaywrightCore string // directory of the playwright-core module
	ChromePath     string // Chromium/Chrome binary
	Headless       bool
	UserAgent      string
	RequestTimeout time.Duration
}

// BrowserFetcher drives helper/cf_helper.cjs over stdio. It is safe for
// concurrent use (requests are serialized through a single helper process).
// The browser process is started lazily on the first Fetch so ordinary app
// startup never pays for a headless Chromium.
type BrowserFetcher struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	stdin   *os.File
	reader  *bufio.Reader
	node    string
	helper  string // temp path to the extracted helper script
	env     []string
	timeout time.Duration
}

type browserResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	BodyB64 string            `json:"bodyB64"`
	URL     string            `json:"url"`
	Error   string            `json:"error"`
}

// NewBrowserFetcher resolves the runtime and extracts the helper script.
// It returns an error when node / playwright-core / Chromium cannot be found,
// so callers can degrade gracefully instead of failing the module.
func NewBrowserFetcher(cfg BrowserConfig) (*BrowserFetcher, error) {
	node := cfg.NodePath
	if node == "" {
		node, _ = exec.LookPath("node")
	}
	if node == "" {
		return nil, errors.New("浏览器取流：未找到 node")
	}
	pwCore := cfg.PlaywrightCore
	if pwCore == "" {
		pwCore = FindPlaywrightCore()
	}
	if pwCore == "" {
		return nil, errors.New("浏览器取流：未找到 playwright-core")
	}
	chrome := cfg.ChromePath
	if chrome == "" {
		chrome = FindChrome()
	}
	if chrome == "" {
		return nil, errors.New("浏览器取流：未找到 Chromium/Chrome")
	}
	helper, err := writeHelper()
	if err != nil {
		return nil, err
	}
	timeout := cfg.RequestTimeout
	if timeout <= 0 {
		timeout = 45 * time.Second
	}

	env := os.Environ()
	env = append(env,
		"PW_CORE="+pwCore,
		"CHROME_PATH="+chrome,
	)
	if !cfg.Headless {
		env = append(env, "HEADLESS=0")
	}
	if cfg.UserAgent != "" {
		env = append(env, "BROWSER_UA="+cfg.UserAgent)
	}
	return &BrowserFetcher{
		helper:  helper,
		node:    node,
		env:     env,
		timeout: timeout,
	}, nil
}

// ensureStarted launches the helper process on first use. Caller holds b.mu.
func (b *BrowserFetcher) ensureStarted() error {
	if b.cmd != nil {
		return nil
	}
	cmd := exec.Command(b.node, b.helper)
	cmd.Env = b.env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动浏览器取流助手失败：%w", err)
	}
	b.cmd = cmd
	b.stdin = stdin.(*os.File)
	b.reader = bufio.NewReaderSize(stdout, 1<<20)
	return nil
}

func writeHelper() (string, error) {
	dir, err := os.MkdirTemp("", "mimao-cf-")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "cf_helper.cjs")
	if err := os.WriteFile(path, []byte(cfHelperSource), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// Fetch performs one request through the headless browser.
func (b *BrowserFetcher) Fetch(ctx context.Context, rawURL string, opts Options) (*Response, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.ensureStarted(); err != nil {
		return nil, err
	}
	timeout := b.timeout
	if d, ok := ctx.Deadline(); ok {
		if remain := time.Until(d); remain < timeout {
			timeout = remain
		}
	}
	req := map[string]any{
		"url":       rawURL,
		"method":    opts.Method,
		"headers":   opts.Headers,
		"timeoutMs": int(timeout / time.Millisecond),
	}
	if opts.Referer != "" {
		if req["headers"] == nil {
			req["headers"] = map[string]string{"Referer": opts.Referer}
		} else {
			req["headers"].(map[string]string)["Referer"] = opts.Referer
		}
	}
	if len(opts.Body) > 0 {
		req["bodyB64"] = base64.StdEncoding.EncodeToString(opts.Body)
	}
	line, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if _, err := b.stdin.Write(append(line, '\n')); err != nil {
		return nil, fmt.Errorf("浏览器取流写入失败：%w", err)
	}

	type readResult struct {
		resp browserResponse
		err  error
	}
	ch := make(chan readResult, 1)
	go func() {
		raw, err := b.reader.ReadBytes('\n')
		if err != nil {
			ch <- readResult{err: err}
			return
		}
		var br browserResponse
		if err := json.Unmarshal(raw, &br); err != nil {
			ch <- readResult{err: err}
			return
		}
		ch <- readResult{resp: br}
	}()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		if r.err != nil {
			return nil, fmt.Errorf("浏览器取流读取失败：%w", r.err)
		}
		if r.resp.Error != "" {
			return nil, errors.New(r.resp.Error)
		}
		body, err := base64.StdEncoding.DecodeString(r.resp.BodyB64)
		if err != nil {
			return nil, err
		}
		header := make(map[string]string, len(r.resp.Headers))
		for k, v := range r.resp.Headers {
			header[k] = v
		}
		return &Response{
			StatusCode: r.resp.Status,
			Body:       body,
			Header:     toHTTPHeader(r.resp.Headers),
			URL:        r.resp.URL,
		}, nil
	}
}

// Close terminates the helper process and removes the extracted script.
func (b *BrowserFetcher) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cmd == nil {
		return nil
	}
	_ = b.stdin.Close()
	done := make(chan error, 1)
	go func() { done <- b.cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		_ = b.cmd.Process.Kill()
	}
	b.cmd = nil
	if b.helper != "" {
		_ = os.RemoveAll(filepath.Dir(b.helper))
	}
	return nil
}

func toHTTPHeader(m map[string]string) map[string][]string {
	out := make(map[string][]string, len(m))
	for k, v := range m {
		out[k] = []string{v}
	}
	return out
}

// FindPlaywrightCore returns an absolute playwright-core module directory, or "".
func FindPlaywrightCore() string {
	if v := os.Getenv("MIMAO_PLAYWRIGHT_CORE"); v != "" {
		if isPlaywrightCore(v) {
			return v
		}
	}
	home, _ := os.UserHomeDir()
	patterns := []string{
		filepath.Join(home, ".npm/_npx/*/node_modules/playwright-core"),
		filepath.Join(home, "项目/*/node_modules/playwright-core"),
		filepath.Join(home, "项目/*/*/node_modules/playwright-core"),
		filepath.Join(home, "*/*/node_modules/playwright-core"),
		filepath.Join(home, "*/node_modules/playwright-core"),
	}
	for _, p := range patterns {
		matches, _ := filepath.Glob(p)
		for _, m := range matches {
			if isPlaywrightCore(m) {
				return m
			}
		}
	}
	// npm global root
	if out, err := exec.Command("npm", "root", "-g").Output(); err == nil {
		cand := filepath.Join(stringsTrim(string(out)), "playwright-core")
		if isPlaywrightCore(cand) {
			return cand
		}
	}
	return ""
}

func isPlaywrightCore(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "package.json"))
	return err == nil
}

// FindChrome returns a Chromium/Chrome executable path, or "".
func FindChrome() string {
	if v := os.Getenv("MIMAO_CHROME"); v != "" {
		if _, err := os.Stat(v); err == nil {
			return v
		}
	}
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	home, _ := os.UserHomeDir()
	patterns := []string{
		filepath.Join(home, ".cache/ms-playwright/chromium-*/chrome-linux*/chrome"),
		filepath.Join(home, ".cache/ms-playwright/chromium-*/chrome-linux*/headless_shell"),
		filepath.Join(home, ".cache/puppeteer/chrome/*/chrome-linux*/chrome"),
		filepath.Join(home, ".cache/puppeteer/chrome-headless-shell/*/chrome-headless-shell-linux*/chrome-headless-shell"),
	}
	for _, p := range patterns {
		matches, _ := filepath.Glob(p)
		// Prefer the highest version (last match after sort) that exists.
		for i := len(matches) - 1; i >= 0; i-- {
			if _, err := os.Stat(matches[i]); err == nil {
				return matches[i]
			}
		}
	}
	return ""
}

func stringsTrim(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r' || s[len(s)-1] == ' ') {
		s = s[:len(s)-1]
	}
	return s
}
