package novel_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/rinnki-L/mimao/internal/novel/analyzer"
	"github.com/rinnki-L/mimao/internal/novel/js"
)

// TestRuleParsingAndSourceVariables verifies CSS/XPath/JSONPath/@js extraction,
// @put/@get, ## replacement, and source-scoped java.put/get across analyzers.
func TestRuleParsingAndSourceVariables(t *testing.T) {
	vars := js.NewSourceVariables()
	html := `<div class="list"><ul><li><a href="/book/1">三体</a></li><li><a href="/book/2">球状闪电</a></li></ul></div>`
	a := analyzer.NewRuleAnalyzer(html)
	a.SourceVariables = vars
	a.SourceKey = "src-a"
	a.BaseURL = "https://example.com"

	got, err := a.GetString(`div.list > ul > li > a@href`, nil, true, true)
	if err != nil || got != "https://example.com/book/1" {
		t.Fatalf("css rule = %q, err=%v", got, err)
	}
	gotList, err := a.GetStringList(`div.list > ul > li > a@href`, nil, true)
	if err != nil || len(gotList) != 2 || gotList[1] != "https://example.com/book/2" {
		t.Fatalf("css list = %#v, err=%v", gotList, err)
	}
	gotList, err = a.GetStringList(`@xpath://a/@href`, nil, true)
	if err != nil || len(gotList) != 2 || gotList[1] != "https://example.com/book/2" {
		t.Fatalf("xpath list = %#v, err=%v", gotList, err)
	}
	got, err = a.GetString(`div.list ul li.1@text`, nil, false, true)
	if err != nil || got != "球状闪电" {
		t.Fatalf("indexed css rule = %q, err=%v", got, err)
	}
	got, err = a.GetString(`@xpath://li[contains(@class,'x')]/a/text()`, nil, false, true)
	if err != nil || got != "" {
		t.Fatalf("unmatched xpath = %q, err=%v", got, err)
	}

	// JSONPath + Jayway filter
	a.SetContent(`{"books":[{"name":"三体","wordCount":"30万字"},{"name":"球状闪电","wordCount":"20万字"}],"token":"abc"}`)
	got, err = a.GetString(`$.books[?(@.name == '三体')].wordCount`, nil, false, true)
	if err != nil || got != "30万字" {
		t.Fatalf("jsonpath filter = %q, err=%v", got, err)
	}
	// @put / @get and ## replacement
	got, err = a.GetString(`@put:{"bid":"$.token"}$.token`, nil, false, true)
	if err != nil || got != "abc" {
		t.Fatalf("put rule = %q, err=%v", got, err)
	}
	if vars.Get("src-a", "bid") != "abc" {
		t.Fatalf("missing source variable bid: %q", vars.Get("src-a", "bid"))
	}
	got, err = a.GetString(`$.token##(.+)##$1-$1`, nil, false, true)
	if err != nil || got != "abc-abc" {
		t.Fatalf("replace rule = %q, err=%v", got, err)
	}
	if vars.Get("src-b", "bid") != "" {
		t.Fatalf("source variables leaked across sourceKey")
	}
	got, err = a.GetString(`@get:{bid}`, nil, false, true)
	if err != nil || got != "abc" {
		t.Fatalf("get variable = %q, err=%v", got, err)
	}

	// gInt / index are local counters and must not pollute the source table.
	a.PutRuleVariable("gInt", "7")
	if vars.Get("src-a", "gInt") != "" || a.GetRuleVariable("gInt") != "7" {
		t.Fatalf("gInt should be local only")
	}

	// Rule splitting survives separators inside quotes/brackets.
	sp := analyzer.NewRuleSplitter(`li > a[title="A&&B"]@text`, false)
	parts := sp.SplitRule([]string{"&&", "||", "%%"})
	if len(parts) != 1 || parts[0] != `li > a[title="A&&B"]@text` || sp.ElementsType != "" {
		t.Fatalf("splitter broke quoted separator: %#v type=%q", parts, sp.ElementsType)
	}
}

// TestJSHostReplayAndSourceVariables verifies goja execution, java.put/get with
// snapshot isolation, java.getString callbacks and synchronous ajax replay.
func TestJSHostReplayAndSourceVariables(t *testing.T) {
	vars := js.NewSourceVariables()
	fetchCalls := 0
	host := js.NewHost(func(spec js.FetchSpec) (js.FetchResult, error) {
		fetchCalls++
		return js.FetchResult{Body: `{"n":` + string(rune('0'+fetchCalls)) + `}`, URL: spec.URL, StatusCode: 200}, nil
	}, vars, "test-src", "mimao-test")
	defer host.Close()

	a := analyzer.NewRuleAnalyzer(`<div id="t">你好</div>`)
	a.SourceVariables = vars
	a.SourceKey = "test-src"
	a.JSRunner = host

	val, err := a.GetString(`@js:(function(){ java.put('bid', java.getString('#t@text')); return java.get('bid') + ':' + java.ajax('/api'); })()`, nil, false, false)
	if err != nil {
		t.Fatalf("js eval: %v", err)
	}
	if !strings.Contains(val, "你好:") {
		t.Fatalf("unexpected js result %q", val)
	}
	if vars.Get("test-src", "bid") != "你好" {
		t.Fatalf("java.put did not persist to source table: %q", vars.Get("test-src", "bid"))
	}
	if fetchCalls != 1 {
		t.Fatalf("expected 1 prefetch, got %d", fetchCalls)
	}
	// A second analyzer instance for the same source sees the variable.
	b := analyzer.NewRuleAnalyzer("")
	b.SourceVariables = vars
	b.SourceKey = "test-src"
	b.JSRunner = host
	val, err = b.GetString(`@js:java.get('bid')`, nil, false, false)
	if err != nil || val != "你好" {
		t.Fatalf("java.put/get across analyzers = %q, err=%v", val, err)
	}
	// Syntax errors give readable errors instead of panicking.
	if _, err := host.Run(`java.put('x',`, js.Context{}); err == nil {
		t.Fatalf("expected syntax error")
	}
	_ = errors.New
}
