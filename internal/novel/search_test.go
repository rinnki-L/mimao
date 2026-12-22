package novel_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/rinnki-L/mimao/internal/novel/engine"
	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/search"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

func makeSource(name, url, group string, weight int) source.BookSource {
	raw := map[string]any{
		"bookSourceName":  name,
		"bookSourceUrl":   url,
		"bookSourceGroup": group,
		"weight":          float64(weight),
		"searchUrl":       url + "/search?q={{key}}",
		"ruleSearch":      map[string]any{"bookList": "li"},
	}
	return source.FromLegado(raw)
}

// TestCrossSourceMergeAndSort verifies normalization/merging, deterministic
// relevance/weight/word-count ordering, scope selection and session cancellation.
func TestCrossSourceMergeAndSort(t *testing.T) {
	a := makeSource("源A", "https://a.test", "玄幻", 10)
	b := makeSource("源B", "https://b.test", "都市", 50)
	c := makeSource("源C", "https://c.test", "", 5)

	hit := func(src source.BookSource, title, author, bookURL, words, intro string) search.Hit {
		return search.Hit{Source: src, Book: models.Summary{
			ID: src.Key + "::" + bookURL, Title: title, Author: author,
			BookURL: bookURL, SourceKey: src.Key, WordCount: words, Intro: intro,
		}}
	}
	hits := []search.Hit{
		hit(a, "《三体》", "刘慈欣", "https://a.test/1", "30万字", "科幻"),
		hit(b, "三体", "刘慈欣", "https://b.test/1", "50万字", "科幻小说"),
		hit(b, "三体", "刘慈欣", "https://b.test/1", "50万字", "科幻小说"), // duplicate page hit
		hit(c, "三体·前传", "刘慈欣", "https://c.test/1", "0", ""),
		hit(a, "球状闪电", "刘慈欣", "https://a.test/2", "20万字", ""),
	}
	byRel := search.MergeHits(hits, search.SortRelevance, "三体")
	if len(byRel) != 3 {
		t.Fatalf("merged count = %d, want 3", len(byRel))
	}
	if byRel[0].Key != "三体|刘慈欣" {
		t.Fatalf("top relevance = %q", byRel[0].Key)
	}
	if byRel[0].SourceCount() != 2 || byRel[0].BestWeight() != 50 {
		t.Fatalf("merged sources = %d weight=%d", byRel[0].SourceCount(), byRel[0].BestWeight())
	}
	if byRel[0].Primary().Source.Key != b.Key {
		t.Fatalf("primary source should be highest weight")
	}
	if wc := byRel[0].WordCount(); wc == nil || *wc != 500000 {
		t.Fatalf("word count = %v", wc)
	}
	if byRel[0].DisplayBook().Intro != "科幻小说" { // primary is 源B
		t.Fatalf("display intro = %q", byRel[0].DisplayBook().Intro)
	}
	byWeight := search.MergeHits(hits, search.SortSourceWeight, "三体")
	if byWeight[0].Key != "三体|刘慈欣" {
		t.Fatalf("weight order top = %q", byWeight[0].Key)
	}
	byWords := search.MergeHits(hits, search.SortWordCount, "")
	if byWords[0].Key != "三体|刘慈欣" {
		t.Fatalf("word count order top = %q", byWords[0].Key)
	}
	if byWords[len(byWords)-1].WordCount() != nil {
		t.Fatalf("unknown word count should sort last")
	}

	// Scope selection: group / manual, sorted by weight desc.
	all := search.DefaultScope().Select([]source.BookSource{a, b, c})
	if len(all) != 3 || all[0].Key != b.Key {
		t.Fatalf("all scope = %#v", all)
	}
	group := search.DefaultScope().ToggleGroup("玄幻").Select([]source.BookSource{a, b, c})
	if len(group) != 1 || group[0].Key != a.Key {
		t.Fatalf("group scope = %#v", group)
	}
	manual := search.DefaultScope().ToggleSource(c.Key).ToggleSource(a.Key).Select([]source.BookSource{a, b, c})
	if len(manual) != 2 || manual[0].Key != a.Key {
		t.Fatalf("manual scope = %#v", manual)
	}
	// Empty group selection falls back to all.
	if got := search.DefaultScope().WithMode(search.ScopeGroup).Select([]source.BookSource{a, b}); len(got) != 2 {
		t.Fatalf("empty group should fall back to all, got %d", len(got))
	}

	// Session: bounded concurrency, cancellation discards late responses.
	called := atomic.Int32{}
	fe := &fakeSearchEngine{fn: func(_ context.Context, src source.BookSource, _ string, _ int) ([]models.Summary, error) {
		called.Add(1)
		return []models.Summary{{
			ID: src.Key + "::/1", Title: "三体", BookURL: "/1", SourceKey: src.Key,
		}}, nil
	}}
	sess := search.NewSession(fe)
	sess.Concurrency = 2
	if err := sess.Start([]source.BookSource{a, b, c}, "三体"); err != nil {
		t.Fatal(err)
	}
	if called.Load() != 3 || len(sess.Merged(search.SortRelevance)) != 1 {
		t.Fatalf("session calls=%d merged=%d", called.Load(), len(sess.Merged(search.SortRelevance)))
	}
	sess.Cancel()
	if !sess.Cancelled() {
		t.Fatalf("expected cancelled session")
	}
}

type fakeSearchEngine struct {
	fn func(context.Context, source.BookSource, string, int) ([]models.Summary, error)
}

func (f *fakeSearchEngine) SearchSource(ctx context.Context, src source.BookSource, keyword string, page int) ([]models.Summary, error) {
	if f.fn != nil {
		return f.fn(ctx, src, keyword, page)
	}
	return nil, nil
}
func (f *fakeSearchEngine) ExploreKinds(context.Context, source.BookSource) ([]engine.ExploreKind, error) {
	return nil, nil
}
func (f *fakeSearchEngine) ExploreSource(context.Context, source.BookSource, engine.ExploreKind, int) ([]models.Summary, error) {
	return nil, nil
}
func (f *fakeSearchEngine) BookDetail(context.Context, source.BookSource, models.Ref, string, string) (models.Detail, error) {
	return models.Detail{}, nil
}
func (f *fakeSearchEngine) ContentFor(context.Context, source.BookSource, models.Ref, models.Chapter) (models.Content, error) {
	return models.Content{}, nil
}
func (f *fakeSearchEngine) Close() {}
