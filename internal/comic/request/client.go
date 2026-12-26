// Package request wraps HTTP fetching for Venera comic sources: a desktop
// User-Agent, cookie jar management, charset decoding and an injectable
// challenge-solving hook. It has no dependency on the JS engine or UI.
package request

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// DefaultUserAgent is a desktop Chrome UA. Many comic sites reject an empty or
// Go-default User-Agent with 403, matching the Flutter client's desktop UA.
const DefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
	"(KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// Options describes a single fetch.
type Options struct {
	Method    string
	UserAgent string
	Referer   string
	Headers   map[string]string
	Body      []byte
	// DisableCookieJar opts out of the default jar-backed cookie handling.
	DisableCookieJar bool
}

// HeadersWithDefaults builds the final header set. Explicit Headers win over
// defaults. Cookie is filled by the client from its jar when UseCookieJar is true.
func (o Options) HeadersWithDefaults(defaultUA string) http.Header {
	h := make(http.Header)
	method := strings.ToUpper(strings.TrimSpace(o.Method))
	if method == "" {
		method = http.MethodGet
	}
	ua := strings.TrimSpace(o.UserAgent)
	if ua == "" {
		ua = defaultUA
	}
	if ua == "" {
		ua = DefaultUserAgent
	}
	h.Set("User-Agent", ua)
	h.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")
	h.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	if ref := strings.TrimSpace(o.Referer); ref != "" {
		h.Set("Referer", ref)
	}
	for k, v := range o.Headers {
		h.Set(k, v)
	}
	// Comic sources often advertise br/zstd, which Go's http.Transport will not
	// decode automatically. Keep gzip only (handled transparently by net/http).
	if enc := h.Get("Accept-Encoding"); enc != "" {
		h.Set("Accept-Encoding", "gzip")
	}
	return h
}

// Response is the transport-independent result of a fetch. Status codes 4xx/5xx
// are returned as normal responses because source scripts inspect them.
type Response struct {
	StatusCode int
	Body       []byte
	Header     http.Header
	URL        string
}

// Text decodes Body using the Content-Type charset, defaulting to UTF-8 and
// falling back to replacement characters for malformed bytes.
func (r Response) Text() string {
	if len(r.Body) == 0 {
		return ""
	}
	enc := charsetFromContentType(r.Header.Get("Content-Type"))
	decoded, err := enc.NewDecoder().Bytes(r.Body)
	if err != nil {
		return strings.ToValidUTF8(string(r.Body), "\uFFFD")
	}
	return strings.ToValidUTF8(string(decoded), "\uFFFD")
}

func charsetFromContentType(ct string) encoding.Encoding {
	lower := strings.ToLower(ct)
	for _, part := range strings.Split(lower, ";") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "charset=") {
			name := strings.Trim(strings.TrimPrefix(part, "charset="), `"' `)
			switch name {
			case "gbk", "gb2312", "gb18030":
				return simplifiedchinese.GBK
			case "latin1", "iso-8859-1":
				return charmap.ISO8859_1
			case "utf-16", "utf-16le":
				return charmap.Windows1252 // UTF-16 is handled by source scripts via Convert.
			}
		}
	}
	return encoding.Nop // UTF-8 is valid as-is; replace invalid bytes below.
}

// Client is the minimal fetch/cookie interface consumed by the JS bridge.
type Client interface {
	Fetch(ctx context.Context, rawURL string, opts Options) (*Response, error)
	SetCookies(rawURL string, cookies map[string]string) error
	GetCookies(rawURL string) []map[string]string
	DeleteCookies(rawURL string) error
}

// WebClient is the production Client backed by net/http + cookiejar.
// Its Transport can be replaced in tests so no real network is touched.
type WebClient struct {
	HTTP      *http.Client
	DefaultUA string
	Challenge ChallengeSolver
	// Browser, when set, is the fallback used when the plain Go request is
	// reset or answered with a Cloudflare/gatekeeper challenge. It drives a
	// real headless Chromium so anti-bot gates pass.
	Browser      Browser
	MaxBodyBytes int64
	// CookieUA records a User-Agent bound to a host by a challenge pass so
	// cf_clearance retries use the same UA (see ChallengePass.UserAgent).
	mu       sync.Mutex
	cookieUA map[string]string
}

// NewWebClient builds a client with an in-memory cookie jar and a 20s timeout.
func NewWebClient(base *http.Client) *WebClient {
	if base == nil {
		base = &http.Client{Timeout: 20 * time.Second}
	}
	if base.Jar == nil {
		jar, _ := cookiejar.New(nil)
		base.Jar = jar
	}
	return &WebClient{
		HTTP:         base,
		DefaultUA:    DefaultUserAgent,
		MaxBodyBytes: 32 << 20,
		cookieUA:     make(map[string]string),
	}
}

// Fetch sends one request, applies the injected challenge solver if the
// response looks like a browser challenge, and retries once after a pass.
func (c *WebClient) Fetch(ctx context.Context, rawURL string, opts Options) (*Response, error) {
	parsed, err := ParseAbsoluteURL(rawURL)
	if err != nil {
		return nil, err
	}
	resp, err := c.send(ctx, parsed, opts)
	if err != nil {
		if c.Browser != nil {
			if bresp, berr := c.Browser.Fetch(ctx, rawURL, opts); berr == nil {
				return bresp, nil
			}
		}
		return nil, err
	}
	solver := c.Challenge
	kind := DetectChallenge(resp)
	// A headless-browser fallback solves Cloudflare/gatekeeper gates that a
	// plain request cannot; prefer it over the (optional) cookie-only solver.
	if c.Browser != nil && kind != "" {
		if bresp, berr := c.Browser.Fetch(ctx, rawURL, opts); berr == nil && DetectChallenge(bresp) == "" {
			return bresp, nil
		}
	}
	if solver == nil || kind == "" {
		return resp, nil
	}
	pass, err := solver.Solve(ctx, Challenge{URL: parsed.String(), Kind: kind})
	if err != nil || pass == nil {
		return resp, nil // Keep the 403 for the source script to report.
	}
	if err := c.ApplyChallengePass(parsed, pass); err != nil {
		return resp, nil
	}
	retry, err := c.send(ctx, parsed, opts)
	if err != nil {
		return resp, nil
	}
	if DetectChallenge(retry) != "" && len(pass.Body) > 0 && canAdoptBody(parsed, opts, pass.URL) {
		return &Response{
			StatusCode: pass.StatusCode,
			Body:       pass.Body,
			Header:     pass.Header,
			URL:        pass.URL,
		}, nil
	}
	return retry, nil
}

func (c *WebClient) send(ctx context.Context, parsed *url.URL, opts Options) (*Response, error) {
	headers := opts.HeadersWithDefaults(c.DefaultUA)
	if !opts.DisableCookieJar {
		c.applyCookieUA(parsed.Hostname(), headers)
		// http.Client.Do merges jar cookies itself (even with a custom Transport),
		// so an explicit Cookie header here would duplicate them.
	}
	method := strings.ToUpper(strings.TrimSpace(opts.Method))
	if method == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, parsed.String(), bytes.NewReader(opts.Body))
	if err != nil {
		return nil, err
	}
	req.Header = headers
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	limit := c.MaxBodyBytes
	if limit <= 0 {
		limit = 32 << 20
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		body = body[:limit]
	}
	return &Response{
		StatusCode: resp.StatusCode,
		Body:       body,
		Header:     resp.Header.Clone(),
		URL:        resp.Request.URL.String(),
	}, nil
}

func (c *WebClient) applyCookieUA(host string, h http.Header) {
	c.mu.Lock()
	ua := c.cookieUA[strings.ToLower(host)]
	c.mu.Unlock()
	if ua != "" {
		h.Set("User-Agent", ua)
	}
}

// ApplyChallengePass stores cookies and the UA bound to cf_clearance.
func (c *WebClient) ApplyChallengePass(parsed *url.URL, pass *ChallengePass) error {
	if pass == nil {
		return errors.New("request: nil challenge pass")
	}
	if len(pass.Cookies) > 0 && c.HTTP.Jar != nil {
		var cks []*http.Cookie
		for k, v := range pass.Cookies {
			if k != "" {
				cks = append(cks, &http.Cookie{Name: k, Value: v})
			}
		}
		c.HTTP.Jar.SetCookies(parsed, cks)
	}
	if pass.UserAgent != "" {
		c.mu.Lock()
		c.cookieUA[strings.ToLower(parsed.Hostname())] = pass.UserAgent
		c.mu.Unlock()
	}
	return nil
}

// SetCookies writes explicit cookies for a URL into the jar.
func (c *WebClient) SetCookies(rawURL string, cookies map[string]string) error {
	parsed, err := ParseAbsoluteURL(rawURL)
	if err != nil {
		return err
	}
	if c.HTTP.Jar == nil {
		return errors.New("request: client has no cookie jar")
	}
	var cks []*http.Cookie
	for k, v := range cookies {
		if k == "" {
			continue
		}
		cks = append(cks, &http.Cookie{Name: k, Value: v})
	}
	c.HTTP.Jar.SetCookies(parsed, cks)
	return nil
}

// GetCookies returns cookies visible for a URL, in the shape expected by
// Venera's Network.getCookies (array of {name, value, domain}).
func (c *WebClient) GetCookies(rawURL string) []map[string]string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" || c.HTTP.Jar == nil {
		return nil
	}
	out := make([]map[string]string, 0)
	for _, ck := range c.HTTP.Jar.Cookies(parsed) {
		out = append(out, map[string]string{
			"name":   ck.Name,
			"value":  ck.Value,
			"domain": ck.Domain,
		})
	}
	return out
}

// DeleteCookies removes all cookies for a URL's host.
func (c *WebClient) DeleteCookies(rawURL string) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" || c.HTTP.Jar == nil {
		return err
	}
	// cookiejar.SetCookies(parsed, nil) is a no-op; expire each known cookie.
	var expired []*http.Cookie
	for _, ck := range c.HTTP.Jar.Cookies(parsed) {
		copy := *ck
		copy.MaxAge = -1
		copy.Expires = time.Unix(0, 0)
		expired = append(expired, &copy)
	}
	if len(expired) > 0 {
		c.HTTP.Jar.SetCookies(parsed, expired)
	}
	return nil
}

func ParseAbsoluteURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("request: invalid URL %q: %w", raw, err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("request: only absolute http(s) URLs are supported: %q", raw)
	}
	return parsed, nil
}

func canAdoptBody(requested *url.URL, opts Options, fetchedURL string) bool {
	if strings.ToUpper(strings.TrimSpace(opts.Method)) != "" &&
		strings.ToUpper(strings.TrimSpace(opts.Method)) != http.MethodGet {
		return false
	}
	fetched, err := url.Parse(strings.TrimSpace(fetchedURL))
	if err != nil || fetched.Host == "" {
		return false
	}
	return strings.EqualFold(fetched.Host, requested.Host) &&
		strings.TrimSuffix(fetched.Path, "/") == strings.TrimSuffix(requested.Path, "/")
}
