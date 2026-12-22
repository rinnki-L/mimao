package request_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/rinnki-L/mimao/internal/comic/request"
)

type recorderTransport struct {
	seenUA     string
	seenCookie string
	responses  []*http.Response
	calls      int
}

func (r *recorderTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.seenUA = req.Header.Get("User-Agent")
	r.seenCookie = req.Header.Get("Cookie")
	i := r.calls
	r.calls++
	if i < len(r.responses) {
		resp := r.responses[i]
		resp.Request = req
		return resp, nil
	}
	return &http.Response{
		StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/plain"}},
		Body: io.NopCloser(strings.NewReader("ok")), Request: req,
	}, nil
}

func response(code int, body, ct, cfMitigated string) *http.Response {
	h := http.Header{"Content-Type": []string{ct}}
	if cfMitigated != "" {
		h.Set("cf-mitigated", cfMitigated)
	}
	return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(body))}
}

func TestWebClientUAAndCookies(t *testing.T) {
	rt := &recorderTransport{}
	c := request.NewWebClient(&http.Client{Transport: rt})
	if err := c.SetCookies("https://example.invalid/manga", map[string]string{"sid": "abc"}); err != nil {
		t.Fatal(err)
	}
	resp, err := c.Fetch(context.Background(), "https://example.invalid/manga", request.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text() != "ok" {
		t.Fatalf("body = %q", resp.Text())
	}
	if rt.seenUA != request.DefaultUserAgent {
		t.Fatalf("unexpected UA: %q", rt.seenUA)
	}
	if rt.seenCookie != "sid=abc" {
		t.Fatalf("unexpected Cookie: %q", rt.seenCookie)
	}
	got := c.GetCookies("https://example.invalid/manga")
	if len(got) != 1 || got[0]["name"] != "sid" || got[0]["value"] != "abc" {
		t.Fatalf("unexpected cookies: %+v", got)
	}
	if err := c.DeleteCookies("https://example.invalid/manga"); err != nil {
		t.Fatal(err)
	}
	if len(c.GetCookies("https://example.invalid/manga")) != 0 {
		t.Fatal("cookies not deleted")
	}
}

func TestChallengeDetectionAndSolver(t *testing.T) {
	rt := &recorderTransport{responses: []*http.Response{
		response(403, "Just a moment...", "text/html", "challenge"),
		response(200, "passed", "text/html", ""),
	}}
	c := request.NewWebClient(&http.Client{Transport: rt})
	c.Challenge = request.ChallengeSolverFunc(func(ctx context.Context, ch request.Challenge) (*request.ChallengePass, error) {
		if ch.Kind != request.ChallengeCloudflare {
			t.Fatalf("unexpected kind: %v", ch.Kind)
		}
		return &request.ChallengePass{Cookies: map[string]string{"cf_clearance": "token"}, UserAgent: "Chrome/Challenge"}, nil
	})
	resp, err := c.Fetch(context.Background(), "https://example.invalid/chapter", request.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || resp.Text() != "passed" {
		t.Fatalf("challenge not solved: %d %q", resp.StatusCode, resp.Text())
	}
	if rt.calls != 2 || rt.seenUA != "Chrome/Challenge" {
		t.Fatalf("unexpected retry: calls=%d ua=%q", rt.calls, rt.seenUA)
	}
	if c.GetCookies("https://example.invalid/chapter")[0]["name"] != "cf_clearance" {
		t.Fatal("challenge cookie not applied")
	}
}

func TestCharsetDecoding(t *testing.T) {
	// GBK bytes for "漫画" are 0xC2 0xFE 0xBB 0xAD.
	r := &request.Response{
		StatusCode: 200,
		Body:       []byte{0xC2, 0xFE, 0xBB, 0xAD},
		Header:     http.Header{"Content-Type": []string{"text/html; charset=gbk"}},
	}
	if got := r.Text(); got != "漫画" {
		t.Fatalf("GBK decode = %q", got)
	}
}
