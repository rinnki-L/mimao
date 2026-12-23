package player

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMyGoEngineFactoryLifecycle(t *testing.T) {
	e := NewMyGoEngineFactory(nil)()
	un := e.Subscribe(func(Snapshot) {})
	if un == nil {
		t.Fatal("Subscribe returned nil unsubscribe")
	}
	un()
	if err := e.Dispose(); err != nil {
		t.Fatalf("Dispose: %v", err)
	}
}

func TestMyGoEngineOpenHTTPFailure(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusForbidden,
			Body:       io.NopCloser(strings.NewReader("nope")),
			Header:     make(http.Header),
		}, nil
	})}
	e := NewMyGoEngineFactory(client)()
	defer func() { _ = e.Dispose() }()
	if err := e.Open(context.Background(), "https://example.invalid/song.mp3", 0); err == nil {
		t.Fatal("expected error for HTTP 403")
	}
}

func TestMyGoEngineOpenTransportError(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("boom")
	})}
	e := NewMyGoEngineFactory(client)()
	defer func() { _ = e.Dispose() }()
	if err := e.Open(context.Background(), "https://example.invalid/song.mp3", 0); err == nil {
		t.Fatal("expected transport error")
	}
}
