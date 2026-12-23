package novelui

import (
	"fmt"
	"io"
	"net/http"

	"github.com/egoist/mygo/ui"

	"github.com/rinnki-L/mimao/internal/core"
)

// coverSrc returns the cached decoded cover for url, starting a background
// fetch on a miss (core.ImageStore). While the image loads it returns nil so
// callers draw the placeholder; invalidate (usually svc.Invalidate) asks for
// the frame that shows the real picture. Empty URLs and a nil store return nil.
func (p *Page) coverSrc(url string, invalidate func()) ui.ImageSource {
	if url == "" || p.covers == nil {
		return nil
	}
	client := p.m.httpClient()
	return p.covers.Cover(url, func() ([]byte, error) {
		return fetchCoverBytes(client, url)
	}, invalidate)
}

// fetchCoverBytes downloads an image body with the shared UA. The decoder in
// core.ImageStore scales it down, so this only needs to return the raw bytes.
func fetchCoverBytes(client *http.Client, url string) ([]byte, error) {
	if client == nil {
		client = core.NewHTTPClient()
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", core.UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	const maxCoverBytes = 8 << 20 // 8 MiB cap keeps a bad URL from ballooning memory
	return io.ReadAll(io.LimitReader(resp.Body, maxCoverBytes))
}
