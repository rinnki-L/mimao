package audio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestXiaoShi3SearchDetailAndStream(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s", r.Method)
		}
		if r.Header.Get("Cookie") == "" {
			t.Fatal("search must send session cookie")
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if got := r.Form.Get("searchword"); got != "夜的命名术" {
			t.Fatalf("searchword = %q", got)
		}
		_, _ = w.Write([]byte(`<div class="content"><ul>
<li><div class="list-book-dt"><a href="/youshengxiaoshuo/18763/">夜的命名术</a><a>共 2 集 连载</a></div>
<div class="book-boyin"><a>主播甲</a></div><img src="/c.jpg"><div class="list-book-des">简介</div></li>
</ul></div>`))
	})
	mux.HandleFunc("/youshengxiaoshuo/18763/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><body><a href="/catalog/18763/">查看完整目录</a></body></html>`))
	})
	mux.HandleFunc("/catalog/18763/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write([]byte(`<div class="novel-header-l"><span>共 1 集</span></div>
<div class="novel-text-list"><a href="/play/18763_1_201874.html">第一集</a></div>`))
			return
		}
		_, _ = w.Write([]byte(`<div class="empty"></div>`))
	})
	mux.HandleFunc("/play/18763_1_201874.html", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") == "" {
			t.Fatal("play page must send cookie")
		}
		_, _ = w.Write([]byte(`<html><head><meta name="_c" content="abc"><meta name="_b" content="18763"><meta name="_p" content="201874"><meta name="_d" content="1"></head></html>`))
	})
	mux.HandleFunc("/api/mapi/play", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("nid") != "18763" || r.Form.Get("cid") != "201874" || r.Form.Get("sort") != "1" {
			t.Fatalf("form = %v", r.Form)
		}
		if r.Header.Get("sc") != "abc" || r.Header.Get("sp") == "" {
			t.Fatalf("missing signed headers: sc=%q sp=%q", r.Header.Get("sc"), r.Header.Get("sp"))
		}
		if r.Header.Get("Cookie") == "" {
			t.Fatal("play API must send cookie")
		}
		_, _ = w.Write([]byte(`{"status":200,"url":"https://a/2.m4a"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoShi3Source(srv.Client())
	src.baseURL = srv.URL
	src.streamBase = srv.URL
	src.searchURL = srv.URL + "/search"
	src.playURL = srv.URL + "/api/mapi/play"
	src.cookie = "test-session"

	books, err := src.Search(context.Background(), "夜的命名术")
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 1 || books[0].ID != "18763" || books[0].DetailURL != "/youshengxiaoshuo/18763/" ||
		books[0].Author != "主播甲" || books[0].ChapterCount != 2 || books[0].CoverURL != "/c.jpg" {
		t.Fatalf("unexpected books: %+v", books)
	}
	chapters, err := src.Detail(context.Background(), books[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 1 || chapters[0].ID != "1201874" || chapters[0].Title != "第一集" ||
		chapters[0].Extra != "/play/18763_1_201874.html" {
		t.Fatalf("unexpected chapters: %+v", chapters)
	}
	stream, err := src.Stream(context.Background(), books[0], chapters[0])
	if err != nil || stream != "https://a/2.m4a" {
		t.Fatalf("stream=%q err=%v", stream, err)
	}
}

func TestXiaoShi3NoResultAndStreamErrors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><body>抱歉，无相关内容</body></html>`))
	})
	mux.HandleFunc("/play/18763_1_201874.html", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><head><meta name="_c" content="abc"></head></html>`))
	})
	mux.HandleFunc("/api/mapi/play", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":404,"msg":"not found"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoShi3Source(srv.Client())
	src.baseURL = srv.URL
	src.streamBase = srv.URL
	src.searchURL = srv.URL + "/search"
	src.playURL = srv.URL + "/api/mapi/play"
	src.cookie = "test-session"

	books, err := src.Search(context.Background(), "不存在的书")
	if err != nil || len(books) != 0 {
		t.Fatalf("books=%v err=%v", books, err)
	}
	_, err = src.Stream(context.Background(), Book{ID: "18763"}, Chapter{Extra: "/play/18763_1_201874.html"})
	if err == nil || !strings.Contains(err.Error(), "获取失败") {
		t.Fatalf("err = %v", err)
	}
	_, err = src.Stream(context.Background(), Book{ID: "18763"}, Chapter{})
	if err == nil || !strings.Contains(err.Error(), "播放页面地址") {
		t.Fatalf("err = %v", err)
	}
}
