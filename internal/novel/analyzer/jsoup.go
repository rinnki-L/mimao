package analyzer

import (
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// JsoupStringList evaluates a Legado JSoup-style text extraction rule.
// Examples: `div.info@text`, `a@href`, `class.info@p.1@text`, `li > a@href`.
func JsoupStringList(root *html.Node, rule string) []string {
	if root == nil || strings.TrimSpace(rule) == "" {
		return nil
	}
	css := false
	if strings.HasPrefix(strings.ToLower(rule), "@css:") {
		css = true
		rule = strings.TrimSpace(rule[5:])
	} else if strings.HasPrefix(rule, "@@") {
		rule = strings.TrimSpace(rule[2:])
	}
	if css {
		parts := NewRuleSplitter(rule, false).SplitRule([]string{"&&", "||", "%%"})
		var results [][]string
		sep := NewRuleSplitter(rule, false).ElementsType
		for _, part := range parts {
			at := strings.LastIndex(part, "@")
			if at < 0 {
				continue
			}
			sel := strings.TrimSpace(part[:at])
			attr := strings.TrimSpace(part[at+1:])
			results = append(results, resultLast(CSSSelect(root, sel), attr))
			if sep == "||" && len(results[len(results)-1]) > 0 {
				break
			}
		}
		return combineStrings(results, sep)
	}
	parts := NewRuleSplitter(rule, false).SplitRule([]string{"&&", "||", "%%"})
	sep := NewRuleSplitter(rule, false).ElementsType
	var results [][]string
	for _, part := range parts {
		res := jsoupPart(root, part)
		if len(res) > 0 {
			results = append(results, res)
			if sep == "||" {
				break
			}
		}
	}
	return combineStrings(results, sep)
}

func JsoupString(root *html.Node, rule string) string {
	list := JsoupStringList(root, rule)
	if len(list) == 0 {
		return ""
	}
	return strings.Join(list, "\n")
}

func JsoupString0(root *html.Node, rule string) string {
	list := JsoupStringList(root, rule)
	if len(list) == 0 {
		return ""
	}
	return list[0]
}

// JsoupElements selects element nodes for bookList / chapterList rules.
func JsoupElements(root *html.Node, rule string) []*html.Node {
	if root == nil || strings.TrimSpace(rule) == "" {
		return nil
	}
	css := false
	if strings.HasPrefix(strings.ToLower(rule), "@css:") {
		css = true
		rule = strings.TrimSpace(rule[5:])
	} else if strings.HasPrefix(rule, "@@") {
		rule = strings.TrimSpace(rule[2:])
	}
	parts := NewRuleSplitter(rule, false).SplitRule([]string{"&&", "||", "%%"})
	sep := NewRuleSplitter(rule, false).ElementsType
	var results [][]*html.Node
	for _, part := range parts {
		var found []*html.Node
		if css {
			found = CSSSelect(root, strings.TrimSpace(part))
		} else {
			trimmed := strings.TrimLeft(part, " @")
			chain := NewRuleSplitter(trimmed, false).SplitRule([]string{"@"})
			current := []*html.Node{root}
			for _, step := range chain {
				next := []*html.Node{}
				for _, node := range current {
					next = append(next, selectElementsSingle(node, strings.TrimSpace(step))...)
				}
				current = next
			}
			found = current
		}
		results = append(results, found)
		if sep == "||" && len(found) > 0 {
			break
		}
	}
	return combineNodes(results, sep)
}

func jsoupPart(root *html.Node, part string) []string {
	if strings.TrimSpace(part) == "" {
		return nil
	}
	trimmed := strings.TrimLeft(part, " @")
	chain := NewRuleSplitter(trimmed, false).SplitRule([]string{"@"})
	if len(chain) == 0 {
		return nil
	}
	current := []*html.Node{root}
	for _, step := range chain[:len(chain)-1] {
		next := []*html.Node{}
		for _, node := range current {
			next = append(next, selectElementsSingle(node, strings.TrimSpace(step))...)
		}
		current = next
		if len(current) == 0 {
			return nil
		}
	}
	return resultLast(current, strings.TrimSpace(chain[len(chain)-1]))
}

func resultLast(elements []*html.Node, last string) []string {
	out := []string{}
	switch last {
	case "text":
		for _, el := range elements {
			if t := NodeText(el); t != "" {
				out = append(out, t)
			}
		}
	case "textNodes":
		for _, el := range elements {
			var parts []string
			for c := el.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.TextNode && strings.TrimSpace(c.Data) != "" {
					parts = append(parts, strings.TrimSpace(c.Data))
				}
			}
			if len(parts) > 0 {
				out = append(out, strings.Join(parts, "\n"))
			}
		}
	case "ownText":
		for _, el := range elements {
			if t := OwnText(el); t != "" {
				out = append(out, t)
			}
		}
	case "html":
		for _, el := range elements {
			var b strings.Builder
			_ = html.Render(&b, el)
			s := strings.TrimSpace(b.String())
			if s != "" {
				out = append(out, s)
			}
		}
	case "all":
		for _, el := range elements {
			var b strings.Builder
			_ = html.Render(&b, el)
			out = append(out, b.String())
		}
	default:
		for _, el := range elements {
			if v, ok := nodeAttr(el, last); ok && strings.TrimSpace(v) != "" {
				if !containsString(out, v) {
					out = append(out, v)
				}
			}
		}
	}
	return out
}

// selectElementsSingle handles a Legado element step like `tag.li.1`,
// `class.info`, `id.content`, `text.下一章`, or a plain CSS selector, plus
// index suffixes (`.1`, `!0`, `[-1,3:-2]`).
func selectElementsSingle(root *html.Node, rule string) []*html.Node {
	if rule == "" {
		return nil
	}
	before, indexes, split := parseElementsSingle(rule)
	var elements []*html.Node
	head := before
	if head == "" {
		head = rule
	}
	switch {
	case strings.HasPrefix(head, "children"):
		for c := root.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode {
				elements = append(elements, c)
			}
		}
	case strings.HasPrefix(head, "class."):
		wanted := strings.Fields(head[len("class."):])
		for _, el := range descendants(root) {
			if classHasAll(el, wanted) {
				elements = append(elements, el)
			}
		}
	case strings.HasPrefix(head, "tag."):
		tag := head[len("tag."):]
		for _, el := range descendants(root) {
			if strings.EqualFold(el.Data, tag) {
				elements = append(elements, el)
			}
		}
	case strings.HasPrefix(head, "id."):
		id := head[len("id."):]
		for _, el := range descendants(root) {
			if v, _ := nodeAttr(el, "id"); v == id {
				elements = append(elements, el)
			}
		}
	case strings.HasPrefix(head, "text."):
		needle := strings.ToLower(head[len("text."):])
		for _, el := range descendants(root) {
			if strings.Contains(strings.ToLower(OwnText(el)), needle) {
				elements = append(elements, el)
			}
		}
	default:
		elements = CSSSelect(root, head)
	}
	length := len(elements)
	selected := map[int]bool{}
	for i := len(indexes) - 1; i >= 0; i-- {
		idx := &indexes[i]
		if idx.isRange {
			addRange(selected, *idx, length)
		} else if idx.n >= 0 && idx.n < length {
			selected[idx.n] = true
		} else if idx.n < 0 && length >= -idx.n {
			selected[idx.n+length] = true
		}
	}
	if len(indexes) == 0 {
		return elements
	}
	var out []*html.Node
	if split == '!' {
		for i, el := range elements {
			if !selected[i] {
				out = append(out, el)
			}
		}
	} else {
		for i, el := range elements {
			if selected[i] {
				out = append(out, el)
			}
		}
	}
	return out
}

type singleIndex struct {
	n       int
	isRange bool
	start   *int
	end     *int
	step    int
}

// parseElementsSingle parses trailing `.n`, `!n`, or `[index,start:end:step]`.
func parseElementsSingle(rule string) (string, []singleIndex, byte) {
	text := strings.TrimSpace(rule)
	if strings.HasSuffix(text, "]") {
		open := strings.LastIndexByte(text, '[')
		if open >= 0 {
			before := strings.TrimSpace(text[:open])
			inner := text[open+1 : len(text)-1]
			split := byte('.')
			var indexes []singleIndex
			for _, token := range strings.Split(inner, ",") {
				token = strings.TrimSpace(token)
				if token == "" {
					continue
				}
				if strings.Contains(token, ":") {
					parts := strings.Split(token, ":")
					idx := singleIndex{isRange: true, step: 1}
					if parts[0] != "" {
						v, _ := strconvAtoi(parts[0])
						idx.start = &v
					}
					if len(parts) > 1 && parts[1] != "" {
						v, _ := strconvAtoi(parts[1])
						idx.end = &v
					}
					if len(parts) > 2 && parts[2] != "" {
						idx.step, _ = strconvAtoi(parts[2])
					}
					indexes = append(indexes, idx)
				} else if v, ok := strconvAtoi(token); ok {
					indexes = append(indexes, singleIndex{n: v})
				}
			}
			return before, indexes, split
		}
	}
	// Trailing `.n` / `!n` (last dot or bang with digits).
	i := len(text)
	if i > 0 && text[i-1] >= '0' && text[i-1] <= '9' {
		end := i
		negative := false
		for i > 0 {
			c := text[i-1]
			if c >= '0' && c <= '9' {
				i--
				continue
			}
			if c == '-' && negative == false {
				negative = true
				i--
				continue
			}
			break
		}
		if i > 0 && (text[i-1] == '.' || text[i-1] == '!') {
			split := text[i-1]
			n, _ := strconvAtoi(text[i:end])
			if negative {
				n = -n
			}
			return strings.TrimSpace(text[:i-1]), []singleIndex{{n: n}}, split
		}
	}
	return text, nil, '.'
}

func strconvAtoi(s string) (int, bool) {
	if strings.HasPrefix(s, "-") {
		v, err := strconv.Atoi(s[1:])
		return -v, err == nil
	}
	v, err := strconv.Atoi(s)
	return v, err == nil
}

func addRange(selected map[int]bool, idx singleIndex, length int) {
	start, end := 0, length-1
	if idx.start != nil {
		start = *idx.start
		if start < 0 {
			start += length
		}
	}
	if idx.end != nil {
		end = *idx.end
		if end < 0 {
			end += length
		}
	}
	if (start < 0 && end < 0) || (start >= length && end >= length) {
		return
	}
	if start >= length {
		start = length - 1
	} else if start < 0 {
		start = 0
	}
	if end >= length {
		end = length - 1
	} else if end < 0 {
		end = 0
	}
	step := idx.step
	if step == 0 || (step < 0 && -step >= length) {
		step = 1
	}
	if start == end || (step >= length && step > 0) {
		selected[start] = true
		return
	}
	if end > start {
		for i := start; i <= end; i += step {
			selected[i] = true
		}
	} else {
		for i := start; i >= end; i += step {
			selected[i] = true
		}
	}
}

func classHasAll(n *html.Node, wanted []string) bool {
	cls, ok := nodeAttr(n, "class")
	if !ok {
		return false
	}
	actual := strings.Fields(cls)
	for _, w := range wanted {
		found := false
		for _, a := range actual {
			if a == w {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func combineStrings(results [][]string, sep string) []string {
	if len(results) == 0 {
		return nil
	}
	if sep == "%%" {
		var out []string
		for i := 0; i < len(results[0]); i++ {
			for _, r := range results {
				if i < len(r) {
					out = append(out, r[i])
				}
			}
		}
		return out
	}
	var out []string
	for _, r := range results {
		out = append(out, r...)
	}
	return out
}

func combineNodes(results [][]*html.Node, sep string) []*html.Node {
	if len(results) == 0 {
		return nil
	}
	if sep == "%%" {
		var out []*html.Node
		for i := 0; i < len(results[0]); i++ {
			for _, r := range results {
				if i < len(r) {
					out = append(out, r[i])
				}
			}
		}
		return out
	}
	var out []*html.Node
	for _, r := range results {
		out = append(out, r...)
	}
	return out
}

func containsString(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}
