package audio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestXiaoShi2SearchDetailAndStream(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s", r.Method)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if got := r.Form.Get("searchword"); got != "夜的命名术" {
			t.Fatalf("searchword = %q", got)
		}
		_, _ = w.Write([]byte(`<div class="list-works"><ul>
<li><div class="list-book-dt"><a href="/tingshu/18763/">夜的命名术</a><span>连载</span></div>
<div class="book-author"><a>主播甲</a></div><img data-original="/c.jpg"><div class="list-book-des">简介</div></li>
</ul></div>`))
	})
	mux.HandleFunc("/tingshu/18763/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><body><a class="more" href="/catalog/18763/">全部章节</a></body></html>`))
	})
	mux.HandleFunc("/catalog/18763/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write([]byte(`<div class="playlist-top"><span>共 1 集</span></div>
<div class="play-list"><a href="/tingshu/18763/201874.html"><div class="num">1</div>第一集</a></div>`))
			return
		}
		_, _ = w.Write([]byte(`<div class="empty"></div>`))
	})
	mux.HandleFunc("/tingshu/18763/201874.html", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "PostmanRuntime-ApipostRuntime/1.1.0" {
			t.Fatalf("User-Agent = %q", got)
		}
		_, _ = w.Write([]byte(`<html><head><meta name="_c" content="abc"></head></html>`))
	})
	mux.HandleFunc("/api/act/play", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("nid") != "18763" || r.Form.Get("cid") != "201874" {
			t.Fatalf("form = %v", r.Form)
		}
		sc := r.Header.Get("sc")
		if sc == "" || r.Header.Get("st") != sc {
			t.Fatalf("bad sc/st headers: sc=%q st=%q", sc, r.Header.Get("st"))
		}
		if len(sc) != 9 {
			t.Fatalf("sc = %q, want transformed length 9", sc)
		}
		if r.Header.Get("Cookie") == "" {
			t.Fatal("play API must send cookie")
		}
		_, _ = w.Write([]byte(`{"status":200,"url":"https://a/1.m4a"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoShi2Source(srv.Client())
	src.baseURL = srv.URL
	src.searchURL = srv.URL + "/search"
	src.playURL = srv.URL + "/api/act/play"
	src.cookie = "test-session"

	books, err := src.Search(context.Background(), "夜的命名术")
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 1 || books[0].ID != "18763" || books[0].DetailURL != "/tingshu/18763/" ||
		books[0].Author != "主播甲" || books[0].CoverURL != "/c.jpg" || books[0].Title != "夜的命名术" {
		t.Fatalf("unexpected books: %+v", books)
	}
	chapters, err := src.Detail(context.Background(), books[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 1 || chapters[0].ID != "201874" || chapters[0].Title != "第一集" ||
		chapters[0].Extra != "/tingshu/18763/201874.html" {
		t.Fatalf("unexpected chapters: %+v", chapters)
	}
	stream, err := src.Stream(context.Background(), books[0], chapters[0])
	if err != nil || stream != "https://a/1.m4a" {
		t.Fatalf("stream=%q err=%v", stream, err)
	}
}

func TestXiaoShi2StreamErrors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/tingshu/18763/201874.html", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><head><meta name="_c" content="abc"></head></html>`))
	})
	mux.HandleFunc("/api/act/play", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":400,"msg":"这一集没有数据"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoShi2Source(srv.Client())
	src.baseURL = srv.URL
	src.playURL = srv.URL + "/api/act/play"
	src.cookie = "test-session"

	_, err := src.Stream(context.Background(), Book{ID: "18763"}, Chapter{ID: "201874", Extra: "/tingshu/18763/201874.html"})
	if err == nil || !strings.Contains(err.Error(), "这一集没有数据") {
		t.Fatalf("err = %v", err)
	}
	_, err = src.Stream(context.Background(), Book{ID: "18763"}, Chapter{})
	if err == nil || !strings.Contains(err.Error(), "播放页面地址") {
		t.Fatalf("err = %v", err)
	}
}
