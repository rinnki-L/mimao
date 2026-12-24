package audio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func verifySanMaoRequest(t *testing.T, r *http.Request) {
	t.Helper()
	q := r.URL.Query()
	params := make(map[string]string, len(q))
	for k := range q {
		if k == "sign" {
			continue
		}
		params[k] = q.Get(k)
	}
	if got, want := q.Get("sign"), sanMaoSign(params); got != want {
		t.Fatalf("query sign = %q, want %q (params=%v)", got, want, params)
	}

	headers := map[string]string{
		"AUTHORIZATION":  r.Header.Get("AUTHORIZATION"),
		"app-version":    r.Header.Get("app-version"),
		"application-id": r.Header.Get("application-id"),
		"channel":        r.Header.Get("channel"),
		"net-env":        r.Header.Get("net-env"),
		"platform":       r.Header.Get("platform"),
		"qm-params":      r.Header.Get("qm-params"),
		"reg":            r.Header.Get("reg"),
	}
	wantHeaders := map[string]string{
		"AUTHORIZATION":  "",
		"app-version":    "81100",
		"application-id": "com.kmxs.reader",
		"channel":        "unknown",
		"net-env":        "1",
		"platform":       "android",
		"qm-params":      "",
		"reg":            "0",
	}
	for k, want := range wantHeaders {
		if headers[k] != want {
			t.Fatalf("header %s = %q, want %q", k, headers[k], want)
		}
	}
	if got, want := r.Header.Get("sign"), sanMaoSign(wantHeaders); got != want {
		t.Fatalf("header sign = %q, want %q", got, want)
	}
}

func TestSanMaoSignVector(t *testing.T) {
	params := map[string]string{
		"gender":  "3",
		"imei_ip": "2937357107",
		"page":    "1",
		"tab":     "1",
		"wd":      "纪委书记",
	}
	if got, want := sanMaoSign(params), "3fab0f87b4163acfe1d66c8eb19aec68"; got != want {
		t.Fatalf("query sign = %q, want %q", got, want)
	}
	if got, want := sanMaoHeaderSign(), "ba083e0b7826aa834ec85384ce36abbd"; got != want {
		t.Fatalf("header sign = %q, want %q", got, want)
	}
}

func TestSanMaoSearchDetailAndStream(t *testing.T) {
	var searchHits, humanDetailHits, aiDetailHits, albumInfoHits int

	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		searchHits++
		verifySanMaoRequest(t, r)
		q := r.URL.Query()
		if got := q.Get("wd"); got != "纪委书记" {
			t.Fatalf("wd = %q", got)
		}
		if got := q.Get("gender"); got != "3" {
			t.Fatalf("gender = %q", got)
		}
		if got := q.Get("imei_ip"); got != "2937357107" {
			t.Fatalf("imei_ip = %q", got)
		}
		if got := q.Get("page"); got != "1" {
			t.Fatalf("page = %q", got)
		}
		if got := q.Get("tab"); got != "1" {
			t.Fatalf("tab = %q", got)
		}
		_, _ = w.Write([]byte(`{"data":{"books":[
			{"is_audio":"1","album_id":"25059","original_title":"纪委书记","title":"纪委书记","author":"罗晓（主播：正宗）","original_author":"罗晓","image_link":"https://img/1.jpg","intro":"<b>反腐</b>小说","is_over":"1","pay_type":"1"},
			{"is_audio":"1","album_id":"1835900","original_title":"纪委书记（AI）","title":"纪委书记","author":"罗晓","original_author":"罗晓","image_link":"https://img/2.jpg","intro":"AI朗读","is_over":"1","is_vip":"1"},
			{"is_audio":"0","album_id":"999","original_title":"非音频","title":"非音频","author":"某人"}
		]}}`))
	})
	mux.HandleFunc("/album-chapters", func(w http.ResponseWriter, r *http.Request) {
		verifySanMaoRequest(t, r)
		switch r.URL.Query().Get("album_id") {
		case "25059":
			humanDetailHits++
			_, _ = w.Write([]byte(`{"data":{"chapter_list":[
				{"id":"5262744","index":"1","title":"第001集-贪赃枉法","duration":"08:11"},
				{"id":"5262745","index":"2","title":"第002集-被逮捕","duration":"06:50"}
			]}}`))
		case "1835900":
			_, _ = w.Write([]byte(`{"data":{"chapter_list":null}}`))
		default:
			t.Fatalf("unexpected album_id %q", r.URL.Query().Get("album_id"))
		}
	})
	mux.HandleFunc("/ai-chapters", func(w http.ResponseWriter, r *http.Request) {
		verifySanMaoRequest(t, r)
		if got := r.URL.Query().Get("id"); got != "1835900" {
			t.Fatalf("id = %q", got)
		}
		aiDetailHits++
		_, _ = w.Write([]byte(`{"data":{"chapter_lists":[
			{"id":"1","content_md5":"abc123","index":"1","title":"第一章 暗潮涌动","words":"18750"}
		]}}`))
	})
	mux.HandleFunc("/album-info", func(w http.ResponseWriter, r *http.Request) {
		albumInfoHits++
		verifySanMaoRequest(t, r)
		q := r.URL.Query()
		if got := q.Get("new_user"); got != "0" {
			t.Fatalf("new_user = %q", got)
		}
		switch q.Get("chapter_id") {
		case "5262744":
			if got := q.Get("album_id"); got != "25059" {
				t.Fatalf("album_id = %q", got)
			}
			_, _ = w.Write([]byte(`{"data":{"voice_list":[
				{"voice_type":"5","voice_name":"明朗青年","voice_url":"","voice_id":"8"},
				{"voice_type":"3","voice_name":"正宗","voice_url":"https://cdn.example.com/audio/1.mp3?expire=1","voice_id":"25059"}
			]}}`))
		case "1":
			if got := q.Get("album_id"); got != "1835900" {
				t.Fatalf("album_id = %q", got)
			}
			if got := q.Get("content_md5"); got != "abc123" {
				t.Fatalf("content_md5 = %q", got)
			}
			_, _ = w.Write([]byte(`{"data":{"voice_list":[
				{"voice_type":"5","voice_name":"明朗青年","voice_url":"","voice_id":"8"}
			]}}`))
		default:
			t.Fatalf("unexpected chapter_id %q", q.Get("chapter_id"))
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewSanMaoSource(srv.Client())
	src.searchURL = srv.URL + "/search"
	src.albumChaptersURL = srv.URL + "/album-chapters"
	src.aiChaptersURL = srv.URL + "/ai-chapters"
	src.albumInfoURL = srv.URL + "/album-info"

	if src.ID() != "sanmao" || src.Name() != "三毛听书" {
		t.Fatalf("unexpected identity: %s/%s", src.ID(), src.Name())
	}

	books, err := src.Search(context.Background(), "纪委书记")
	if err != nil {
		t.Fatal(err)
	}
	if searchHits != 1 {
		t.Fatalf("searchHits = %d", searchHits)
	}
	if len(books) != 2 {
		t.Fatalf("books = %+v", books)
	}
	if books[0].ID != "25059" || books[0].Title != "纪委书记" || books[0].Author != "罗晓" ||
		books[0].Intro != "反腐小说" || books[0].SourceID != "sanmao" || books[0].SourceName != "三毛听书" || !books[0].Free {
		t.Fatalf("unexpected first book: %+v", books[0])
	}
	if books[1].ID != "1835900" || books[1].Title != "纪委书记（AI）" {
		t.Fatalf("paid/AI result must not be filtered: %+v", books[1])
	}

	humanChapters, err := src.Detail(context.Background(), books[0])
	if err != nil {
		t.Fatal(err)
	}
	if humanDetailHits != 1 || aiDetailHits != 0 {
		t.Fatalf("detail hits human=%d ai=%d", humanDetailHits, aiDetailHits)
	}
	if len(humanChapters) != 2 || humanChapters[0].ID != "5262744" ||
		humanChapters[0].Index != 1 || humanChapters[0].Duration != 8*time.Minute+11*time.Second ||
		humanChapters[0].Extra != "5262744" {
		t.Fatalf("unexpected human chapters: %+v", humanChapters)
	}
	stream, err := src.Stream(context.Background(), books[0], humanChapters[0])
	if err != nil {
		t.Fatal(err)
	}
	if stream != "https://cdn.example.com/audio/1.mp3?expire=1" {
		t.Fatalf("stream = %q", stream)
	}
	if albumInfoHits != 1 {
		t.Fatalf("albumInfoHits = %d", albumInfoHits)
	}

	aiChapters, err := src.Detail(context.Background(), books[1])
	if err != nil {
		t.Fatal(err)
	}
	if humanDetailHits != 1 || aiDetailHits != 1 {
		t.Fatalf("AI detail hits human=%d ai=%d", humanDetailHits, aiDetailHits)
	}
	if len(aiChapters) != 1 || aiChapters[0].ID != "1_abc123" ||
		aiChapters[0].Extra != "1_abc123" || aiChapters[0].Index != 1 || aiChapters[0].Title != "第一章 暗潮涌动" {
		t.Fatalf("unexpected AI chapters: %+v", aiChapters)
	}
	if _, err := src.Stream(context.Background(), books[1], aiChapters[0]); err == nil || !strings.Contains(err.Error(), "AI 朗读") {
		t.Fatalf("AI stream error = %v", err)
	}

	if _, err := src.Search(context.Background(), "  "); err == nil {
		t.Fatal("empty keyword should fail")
	}
	if _, err := src.Detail(context.Background(), Book{}); err == nil {
		t.Fatal("missing album id should fail")
	}
	if _, err := src.Stream(context.Background(), Book{ID: "25059"}, Chapter{}); err == nil {
		t.Fatal("missing chapter id should fail")
	}
}
