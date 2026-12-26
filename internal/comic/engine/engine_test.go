package engine_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rinnki-L/mimao/internal/comic/engine"
	"github.com/rinnki-L/mimao/internal/comic/request"
)

type fakeTransport struct {
	t         *testing.T
	lastQuery string
}

func (f *fakeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != "fixture.invalid" {
		return nil, io.EOF
	}
	var body string
	ct := "application/json; charset=utf-8"
	switch {
	case req.URL.Path == "/search":
		q := req.URL.Query()
		f.lastQuery = q.Get("q") + "|" + q.Get("page") + "|" + q.Get("opt")
		body = `<html><body><ul>
			<li class="comic" data-id="c1"><a class="title">测试漫画</a><img src="https://fixture.invalid/c1.png"></li>
			<li class="comic" data-id="c2"><a class="title">另一部</a><img src="https://fixture.invalid/c2.png"></li>
		</ul></body></html>`
		ct = "text/html; charset=utf-8"
	case req.URL.Path == "/explore":
		body = `<ul><li class="comic" data-id="c3"><a class="title">热门漫画</a></li></ul>`
		ct = "text/html; charset=utf-8"
	case req.URL.Path == "/detail/c1":
		body = `{"title":"测试漫画","cover":"https://fixture.invalid/c1.png","chapters":[{"id":"ep1","title":"第1话"},{"id":"ep2","title":"第2话"}]}`
	case req.URL.Path == "/images/c1/ep1":
		body = `{"images":["https://fixture.invalid/1.png","https://fixture.invalid/2.png"]}`
	default:
		return &http.Response{
			StatusCode: 404, Header: http.Header{"Content-Type": []string{"text/plain"}},
			Body: io.NopCloser(strings.NewReader("not found")), Request: req,
		}, nil
	}
	return &http.Response{
		StatusCode: 200,
		Header:     http.Header{"Content-Type": []string{ct}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

func fixtureScript(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/fixture_source.js")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func newFixtureEngine(t *testing.T) (*engine.SourceEngine, *fakeTransport, *engine.Pool) {
	t.Helper()
	rt := &fakeTransport{t: t}
	client := request.NewWebClient(&http.Client{Transport: rt})
	pool := engine.NewPool(client, nil, 5*time.Second)
	if err := pool.Register("fixture", fixtureScript(t)); err != nil {
		t.Fatalf("register fixture source: %v", err)
	}
	return engine.NewSourceEngine(pool), rt, pool
}

func TestFixtureSourceSearchDetailImages(t *testing.T) {
	e, rt, pool := newFixtureEngine(t)
	ctx := context.Background()

	// Default search optionList picks "all" (before the dash) on the JS side.
	res := e.Search(ctx, "fixture", "海贼 100%", 1, nil)
	t.Logf("diagnostics: %v", pool.Diagnostics("fixture"))
	if len(res.Diagnostics) != 0 {
		t.Fatalf("search diagnostics: %v", res.Diagnostics)
	}
	if rt.lastQuery != "海贼 100%|1|all" {
		t.Fatalf("unexpected search query: %q", rt.lastQuery)
	}
	if len(res.Items) != 2 || res.Items[0].ID != "c1" || res.Items[0].Title != "测试漫画" ||
		res.Items[0].Cover != "https://fixture.invalid/c1.png" {
		t.Fatalf("unexpected search items: %+v", res.Items)
	}
	if res.MaxPage == nil || *res.MaxPage != 2 {
		t.Fatalf("unexpected maxPage: %v", res.MaxPage)
	}

	detailRes := e.Detail(ctx, "fixture", "c1")
	if len(detailRes.Diagnostics) != 0 || len(detailRes.Items) != 1 {
		t.Fatalf("detail failed: %+v", detailRes)
	}
	d := detailRes.Items[0]
	if d.Title != "测试漫画" || len(d.Chapters) != 2 ||
		d.Chapters[0].ID != "ep1" || d.Chapters[0].Title != "第1话" {
		t.Fatalf("unexpected detail: %+v", d)
	}

	images := e.ImagesWithHeaders(ctx, "fixture", "c1", "ep1")
	if len(images.Diagnostics) != 0 || len(images.Items) != 2 {
		t.Fatalf("images failed: %+v", images)
	}
	if images.Items[0].URL != "https://fixture.invalid/1.png" ||
		images.Items[0].Headers["Referer"] != "https://fixture.invalid/" {
		t.Fatalf("unexpected image refs: %+v", images.Items)
	}

	explore := e.ExploreGroups(ctx, "fixture", 1)
	if len(explore.Diagnostics) != 0 || len(explore.Items) != 1 ||
		len(explore.Items[0].Comics) != 1 || explore.Items[0].Comics[0].Title != "热门漫画" {
		t.Fatalf("unexpected explore: %+v", explore)
	}
	if h := pool.TakeInitError("fixture"); h != "" {
		t.Fatalf("unexpected init error: %s", h)
	}
}

func TestBridgeBodyIsStringForGet(t *testing.T) {
	e, _, _ := newFixtureEngine(t)
	val, err := e.Pool.Execute(context.Background(), "fixture", `(async () => {
		const r = await Network.get('https://fixture.invalid/search?q=x');
		const b = await Network.fetchBytes('GET', 'https://fixture.invalid/search?q=x');
		return { getType: typeof r.body, bytesType: typeof b.body, isArray: Array.isArray(b.body) };
	})()`)
	if err != nil {
		t.Fatal(err)
	}
	m := val.(map[string]any)
	if m["getType"] != "string" {
		t.Fatalf("Network.get body should be a string, got %v", m["getType"])
	}
	if m["bytesType"] != "object" || m["isArray"] != true {
		t.Fatalf("fetchBytes body should be a byte array, got type=%v isArray=%v", m["bytesType"], m["isArray"])
	}
}

func TestBridgeConvertDOMAndKV(t *testing.T) {
	h, err := engine.NewHost("fixture", request.NewWebClient(&http.Client{Transport: &fakeTransport{t: t}}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.LoadScript(fixtureScript(t)); err != nil {
		t.Fatal(err)
	}
	val, err := h.Execute(`(async () => {
		const html = await Network.get('https://fixture.invalid/search?q=abc&page=1&opt=all').then(r => Convert.decodeUtf8(r.body));
		const doc = new HtmlDocument(html);
		const first = doc.querySelector('li.comic[data-id=c1] a.title');
		const text = first.text;
		const classes = first.classNames;
		doc.dispose();
		const bytes = Convert.encodeUtf8('中文');
		const roundtrip = Convert.decodeUtf8(bytes);
		const b64 = Convert.encodeBase64(bytes);
		const md5 = Convert.md5(bytes);
		source.saveData('cursor', 'page-3');
		const cursor = source.loadData('cursor');
		return { text, classes, roundtrip, b64, md5len: md5.length,
			cursor, setting: source.loadSetting('api'), logged: source.isLogged };
	})()`, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := val.(map[string]any)
	if !ok {
		t.Fatalf("unexpected value type %T", val)
	}
	if m["text"] != "测试漫画" || m["roundtrip"] != "中文" ||
		m["setting"] != "https://fixture.invalid" ||
		m["cursor"] != "page-3" || m["logged"] != false {
		t.Fatalf("unexpected bridge result: %+v", m)
	}
	if m["b64"] != "5Lit5paH" {
		t.Fatalf("unexpected base64: %v", m["b64"])
	}
	if fmt.Sprint(m["md5len"]) != "16" {
		t.Fatalf("unexpected md5 length: %v", m["md5len"])
	}
	foundLog := false
	for _, l := range h.Bridge.Logs() {
		if l.Content == "fixture loaded" {
			foundLog = true
		}
	}
	if !foundLog {
		t.Fatalf("console logs not captured: %+v", h.Bridge.Logs())
	}
	// Unsupported APIs must return readable errors, never panic.
	if _, err := h.Execute(`HtmlDocument.prototype.nonexistent()`, 5*time.Second); err == nil {
		t.Fatal("expected readable error for unsupported API")
	}
}
