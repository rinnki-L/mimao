package search

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

type SortMode int

const (
	SortRelevance SortMode = iota
	SortSourceWeight
	SortWordCount
)

type Hit struct {
	Source source.BookSource
	Book   models.Summary
	Page   int
}

func (h Hit) Identity() string { return h.Source.Key + "|" + h.Book.BookURL }

type MergedBook struct {
	Key  string
	Hits []Hit
}

func (m MergedBook) Primary() Hit         { return m.Hits[0] }
func (m MergedBook) Book() models.Summary { return m.Primary().Book }
func (m MergedBook) SourceCount() int     { return len(m.Hits) }
func (m MergedBook) SourceNames() []string {
	out := make([]string, 0, len(m.Hits))
	for _, h := range m.Hits {
		out = append(out, h.Source.Name)
	}
	return out
}

func (m MergedBook) BestWeight() int {
	best := m.Hits[0].Source.Weight()
	for _, h := range m.Hits[1:] {
		if h.Source.Weight() > best {
			best = h.Source.Weight()
		}
	}
	return best
}

func (m MergedBook) WordCount() *int {
	var best *int
	for _, h := range m.Hits {
		if n := ParseNovelWordCount(h.Book.WordCount); n != nil && (best == nil || *n > *best) {
			v := *n
			best = &v
		}
	}
	return best
}

// DisplayBook fills missing intro/cover/wordCount fields from other sources.
func (m MergedBook) DisplayBook() models.Summary {
	base := m.Primary().Book
	if base.Intro != "" && base.WordCount != "" {
		return base
	}
	first := func(pick func(models.Summary) string) string {
		if v := pick(base); v != "" {
			return v
		}
		for _, h := range m.Hits {
			if v := pick(h.Book); v != "" {
				return v
			}
		}
		return ""
	}
	base.CoverURL = first(func(b models.Summary) string { return b.CoverURL })
	base.Intro = first(func(b models.Summary) string { return b.Intro })
	base.Kind = first(func(b models.Summary) string { return b.Kind })
	base.LatestChapter = first(func(b models.Summary) string { return b.LatestChapter })
	base.WordCount = first(func(b models.Summary) string { return b.WordCount })
	return base
}

// MergeHits deduplicates by (source, bookUrl), groups by normalized title+author,
// and sorts deterministically.
func MergeHits(hits []Hit, sortMode SortMode, keyword string) []MergedBook {
	unique := make(map[string]Hit, len(hits))
	for _, h := range hits {
		if _, ok := unique[h.Identity()]; !ok {
			unique[h.Identity()] = h
		}
	}
	groups := make(map[string][]Hit)
	for _, h := range unique {
		key := MergeKey(h.Book)
		groups[key] = append(groups[key], h)
	}
	merged := make([]MergedBook, 0, len(groups))
	for k, list := range groups {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Source.Weight() != list[j].Source.Weight() {
				return list[i].Source.Weight() > list[j].Source.Weight()
			}
			return list[i].Source.Name < list[j].Source.Name
		})
		merged = append(merged, MergedBook{Key: k, Hits: list})
	}
	needle := strings.ToLower(strings.TrimSpace(keyword))
	sort.SliceStable(merged, func(i, j int) bool {
		cmp := compare(merged[i], merged[j], sortMode, needle)
		if cmp != 0 {
			return cmp < 0
		}
		return merged[i].Book().Title < merged[j].Book().Title
	})
	return merged
}

// MergeKey normalizes title + author so punctuation/fullwidth differences merge.
func MergeKey(book models.Summary) string {
	return Normalize(book.Title) + "|" + Normalize(book.Author)
}

var punctuationRE = regexp.MustCompile(`[\s·,，.。:：;；!！?？"“”‘’()（）\[\]【】<>《》\-—_/\\|']`)

func Normalize(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		if r == 0x3000 {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return punctuationRE.ReplaceAllString(b.String(), "")
}

var wordCountRE = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*(万|亿|千)?`)

func ParseNovelWordCount(text string) *int {
	m := wordCountRE.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return nil
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return nil
	}
	mult := 1.0
	switch m[2] {
	case "万":
		mult = 10000
	case "亿":
		mult = 100000000
	case "千":
		mult = 1000
	}
	n := int(v * mult)
	if n <= 0 {
		return nil
	}
	return &n
}

func compare(a, b MergedBook, mode SortMode, needle string) int {
	switch mode {
	case SortSourceWeight:
		if c := cmpInt(b.BestWeight(), a.BestWeight()); c != 0 {
			return c
		}
		if c := cmpInt(b.SourceCount(), a.SourceCount()); c != 0 {
			return c
		}
		return compare(a, b, SortRelevance, needle)
	case SortWordCount:
		aw, bw := a.WordCount(), b.WordCount()
		if aw == nil && bw != nil {
			return 1
		}
		if aw != nil && bw == nil {
			return -1
		}
		if aw != nil && bw != nil {
			if c := cmpInt(*bw, *aw); c != 0 {
				return c
			}
		}
		return compare(a, b, SortRelevance, needle)
	default:
		if c := cmpInt(relevance(b, needle), relevance(a, needle)); c != 0 {
			return c
		}
		if c := cmpInt(b.BestWeight(), a.BestWeight()); c != 0 {
			return c
		}
		aw, bw := a.WordCount(), b.WordCount()
		av, bv := 0, 0
		if aw != nil {
			av = *aw
		}
		if bw != nil {
			bv = *bw
		}
		return cmpInt(bv, av)
	}
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func relevance(m MergedBook, needle string) int {
	if needle == "" {
		return 0
	}
	title := strings.ToLower(m.Book().Title)
	author := strings.ToLower(m.Book().Author)
	switch {
	case title == needle:
		return 100
	case strings.Contains(title, needle):
		return 60
	case strings.Contains(author, needle):
		return 30
	}
	for _, h := range m.Hits {
		if strings.Contains(strings.ToLower(h.Book.Intro), needle) {
			return 10
		}
	}
	return 0
}
