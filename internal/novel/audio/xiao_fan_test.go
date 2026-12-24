package audio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestXiaoFanSearchDetailAndStream(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if got := q.Get("query_word"); got != "黑猫警长" {
			t.Fatalf("query_word = %q", got)
		}
		if got := q.Get("msToken"); len(got) != 107 {
			t.Fatalf("msToken length = %d", len(got))
		}
		if got := q.Get("a_bogus"); got == "" {
			t.Fatalf("a_bogus must be generated")
		}
		if got := r.Header.Get("User-Agent"); !strings.Contains(got, "Chrome/138") {
			t.Fatalf("User-Agent = %q", got)
		}
		_, _ = w.Write([]byte(`{"code":"0","data":{"search_book_data_list":[{"book_id":"12345","book_name":"\ue514\ue3e9","author":"作者甲","thumb_url":"https://c/1.jpg","book_abstract":"简介购买须知尾巴","creation_status":0}]}}`))
	})
	mux.HandleFunc("/directory", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("bookId"); got != "12345" {
			t.Fatalf("bookId = %q", got)
		}
		_, _ = w.Write([]byte(`{"data":{"chapterListWithVolume":[[{"title":"第一集","itemId":"701"},{"title":"第二集","itemId":702}]]}}`))
	})
	mux.HandleFunc("/content", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s", r.Method)
		}
		if got := r.Header.Get("User-Agent"); !strings.Contains(got, "com.xs.fm/632") {
			t.Fatalf("content User-Agent = %q", got)
		}
		if got := r.Header.Get("sdk-version"); got != "2" {
			t.Fatalf("sdk-version = %q", got)
		}
		var body struct {
			BookID  string   `json:"book_id"`
			ItemIDs []string `json:"item_ids"`
			Source  string   `json:"source"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body.BookID != "12345" || len(body.ItemIDs) != 1 || body.ItemIDs[0] != "701" || body.Source != "default" {
			t.Fatalf("unexpected content body: %+v", body)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"video_model_datas":[{"video_model":"{\"video_list\":[{\"main_url\":\"https://a/1.m4a\",\"encrypt_info\":{\"encrypt\":\"true\",\"spade_a\":\"abc\"}}]}"}]}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoFanSource(srv.Client())
	if src.ID() != "xiaofan" || src.Name() != "小番听书" {
		t.Fatalf("id/name = %q/%q", src.ID(), src.Name())
	}
	src.searchURL = srv.URL + "/search"
	src.directoryURL = srv.URL + "/directory"
	src.contentURL = srv.URL + "/content"

	books, err := src.Search(context.Background(), "黑猫警长")
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 1 {
		t.Fatalf("books = %+v", books)
	}
	b := books[0]
	if b.ID != "12345" || b.Title != "你s" || b.Author != "作者甲" || b.Intro != "简" || b.SourceName != "小番听书" {
		t.Fatalf("unexpected book: %+v", b)
	}

	chapters, err := src.Detail(context.Background(), b)
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 2 || chapters[0].ID != "701" || chapters[1].ID != "702" || chapters[1].Index != 2 {
		t.Fatalf("unexpected chapters: %+v", chapters)
	}

	stream, err := src.Stream(context.Background(), b, chapters[0])
	if err != nil || stream != "https://a/1.m4a@jieMiParam@=abc" {
		t.Fatalf("stream=%q err=%v", stream, err)
	}
}

func TestXiaoFanStreamWithoutContentURL(t *testing.T) {
	src := NewXiaoFanSource(http.DefaultClient)
	_, err := src.Stream(context.Background(), Book{ID: "123"}, Chapter{ID: "456"})
	if err == nil || !strings.Contains(err.Error(), "缺少番茄内容网关地址") {
		t.Fatalf("expected clear missing gateway error, got %v", err)
	}
}

func TestXiaoFanABogusAndFontDecode(t *testing.T) {
	src := NewXiaoFanSource(http.DefaultClient)
	a := src.genABogus("filter=127%2C127%2C127%2C127&query_word=%E9%BB%91%E7%8C%AB", xiaoFanWebUA)
	b := src.genABogus("filter=127%2C127%2C127%2C127&query_word=%E9%BB%91%E7%8C%AB", xiaoFanWebUA)
	if a == "" || b == "" {
		t.Fatal("empty a_bogus")
	}
	if a == b {
		t.Fatal("a_bogus should vary between calls")
	}
	token := xiaoFanRandomMsToken()
	if len(token) != 107 {
		t.Fatalf("msToken length = %d", len(token))
	}
	if got := xiaoFanDecodeFont("\ue514\ue3e9"); got != "你s" {
		t.Fatalf("decode = %q", got)
	}
	if got := xiaoFanURLEncode("黑猫 警长"); got != "%E9%BB%91%E7%8C%AB%20%E8%AD%A6%E9%95%BF" {
		t.Fatalf("url encode = %q", got)
	}
}
