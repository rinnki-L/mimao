package audio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestXiaoKuSearchDetailAndStream(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("all") != "三体" || q.Get("ft") != "album" || q.Get("encoding") != "utf8" || q.Get("rformat") != "json" {
			t.Fatalf("unexpected search query: %v", q)
		}
		if q.Get("vipver") != "MUSIC_8.0.3.0_BCS75" || q.Get("rn") != "15" {
			t.Fatalf("unexpected search params: %v", q)
		}
		if r.Header.Get("User-Agent") == "" {
			t.Fatal("search request missing User-Agent")
		}
		_, _ = w.Write([]byte(`{"albumlist":[
			{"id":"100","name":"三体广播剧","musiccnt":20,"artist":"主播刘慈欣","finished":1,"img":"https://c/100.jpg"},
			{"id":"101","name":"三体有声小说","musiccnt":50,"artist":"Unknown主播","finished":0,"img":"https://c/101.jpg"},
			{"id":"102","name":"三体短篇","musiccnt":5,"artist":"主播甲","finished":1,"img":"https://c/102.jpg"},
			{"id":"103","name":"无关专辑","musiccnt":99,"artist":"主播乙","finished":1,"img":"https://c/103.jpg"},
			{"id":"104","name":"三体全集","musiccnt":30,"artist":"主播很长很长的名字\\u0026其他","finished":1,"img":"https://c/104.jpg"}
		]}`))
	})
	mux.HandleFunc("/detail", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("stype") != "albuminfo" || q.Get("albumid") != "100" || q.Get("pn") != "0" || q.Get("rn") != "600" || q.Get("iskwbook") != "1" {
			t.Fatalf("unexpected detail query: %v", q)
		}
		_, _ = w.Write([]byte(`{"songnum":2,"info":"简介","musiclist":[
			{"musicrid":"MUSIC_54741091","name":"第一章 科学边界（购买须知：付费）","duration":120},
			{"musicrid":"MUSIC_54741092","name":"第二章 台球","duration":"61"}
		]}`))
	})
	mux.HandleFunc("/stream", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("rid") != "MUSIC_54741091" || q.Get("type") != "convert_url_with_sign" || q.Get("br") != "320kmp3" || q.Get("f") != "web" {
			t.Fatalf("unexpected stream query: %v", q)
		}
		_, _ = w.Write([]byte(`{"code":200,"data":{"url":"https://mobi.kuwo.cn/audio/54741091.mp3"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoKuSource(srv.Client())
	src.searchURL = srv.URL + "/search"
	src.detailURL = srv.URL + "/detail"
	src.streamURL = srv.URL + "/stream"

	books, err := src.Search(context.Background(), "三体")
	if err != nil {
		t.Fatal(err)
	}
	// Unknown 主播、少于 11 集、标题不含关键词的条目都被过滤，按集数降序。
	if len(books) != 2 {
		t.Fatalf("expected 2 books, got %+v", books)
	}
	if books[0].ID != "104" || books[0].ChapterCount != 30 {
		t.Fatalf("expected sorted first book 104, got %+v", books)
	}
	if books[0].Author != "很长很长的名字" {
		t.Fatalf("author not filtered/truncated: %q", books[0].Author)
	}
	if books[1].ID != "100" || books[1].Author != "刘慈欣" || books[1].SourceName != "小库听书" {
		t.Fatalf("unexpected second book: %+v", books[1])
	}

	chapters, err := src.Detail(context.Background(), books[1])
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 2 {
		t.Fatalf("expected 2 chapters, got %+v", chapters)
	}
	if chapters[0].ID != "MUSIC_54741091" || chapters[0].Index != 1 || chapters[0].Extra != "MUSIC_54741091" {
		t.Fatalf("unexpected chapter 0: %+v", chapters[0])
	}
	if strings.Contains(chapters[0].Title, "购买须知") || chapters[0].Duration.Seconds() != 120 {
		t.Fatalf("unexpected chapter 0 title/duration: %+v", chapters[0])
	}
	if chapters[1].Index != 2 || chapters[1].Duration.Seconds() != 61 {
		t.Fatalf("unexpected chapter 1: %+v", chapters[1])
	}

	stream, err := src.Stream(context.Background(), books[1], chapters[0])
	if err != nil || stream != "https://mobi.kuwo.cn/audio/54741091.mp3" {
		t.Fatalf("stream=%q err=%v", stream, err)
	}
}

func TestXiaoKuSearchFallback(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/primary", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	mux.HandleFunc("/fallback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("wd") != "剑来" || q.Get("type") != "album" || q.Get("rn") != "15" || q.Get("kweexVersion") != "1.0.2" {
			t.Fatalf("unexpected fallback query: %v", q)
		}
		if !strings.Contains(r.Header.Get("User-Agent"), "Nexus 5") {
			t.Fatalf("unexpected fallback UA: %q", r.Header.Get("User-Agent"))
		}
		_, _ = w.Write([]byte(`{"code":200,"data":{"data":[
			{"albumId":"200","albumName":"剑来","artistName":"主播烽火","songTotal":120,"finished":0,"coverImg":"https://c/200.jpg"},
			{"albumId":"201","albumName":"剑来番外","artistName":"主播甲","songTotal":5,"finished":1,"coverImg":"https://c/201.jpg"}
		]}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoKuSource(srv.Client())
	src.searchURL = srv.URL + "/primary"
	src.fallbackSearchURL = srv.URL + "/fallback"

	books, err := src.Search(context.Background(), "剑来")
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 1 || books[0].ID != "200" || books[0].Author != "烽火" || books[0].ChapterCount != 120 {
		t.Fatalf("unexpected fallback books: %+v", books)
	}
}

func TestXiaoKuStreamWMAFallbackAndErrors(t *testing.T) {
	var calls []string
	mux := http.NewServeMux()
	mux.HandleFunc("/stream", func(w http.ResponseWriter, r *http.Request) {
		rid := r.URL.Query().Get("rid")
		br := r.URL.Query().Get("br")
		calls = append(calls, rid+":"+br)
		switch rid {
		case "wma":
			if br == "320kmp3" {
				_, _ = w.Write([]byte(`{"code":200,"data":{"url":"https://a/1.wma"}}`))
			} else {
				_, _ = w.Write([]byte(`{"code":200,"data":{"url":"https://a/1.mp3"}}`))
			}
		case "vip":
			_, _ = w.Write([]byte(`{"code":200,"data":{"url":"https://a/3759149332.mp3"}}`))
		case "bad":
			_, _ = w.Write([]byte(`{"code":500,"msg":"资源不存在"}`))
		default:
			_, _ = w.Write([]byte(`{"code":200,"data":{"url":""}}`))
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoKuSource(srv.Client())
	src.streamURL = srv.URL + "/stream"
	book := Book{ID: "1"}

	got, err := src.Stream(context.Background(), book, Chapter{ID: "wma"})
	if err != nil || got != "https://a/1.mp3" {
		t.Fatalf("wma fallback got=%q err=%v", got, err)
	}
	if len(calls) != 2 || calls[0] != "wma:320kmp3" || calls[1] != "wma:128kmp3" {
		t.Fatalf("unexpected calls: %v", calls)
	}

	if _, err := src.Stream(context.Background(), book, Chapter{ID: "vip"}); err == nil || !strings.Contains(err.Error(), "vip") {
		t.Fatalf("expected vip error, got %v", err)
	}
	if _, err := src.Stream(context.Background(), book, Chapter{ID: "bad"}); err == nil || !strings.Contains(err.Error(), "资源不存在") {
		t.Fatalf("expected upstream error, got %v", err)
	}
	if _, err := src.Stream(context.Background(), book, Chapter{ID: "empty"}); err == nil || !strings.Contains(err.Error(), "没有返回播放地址") {
		t.Fatalf("expected empty url error, got %v", err)
	}
}

func TestXiaoKuEmptyKeyword(t *testing.T) {
	src := NewXiaoKuSource(http.DefaultClient)
	if _, err := src.Search(context.Background(), "  "); err == nil {
		t.Fatal("expected empty keyword error")
	}
	if src.ID() != "xiaoku" || src.Name() != "小库听书" {
		t.Fatalf("unexpected id/name: %q/%q", src.ID(), src.Name())
	}
}
