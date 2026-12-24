package audio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestXiaoQingSearchDetailPaginationAndStream(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search/", func(w http.ResponseWriter, r *http.Request) {
		if got := strings.TrimPrefix(r.URL.Path, "/search/"); got != "剑来" {
			t.Fatalf("keyword path = %q", got)
		}
		_, _ = w.Write([]byte(`{"channels":{"total":2,"data":[
			{"id":464901,"title":"剑仙来也","podcaster":"众创众阅","cover":"https://c/1.jpg","description":"简介","program_count":32},
			{"id":464902,"title":"付费专辑","podcaster":"主播乙","cover":"https://c/2.jpg","description":"付费","program_count":10}
		]}}`))
	})
	mux.HandleFunc("/channels/464901", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"channel":{"v":"ver-1","novel_monthly_vip":true,"channelType":"program-sale","finished":-2,"title":"剑仙来也","program_count":32}}`))
	})
	mux.HandleFunc("/channels/464901/programs", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("version"); got != "ver-1" {
			t.Fatalf("version = %q", got)
		}
		page := r.URL.Query().Get("page_index")
		switch page {
		case "1":
			var b strings.Builder
			b.WriteString(`{"total":32,"pageSize":30,"programs":[`)
			for i := 1; i <= 30; i++ {
				if i > 1 {
					b.WriteByte(',')
				}
				fmt.Fprintf(&b, `{"programId":%d,"title":"第%d集","duration":60,"isFree":true,"saleStatus":"free","updateTime":"2023-06-01T09:04:12.000Z"}`, 24575000+i, i)
			}
			b.WriteString(`]}`)
			_, _ = w.Write([]byte(b.String()))
		case "2":
			_, _ = w.Write([]byte(`{"total":32,"pageSize":30,"programs":[
				{"programId":24575031,"title":"第31集","duration":120,"isFree":false,"saleStatus":"unpaid"},
				{"programId":24575032,"title":"第32集","duration":90,"isFree":true,"saleStatus":"free"}
			]}`))
		default:
			t.Fatalf("unexpected page_index = %q", page)
		}
	})
	mux.HandleFunc("/channels/464901/programs/24575001", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"programInfo":{"programId":24575001,"title":"第1集","audioUrl":"https://a/free.m4a","saleStatus":"free"}}`))
	})
	mux.HandleFunc("/channels/464901/programs/24575031", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"programInfo":{"programId":24575031,"title":"第31集","audioUrl":"","saleStatus":"unpaid"}}`))
	})
	mux.HandleFunc("/channels/464902", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"channel":{"v":"ver-2","novel_monthly_vip":false,"channelType":"program-sale","finished":1}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoQingSource(srv.Client())
	src.searchURL = srv.URL + "/search/"
	src.channelURL = srv.URL + "/channels/"
	src.programsURL = srv.URL + "/channels/"
	src.programURL = srv.URL + "/channels/"

	ctx := context.Background()
	books, err := src.Search(ctx, "剑来")
	if err != nil {
		t.Fatal(err)
	}
	// 搜索结果不按免费/付费过滤，两条都返回。
	if len(books) != 2 || books[0].ID != "464901" || books[0].SourceID != "xiaoqing" || books[0].SourceName != "小蜻听书" || books[0].ChapterCount != 32 {
		t.Fatalf("unexpected books: %+v", books)
	}

	chapters, err := src.Detail(ctx, books[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 32 {
		t.Fatalf("chapters = %d, want 32", len(chapters))
	}
	if chapters[0].ID != "24575001" || chapters[0].Index != 1 || chapters[0].Duration.String() != "1m0s" || chapters[0].Extra != "free" {
		t.Fatalf("unexpected first chapter: %+v", chapters[0])
	}
	if chapters[30].ID != "24575031" || chapters[30].Index != 31 || chapters[30].Extra != "unpaid" {
		t.Fatalf("unexpected 31st chapter: %+v", chapters[30])
	}

	stream, err := src.Stream(ctx, books[0], chapters[0])
	if err != nil || stream != "https://a/free.m4a" {
		t.Fatalf("stream=%q err=%v", stream, err)
	}
	// 接口不返回付费播放地址时给出清晰中文错误。
	if _, err := src.Stream(ctx, books[0], chapters[30]); err == nil || !strings.Contains(err.Error(), "付费") {
		t.Fatalf("paid stream err = %v", err)
	}

	// 非会员且非免费的专辑按 Java 源码行为直接拒绝。
	if _, err := src.Detail(ctx, books[1]); err == nil || !strings.Contains(err.Error(), "付费作品不支持收听") {
		t.Fatalf("paid album err = %v", err)
	}
}

func TestXiaoQingNotFoundAndMissingInput(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/channels/404", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("Not Found"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	src := NewXiaoQingSource(srv.Client())
	src.channelURL = srv.URL + "/channels/"

	if _, err := src.Search(context.Background(), "  "); err == nil {
		t.Fatal("empty keyword should fail")
	}
	if _, err := src.Detail(context.Background(), Book{ID: "404"}); err == nil || !strings.Contains(err.Error(), "没有数据") {
		t.Fatalf("not found err = %v", err)
	}
	if _, err := src.Stream(context.Background(), Book{ID: "404"}, Chapter{}); err == nil || !strings.Contains(err.Error(), "缺少节目 ID") {
		t.Fatalf("missing program id err = %v", err)
	}
}
