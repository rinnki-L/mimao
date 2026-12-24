package audio

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestXiaoYinSearchDetailAndStream(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if got := q.Get("keyword"); got != "完美世界" {
			t.Fatalf("keyword = %q", got)
		}
		if q.Get("act") != "list" || q.Get("mod") != "movie" || q.Get("classid") != "0" {
			t.Fatalf("act=%q mod=%q classid=%q", q.Get("act"), q.Get("mod"), q.Get("classid"))
		}
		if got := q.Get("page"); got != "1" || q.Get("pagesize") != "15" {
			t.Fatalf("page=%q pagesize=%q", q.Get("page"), q.Get("pagesize"))
		}
		_, _ = w.Write([]byte(`{"code":1,"data":{"total":2,"list":[
			{"id":107805,"title":"完美世界","player":"主播甲","titlepic":"https://c/1.jpg","moviesay":"简介","filetype":"完结"},
			{"id":15626,"title":"完美世界 有声版","player":"主播乙","titlepic":"https://c/2.jpg","moviesay":"简介2","filetype":"连载"}
		]}}`))
	})
	mux.HandleFunc("/detail", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("mod") != "movie" || q.Get("act") != "movielist" {
			t.Fatalf("mod=%q act=%q", q.Get("mod"), q.Get("act"))
		}
		if got := q.Get("id"); got != "107805" {
			t.Fatalf("id = %q", got)
		}
		if got := q.Get("pagesize"); got != "100" {
			t.Fatalf("pagesize = %q", got)
		}
		_, _ = w.Write([]byte(`{"code":"1","data":{"count":2,"moielist":[
			{"id":99,"title":"第一集"},
			{"id":100,"title":"第二集"}
		]}}`))
	})
	mux.HandleFunc("/stream", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("act") != "wapseries" || q.Get("mod") != "movie" {
			t.Fatalf("act=%q mod=%q", q.Get("act"), q.Get("mod"))
		}
		if got := q.Get("id"); got != "107805" {
			t.Fatalf("id = %q", got)
		}
		if got := q.Get("t"); got != "1700000000" {
			t.Fatalf("t = %q", got)
		}
		signed := "act=wapseries&id=107805&mod=movie&movieId=" + q.Get("movieId") + "&t=1700000000&token=test-salt"
		sum := md5.Sum([]byte(signed))
		if got := q.Get("token"); got != hex.EncodeToString(sum[:]) {
			_, _ = w.Write([]byte(`{"code":"0","message":"签名错误"}`))
			return
		}
		if q.Get("movieId") == "100" {
			_, _ = w.Write([]byte(`{"code":"0","message":"付费内容，请购买后收听"}`))
			return
		}
		if q.Get("movieId") != "99" {
			t.Fatalf("movieId = %q", q.Get("movieId"))
		}
		_, _ = w.Write([]byte(`{"code":"1","data":{"SeriesUrl":"https://a/107805/99.m4a"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoYinSource(srv.Client())
	src.searchURL = srv.URL + "/search"
	src.detailURL = srv.URL + "/detail"
	src.streamURL = srv.URL + "/stream"
	src.tokenSalt = "test-salt"
	src.now = func() time.Time { return time.Unix(1700000000, 0) }

	if src.ID() != "xiaoyin" || src.Name() == "" {
		t.Fatalf("identity = %q / %q", src.ID(), src.Name())
	}

	books, err := src.Search(context.Background(), "完美世界")
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 2 {
		t.Fatalf("expected 2 books, got %+v", books)
	}
	if books[0].ID != "107805" || books[0].Author != "主播甲" || books[0].SourceID != "xiaoyin" || books[0].SourceName != "小音听书" {
		t.Fatalf("unexpected book: %+v", books[0])
	}

	chapters, err := src.Detail(context.Background(), books[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 2 || chapters[0].ID != "107805_99" || chapters[0].Extra != "107805_99" || chapters[0].Index != 99 || chapters[0].Title != "第一集" {
		t.Fatalf("unexpected chapters: %+v", chapters)
	}

	stream, err := src.Stream(context.Background(), books[0], chapters[0])
	if err != nil || stream != "https://a/107805/99.m4a" {
		t.Fatalf("stream=%q err=%v", stream, err)
	}

	// 付费章节不返回地址时给出清晰中文错误。
	if _, err := src.Stream(context.Background(), books[0], chapters[1]); err == nil || !strings.Contains(err.Error(), "付费内容") {
		t.Fatalf("expected paid error, got %v", err)
	}
}

func TestXiaoYinGenerateToken(t *testing.T) {
	src := NewXiaoYinSource(http.DefaultClient)
	src.tokenSalt = "test-salt"
	got := src.generateXiaoYinToken("107805", "99", 1700000000, "")
	signed := "act=wapseries&id=107805&mod=movie&movieId=99&t=1700000000&token=test-salt"
	sum := md5.Sum([]byte(signed))
	want := hex.EncodeToString(sum[:])
	if got != want {
		t.Fatalf("token = %q, want %q", got, want)
	}
}

func TestXiaoYinErrors(t *testing.T) {
	src := NewXiaoYinSource(http.DefaultClient)
	if _, err := src.Search(context.Background(), "  "); err == nil {
		t.Fatal("expected empty keyword error")
	}
	if _, err := src.Detail(context.Background(), Book{}); err == nil {
		t.Fatal("expected missing album error")
	}
	if _, err := src.Stream(context.Background(), Book{}, Chapter{ID: "bad"}); err == nil {
		t.Fatal("expected invalid track id error")
	}
}
