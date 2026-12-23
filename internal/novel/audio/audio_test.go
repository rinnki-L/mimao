package audio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestXiaoBoSearchAndDetail(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("keyword"); got != "好书快读" {
			t.Fatalf("keyword = %q", got)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"list":[{"id":3331832,"name":"好书快读（1年级）","cover":"http://c/1.jpg","total":2,"extra":{"author":"主播A"}}]}}`))
	})
	mux.HandleFunc("/units", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("album_id"); got != "3331832" {
			t.Fatalf("album_id = %q", got)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"total":2,"list":[{"id":1,"title":"第一章","duration":60,"file":"http://a/1.m4a"},{"id":2,"title":"第二章","duration":61,"file":"http://a/2.m4a"}]}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoBoSource(srv.Client())
	src.searchURL = srv.URL + "/search"
	src.unitsURL = srv.URL + "/units"

	books, err := src.Search(context.Background(), "好书快读")
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 1 || books[0].ID != "3331832" || books[0].Author != "主播A" || books[0].SourceName != "小博听书" {
		t.Fatalf("unexpected books: %+v", books)
	}
	chapters, err := src.Detail(context.Background(), books[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 2 || chapters[0].URL != "http://a/1.m4a" || chapters[0].Index != 1 {
		t.Fatalf("unexpected chapters: %+v", chapters)
	}
	stream, err := src.Stream(context.Background(), books[0], chapters[0])
	if err != nil || stream != "http://a/1.m4a" {
		t.Fatalf("stream = %q err=%v", stream, err)
	}
}

func TestXiaoBoEmptyKeyword(t *testing.T) {
	src := NewXiaoBoSource(http.DefaultClient)
	if _, err := src.Search(context.Background(), "  "); err == nil {
		t.Fatal("expected empty keyword error")
	}
}
