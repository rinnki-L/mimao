package audio

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func verifyGatewaySignature(t *testing.T, src *XiaoGouSource, r *http.Request, body string) {
	t.Helper()
	q := r.URL.Query()
	got := q.Get("signature")
	if got == "" {
		t.Fatalf("missing signature in %s", r.URL.String())
	}
	params := make(map[string]string, len(q))
	for k := range q {
		if k == "signature" {
			continue
		}
		params[k] = q.Get(k)
	}
	if want := src.sign(params, body); got != want {
		t.Fatalf("signature mismatch: got %q want %q", got, want)
	}
	if q.Get("appid") != "1005" || q.Get("dfid") != "-" || q.Get("uuid") != "-" {
		t.Fatalf("unexpected base params: %v", q)
	}
	if q.Get("mid") != src.mid {
		t.Fatalf("mid = %q, want %q", q.Get("mid"), src.mid)
	}
	if gotUA := r.Header.Get("User-Agent"); gotUA != xiaoGouUA {
		t.Fatalf("User-Agent = %q", gotUA)
	}
	if r.Header.Get("kg-thash") != "5d816a0" || r.Header.Get("kg-rf") != "B9EDA08A64250DEFFBCADDEE00F8F25F" {
		t.Fatalf("missing gateway headers: %v", r.Header)
	}
}

func TestXiaoGouSearchDetailStream(t *testing.T) {
	src := NewXiaoGouSource(nil)
	src.mid = "testmid"

	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("keyword") != "剑来" || q.Get("category") != "2" || q.Get("showtype") != "1" {
			t.Fatalf("unexpected search query: %v", q)
		}
		_, _ = w.Write([]byte(`{"data":{"info":[
			{"albumid":105824919,"albumname":"剑来广播剧","singername":"主播甲","songcount":82,"imgurl":"https://img/1.jpg","intro":"简介购买须知xxx","category":"2","privilege":10},
			{"albumid":"179620725","albumname":"斗罗大陆","singername":"乙","songcount":"100","imgurl":"https://img/2.jpg","intro":"简介","category":2,"privilege":0}
		]}}`))
	})
	mux.HandleFunc("/longaudio/v2/album_audios", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s", r.Method)
		}
		if r.Header.Get("x-router") != "openapi.kugou.com" || r.Header.Get("KG-TID") != "78" {
			t.Fatalf("missing album headers: %v", r.Header)
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"album_id":"105824919"`) {
			t.Fatalf("unexpected body: %s", body)
		}
		verifyGatewaySignature(t, src, r, string(body))
		_, _ = w.Write([]byte(`{"error_code":0,"total":2,"data":[
			{"hash":"ABCDEF","album_audio_id":709301465,"timelength":120000,"audio_name":"第一集","publish_date":"2020-01-01"},
			{"hash":"1234ab","album_audio_id":"709301466","timelength":60000,"audio_name":"第二集"}
		]}`))
	})
	mux.HandleFunc("/v5/url", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method = %s", r.Method)
		}
		if r.Header.Get("x-router") != "trackercdn.kugou.com" {
			t.Fatalf("missing stream header: %v", r.Header)
		}
		verifyGatewaySignature(t, src, r, "")
		q := r.URL.Query()
		hash := q.Get("hash")
		if hash != "abcdef" || q.Get("album_audio_id") != "709301465" || q.Get("album_id") != "105824919" {
			t.Fatalf("unexpected stream query: %v", q)
		}
		if q.Get("quality") != "128" || q.Get("behavior") != "play" || q.Get("module") != "" {
			t.Fatalf("unexpected stream params: %v", q)
		}
		wantKey := xiaoGouMD5(hash + xiaoGouKeySecret + src.mid + "0")
		if got := q.Get("key"); got != wantKey {
			t.Fatalf("key = %q, want %q", got, wantKey)
		}
		_, _ = w.Write([]byte(`{"url":["https://cdn.kugou.com/1.m4a"],"errcode":0}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	src.client = srv.Client()
	src.searchURL = srv.URL + "/search"
	src.gatewayURL = srv.URL

	books, err := src.Search(context.Background(), "剑来")
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 2 {
		t.Fatalf("expected paid and free albums both returned, got %+v", books)
	}
	if books[0].ID != "105824919" || books[0].SourceID != "xiaogou" || books[0].SourceName != "小狗听书" ||
		books[0].Author != "甲" || books[0].ChapterCount != 82 || books[0].CoverURL != "https://img/1.jpg" {
		t.Fatalf("unexpected book: %+v", books[0])
	}
	if books[0].Intro != "简介" || books[1].ID != "179620725" || books[1].ChapterCount != 100 {
		t.Fatalf("unexpected books: %+v", books)
	}

	chapters, err := src.Detail(context.Background(), books[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 2 {
		t.Fatalf("unexpected chapters: %+v", chapters)
	}
	if chapters[0].Extra != "709301465@abcdef@120000" || chapters[0].Index != 1 ||
		chapters[0].Duration.Milliseconds() != 120000 || chapters[0].Title != "第一集" {
		t.Fatalf("unexpected chapter[0]: %+v", chapters[0])
	}
	if chapters[1].Extra != "709301466@1234ab@60000" || chapters[1].Index != 2 {
		t.Fatalf("unexpected chapter[1]: %+v", chapters[1])
	}

	stream, err := src.Stream(context.Background(), books[0], chapters[0])
	if err != nil || stream != "https://cdn.kugou.com/1.m4a" {
		t.Fatalf("stream=%q err=%v", stream, err)
	}
}

func TestXiaoGouSignatureAndStreamKey(t *testing.T) {
	var streamReq *http.Request
	mux := http.NewServeMux()
	mux.HandleFunc("/v5/url", func(w http.ResponseWriter, r *http.Request) {
		streamReq = r.Clone(context.Background())
		_, _ = w.Write([]byte(`{"url":["https://cdn.kugou.com/2.m4a"]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoGouSource(srv.Client())
	src.gatewayURL = srv.URL
	src.mid = "fixedmid"

	book := Book{ID: "kuGou105824919"}
	chapter := Chapter{ID: "709301465@abcdef@120000"}
	stream, err := src.Stream(context.Background(), book, chapter)
	if err != nil || stream != "https://cdn.kugou.com/2.m4a" {
		t.Fatalf("stream=%q err=%v", stream, err)
	}
	if streamReq == nil {
		t.Fatal("no stream request captured")
	}
	verifyGatewaySignature(t, src, streamReq, "")
	q := streamReq.URL.Query()
	if q.Get("album_id") != "105824919" {
		t.Fatalf("album_id = %q", q.Get("album_id"))
	}
	wantKey := xiaoGouMD5("abcdef" + src.keySecret + "fixedmid" + "0")
	if got := q.Get("key"); got != wantKey {
		t.Fatalf("key = %q, want %q", got, wantKey)
	}
	if q.Get("quality") != "128" || q.Get("IsFreePart") != "0" || q.Get("ssa_flag") != "is_fromtrack" {
		t.Fatalf("unexpected params: %v", q)
	}
}

func TestXiaoGouSignSortsParamsAndBody(t *testing.T) {
	src := &XiaoGouSource{secret: "sec"}
	params := map[string]string{"b": "2", "a": "1"}
	want := md5.Sum([]byte("seca=1b=2{\"x\":1}sec"))
	wantHex := hex.EncodeToString(want[:])
	if got := src.sign(params, `{"x":1}`); got != wantHex {
		t.Fatalf("sign = %q, want %q", got, wantHex)
	}
}

func TestXiaoGouStreamPaidError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v5/url", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"url":[],"errcode":20010,"errmsg":"该资源需付费"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoGouSource(srv.Client())
	src.gatewayURL = srv.URL
	_, err := src.Stream(context.Background(), Book{ID: "105824919"}, Chapter{Extra: "709301465@abcdef@120000"})
	if err == nil {
		t.Fatal("expected paid error")
	}
	if !strings.Contains(err.Error(), "酷狗会员或付费") || !strings.Contains(err.Error(), "请换个资源") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestXiaoGouDetailVerifyRetry(t *testing.T) {
	calls := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/longaudio/v2/album_audios", func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			_, _ = w.Write([]byte(`{"error_code":1,"message":"需要验证"}`))
			return
		}
		_, _ = w.Write([]byte(`{"error_code":"0","total":1,"data":[{"hash":"ab","album_audio_id":1,"timelength":1000,"audio_name":"一"}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoGouSource(srv.Client())
	src.gatewayURL = srv.URL
	oldMid := src.mid
	chapters, err := src.Detail(context.Background(), Book{ID: "105824919"})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(chapters) != 1 || src.mid == oldMid {
		t.Fatalf("calls=%d chapters=%+v midChanged=%v", calls, chapters, src.mid != oldMid)
	}
}
