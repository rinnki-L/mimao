package engine_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rinnki-L/mimao/internal/comic/engine"
	"github.com/rinnki-L/mimao/internal/comic/request"
)

func TestManifestParseAndKeyDerivation(t *testing.T) {
	script := fixtureScript(t)
	m := engine.ParseManifest(script, "fallback")
	if m.Key != "fixture" || m.Name != "Fixture Manga" || m.Version != "1.2.3" ||
		m.MinAppVersion != "0.1.0" || !m.Enabled {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	if m.URL != "https://scripts.invalid/other.js" {
		t.Fatalf("url = %q", m.URL)
	}

	// enabled missing => true; explicit false => false.
	disabled := `class A extends ComicSource { key = "a"; this.enabled = false; }`
	if got := engine.ParseManifest(disabled, "").Enabled; got {
		t.Fatal("enabled missing/false misread")
	}
	disabled = `class A extends ComicSource { key = "a"; enabled: false, }`
	if got := engine.ParseManifest(disabled, "").Enabled; got {
		t.Fatal("enabled: false misread")
	}
	if got := engine.ParseManifest(`class A extends ComicSource {}`, "").Enabled; !got {
		t.Fatal("missing enabled should default to true")
	}
	if engine.FindSourceClassName(script) != "FixtureSource" {
		t.Fatal("source class not found")
	}
	if engine.CompareVersion("1.2.3", "1.10.0") >= 0 || engine.CompareVersion("1.2", "1.2.0") != 0 {
		t.Fatal("version compare broken")
	}
	cases := map[string]string{
		"https://example.com/sources/bilimanga.js":    "bilimanga",
		"https://example.com/sources/My Source!@#.js": "My-Source",
		"https://example.com/sources/---.js":          "source",
		"https://example.com/sources/小说源_v2.js":       "小说源_v2",
	}
	for url, want := range cases {
		if got := engine.DeriveSourceKeyFromURL(url); got != want {
			t.Errorf("DeriveSourceKeyFromURL(%q) = %q, want %q", url, got, want)
		}
	}
	// Bulk import: JSON array with one valid script and one broken entry.
	encodedScript, _ := json.Marshal(script)
	bulk := `[{"key":"one","script":` + string(encodedScript) + `},"not a source"]`
	res := engine.ParseImport(bulk, "")
	if len(res.Sources) != 1 || res.Sources[0].Key != "one" || len(res.Failures) != 1 {
		t.Fatalf("unexpected bulk import: %+v", res)
	}
}

type scriptTransport struct{ script string }

func (s scriptTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Path == "/sources/fixture.js" {
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": []string{"application/javascript"}},
			Body:       io.NopCloser(strings.NewReader(s.script)),
			Request:    req,
		}, nil
	}
	return &http.Response{
		StatusCode: 404, Header: http.Header{},
		Body: io.NopCloser(strings.NewReader("missing")), Request: req,
	}, nil
}

func TestImportSourceOrderAndRollback(t *testing.T) {
	client := request.NewWebClient(&http.Client{Transport: scriptTransport{script: fixtureScript(t)}})
	pool := engine.NewPool(client, nil, 5e9)
	dir := t.TempDir()
	store := &engine.FileSourceStore{Dir: dir}
	mgr := &engine.SourceManager{Pool: pool, Repo: store, Client: client}

	url := "https://scripts.invalid/sources/fixture.js"
	src, err := mgr.ImportSource(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	// Script's own key wins over the URL-derived key; import URL overrides script url.
	if src.Key != "fixture" || src.URL != url || !src.Enabled {
		t.Fatalf("unexpected imported source: %+v", src.Manifest)
	}
	if !pool.Contains("fixture") {
		t.Fatal("source not registered in pool")
	}
	// Enabled=false must survive a manifest round-trip (missing enabled => true).
	if err := store.Save(engine.SourceScript{Manifest: engine.Manifest{Key: "fixture", Enabled: false}, Script: fixtureScript(t)}); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.List()
	if err != nil || len(loaded) != 1 || loaded[0].Enabled {
		t.Fatalf("manifest enabled not preserved: %+v %v", loaded, err)
	}
	if _, err := mgr.ImportSource(context.Background(), url); err != nil {
		t.Fatal(err)
	}
	loaded, _ = store.List()
	if loaded[0].Enabled {
		t.Fatal("re-import should preserve user's disabled choice")
	}

	// SyncPool is idempotent and zero-network: deleting the file removes the pool entry.
	if err := store.Delete("fixture"); err != nil {
		t.Fatal(err)
	}
	if err := mgr.SyncPool(); err != nil {
		t.Fatal(err)
	}
	if pool.Contains("fixture") {
		t.Fatal("SyncPool should dispose deleted source")
	}

	// A failing repository save must roll back the pool registration.
	clientFail := request.NewWebClient(&http.Client{Transport: scriptTransport{script: fixtureScript(t)}})
	poolFail := engine.NewPool(clientFail, nil, 5e9)
	mgrFail := &engine.SourceManager{
		Pool: poolFail, Client: clientFail,
		Repo: &failingRepo{},
	}
	if _, err := mgrFail.ImportSource(context.Background(), url); err == nil {
		t.Fatal("expected save failure")
	}
	if poolFail.Contains("fixture") {
		t.Fatal("pool should be rolled back on repository failure")
	}
	_ = os.Remove(filepath.Join(dir, "unused"))
}

type failingRepo struct{}

func (*failingRepo) List() ([]engine.SourceScript, error) { return nil, nil }
func (*failingRepo) Save(engine.SourceScript) error       { return io.ErrClosedPipe }
func (*failingRepo) Delete(string) error                  { return nil }
