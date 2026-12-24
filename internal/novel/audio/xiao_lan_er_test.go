package audio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestXiaoLanErSearchDetailAndStream(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("keyWord"); got != "红楼梦" {
			t.Fatalf("keyWord = %q", got)
		}
		if r.Header.Get("Cookie") == "" {
			t.Fatal("search must send session cookie")
		}
		_, _ = w.Write([]byte(`{"status":0,"data":{"bookResult":{"count":1,"list":[{"id":58792,"name":"红楼梦","announcer":"主播甲","cover":"https://c/1.jpg","desc":"简介","sections":120}]}}}`))
	})
	mux.HandleFunc("/menu", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("bookId"); got != "58792" {
			t.Fatalf("bookId = %q", got)
		}
		if r.Header.Get("Cookie") == "" {
			t.Fatal("menu must send session cookie")
		}
		_, _ = w.Write([]byte(`{"status":0,"sections":1,"list":[{"id":13405804,"sectionId":"13405804","section":1,"name":"第一回","length":60,"payType":0}]}`))
	})
	mux.HandleFunc("/play", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("section"); got != "1" {
			t.Fatalf("section = %q", got)
		}
		if got := r.URL.Query().Get("resId"); got != "13405804" {
			t.Fatalf("resId = %q", got)
		}
		if got := r.URL.Query().Get("entityType"); got != "3" {
			t.Fatalf("entityType = %q", got)
		}
		if r.Header.Get("Cookie") == "" {
			t.Fatal("stream must send session cookie")
		}
		_, _ = w.Write([]byte(`{"status":0,"data":{"path":"https://a/1.m4a"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoLanErSource(srv.Client())
	src.searchURL = srv.URL + "/search"
	src.menuURL = srv.URL + "/menu"
	src.playURL = srv.URL + "/play"
	src.cookie = "test-session"

	books, err := src.Search(context.Background(), "红楼梦")
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 1 || books[0].ID != "58792" || books[0].SourceName != xiaoLanErName {
		t.Fatalf("unexpected books: %+v", books)
	}
	chapters, err := src.Detail(context.Background(), books[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 1 || chapters[0].ID != "13405804__1" || chapters[0].Index != 1 {
		t.Fatalf("unexpected chapters: %+v", chapters)
	}
	stream, err := src.Stream(context.Background(), books[0], chapters[0])
	if err != nil || stream != "https://a/1.m4a" {
		t.Fatalf("stream=%q err=%v", stream, err)
	}
}
