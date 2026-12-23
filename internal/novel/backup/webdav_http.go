package backup

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// HTTPClient is a real WebDAV client implementing the WebDAVClient interface
// against any server that speaks HTTP PUT/GET plus MKCOL. It uses HTTP Basic
// auth when credentials are supplied and turns non-2xx responses into readable
// *WebDAVError values. A 404 on GET is surfaced as ErrNotFound so callers can
// treat "file not there yet" as an empty remote.
type HTTPClient struct {
	client *http.Client
}

var _ WebDAVClient = (*HTTPClient)(nil)

// NewHTTPClient wraps hc (or a 30s-timeout default when nil).
func NewHTTPClient(hc *http.Client) *HTTPClient {
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	return &HTTPClient{client: hc}
}

func (h *HTTPClient) httpClient() *http.Client {
	if h == nil || h.client == nil {
		return http.DefaultClient
	}
	return h.client
}

// Get downloads the file body. Missing files return *WebDAVError{Kind: ErrNotFound}.
func (h *HTTPClient) Get(ctx context.Context, fileURL, user, password string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return "", &WebDAVError{Kind: ErrBadResponse, Detail: err.Error()}
	}
	applyBasicAuth(req, user, password)
	resp, err := h.httpClient().Do(req)
	if err != nil {
		return "", transportError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", &WebDAVError{Kind: ErrNotFound, StatusCode: resp.StatusCode}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", statusError(resp)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", transportError(err)
	}
	return string(body), nil
}

// Put uploads body. When the parent collection is missing (409/404) it creates
// the directory chain with MKCOL and retries once.
func (h *HTTPClient) Put(ctx context.Context, fileURL, user, password, body string) error {
	err := h.putOnce(ctx, fileURL, user, password, body)
	if err == nil {
		return nil
	}
	var davErr *WebDAVError
	if errors.As(err, &davErr) && (davErr.Kind == ErrNotFound || davErr.StatusCode == http.StatusConflict) {
		if dir := parentCollectionURL(fileURL); dir != "" {
			if mkErr := h.mkdirAll(ctx, dir, user, password); mkErr != nil {
				return mkErr
			}
			return h.putOnce(ctx, fileURL, user, password, body)
		}
	}
	return err
}

func (h *HTTPClient) putOnce(ctx context.Context, fileURL, user, password, body string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, fileURL, strings.NewReader(body))
	if err != nil {
		return &WebDAVError{Kind: ErrBadResponse, Detail: err.Error()}
	}
	applyBasicAuth(req, user, password)
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := h.httpClient().Do(req)
	if err != nil {
		return transportError(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 8<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return statusError(resp)
	}
	return nil
}

// mkdirAll creates every path segment of dirURL with MKCOL, ignoring segments
// that already exist (405 Method Not Allowed).
func (h *HTTPClient) mkdirAll(ctx context.Context, dirURL, user, password string) error {
	u, err := url.Parse(dirURL)
	if err != nil {
		return &WebDAVError{Kind: ErrBadResponse, Detail: err.Error()}
	}
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	cur := ""
	for _, seg := range segments {
		if seg == "" {
			continue
		}
		cur += "/" + seg
		next := &url.URL{Scheme: u.Scheme, Host: u.Host, Path: cur}
		if err := h.mkcol(ctx, next.String(), user, password); err != nil {
			return err
		}
	}
	return nil
}

func (h *HTTPClient) mkcol(ctx context.Context, dirURL, user, password string) error {
	req, err := http.NewRequestWithContext(ctx, "MKCOL", dirURL, nil)
	if err != nil {
		return &WebDAVError{Kind: ErrBadResponse, Detail: err.Error()}
	}
	applyBasicAuth(req, user, password)
	resp, err := h.httpClient().Do(req)
	if err != nil {
		return transportError(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 8<<10))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusConflict:
		// Already exists — fine.
		return nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return &WebDAVError{Kind: ErrUnauthorized, StatusCode: resp.StatusCode}
	case resp.StatusCode >= 500:
		return &WebDAVError{Kind: ErrServer, StatusCode: resp.StatusCode}
	default:
		return &WebDAVError{Kind: ErrUnsupported, StatusCode: resp.StatusCode}
	}
}

func applyBasicAuth(req *http.Request, user, password string) {
	if user == "" && password == "" {
		return
	}
	req.SetBasicAuth(user, password)
}

func statusError(resp *http.Response) error {
	detail, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	return &WebDAVError{
		Kind:       ErrorKindFromStatus(resp.StatusCode),
		StatusCode: resp.StatusCode,
		Detail:     strings.TrimSpace(string(detail)),
	}
}

func transportError(err error) error {
	if err == nil {
		return nil
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return &WebDAVError{Kind: ErrTimeout, Detail: err.Error()}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &WebDAVError{Kind: ErrTimeout, Detail: err.Error()}
	}
	return &WebDAVError{Kind: ErrUnreachable, Detail: err.Error()}
}

// parentCollectionURL returns the directory URL holding fileURL (trailing slash).
func parentCollectionURL(fileURL string) string {
	u, err := url.Parse(fileURL)
	if err != nil {
		return ""
	}
	p := strings.TrimRight(u.Path, "/")
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return ""
	}
	u.Path = p[:i+1]
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}
