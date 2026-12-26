package request

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCFHelperEmbedded(t *testing.T) {
	if !strings.Contains(cfHelperSource, "PW_CORE") || !strings.Contains(cfHelperSource, "APIRequestContext") {
		t.Fatalf("embedded helper looks wrong (len=%d)", len(cfHelperSource))
	}
}

func TestFindChromeAndPlaywrightCore(t *testing.T) {
	// These are environment discoveries; assert only shape, never fail CI when
	// a developer machine lacks the runtime.
	chrome := FindChrome()
	pw := FindPlaywrightCore()
	t.Logf("chrome=%q playwright-core=%q", chrome, pw)
	if chrome != "" && !strings.Contains(chrome, "chrome") {
		t.Fatalf("unexpected chrome path %q", chrome)
	}
}

// TestBrowserFetchSmoke is a manual, network-gated smoke test:
//
//	MIMAO_BROWSER_SMOKE=1 go test ./internal/comic/request -run TestBrowserFetchSmoke
func TestBrowserFetchSmoke(t *testing.T) {
	if os.Getenv("MIMAO_BROWSER_SMOKE") == "" {
		t.Skip("set MIMAO_BROWSER_SMOKE=1 to run the live browser smoke test")
	}
	bf, err := NewBrowserFetcher(BrowserConfig{})
	if err != nil {
		t.Skipf("browser runtime unavailable: %v", err)
	}
	defer bf.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	resp, err := bf.Fetch(ctx, "https://example.com/", Options{})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if resp.StatusCode != 200 || !strings.Contains(string(resp.Body), "Example Domain") {
		t.Fatalf("unexpected response status=%d len=%d", resp.StatusCode, len(resp.Body))
	}
}
