package engine

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
)

// Summary is a comic entry returned by search/explore/recommend.
type Summary struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Subtitle    string   `json:"subtitle"`
	Cover       string   `json:"cover"`
	Tags        []string `json:"tags"`
	Description string   `json:"description"`
	MaxPage     *int     `json:"maxPage,omitempty"`
	Language    string   `json:"language"`
	FavoriteID  string   `json:"favoriteId,omitempty"`
	Stars       *float64 `json:"stars,omitempty"`
}

// Chapter is one entry of a source's `chapters` map (insertion order preserved).
type Chapter struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Detail is a `ComicDetails` result.
type Detail struct {
	Title       string              `json:"title"`
	Subtitle    string              `json:"subtitle"`
	Cover       string              `json:"cover"`
	Description string              `json:"description"`
	Tags        map[string][]string `json:"tags"`
	Chapters    []Chapter           `json:"chapters"`
	Thumbnails  []string            `json:"thumbnails"`
	Recommend   []Summary           `json:"recommend"`
	URL         string              `json:"url"`
	Stars       *float64            `json:"stars,omitempty"`
	MaxPage     *int                `json:"maxPage,omitempty"`
}

// ImageRef is one image URL plus optional headers from `comic.onImageLoad`.
type ImageRef struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
}

// ExploreGroup is one section of a source's explore/category result.
type ExploreGroup struct {
	Title       string    `json:"title"`
	Comics      []Summary `json:"comics"`
	Index       int       `json:"index"`
	Page        int       `json:"page"`
	MaxPage     *int      `json:"maxPage,omitempty"`
	Diagnostics []string  `json:"diagnostics,omitempty"`
}

// CategoryItem is one clickable category entry.
type CategoryItem struct {
	Name  string  `json:"name"`
	Param *string `json:"param,omitempty"`
}

// CategoryPart is a group of category items.
type CategoryPart struct {
	Name  string         `json:"name"`
	Items []CategoryItem `json:"items"`
}

// Category is a source's category tree.
type Category struct {
	Title string         `json:"title"`
	Parts []CategoryPart `json:"parts"`
}

// Result carries data plus per-source diagnostics; errors never panic upward.
type Result[T any] struct {
	Items       []T
	Diagnostics []string
	MaxPage     *int
}

// SourceEngine turns goja expressions into the stable models above.
type SourceEngine struct {
	Pool *Pool
}

func NewSourceEngine(pool *Pool) *SourceEngine {
	return &SourceEngine{Pool: pool}
}

// Search invokes `source.search.load(keyword, options, page)` with a fallback
// to `search.loadNext(keyword, options, null)`. Options default to the values
// declared in `source.search.optionList` on the JS side.
func (e *SourceEngine) Search(ctx context.Context, key, keyword string, page int, options []*string) Result[Summary] {
	if page < 1 {
		page = 1
	}
	optsJS := defaultSearchOptionsJS
	if len(options) > 0 {
		optsJS = jsonListJS(options)
	}
	expr := "source.search.load && typeof source.search.load === \"function\"" +
		" ? source.search.load(" + jsQuote(keyword) + ", " + optsJS + ", " + fmt.Sprint(page) + ")" +
		" : Promise.resolve(source.search.loadNext(" + jsQuote(keyword) + ", " + optsJS + ", null))" +
		".then((r) => Array.isArray(r) ? r : { comics: r && r.comics, maxPage: null })"
	val, err := e.Pool.Execute(ctx, key, expr)
	if err != nil {
		return Result[Summary]{Diagnostics: []string{err.Error()}}
	}
	return ParseComicList(val, "maxPage")
}

// Detail invokes `source.comic.loadInfo(comicId)`.
func (e *SourceEngine) Detail(ctx context.Context, key, comicID string) Result[Detail] {
	val, err := e.Pool.Execute(ctx, key, "source.comic.loadInfo("+jsQuote(comicID)+")")
	if err != nil {
		return Result[Detail]{Diagnostics: []string{err.Error()}}
	}
	detail := ParseComicDetail(val)
	if detail == nil {
		return Result[Detail]{Diagnostics: []string{"详情结果无法解析"}}
	}
	return Result[Detail]{Items: []Detail{*detail}}
}

// Images invokes `source.comic.loadEp(comicId, epId)`.
func (e *SourceEngine) Images(ctx context.Context, key, comicID, epID string) Result[ImageRef] {
	ep := "null"
	if epID != "" {
		ep = jsQuote(epID)
	}
	val, err := e.Pool.Execute(ctx, key,
		"source.comic.loadEp("+jsQuote(comicID)+", "+ep+")")
	if err != nil {
		return Result[ImageRef]{Diagnostics: []string{err.Error()}}
	}
	return ParseImages(val)
}

// ImagesWithHeaders runs loadEp and per-image `comic.onImageLoad` in one call.
func (e *SourceEngine) ImagesWithHeaders(ctx context.Context, key, comicID, epID string) Result[ImageRef] {
	ep := "null"
	if epID != "" {
		ep = jsQuote(epID)
	}
	cid := jsQuote(comicID)
	expr := fmt.Sprintf(`(async () => {
  if (!source.comic || typeof source.comic.loadEp !== 'function') return null;
  const result = await source.comic.loadEp(%s, %s);
  const images = Array.isArray(result) ? result : ((result && result.images) || []);
  const headers = {};
  if (typeof source.comic.onImageLoad === 'function') {
    for (const image of images) {
      if (typeof image !== 'string') continue;
      try {
        const config = await source.comic.onImageLoad(image, %s, %s);
        if (config && config.headers) headers[image] = config.headers;
      } catch (error) {}
    }
  }
  return {images, headers};
})()`, cid, ep, cid, ep)
	val, err := e.Pool.Execute(ctx, key, expr)
	if err != nil {
		return Result[ImageRef]{Diagnostics: []string{err.Error()}}
	}
	return ParseImages(val)
}

// ExploreGroups executes all `source.explore[i].load(page)` sections, isolating
// section failures like the Flutter engine does.
func (e *SourceEngine) ExploreGroups(ctx context.Context, key string, page int) Result[ExploreGroup] {
	if page < 1 {
		page = 1
	}
	val, err := e.Pool.Execute(ctx, key, exploreAllExpression(page))
	if err != nil {
		return Result[ExploreGroup]{Diagnostics: []string{err.Error()}}
	}
	raw, ok := val.([]any)
	if !ok {
		return Result[ExploreGroup]{Diagnostics: []string{"探索结果无法解析（源未提供 explore）"}}
	}
	var groups []ExploreGroup
	var diagnostics []string
	for i, entry := range raw {
		m := asMap(entry)
		if m == nil {
			continue
		}
		title := modelString(m["title"])
		index := i
		if v, ok := asIntOk(m["index"]); ok {
			index = v
		}
		if errText := modelString(m["error"]); errText != "" {
			section := title
			if section == "" {
				section = fmt.Sprintf("分区 %d", index)
			}
			diagnostics = append(diagnostics, section+"："+errText)
			groups = append(groups, ExploreGroup{
				Title: title, Index: index, Page: page,
				Diagnostics: []string{errText},
			})
			continue
		}
		parsed := ParseExplorePayload(m["data"], title, index, page)
		groups = append(groups, parsed.Items...)
		diagnostics = append(diagnostics, parsed.Diagnostics...)
	}
	return Result[ExploreGroup]{Items: groups, Diagnostics: diagnostics}
}

// Category returns the source's category tree, or nil when unavailable/empty.
func (e *SourceEngine) Category(ctx context.Context, key string) *Category {
	val, err := e.Pool.Execute(ctx, key, categoryExpression)
	if err != nil {
		return nil
	}
	m := asMap(val)
	if m == nil {
		return nil
	}
	var parts []CategoryPart
	rawParts, _ := m["parts"].([]any)
	for _, rp := range rawParts {
		part := asMap(rp)
		if part == nil {
			continue
		}
		var items []CategoryItem
		if rawItems, ok := part["items"].([]any); ok {
			for _, ri := range rawItems {
				item := asMap(ri)
				if item == nil {
					continue
				}
				name := modelString(item["name"])
				if name == "" {
					continue
				}
				items = append(items, CategoryItem{Name: name, Param: optionalString(modelString(item["param"]))})
			}
		}
		categories := part["categories"]
		params := part["categoryParams"]
		if params == nil {
			params = part["params"]
		}
		switch c := categories.(type) {
		case []any:
			for i, entry := range c {
				param := stringAt(params, i)
				if em := asMap(entry); em != nil {
					label := firstNonEmpty(modelString(em["label"]), modelString(em["name"]), modelString(em["title"]))
					if label == "" {
						continue
					}
					target := modelString(em["target"])
					p := target
					if p == "" {
						p = param
					}
					items = append(items, CategoryItem{Name: label, Param: optionalString(p)})
				} else if label := modelString(entry); label != "" {
					items = append(items, CategoryItem{Name: label, Param: optionalString(param)})
				}
			}
		case map[string]any:
			keys := make([]string, 0, len(c))
			for k := range c {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, label := range keys {
				items = append(items, CategoryItem{Name: label, Param: optionalString(modelString(c[label]))})
			}
		}
		name := modelString(part["name"])
		if len(items) == 0 && name == "" {
			continue
		}
		parts = append(parts, CategoryPart{Name: name, Items: items})
	}
	if len(parts) == 0 {
		return nil
	}
	total := 0
	for _, p := range parts {
		total += len(p.Items)
	}
	if total == 0 {
		return nil
	}
	return &Category{Title: modelString(m["title"]), Parts: parts}
}

// CategoryComics invokes `categoryComics.load(category, param, options, page)`.
func (e *SourceEngine) CategoryComics(ctx context.Context, key string, item CategoryItem, page int) Result[ExploreGroup] {
	if page < 1 {
		page = 1
	}
	param := "null"
	if item.Param != nil {
		param = jsQuote(*item.Param)
	}
	expr := fmt.Sprintf(`(() => {
  const c = source.categoryComics;
  if (!c || typeof c !== 'object') return { comics: [], maxPage: null };
  const __defaults = (() => {
    const list = c.optionList;
    if (!Array.isArray(list)) return [];
    return list.map((item) => {
      if (item && typeof item === 'object' &&
          Object.prototype.hasOwnProperty.call(item, 'default') && item.default !== undefined) {
        const encoded = JSON.stringify(item.default);
        return encoded === undefined ? "" : encoded;
      }
      const entries = item && Array.isArray(item.options) ? item.options : [];
      for (const entry of entries) {
        if (typeof entry !== 'string') continue;
        const dash = entry.indexOf('-');
        if (dash < 0) continue;
        return entry.slice(0, dash);
      }
      return "";
    });
  })();
  let call;
  try {
    if (typeof c.load === 'function') {
      call = c.load(%s, %s, __defaults, %d);
    } else if (typeof c.loadNext === 'function') {
      call = c.loadNext(%s, %s, __defaults, null);
    } else {
      return { comics: [], maxPage: null };
    }
  } catch (error) {
    return { comics: [], maxPage: null, error: String(error) };
  }
  return Promise.resolve(call).then(
    (r) => Array.isArray(r) ? { comics: r, maxPage: null } : (r || { comics: [], maxPage: null })
  );
})()`, jsQuote(item.Name), param, page, jsQuote(item.Name), param)
	val, err := e.Pool.Execute(ctx, key, expr)
	if err != nil {
		return Result[ExploreGroup]{Diagnostics: []string{err.Error()}}
	}
	parsed := ParseExplorePayload(val, item.Name, -1, page)
	return Result[ExploreGroup]{Items: parsed.Items, Diagnostics: parsed.Diagnostics}
}

// --- Pure parsers -----------------------------------------------------------

// ParseComicList normalizes `{comics, maxPage?}` or a raw array.
func ParseComicList(raw any, maxPageField string) Result[Summary] {
	m := asMap(raw)
	var comicsRaw any = raw
	if m != nil && m["comics"] != nil {
		comicsRaw = m["comics"]
	}
	list, ok := comicsRaw.([]any)
	if !ok {
		return Result[Summary]{Diagnostics: []string{"结果缺少 comics 数组"}}
	}
	items := make([]Summary, 0, len(list))
	var diagnostics []string
	for i, entry := range list {
		c := ParseComic(entry)
		if c == nil {
			diagnostics = append(diagnostics, fmt.Sprintf("第 %d 个漫画无法解析", i+1))
		} else {
			items = append(items, *c)
		}
	}
	var maxPage *int
	if maxPageField != "" && m != nil {
		maxPage = intPtr(m[maxPageField])
	}
	return Result[Summary]{Items: items, Diagnostics: diagnostics, MaxPage: maxPage}
}

// ParseComic converts a `Comic` JS object into Summary.
func ParseComic(raw any) *Summary {
	m := asMap(raw)
	if m == nil {
		return nil
	}
	id, title := modelString(m["id"]), modelString(m["title"])
	if id == "" || title == "" {
		return nil
	}
	sub := modelString(m["subtitle"])
	if sub == "" {
		sub = modelString(m["subTitle"])
	}
	return &Summary{
		ID:          id,
		Title:       title,
		Subtitle:    sub,
		Cover:       modelString(m["cover"]),
		Tags:        stringList(m["tags"]),
		Description: modelString(m["description"]),
		MaxPage:     intPtr(m["maxPage"]),
		Language:    modelString(m["language"]),
		FavoriteID:  modelString(m["favoriteId"]),
		Stars:       floatPtr(m["stars"]),
	}
}

// ParseComicDetail converts a `ComicDetails` JS object into Detail.
func ParseComicDetail(raw any) *Detail {
	m := asMap(raw)
	if m == nil {
		return nil
	}
	title := modelString(m["title"])
	if title == "" {
		return nil
	}
	sub := modelString(m["subtitle"])
	if sub == "" {
		sub = modelString(m["subTitle"])
	}
	var chapters []Chapter
	// A JS object's properties are exported as map[string]any; insertion order
	// is lost, so sort by numeric id when possible, else lexically.
	if cm := asMap(m["chapters"]); cm != nil {
		keys := make([]string, 0, len(cm))
		for k := range cm {
			if k != "" {
				keys = append(keys, k)
			}
		}
		sort.Slice(keys, func(i, j int) bool {
			ni, oki := parseIntOk(keys[i])
			nj, okj := parseIntOk(keys[j])
			if oki && okj && ni != nj {
				return ni < nj
			}
			return keys[i] < keys[j]
		})
		for _, k := range keys {
			chapters = append(chapters, Chapter{ID: k, Title: modelString(cm[k])})
		}
	}
	tags := make(map[string][]string)
	if tm := asMap(m["tags"]); tm != nil {
		for k, v := range tm {
			tags[k] = stringList(v)
		}
	}
	var recommend []Summary
	if list, ok := m["recommend"].([]any); ok {
		for _, item := range list {
			if s := ParseComic(item); s != nil {
				recommend = append(recommend, *s)
			}
		}
	}
	return &Detail{
		Title:       title,
		Subtitle:    sub,
		Cover:       modelString(m["cover"]),
		Description: modelString(m["description"]),
		Tags:        tags,
		Chapters:    chapters,
		Thumbnails:  stringList(m["thumbnails"]),
		Recommend:   recommend,
		URL:         modelString(m["url"]),
		Stars:       floatPtr(m["stars"]),
		MaxPage:     intPtr(m["maxPage"]),
	}
}

// ParseImages normalizes `{images: [...], headers?: {url: headers}}` or an array.
func ParseImages(raw any) Result[ImageRef] {
	m := asMap(raw)
	var imagesRaw any = raw
	if m != nil && m["images"] != nil {
		imagesRaw = m["images"]
	}
	list, ok := imagesRaw.([]any)
	if !ok {
		return Result[ImageRef]{Diagnostics: []string{"结果缺少 images 数组"}}
	}
	var configHeaders map[string]any
	if m != nil {
		configHeaders = asMap(m["headers"])
	}
	items := make([]ImageRef, 0, len(list))
	var diagnostics []string
	for i, entry := range list {
		url := modelString(entry)
		if url == "" {
			diagnostics = append(diagnostics, fmt.Sprintf("第 %d 张图片地址为空", i+1))
			continue
		}
		items = append(items, ImageRef{URL: url, Headers: stringMap(configHeaders[url])})
	}
	return Result[ImageRef]{Items: items, Diagnostics: diagnostics}
}

// ParseExplorePayload handles the Venera explore/category payload variants.
func ParseExplorePayload(raw any, title string, index, page int) Result[ExploreGroup] {
	var groups []ExploreGroup
	var diagnostics []string
	fallback := title
	if fallback == "" {
		fallback = "推荐"
	}
	var addFlat func(any, string, *int)
	addFlat = func(value any, groupTitle string, maxPage *int) {
		m := asMap(value)
		if m != nil && m["data"] != nil {
			onlyWrapper := true
			for k := range m {
				if k != "data" && k != "maxPage" {
					onlyWrapper = false
					break
				}
			}
			if onlyWrapper {
				inherited := maxPage
				if mp := intPtr(m["maxPage"]); mp != nil {
					inherited = mp
				}
				addFlat(m["data"], groupTitle, inherited)
				return
			}
		}
		var list []any
		if m != nil && m["comics"] != nil {
			list, _ = m["comics"].([]any)
		} else {
			list, _ = value.([]any)
		}
		if list != nil {
			comics := make([]Summary, 0, len(list))
			for i, item := range list {
				c := ParseComic(item)
				if c == nil {
					diagnostics = append(diagnostics, fmt.Sprintf("%s：第 %d 个漫画无法解析", groupTitle, i+1))
				} else {
					comics = append(comics, *c)
				}
			}
			mp := maxPage
			if mp == nil && m != nil {
				mp = intPtr(m["maxPage"])
			}
			groups = append(groups, ExploreGroup{
				Title: groupTitle, Comics: comics, Index: index, Page: page, MaxPage: mp,
			})
			return
		}
		if m != nil && len(m) > 0 {
			emitted := false
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if k == "maxPage" {
					continue
				}
				child := m[k]
				if _, isList := child.([]any); !isList {
					if asMap(child) == nil {
						continue
					}
				}
				section := strings.TrimSpace(k)
				if section == "" {
					section = groupTitle
				}
				addFlat(child, section, maxPage)
				emitted = true
			}
			if emitted {
				return
			}
		}
		diagnostics = append(diagnostics, groupTitle+"：结果缺少 comics 数组")
	}

	if list, ok := raw.([]any); ok {
		sectionList := len(list) > 0
		for _, entry := range list {
			m := asMap(entry)
			if m == nil || (m["comics"] == nil && m["data"] == nil) {
				sectionList = false
				break
			}
		}
		if sectionList {
			for _, entry := range list {
				m := asMap(entry)
				section := firstNonEmpty(modelString(m["title"]), modelString(m["name"]), fallback)
				data := m["data"]
				if data == nil {
					data = m
				}
				addFlat(data, section, nil)
			}
		} else {
			addFlat(raw, fallback, nil)
		}
	} else if raw != nil {
		addFlat(raw, fallback, nil)
	} else {
		diagnostics = append(diagnostics, fallback+"：探索结果无法解析")
	}
	return Result[ExploreGroup]{Items: groups, Diagnostics: diagnostics}
}

// --- Normalization helpers --------------------------------------------------

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func modelString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return ""
		}
		if x == math.Trunc(x) {
			return fmt.Sprint(int64(x))
		}
		return fmt.Sprint(x)
	case int64:
		return fmt.Sprint(x)
	case bool:
		return fmt.Sprint(x)
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

func asIntOk(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return int(x), true
	case int:
		return x, true
	case int64:
		return int(x), true
	case uint64:
		return int(x), true
	case string:
		var i int
		_, err := fmt.Sscanf(strings.TrimSpace(x), "%d", &i)
		return i, err == nil
	default:
		return 0, false
	}
}

func parseIntOk(s string) (int, bool) {
	var i int
	_, err := fmt.Sscanf(strings.TrimSpace(s), "%d", &i)
	return i, err == nil
}

func intPtr(v any) *int {
	if i, ok := asIntOk(v); ok {
		return &i
	}
	return nil
}

func floatPtr(v any) *float64 {
	switch x := v.(type) {
	case float64:
		if !math.IsNaN(x) && !math.IsInf(x, 0) {
			return &x
		}
	case int:
		f := float64(x)
		return &f
	case int64:
		f := float64(x)
		return &f
	case uint64:
		f := float64(x)
		return &f
	case string:
		var f float64
		if _, err := fmt.Sscanf(strings.TrimSpace(x), "%f", &f); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return &f
		}
	}
	return nil
}

func stringList(v any) []string {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s := modelString(item); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func stringMap(v any) map[string]string {
	m := asMap(v)
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, val := range m {
		if s, ok := val.(string); ok {
			out[k] = s
		}
	}
	return out
}

func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func stringAt(v any, idx int) string {
	list, ok := v.([]any)
	if !ok || idx < 0 || idx >= len(list) {
		return ""
	}
	return modelString(list[idx])
}

func jsonListJS(values []*string) string {
	parts := make([]string, 0, len(values))
	for _, v := range values {
		if v == nil {
			parts = append(parts, "null")
		} else {
			parts = append(parts, jsQuote(*v))
		}
	}
	return "[" + strings.Join(parts, ",") + "]"
}

const defaultSearchOptionsJS = `(() => {
  const list = source.search && source.search.optionList;
  if (!Array.isArray(list)) return [];
  return list.map((item) => {
    if (item && typeof item === 'object' &&
        Object.prototype.hasOwnProperty.call(item, 'default') && item.default !== undefined) {
      const encoded = JSON.stringify(item.default);
      return encoded === undefined ? "" : encoded;
    }
    const entries = item && Array.isArray(item.options) ? item.options : [];
    for (const entry of entries) {
      if (typeof entry !== "string") continue;
      const dash = entry.indexOf("-");
      if (dash < 0) continue;
      return entry.slice(0, dash);
    }
    return "";
  });
})()`

func exploreAllExpression(page int) string {
	return fmt.Sprintf(`(() => {
  const list = source.explore;
  if (!Array.isArray(list)) return Promise.resolve([]);
  return Promise.all(list.map((item, i) => {
    if (!item || typeof item !== 'object') {
      return { index: i, title: '', error: '分区定义无效' };
    }
    const title = item.title === undefined ? '' : String(item.title);
    let call;
    try {
      if (typeof item.load === 'function') {
        call = item.load(%d);
      } else if (typeof item.loadNext === 'function') {
        call = item.loadNext(null);
      } else {
        return { index: i, title: title, error: '分区没有 load/loadNext' };
      }
    } catch (error) {
      return { index: i, title: title, error: String(error) };
    }
    return Promise.resolve(call).then(
      (data) => ({ index: i, title: title, data: data }),
      (error) => ({ index: i, title: title, error: String(error) })
    );
  }));
})()`, page)
}

const categoryExpression = `(() => {
  const category = source.category;
  if (!category || typeof category !== 'object') return null;
  const parts = Array.isArray(category.parts) ? category.parts : [];
  const normalizeTarget = (entry) => {
    const target = entry && typeof entry === 'object' ? entry.target : entry;
    const attrs = target && typeof target === 'object' && target.attributes &&
                  typeof target.attributes === 'object' ? target.attributes : null;
    const name = entry && typeof entry === 'object'
      ? String(entry.label === undefined ? (entry.name === undefined ? '' : entry.name) : entry.label)
      : String(entry === undefined ? '' : entry);
    let param;
    if (attrs) {
      param = attrs.param;
      return { name: String(attrs.category === undefined ? name : attrs.category),
               param: param === undefined || param === null ? null : String(param) };
    }
    if (target && typeof target === 'object') {
      param = target.param === undefined ? target.keyword : target.param;
      const nm = target.keyword !== undefined ? target.keyword : name;
      return { name: String(nm === undefined ? '' : nm),
               param: param === undefined || param === null ? null : String(param) };
    }
    return { name: name, param: target === undefined || target === null ? null : String(target) };
  };
  return Promise.all(parts.map((part) => {
    if (!part || typeof part !== 'object') return Promise.resolve({ name: '', categories: [], items: [] });
    const name = part.name === undefined ? '' : String(part.name);
    let categories = part.categories;
    if (categories === undefined && Array.isArray(part.categoryParams)) {
      categories = part.categoryParams;
    }
    if (part.type === 'dynamic' && typeof part.loader === 'function') {
      return Promise.resolve()
        .then(() => part.loader())
        .then((loaded) => ({
          name: name,
          categories: [],
          items: Array.isArray(loaded) ? loaded.map(normalizeTarget) : []
        }))
        .catch(() => ({ name: name, categories: [], items: [] }));
    }
    return Promise.resolve({
      name: name,
      categories: categories === undefined ? [] : categories,
      categoryParams: Array.isArray(part.categoryParams) ? part.categoryParams : [],
      items: []
    });
  })).then((resolvedParts) => ({
    title: category.title === undefined ? '' : String(category.title),
    parts: resolvedParts
  }));
})()`
