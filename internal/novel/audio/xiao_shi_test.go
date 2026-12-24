package audio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestXiaoShiSearchDetailAndStream(t *testing.T) {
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
<li><div class="list-book-dt"><a href="/youshengxiaoshuo/18763/">夜的命名术</a><a>共 2 集 连载</a></div>
<div class="book-boyin"><a>主播甲</a></div><img src="/c.jpg"><div class="list-book-des">简介</div></li>
</ul></div>`))
	})
	mux.HandleFunc("/detail/18763/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("p") == "1" {
			_, _ = w.Write([]byte(`<div class="play-list"><a href="/play/18763_1_201874.html"><i>第一集</i></a></div>`))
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
		if r.Form.Get("nid") != "18763" || r.Form.Get("cid") != "201874" {
			t.Fatalf("form = %v", r.Form)
		}
		if r.Header.Get("sc") != "abc" || r.Header.Get("sp") == "" {
			t.Fatalf("missing signed headers: sc=%q sp=%q", r.Header.Get("sc"), r.Header.Get("sp"))
		}
		if r.Header.Get("Cookie") == "" {
			t.Fatal("play API must send cookie")
		}
		_, _ = w.Write([]byte(`{"status":200,"url":"https://a/1.m4a"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoShiSource(srv.Client())
	src.searchURL = srv.URL + "/search"
	src.baseURL = srv.URL
	src.playURL = srv.URL + "/api/mapi/play"

	books, err := src.Search(context.Background(), "夜的命名术")
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 1 || books[0].ID != "18763" || books[0].DetailURL != "/youshengxiaoshuo/18763/" || books[0].Author != "主播甲" {
		t.Fatalf("unexpected books: %+v", books)
	}
	// Route the album page under the test server path.
	books[0].DetailURL = "/detail/18763/"
	chapters, err := src.Detail(context.Background(), books[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 1 || chapters[0].Title != "第一集" || chapters[0].Extra != "/play/18763_1_201874.html" {
		t.Fatalf("unexpected chapters: %+v", chapters)
	}
	stream, err := src.Stream(context.Background(), books[0], chapters[0])
	if err != nil || stream != "https://a/1.m4a" {
		t.Fatalf("stream=%q err=%v", stream, err)
	}
	if len(xiaoShiTransform("abc")) != 9 {
		// transform wraps each char with two random chars
		t.Fatalf("unexpected sp transform")
	}
}

func TestXiaoShiTransformLength(t *testing.T) {
	if got := len(xiaoShiTransform("abc")); got != 9 {
		t.Fatalf("len = %d, want 9", got)
	}
}
