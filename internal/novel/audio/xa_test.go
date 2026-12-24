package audio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestXASearchDetailAndStream(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("kw") != "剑来" || q.Get("core") != "album" || q.Get("page") != "1" || q.Get("rows") != "20" {
			t.Fatalf("unexpected search query: %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"ret":0,"data":{"albumViews":{"albums":[
			{"albumInfo":{"id":123456,"title":"剑来","nickname":"主播甲","tracks":2,"cover_path":"albumcover/a.jpg!op_type=1&columns=100","intro":"简介","is_finished":2,"vipFreeType":"0"}},
			{"albumInfo":{"id":"789","title":"剑来 会员版","nickname":"主播乙","tracks":"50","cover_path":"https://c/2.jpg","intro":"简介2"}}
		]}}}`))
	})
	mux.HandleFunc("/album/track/123456/false/1/200", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ret":0,"tracks":{"totalCount":2,"list":[
			{"trackId":111,"title":"第一集","duration":120,"isFree":true,"priceTypeId":0,"playUrl64":"https://a/1.m4a"},
			{"trackId":"222","title":"第二集","duration":"60","isFree":false,"priceTypeId":1,"playUrl64":"","playPathAacv164":""}
		]}}`))
	})
	mux.HandleFunc("/album/track/789/false/1/200", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ret":0,"tracks":{"totalCount":0,"list":[]}}`))
	})
	mux.HandleFunc("/play", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("id") != "222" || r.URL.Query().Get("ptype") != "1" {
			t.Fatalf("unexpected stream query: %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"ret":200,"msg":"success","data":{"trackId":222,"canPlay":true,"src":"https://a/2.m4a"}}`))
	})
	mux.HandleFunc("/play-empty", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ret":200,"msg":"success","data":{"trackId":222,"canPlay":false,"isPaid":true,"src":""}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXASource(srv.Client())
	if src.ID() != "xa" || src.Name() != "喜马拉雅" {
		t.Fatalf("id=%q name=%q", src.ID(), src.Name())
	}
	src.searchURL = srv.URL + "/search"
	src.detailURL = srv.URL + "/album/track"
	src.streamURL = srv.URL + "/play"

	books, err := src.Search(context.Background(), "剑来")
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 2 {
		t.Fatalf("expected both free and paid albums, got %+v", books)
	}
	if books[0].ID != "123456" || books[0].SourceID != "xa" || books[0].SourceName != "喜马拉雅" || books[0].ChapterCount != 2 {
		t.Fatalf("unexpected book[0]: %+v", books[0])
	}
	if want := "https://imagev2.xmcdn.com/albumcover/a.jpg!op_type=3&columns=200&rows=200"; books[0].CoverURL != want {
		t.Fatalf("cover=%q want %q", books[0].CoverURL, want)
	}
	if books[1].ID != "789" || books[1].ChapterCount != 50 || books[1].CoverURL != "https://c/2.jpg" {
		t.Fatalf("unexpected book[1]: %+v", books[1])
	}

	chapters, err := src.Detail(context.Background(), books[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 2 || chapters[0].URL != "https://a/1.m4a" || chapters[0].Extra != "111" {
		t.Fatalf("unexpected chapters: %+v", chapters)
	}
	if chapters[1].URL != "" || chapters[1].Duration.Seconds() != 60 {
		t.Fatalf("unexpected chapter[1]: %+v", chapters[1])
	}

	stream, err := src.Stream(context.Background(), books[0], chapters[0])
	if err != nil || stream != "https://a/1.m4a" {
		t.Fatalf("direct stream=%q err=%v", stream, err)
	}
	stream, err = src.Stream(context.Background(), books[0], chapters[1])
	if err != nil || stream != "https://a/2.m4a" {
		t.Fatalf("resolved stream=%q err=%v", stream, err)
	}

	// 公开接口拿不到地址时返回清晰中文错误。
	src.streamURL = srv.URL + "/play-empty"
	if _, err := src.Stream(context.Background(), books[0], chapters[1]); err == nil || !strings.Contains(err.Error(), "未返回播放地址") {
		t.Fatalf("expected clear error, got %v", err)
	}

	if _, err := src.Detail(context.Background(), books[1]); err == nil {
		t.Fatal("expected error for empty album")
	}
	if _, err := src.Search(context.Background(), "  "); err == nil {
		t.Fatal("expected error for empty keyword")
	}
}
