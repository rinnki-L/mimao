package audio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestXiaoLanSearchDetailAndPaidStream(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("keyWord"); got != "剑来" {
			t.Fatalf("keyWord = %q", got)
		}
		_, _ = w.Write([]byte(`{"status":0,"list":[{"id":62363340,"name":"剑来第1-2季","announcer":"主播甲","cover":"https://c/1.jpg","desc":"简介","sections":82}]}`))
	})
	mux.HandleFunc("/menu", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":0,"sections":2,"list":[{"id":6236334000010085,"section":80,"name":"第一集","payType":2,"length":120},{"id":6236334000010086,"section":81,"name":"第二集","payType":"0","length":60}]}`))
	})
	mux.HandleFunc("/play", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("section"); got != "80" && got != "81" {
			t.Fatalf("section = %q", got)
		}
		if got := r.Header.Get("Cookie"); got == "" && r.URL.Query().Get("section") == "80" {
			t.Fatalf("paid chapter must send session cookie")
		}
		_, _ = w.Write([]byte(`{"status":0,"list":[{"path":"https://a/month/1.m4a"}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoLanSource(srv.Client())
	src.searchURL = srv.URL + "/search"
	src.menuURL = srv.URL + "/menu"
	src.playURL = srv.URL + "/play"
	src.cookie = "test-session"

	books, err := src.Search(context.Background(), "剑来")
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 1 || books[0].SourceName != "小兰听书" || books[0].ChapterCount != 82 {
		t.Fatalf("unexpected books: %+v", books)
	}
	chapters, err := src.Detail(context.Background(), books[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 2 || chapters[0].Extra != "6236334000010085__80__2" {
		t.Fatalf("unexpected chapters: %+v", chapters)
	}
	stream, err := src.Stream(context.Background(), books[0], chapters[0])
	if err != nil || stream != "https://a/month/1.m4a" {
		t.Fatalf("stream=%q err=%v", stream, err)
	}
	stream, err = src.Stream(context.Background(), books[0], chapters[1])
	if err != nil || stream != "https://a/month/1.m4a" {
		t.Fatalf("free stream=%q err=%v", stream, err)
	}
}
