package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rinnki-L/mimao/internal/novel/analyzer"
)

// NetTransport sends HTTP requests through a standard net/http.Client with
// cookies and a per-source User-Agent.
type NetTransport struct {
	Client *http.Client
	UA     string
}

func (t *NetTransport) Send(req Request) (Response, error) {
	client := t.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	ctx := req.Context
	if ctx == nil {
		ctx = context.Background()
	}
	method := req.Method
	if method == "" {
		method = "GET"
	}
	var bodyReader *strings.Reader
	if req.Body != "" {
		bodyReader = strings.NewReader(req.Body)
	}
	var hreq *http.Request
	var err error
	if bodyReader != nil {
		hreq, err = http.NewRequestWithContext(ctx, method, req.URL, bodyReader)
	} else {
		hreq, err = http.NewRequestWithContext(ctx, method, req.URL, nil)
	}
	if err != nil {
		return Response{}, err
	}
	for k, v := range req.Headers {
		hreq.Header.Set(k, v)
	}
	if hreq.Header.Get("User-Agent") == "" && t.UA != "" {
		hreq.Header.Set("User-Agent", t.UA)
	}
	resp, err := client.Do(hreq)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	var sb strings.Builder
	_, _ = io.Copy(&sb, resp.Body)
	headers := make(map[string]string, len(resp.Header))
	for k, v := range resp.Header {
		if len(v) > 0 {
			headers[k] = v[0]
		}
	}
	return Response{
		URL: resp.Request.URL.String(), StatusCode: resp.StatusCode,
		Body: sb.String(), Headers: headers, Charset: req.Charset,
	}, nil
}

func analyzerLenientMap(s string) map[string]any {
	m := analyzer.LenientJSONMap(s)
	if m == nil {
		return nil
	}
	return m
}

func jsonMarshal(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

func analyzerValueToString(v any) string {
	return analyzer.ValueToString(v)
}

func optionString(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case bool, float64, int:
		return fmt.Sprint(x)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(b)
	}
}

func jsEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') ||
			strings.ContainsRune("@*_+-./", r) {
			b.WriteRune(r)
		} else if r < 256 {
			fmt.Fprintf(&b, "%%%02X", r)
		} else {
			fmt.Fprintf(&b, "%%u%04X", r)
		}
	}
	return b.String()
}
