package audio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const xiaoYueSearchHTML = `<!doctype html><html><body>
<div class="col-md-12 col-xs-12 section-box-list-item">
  <img src="/cover/1.jpg">
  <div class="box-list-item-text-title"><a href="/book/detail/3a012d2c-eed6-aedc-5720-2f33859a7226/0">剑来</a></div>
  <div class="box-list-item-text-autspeaker"><a href="/speaker">主播</a><a href="/speaker/1">大斌</a></div>
  <div class="box-list-item-text-intro">  烽火戏诸侯的仙侠长篇  </div>
</div>
<div class="col-md-12 col-xs-12 section-box-list-item">
  <img src="http://img/2.jpg">
  <div class="box-list-item-text-title"><a href="/book/detail/album-2/0">斗破苍穹</a></div>
  <div class="box-list-item-text-autspeaker"><a href="/s">主播</a><a href="/s/2">云海</a></div>
  <div class="box-list-item-text-intro">简介二</div>
</div>
</body></html>`

const xiaoYueDetailHTML = `<!doctype html><html><body>
<div class="col-md-10 col-xs-10"><a href="/book/ting/track-1">第一章 初入江湖</a></div>
<div class="col-md-10 col-xs-10"><a href="/book/ting/track-2">第二章 风起云涌</a></div>
<ul class="nav nav-tabs"><li><a href="/1">1-2</a></li></ul>
</body></html>`

func TestXiaoYueSearchDetailAndStream(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/Search", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("type"); got != "1" {
			t.Fatalf("type = %q", got)
		}
		if got := r.URL.Query().Get("name"); got != "剑来" {
			t.Fatalf("name = %q", got)
		}
		if r.Header.Get("Referer") == "" || r.Header.Get("User-Agent") == "" {
			t.Fatalf("missing expected headers")
		}
		_, _ = w.Write([]byte(xiaoYueSearchHTML))
	})
	mux.HandleFunc("/book/detail/3a012d2c-eed6-aedc-5720-2f33859a7226/0", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(xiaoYueDetailHTML))
	})
	mux.HandleFunc("/api/app/docs-listen/track-1/play-info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"message":"ok","audioUrl":"https://audio.example/1.m4a"}`))
	})
	mux.HandleFunc("/api/app/docs-listen/track-2/play-info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"message":"msg!","audioUrl":""}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoYueSource(srv.Client())
	src.baseURL = srv.URL
	src.searchURL = srv.URL + "/Search"
	src.detailURL = srv.URL + "/book/detail"
	src.playURL = srv.URL + "/api/app/docs-listen"

	if src.ID() != "xiaoyue" || src.Name() != "小悦听书" {
		t.Fatalf("id/name = %q/%q", src.ID(), src.Name())
	}

	books, err := src.Search(context.Background(), "剑来")
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 2 {
		t.Fatalf("expected both results (no free/paid filtering), got %d: %+v", len(books), books)
	}
	first := books[0]
	if first.ID != "3a012d2c-eed6-aedc-5720-2f33859a7226" || first.Title != "剑来" ||
		first.Author != "大斌" || first.Intro != "烽火戏诸侯的仙侠长篇" ||
		first.CoverURL != srv.URL+"/cover/1.jpg" || first.SourceID != "xiaoyue" ||
		first.SourceName != "小悦听书" {
		t.Fatalf("unexpected first book: %+v", first)
	}

	chapters, err := src.Detail(context.Background(), first)
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 2 || chapters[0].ID != "track-1" || chapters[0].Title != "第一章 初入江湖" ||
		chapters[0].Index != 1 || chapters[1].Index != 2 {
		t.Fatalf("unexpected chapters: %+v", chapters)
	}

	stream, err := src.Stream(context.Background(), first, chapters[0])
	if err != nil || stream != "https://audio.example/1.m4a" {
		t.Fatalf("stream = %q err = %v", stream, err)
	}

	if _, err := src.Stream(context.Background(), first, chapters[1]); err == nil || !strings.Contains(err.Error(), "访问太快") {
		t.Fatalf("expected rate-limit error, got %v", err)
	}
}

func TestXiaoYueErrors(t *testing.T) {
	src := NewXiaoYueSource(http.DefaultClient)
	if _, err := src.Search(context.Background(), "  "); err == nil {
		t.Fatal("expected empty keyword error")
	}
	if _, err := src.Detail(context.Background(), Book{}); err == nil {
		t.Fatal("expected missing album ID error")
	}
	if _, err := src.Stream(context.Background(), Book{}, Chapter{}); err == nil {
		t.Fatal("expected missing track ID error")
	}
}
