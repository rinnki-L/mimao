package api_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rinnki-L/mimao/internal/music/api"
	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

type recordedRequest struct {
	Method string
	URL    string
	Header http.Header
	Body   []byte
}

type captureTransport struct {
	mu       sync.Mutex
	requests []recordedRequest
	handler  func(req *http.Request, body []byte) (int, http.Header, []byte)
}

func (c *captureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
	}
	c.mu.Lock()
	c.requests = append(c.requests, recordedRequest{
		Method: req.Method, URL: req.URL.String(), Header: req.Header.Clone(), Body: body,
	})
	h := c.handler
	c.mu.Unlock()
	status, headers, data := h(req, body)
	if headers == nil {
		headers = http.Header{}
	}
	return &http.Response{
		StatusCode: status, Header: headers,
		Body: io.NopCloser(bytes.NewReader(data)), Request: req,
	}, nil
}

func (c *captureTransport) paths() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, 0, len(c.requests))
	for _, r := range c.requests {
		out = append(out, r.URL)
	}
	return out
}

func (c *captureTransport) pathOnly() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, 0, len(c.requests))
	for _, r := range c.requests {
		u, err := url.Parse(r.URL)
		if err != nil {
			out = append(out, r.URL)
			continue
		}
		out = append(out, u.Path)
	}
	return out
}

func (c *captureTransport) last() recordedRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.requests[len(c.requests)-1]
}

func newTestClient(h func(*http.Request, []byte) (int, http.Header, []byte)) (*client.Client, *captureTransport) {
	tr := &captureTransport{handler: h}
	return &client.Client{
		HTTP: &http.Client{Transport: tr},
		Now:  func() time.Time { return time.Unix(1700000000, 0) },
	}, tr
}

func testIdentity() client.Identity {
	return client.Identity{
		UserID:     12345,
		Token:      "test-token",
		Mid:        "mid-123456",
		Dfid:       "dfid-98765",
		UUID:       "-",
		GUID:       "12345678-1234-4123-8123-123456789abc",
		Mac:        "02:00:00:00:00:00",
		DeviceName: "mimao",
	}
}

func testSession(c *client.Client, id client.Identity) *api.Session {
	return &api.Session{
		Client:       c,
		EnsureDevice: func(context.Context) (client.Identity, error) { return id, nil },
		LoadIdentity: func() (client.Identity, error) { return id, nil },
		SaveIdentity: func(client.Identity) error { return nil },
	}
}

func jsonResponse(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func apiError(t *testing.T, err error) *client.APIError {
	t.Helper()
	apiErr, ok := client.AsAPIError(err)
	if !ok {
		t.Fatalf("expected *client.APIError, got %T: %v", err, err)
	}
	return apiErr
}

func TestSearchSongsRequestAndDecode(t *testing.T) {
	const songJSON = `{"status":1,"error_code":0,"data":{"page":1,"pagesize":30,"total":1,"lists":[
		{"MixSongID":"998877","Audioid":555,"FileHash":"0123456789ABCDEF0123456789ABCDEF","SongName":"夜曲",
		 "Singers":[{"id":42,"name":"周杰伦"}],"AlbumID":"321","AlbumName":"十一月的萧邦","Duration":235,
		 "Image":"https://img.kugou.com/{size}/cover.jpg","Privilege":2,"HQFileHash":"aaaa",
		 "HQFileSize":9000,"HQDuration":235,"HQBitrate":320,"HQExtName":"mp3","SQFileHash":"bbbb"}]}}`
	c, tr := newTestClient(func(req *http.Request, body []byte) (int, http.Header, []byte) {
		return 200, nil, []byte(songJSON)
	})
	id := testIdentity()
	s := testSession(c, id)
	page, err := api.SearchSongs(context.Background(), s, api.SearchQuery{Keyword: "夜曲", Page: 1, PageSize: 30})
	if err != nil {
		t.Fatalf("SearchSongs: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].Title != "夜曲" || page.Items[0].ID != "998877" {
		t.Fatalf("unexpected song: %+v", page.Items)
	}
	song := page.Items[0]
	if song.DurationMs == nil || *song.DurationMs != 235000 {
		t.Fatalf("duration should be ms: %+v", song.DurationMs)
	}
	if song.CoverURL != "https://img.kugou.com/240/cover.jpg" {
		t.Fatalf("cover placeholder not replaced: %s", song.CoverURL)
	}
	if len(song.Resources) != 2 || song.Resources[0].Quality != "320" || *song.Resources[0].Hash != "aaaa" {
		t.Fatalf("resources folded incorrectly: %+v", song.Resources)
	}
	if song.Resources[0].BitRateBps == nil || *song.Resources[0].BitRateBps != 320000 {
		t.Fatalf("bitrate should be bps: %+v", song.Resources[0])
	}
	last := tr.last()
	if last.Method != "GET" || !strings.Contains(last.URL, "/v2/search/song") {
		t.Fatalf("unexpected request: %s %s", last.Method, last.URL)
	}
	if got := last.Header.Get("x-router"); got != "complexsearch.kugou.com" {
		t.Fatalf("x-router = %q", got)
	}
	if got := last.Header.Get("User-Agent"); got != client.DefaultUserAgent {
		t.Fatalf("User-Agent = %q", got)
	}
	q := last.URL[strings.Index(last.URL, "?")+1:]
	params := mustParseQuery(t, q)
	for key, want := range map[string]string{
		"appid": "3116", "clientver": "201", "keyword": "夜曲", "page": "1", "pagesize": "30",
		"platform": "AndroidFilter", "iscorrection": "1", "userid": "12345", "clienttime": "1700000000",
		"privilegefilter": "0", "area_code": "1", "dopicfull": "1",
	} {
		if params.Get(key) != want {
			t.Errorf("param %s = %q, want %q", key, params.Get(key), want)
		}
	}
	p := queryToMap(params)
	delete(p, "signature")
	if got := client.SignatureAndroid(p, nil); got != params.Get("signature") {
		t.Fatalf("signature mismatch: got %s, want %s", params.Get("signature"), got)
	}

	// Validation fails locally without any HTTP request.
	before := len(tr.paths())
	for _, q := range []api.SearchQuery{
		{Keyword: "  ", Page: 1, PageSize: 30},
		{Keyword: "a", Page: 0, PageSize: 30},
		{Keyword: "a", Page: 1, PageSize: 101},
	} {
		_, err := api.SearchSongs(context.Background(), s, q)
		if apiError(t, err).Kind != client.KindInput {
			t.Fatalf("expected input error for %+v, got %v", q, err)
		}
	}
	if len(tr.paths()) != before {
		t.Fatal("validation should not issue HTTP requests")
	}
}

func mustParseQuery(t *testing.T, raw string) url.Values {
	t.Helper()
	values, err := url.ParseQuery(raw)
	if err != nil {
		t.Fatal(err)
	}
	return values
}

func intPtr(v int) *int { return &v }

func base64Encode(data []byte) string { return base64.StdEncoding.EncodeToString(data) }

func base64Decode(text string) ([]byte, error) { return base64.StdEncoding.DecodeString(text) }

func queryToMap(values url.Values) map[string]string {
	out := map[string]string{}
	for k, v := range values {
		if len(v) > 0 {
			out[k] = v[0]
		}
	}
	return out
}

func TestPlaybackChainAndSingleBusinessFallback(t *testing.T) {
	var trackerCalls int
	c, tr := newTestClient(func(req *http.Request, body []byte) (int, http.Header, []byte) {
		switch req.URL.Path {
		case "/v1/user_verify":
			return 200, nil, []byte(`{"status":1,"error_code":0,"data":{"valid":1,"auth":"user-auth-token"}}`)
		case "/v1/authorization":
			return 200, nil, []byte(`{"status":1,"error_code":0,"data":{"auth":"song-auth-token","open_time":1700000001}}`)
		case "/tracker/v5/url":
			trackerCalls++
			q := req.URL.Query()
			if trackerCalls == 1 {
				if q.Get("quality") != "320" {
					t.Errorf("first tracker quality = %s, want 320", q.Get("quality"))
				}
				return 200, nil, []byte(`{"status":0,"error_code":12345}`)
			}
			if q.Get("quality") != "128" {
				t.Errorf("fallback tracker quality = %s, want 128", q.Get("quality"))
			}
			return 200, nil, []byte(`{"status":1,"hash":"0123456789abcdef0123456789abcdef","url":["https://cdn.kugou.com/a.mp3"],"backupUrl":["https://cdn2.kugou.com/a.mp3"],"timeLength":210,"std_hash_time":209500,"extName":"mp3","fileName":"a.mp3","volume":-5.5}`)
		default:
			return 404, nil, []byte(`{}`)
		}
	})
	id := testIdentity()
	s := testSession(c, id)
	song := models.Song{
		ID: "998877", Hash: "0123456789ABCDEF0123456789ABCDEF", AlbumID: "321",
		Title: "夜曲", AudioID: intPtr(42), // AudioID must never be used as album_audio_id
	}
	source, err := api.ResolvePlayback(context.Background(), s, song, models.QualityHigher, "")
	if err != nil {
		t.Fatalf("ResolvePlayback: %v", err)
	}
	if source.PrimaryURL() != "https://cdn.kugou.com/a.mp3" || len(source.BackupURLs) != 1 {
		t.Fatalf("unexpected playback source: %+v", source)
	}
	if source.DurationMs == nil || *source.DurationMs != 210000 {
		t.Fatalf("timeLength should be seconds→ms: %+v", source.DurationMs)
	}
	if source.StandardDurationMs == nil || *source.StandardDurationMs != 209500 {
		t.Fatalf("std_hash_time should be passed through: %+v", source.StandardDurationMs)
	}
	paths := tr.pathOnly()
	wantPaths := []string{
		"/v1/user_verify",
		"/v1/authorization",
		"/tracker/v5/url",
		"/tracker/v5/url",
	}
	if strings.Join(paths, "|") != strings.Join(wantPaths, "|") {
		t.Fatalf("call order = %v, want %v", paths, wantPaths)
	}
	trackerURL := tr.paths()[2]
	q := mustParseQuery(t, trackerURL[strings.Index(trackerURL, "?")+1:])
	params := queryToMap(q)
	if len(params) < 24 {
		t.Fatalf("tracker should send >=24 params, got %d", len(params))
	}
	if params["clientver"] != "11561" || params["module_id"] != "51" || params["album_audio_id"] != "998877" {
		t.Fatalf("wrong tracker params: %+v", params)
	}
	if params["key"] != client.TrackerKey(strings.ToLower(song.Hash), id.Mid, id.UserID) {
		t.Fatal("tracker key mismatch")
	}
	if params["hash"] != strings.ToLower(song.Hash) {
		t.Fatal("hash must be lowercase")
	}
	if authReq := tr.requests[1]; authReq.URL[strings.Index(authReq.URL, "?")+1:] != "" {
		p := queryToMap(mustParseQuery(t, authReq.URL[strings.Index(authReq.URL, "?")+1:]))
		if p["clientver"] != "11561" || p["album_audio_id"] != "998877" || p["hash"] != strings.ToLower(song.Hash) {
			t.Fatalf("song_auth params wrong: %+v", p)
		}
	}

	// Injected authorization skips user_verify.
	c2, tr2 := newTestClient(func(req *http.Request, body []byte) (int, http.Header, []byte) {
		switch req.URL.Path {
		case "/v1/authorization":
			return 200, nil, []byte(`{"status":1,"error_code":0,"data":{"auth":"song-auth","open_time":1}}`)
		case "/tracker/v5/url":
			return 200, nil, []byte(`{"status":1,"url":["https://cdn/a.mp3"]}`)
		}
		return 404, nil, []byte(`{}`)
	})
	_, err = api.ResolvePlayback(context.Background(), testSession(c2, id), song, models.QualityHigher, "injected-user-auth")
	if err != nil {
		t.Fatalf("injected auth ResolvePlayback: %v", err)
	}
	for _, p := range tr2.paths() {
		if strings.Contains(p, "user_verify") {
			t.Fatal("injected authorization must skip user_verify")
		}
	}

	// Anonymous business error maps to actionable login error.
	c3, _ := newTestClient(func(req *http.Request, body []byte) (int, http.Header, []byte) {
		return 200, nil, []byte(`{"status":0,"error_code":35002}`)
	})
	anon := client.Identity{Mid: "mid", Dfid: "dfid", GUID: "guid"}
	_, err = api.ResolvePlayback(context.Background(), testSession(c3, anon), song, models.QualityHigher, "")
	if apiError(t, err).Kind != client.KindAuthentication || !strings.Contains(err.Error(), "请先登录酷狗账号后播放") {
		t.Fatalf("expected login-required authentication error, got %v", err)
	}

	// Invalid hash and non-numeric song ID fail before network.
	c4, tr4 := newTestClient(func(req *http.Request, body []byte) (int, http.Header, []byte) {
		return 200, nil, []byte(`{}`)
	})
	for _, bad := range []models.Song{
		{ID: "998877", Hash: "short", AlbumID: "321"},
		{ID: "not-an-int", Hash: song.Hash, AlbumID: "321", AudioID: intPtr(999)},
	} {
		_, err := api.ResolvePlayback(context.Background(), testSession(c4, id), bad, models.QualityHigher, "")
		if apiError(t, err).Kind != client.KindInput {
			t.Fatalf("expected input error for %+v, got %v", bad, err)
		}
	}
	if len(tr4.paths()) != 0 {
		t.Fatal("invalid input must not hit network")
	}
}

func TestErrorMappingAndLyricEnvelope(t *testing.T) {
	c, _ := newTestClient(func(req *http.Request, body []byte) (int, http.Header, []byte) {
		return 200, nil, []byte(`{"status":0,"error_code":20018,"msg":"登录已过期"}`)
	})
	_, err := api.SearchSongs(context.Background(), testSession(c, testIdentity()),
		api.SearchQuery{Keyword: "a", Page: 1, PageSize: 10})
	if apiError(t, err).Kind != client.KindAuthentication {
		t.Fatalf("20018 should map to authentication, got %v", err)
	}

	c, _ = newTestClient(func(req *http.Request, body []byte) (int, http.Header, []byte) {
		return 200, nil, []byte(`{"status":0,"error_code":35005}`)
	})
	_, err = api.UserVerify(context.Background(), c, testIdentity())
	if apiError(t, err).Kind != client.KindAuthentication || *apiError(t, err).Code != 35005 {
		t.Fatalf("user_verify 35005 should map to authentication/35005, got %v", err)
	}

	c, _ = newTestClient(func(req *http.Request, body []byte) (int, http.Header, []byte) {
		return 200, nil, []byte(`not-json`)
	})
	_, err = api.UserVerify(context.Background(), c, testIdentity())
	if apiError(t, err).Kind != client.KindDecode {
		t.Fatalf("invalid JSON should map to decode, got %v", err)
	}

	c, tr := newTestClient(func(req *http.Request, body []byte) (int, http.Header, []byte) {
		return 200, nil, []byte(`{"status":200,"error_code":0,"contenttype":1,"content":"W2FsaWduOnN0YXJ0XQ=="}`)
	})
	lyric, err := api.FetchLyricDownload(context.Background(), testSession(c, testIdentity()),
		api.LyricDownloadQuery{ID: "123", Accesskey: "abc"})
	if err != nil {
		t.Fatalf("FetchLyricDownload: %v", err)
	}
	if lyric.Format != "lrc" || lyric.Encoding != "base64" || lyric.Content != "W2FsaWduOnN0YXJ0XQ==" {
		t.Fatalf("unexpected lyric: %+v", lyric)
	}
	if !strings.Contains(tr.last().URL, "lyrics.kugou.com/download") || !strings.Contains(tr.last().URL, "fmt=krc") {
		t.Fatalf("lyric request wrong: %s", tr.last().URL)
	}

	c, _ = newTestClient(func(req *http.Request, body []byte) (int, http.Header, []byte) {
		return 200, nil, []byte(`{"status":200,"error_code":0,"contenttype":9,"content":"abc"}`)
	})
	_, err = api.FetchLyricDownload(context.Background(), testSession(c, testIdentity()),
		api.LyricDownloadQuery{ID: "123", Accesskey: "abc"})
	if apiError(t, err).Kind != client.KindUnsupported {
		t.Fatalf("unsupported contenttype should map to unsupported, got %v", err)
	}
}

func TestDeviceRegistrationAndIdentityStore(t *testing.T) {
	var capturedBody []byte
	var capturedQuery string
	seed := "abc123"
	c, tr := newTestClient(func(req *http.Request, body []byte) (int, http.Header, []byte) {
		capturedBody = body
		capturedQuery = req.URL.RawQuery
		// Encrypt the response with the injected seed so the envelope can decrypt it.
		respPlain := []byte(`{"status":1,"error_code":0,"data":{"dfid":"real-dfid-001"}}`)
		ciphertext, err := client.AES128CBCPKCS7(respPlain, seed, true)
		if err != nil {
			t.Fatal(err)
		}
		return 200, nil, ciphertext
	})
	id := client.AnonymousIdentity(rand.New(rand.NewSource(7)))
	id = id.WithDfid("-")
	registered, err := api.RegisterDevice(context.Background(), c, id, seed, rand.New(rand.NewSource(11)))
	if err != nil {
		t.Fatalf("RegisterDevice: %v", err)
	}
	if registered.Dfid != "real-dfid-001" || len(capturedBody) == 0 {
		t.Fatalf("unexpected registration: %+v", registered)
	}
	if !strings.HasPrefix(capturedQuery, "dfid=-&mid=311643702104000326981537035053045320973&uuid=-&appid=3116&clientver=11440&clienttime=1700000000&part=1&platid=1&p=") {
		t.Fatalf("registration query order wrong: %s", capturedQuery)
	}
	signedParams := queryToMap(mustParseQuery(t, capturedQuery))
	wantSignature := signedParams["signature"]
	delete(signedParams, "signature")
	if wantSignature != client.SignatureAndroid(signedParams, capturedBody) {
		t.Fatal("registration signature mismatch")
	}
	if tr.last().Header.Get("kg-rc") != "1" {
		t.Fatal("missing kg-rc header")
	}

	// Unassigned device must be its own error kind.
	c2, _ := newTestClient(func(req *http.Request, body []byte) (int, http.Header, []byte) {
		respPlain := []byte(`{"status":1,"error_code":0,"data":[]}`)
		ciphertext, _ := client.AES128CBCPKCS7(respPlain, seed, true)
		return 200, nil, ciphertext
	})
	_, err = api.RegisterDevice(context.Background(), c2, id, seed, nil)
	if apiError(t, err).Kind != client.KindDeviceRegistrationUnassigned {
		t.Fatalf("expected device_registration_unassigned, got %v", err)
	}

	dir := t.TempDir()
	store := client.IdentityStore{Directory: dir}
	loaded, err := store.Load()
	if err != nil || loaded != nil {
		t.Fatalf("empty store load = %v, %v", loaded, err)
	}
	want := id.WithDfid("real-dfid-001").WithAccount(777, "tok", "", "大肥鱼", "")
	if err := store.Save(want); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.Load()
	if err != nil || loaded == nil || loaded.UserID != 777 || loaded.Nickname != "大肥鱼" || loaded.Mid != want.Mid {
		t.Fatalf("roundtrip identity = %+v, %v", loaded, err)
	}
	if !loaded.HasAccount() || !loaded.IsUsable() || loaded.NeedsDeviceRegistration() {
		t.Fatal("identity flags wrong")
	}
	deleted, err := store.Delete()
	if err != nil || !deleted {
		t.Fatalf("delete = %v, %v", deleted, err)
	}
}

func TestListenReportHandshakeAndSessionReuse(t *testing.T) {
	const seed = "0123456789abcdef0123456789abcdef"
	var genCalls, postCalls int
	c, tr := newTestClient(func(req *http.Request, body []byte) (int, http.Header, []byte) {
		switch req.URL.Path {
		case "/v3/qrydid":
			return 200, nil, []byte(`{"status":1,"data":{"deviceid":"dev-001"}}`)
		case "/v2/gen":
			genCalls++
			ciphertext, err := client.AES256CBCPKCS7([]byte(`{"cookie":"ck-001","clienttime":1700000000,"serverstr":"srv"}`),
				[]byte(seed), []byte("1234567890abcdef"), true)
			if err != nil {
				t.Fatal(err)
			}
			return 200, nil, jsonResponse(map[string]any{"status": 1, "data": base64Encode(ciphertext)})
		case "/v2/post":
			postCalls++
			return 200, nil, []byte(`{"status":1,"error_code":0}`)
		}
		return 404, nil, []byte(`{}`)
	})
	id := testIdentity()
	id.UUID = "1234567890abcdef1234567890abcdef"
	id.RenderFingerprint = "fp"
	s := testSession(c, id)
	cache := api.NewListenReportSessionCache()
	clock := func() time.Time { return time.Unix(1700000000, 0) }
	q := models.ListenReportQuery{MixSongID: 998877, Event: models.ListenReportStart}
	for i := 0; i < 2; i++ {
		res, err := api.FetchListenReport(context.Background(), s, q, cache, clock, rand.New(rand.NewSource(5)), seed)
		if err != nil || !res.Accepted {
			t.Fatalf("FetchListenReport #%d: %v", i, err)
		}
	}
	if genCalls != 1 || postCalls != 2 {
		t.Fatalf("session reuse failed: gen=%d post=%d", genCalls, postCalls)
	}
	paths := tr.paths()
	if !strings.Contains(paths[0], "/v3/qrydid") || !strings.Contains(paths[1], "/v2/gen") ||
		!strings.Contains(paths[2], "/v2/post") || !strings.Contains(paths[3], "/v2/post") {
		t.Fatalf("CSCC order wrong: %v", paths)
	}
	// Invalid mixsongid fails locally.
	_, err := api.FetchListenReport(context.Background(), s,
		models.ListenReportQuery{MixSongID: 0, Event: models.ListenReportStart}, cache, clock, nil, "")
	if apiError(t, err).Kind != client.KindInput {
		t.Fatalf("expected input error, got %v", err)
	}
}

func TestEndpointGroupsRequestAssembly(t *testing.T) {
	responses := map[string]string{
		"/ocean/v6/rank/list":                          `{"status":1,"errcode":0,"data":{"info":[{"rankid":"6666","rankname":"飙升榜","rankdesc":"每日更新"}]}}`,
		"/openapi/kmr/v2/rank/audio":                   `{"status":1,"error_code":0,"data":{"total":1,"songlist":[{"album_audio_id":"998877","songname":"晴天","audio_info":{"hash_128":"abcd","duration_128":269000},"album_info":{"album_name":"叶惠美","sizable_cover":"https://img/{size}/a.jpg"},"authors":[{"author_id":42,"author_name":"周杰伦"}]}]}}`,
		"/musicadservice/container/v1/newsong_publish": `{"status":1,"error_code":0,"total":1,"data":[{"album_audio_id":"11","songname":"新歌","audio_info":{"hash_128":"ff"}}]}`,
		"/kmr/v2/albums":                               `{"status":1,"error_code":0,"data":[{"album_id":"321","album_name":"叶惠美","sizable_cover":"https://img/{size}/a.jpg","authors":[{"author_id":42,"author_name":"周杰伦"}]}]}`,
		"/v1/album_audio/lite":                         `{"status":1,"error_code":0,"data":{"total":1,"songs":[{"album_audio_id":"998877","songname":"晴天","audio_info":{"hash":"abcd","duration":269000},"album_id":"321","album_name":"叶惠美","authors":[{"author_id":42,"author_name":"周杰伦"}]}]},"extra":{"disc_cnt":1}}`,
		"/kmr/v3/author":                               `{"status":1,"error_code":0,"data":{"author_id":"42","author_name":"周杰伦","sizable_avatar":"https://img/{size}/av.jpg","long_intro":[{"content":"歌手简介"}]}}`,
		"/openapi/kmr/v2/audio_group/author":           `{"status":1,"error_code":0,"data":{"total":1,"songs":[{"album_audio_id":"998877","songname":"晴天","audio_info":{"hash_128":"abcd","duration":269000},"authors":[{"author_id":42,"author_name":"周杰伦"}]}]}}`,
		"/homediscoverrec/v1/client/home_discover_rec": `{"status":1,"errcode":0,"data":{"items":[{"item_type":"song","song_info":{"mixsongid":"998877","hash_128":"abcd","songname":"晴天","author_name":"周杰伦","album_name":"叶惠美","ori_album_id":"321","timelength_128":269000}}]}}`,
		"/everyday_song_recommend":                     `{"status":1,"error_code":0,"data":{"creation_date":"2026-12-22","sub_title":"每日推荐","song_list":[{"album_audio_id":"998877","hash":"abcd","songname":"晴天","time_length":269,"singerinfo":[{"id":42,"name":"周杰伦"}]}]}}`,
		"/v3/get_list_info":                            `{"status":1,"error_code":0,"data":[{"global_collection_id":"gid-1","name":"华语精选","count":10,"pic":"https://img/{size}/p.jpg"}]}`,
		"/pubsongs/v2/get_other_list_file_nofilt":      `{"status":1,"error_code":0,"data":{"count":1,"songs":[{"album_audio_id":"998877","name":"晴天","hash":"abcd","timelen":269000,"singerinfo":[{"id":42,"name":"周杰伦"}]}]}}`,
		"/v7/get_all_list":                             `{"status":1,"error_code":0,"data":{"userid":12345,"list_count":1,"info":[{"listid":100,"name":"我喜欢的音乐","song_count":3}]}}`,
		"/v3/get_my_info":                              `{"status":1,"error_code":0,"data":{"nickname":"大肥鱼","pic":"https://img/a.jpg","vip_type":1}}`,
		"/v2/qrcode":                                   `{"status":1,"error_code":0,"data":{"qrcode":"key-1","qrcode_img":"data:image/png;base64,AAA"}}`,
		"/v2/get_userinfo_qrcode":                      `{"status":1,"error_code":0,"data":{"status":4,"userid":12345,"token":"tok","nickname":"大肥鱼"}}`,
		"/verifyservice/v3/get_verify_info":            `{"status":1,"error_code":0,"data":{"txappid":1001,"v_type_list":[23,32],"sessionid":"sid-1"}}`,
		"/v4/verify_user_info":                         `{"status":1,"error_code":0}`,
	}
	c, tr := newTestClient(func(req *http.Request, body []byte) (int, http.Header, []byte) {
		if resp, ok := responses[req.URL.Path]; ok {
			return 200, nil, []byte(resp)
		}
		return 404, nil, []byte(`{"status":0,"error_code":404,"path":"` + req.URL.Path + `"}`)
	})
	id := testIdentity()
	s := testSession(c, id)
	ctx := context.Background()

	ranks, err := api.FetchRankList(ctx, s)
	if err != nil || len(ranks) != 1 || ranks[0].Title != "飙升榜" {
		t.Fatalf("FetchRankList: %+v, %v", ranks, err)
	}
	if !strings.Contains(tr.last().URL, "plat=2") || !strings.Contains(tr.last().URL, "withsong=1") {
		t.Fatalf("rank list params wrong: %s", tr.last().URL)
	}
	rankSongs, err := api.FetchRankAudio(ctx, s, api.RankAudioQuery{RankID: 6666})
	if err != nil || len(rankSongs.Songs) != 1 || len(rankSongs.Songs[0].Resources) != 5 {
		t.Fatalf("FetchRankAudio: %+v, %v", rankSongs, err)
	}
	if tr.last().Header.Get("kg-tid") != "369" || !strings.Contains(string(tr.last().Body), `"rank_id":6666`) {
		t.Fatalf("rank audio request wrong: %s %s", tr.last().Header.Get("kg-tid"), tr.last().Body)
	}
	newSongs, err := api.FetchTopSongs(ctx, s)
	if err != nil || len(newSongs.Songs) != 1 || !strings.Contains(string(tr.last().Body), `"rank_id":21608`) {
		t.Fatalf("FetchTopSongs: %+v, %v", newSongs, err)
	}
	album, err := api.FetchAlbumDetail(ctx, s, 321)
	if err != nil || album == nil || album.Title != "叶惠美" || tr.last().Header.Get("kg-tid") != "255" {
		t.Fatalf("FetchAlbumDetail: %+v, %v", album, err)
	}
	tracks, err := api.FetchAlbumSongs(ctx, s, api.AlbumSongsQuery{ID: 321})
	if err != nil || len(tracks.Page.Items) != 1 || tracks.DiscCount == nil || *tracks.DiscCount != 1 {
		t.Fatalf("FetchAlbumSongs: %+v, %v", tracks, err)
	}
	artist, err := api.FetchArtistDetail(ctx, s, 42)
	if err != nil || artist == nil || artist.Name != "周杰伦" || tr.last().Header.Get("kg-tid") != "36" {
		t.Fatalf("FetchArtistDetail: %+v, %v", artist, err)
	}
	artistSongs, err := api.FetchArtistAudiosNew(ctx, s, api.ArtistAudiosQuery{ID: 42})
	if err != nil || len(artistSongs.Items) != 1 || !strings.Contains(tr.last().URL, "sort=2") {
		t.Fatalf("FetchArtistAudiosNew: %+v, %v", artistSongs, err)
	}
	home, err := api.FetchHomeDiscover(ctx, s, api.HomeDiscoverQuery{})
	if err != nil || len(home.Items) != 1 || home.Items[0].Song == nil || home.Items[0].Song.Title != "晴天" {
		t.Fatalf("FetchHomeDiscover: %+v, %v", home, err)
	}
	if !strings.Contains(tr.last().URL, "clientver=20809") || !strings.Contains(string(tr.last().Body), `"pagesize":4`) {
		t.Fatalf("home discover request wrong: %s %s", tr.last().URL, tr.last().Body)
	}
	daily, err := api.FetchEverydayRecommend(ctx, s)
	if err != nil || len(daily.Songs) != 1 || daily.Date != "2026-12-22" || !strings.Contains(tr.last().URL, "platform=ios") {
		t.Fatalf("FetchEverydayRecommend: %+v, %v", daily, err)
	}
	plDetails, err := api.FetchPlaylistDetail(ctx, s, api.PlaylistDetailQuery{GlobalIDs: []string{"gid-1"}})
	if err != nil || len(plDetails) != 1 || plDetails[0].Title != "华语精选" {
		t.Fatalf("FetchPlaylistDetail: %+v, %v", plDetails, err)
	}
	plTracks, err := api.FetchPlaylistTrackAll(ctx, s, api.PlaylistTrackAllQuery{GlobalID: "gid-1", Page: 2, PageSize: 20})
	if err != nil || len(plTracks.Items) != 1 || !strings.Contains(tr.last().URL, "begin_idx=20") {
		t.Fatalf("FetchPlaylistTrackAll: %+v, %v", plTracks, err)
	}
	userPlaylists, err := api.FetchUserPlaylist(ctx, s, api.UserPlaylistQuery{Page: 1, PageSize: 20})
	if err != nil || len(userPlaylists.Page.Items) != 1 || tr.last().Header.Get("x-router") != "cloudlist.service.kugou.com" {
		t.Fatalf("FetchUserPlaylist: %+v, %v", userPlaylists, err)
	}
	profile, err := api.FetchUserDetail(ctx, s)
	if err != nil || profile.Nickname != "大肥鱼" || tr.last().Header.Get("x-router") != "usercenter.kugou.com" {
		t.Fatalf("FetchUserDetail: %+v, %v", profile, err)
	}
	qrSession, err := api.StartQrLogin(ctx, c, id)
	if err != nil || qrSession.Key != "key-1" {
		t.Fatalf("StartQrLogin: %+v, %v", qrSession, err)
	}
	qrStatus, err := api.PollQrLogin(ctx, c, id, qrSession.Key)
	if err != nil || qrStatus.State != models.QrStateAuthorized || qrStatus.Authorization == nil || qrStatus.Authorization.UserID != 12345 {
		t.Fatalf("PollQrLogin: %+v, %v", qrStatus, err)
	}
	verifyCfg, err := api.FetchVerifyInfo(ctx, s, api.VerifyInfoQuery{EventID: "evt-1"})
	if err != nil || len(verifyCfg.AvailableTypes) != 2 {
		t.Fatalf("FetchVerifyInfo: %+v, %v", verifyCfg, err)
	}
	ack, err := api.FetchVerifyUserInfo(ctx, s,
		api.VerifyUserInfoQuery{EventID: "evt-1", VerifyType: 23, Proof: "1234"},
		&api.SidedtFingerprint{SID: "sid", EDT: "edt"}, "abcd1234", rand.New(rand.NewSource(1)), clockFixed)
	if err != nil || !ack.Accepted || !strings.Contains(tr.last().URL, "clientver=11510") {
		t.Fatalf("FetchVerifyUserInfo: %+v, %v", ack, err)
	}
}

func clockFixed() time.Time { return time.Unix(1700000000, 0) }

func TestCloudPlaylistWrites(t *testing.T) {
	responses := map[string]string{
		"/cloudlist.service/v5/add_list": `{"status":1,"error_code":0,"data":{"userid":12345,"total_ver":1,"list_count":2,"info":{"listid":200,"status":1}}}`,
		"/v7/get_all_list":               `{"status":1,"error_code":0,"data":{"userid":12345,"total_ver":1,"info":[{"listid":200,"name":"我喜欢的音乐","song_count":4,"type":0,"total_ver":1,"sort":0,"global_collection_id":"gid-200"}]}}`,
		"/v1/modify_list":                `{"status":1,"error_code":0,"data":{"userid":12345,"total_ver":2,"info":{"listid":200,"status":1,"pic":"https://img/{size}/custom.jpg"}}}`,
		"/v2/delete_list":                `{"status":1,"error_code":0,"data":{"userid":12345,"total_ver":3,"info":[{"listid":200,"status":1}]}}`,
		"/cloudlist.service/v6/add_song": `{"status":1,"error_code":0,"data":{"userid":12345,"listid":200,"status":1,"list_ver":4,"count":5}}`,
		"/v4/delete_songs":               `{"status":1,"error_code":0,"data":{"userid":12345,"listid":200,"status":1,"list_ver":5,"count":4}}`,
	}
	// Two encrypted endpoints use the same fixed seed so the fake transport can
	// decrypt their bodies with the known AES-128-CBC key/iv.
	seed := "aB3dE7"
	c, tr := newTestClient(func(req *http.Request, body []byte) (int, http.Header, []byte) {
		switch req.URL.Path {
		case "/v1/modify_list":
			plain, err := client.AES128CBCPKCS7(body, seed, false)
			if err != nil || !bytes.Contains(plain, []byte(`"name":"改名歌单"`)) {
				t.Errorf("modify_list envelope invalid: %s %v", plain, err)
			}
			respCipher, _ := client.AES128CBCPKCS7([]byte(responses[req.URL.Path]), seed, true)
			return 200, nil, respCipher
		case "/v2/delete_list":
			cipher, err := base64Decode(string(body))
			if err != nil {
				return 500, nil, []byte(`{}`)
			}
			plain, err := client.AES128CBCPKCS7(cipher, seed, false)
			if err != nil || !bytes.Contains(plain, []byte(`"listid":200`)) {
				t.Errorf("delete_list envelope invalid: %s %v", plain, err)
			}
			respCipher, _ := client.AES128CBCPKCS7([]byte(responses[req.URL.Path]), seed, true)
			return 200, nil, respCipher
		}
		return 200, nil, []byte(responses[req.URL.Path])
	})
	id := testIdentity()
	s := testSession(c, id)
	ctx := context.Background()

	created, err := api.FetchPlaylistAdd(ctx, s, models.PlaylistAddQuery{Title: "自建歌单", IsPrivate: false})
	if err != nil || created.CloudListID == nil || *created.CloudListID != 200 {
		t.Fatalf("FetchPlaylistAdd: %+v, %v", created, err)
	}
	userLists, err := api.FetchUserPlaylist(ctx, s, api.UserPlaylistQuery{Page: 1, PageSize: 20})
	if err != nil || len(userLists.Page.Items) != 1 {
		t.Fatalf("FetchUserPlaylist: %+v, %v", userLists, err)
	}
	if err := s.SaveIdentity(id); err != nil {
		t.Fatal(err)
	}
	title := "改名歌单"
	cover := "custom/abc.png"
	updated, err := api.FetchPlaylistUpdate(ctx, s, models.PlaylistUpdateQuery{
		CloudListID: 200, TotalRevision: 1, SortIndex: 0,
		Title: &title, Description: "desc", Tags: "", CoverReference: &cover,
	}, seed)
	if err != nil || updated.CoverURL != "https://img/240/custom.jpg" {
		t.Fatalf("FetchPlaylistUpdate: %+v, %v", updated, err)
	}
	deleted, err := api.FetchPlaylistDel(ctx, s, models.PlaylistDelQuery{CloudListID: 200}, seed)
	if err != nil || deleted.CloudListID == nil || *deleted.CloudListID != 200 {
		t.Fatalf("FetchPlaylistDel: %+v, %v", deleted, err)
	}
	added, err := api.FetchPlaylistTracksAdd(ctx, s, models.PlaylistTracksAddQuery{
		CloudListID: 200,
		Tracks: []models.PlaylistTrackInput{{
			Title: "晴天", Hash: "0123456789abcdef0123456789abcdef", AlbumID: 321, SongID: 998877,
		}},
	})
	if err != nil || added.Revision == nil || *added.Revision != 4 {
		t.Fatalf("FetchPlaylistTracksAdd: %+v, %v", added, err)
	}
	removed, err := api.FetchPlaylistTracksDel(ctx, s, models.PlaylistTracksDelQuery{
		CloudListID: 200, FileIDs: []int{555},
	})
	if err != nil || removed.Revision == nil || *removed.Revision != 5 {
		t.Fatalf("FetchPlaylistTracksDel: %+v, %v", removed, err)
	}
	if tr.last().Header.Get("x-router") != "cloudlist.service.kugou.com" {
		t.Fatalf("delete_songs router missing: %+v", tr.last().Header)
	}
	if len(tr.paths()) != 6 {
		t.Fatalf("unexpected request count: %v", tr.paths())
	}
}
