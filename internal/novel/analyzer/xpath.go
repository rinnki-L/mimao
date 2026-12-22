package analyzer

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// XPathQuery evaluates the Legado XPath subset on an html.Node tree.
// Results are *html.Node (element/text), or string for @attr steps.
func XPathQuery(root *html.Node, path string) []any {
	if root == nil || strings.TrimSpace(path) == "" {
		return nil
	}
	var out []any
	for _, group := range splitTopLevel(path, '|') {
		vals, err := evalXPath(root, strings.TrimSpace(group))
		if err == nil {
			out = append(out, vals...)
		}
	}
	return out
}

type xpathStep struct {
	descendant bool
	nodeTest   string
	predicates []string
	isLast     bool
}

func evalXPath(root *html.Node, path string) ([]any, error) {
	if path == "" {
		return nil, fmt.Errorf("empty xpath")
	}
	steps, err := parseXPathSteps(path)
	if err != nil {
		return nil, err
	}
	current := []*html.Node{root}
	for _, step := range steps {
		if strings.HasPrefix(step.nodeTest, "@") {
			attr := step.nodeTest[1:]
			pool := current
			if step.descendant {
				pool = nil
				for _, n := range current {
					pool = append(pool, descendantsOrSelf(n)...)
				}
			}
			var values []any
			for _, n := range pool {
				if n.Type == html.ElementNode {
					if v, ok := nodeAttr(n, attr); ok {
						values = append(values, v)
					}
				}
			}
			if !step.isLast {
				return nil, fmt.Errorf("attribute in middle")
			}
			return values, nil
		}
		var pool []*html.Node
		for _, n := range current {
			if step.descendant {
				pool = append(pool, descendantsOrSelf(n)...)
			} else {
				pool = append(pool, childNodes(n)...)
			}
		}
		var selected []*html.Node
		switch step.nodeTest {
		case "text()":
			for _, n := range pool {
				if n.Type == html.TextNode {
					selected = append(selected, n)
				} else if n.Type == html.ElementNode {
					for c := n.FirstChild; c != nil; c = c.NextSibling {
						if c.Type == html.TextNode {
							selected = append(selected, c)
						}
					}
				}
			}
		case "node()":
			selected = pool
		case ".":
			selected = current
		case "..":
			for _, n := range current {
				if n.Parent != nil {
					selected = append(selected, n.Parent)
				}
			}
		default:
			tag := step.nodeTest
			for _, n := range pool {
				if n.Type == html.ElementNode && (tag == "*" || strings.EqualFold(n.Data, tag)) {
					selected = append(selected, n)
				}
			}
		}
		for _, pred := range step.predicates {
			selected, err = applyXPathPredicate(selected, pred)
			if err != nil {
				return nil, err
			}
		}
		current = selected
		if len(current) == 0 {
			break
		}
	}
	out := make([]any, 0, len(current))
	for _, n := range current {
		out = append(out, n)
	}
	return out, nil
}

func parseXPathSteps(path string) ([]xpathStep, error) {
	var raw []struct {
		descendant bool
		text       string
	}
	idx := 0
	descendant := false
	if strings.HasPrefix(path, "//") {
		descendant = true
		idx = 2
	} else if strings.HasPrefix(path, "/") {
		idx = 1
	}
	var b strings.Builder
	var quote byte
	bracket := 0
	for idx < len(path) {
		c := path[idx]
		if quote != 0 {
			b.WriteByte(c)
			if c == '\\' && idx+1 < len(path) {
				idx++
				b.WriteByte(path[idx])
			} else if c == quote {
				quote = 0
			}
			idx++
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			b.WriteByte(c)
			idx++
			continue
		}
		if c == '[' {
			bracket++
			b.WriteByte(c)
			idx++
			continue
		}
		if c == ']' {
			bracket--
			b.WriteByte(c)
			idx++
			continue
		}
		if c == '/' && bracket == 0 {
			raw = append(raw, struct {
				descendant bool
				text       string
			}{descendant, b.String()})
			b.Reset()
			descendant = idx+1 < len(path) && path[idx+1] == '/'
			if descendant {
				idx += 2
			} else {
				idx++
			}
			continue
		}
		b.WriteByte(c)
		idx++
	}
	if b.Len() > 0 {
		raw = append(raw, struct {
			descendant bool
			text       string
		}{descendant, b.String()})
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("empty step")
	}
	steps := make([]xpathStep, 0, len(raw))
	for i, item := range raw {
		text := strings.TrimSpace(item.text)
		nameEnd := strings.IndexByte(text, '[')
		if nameEnd < 0 {
			nameEnd = len(text)
		}
		name := strings.TrimSpace(text[:nameEnd])
		if name == "" {
			return nil, fmt.Errorf("empty node test")
		}
		step := xpathStep{descendant: item.descendant, nodeTest: name, isLast: i == len(raw)-1}
		for pos := nameEnd; pos < len(text); {
			if text[pos] != '[' {
				pos++
				continue
			}
			end := matchingBracket(text, pos)
			if end < 0 {
				return nil, fmt.Errorf("unbalanced predicate")
			}
			step.predicates = append(step.predicates, strings.TrimSpace(text[pos+1:end]))
			pos = end + 1
		}
		steps = append(steps, step)
	}
	return steps, nil
}

func matchingBracket(s string, open int) int {
	depth := 0
	var quote byte
	for i := open; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		if c == '[' {
			depth++
		}
		if c == ']' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func descendantsOrSelf(n *html.Node) []*html.Node {
	out := []*html.Node{n}
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			out = append(out, c)
			walk(c)
		}
	}
	walk(n)
	return out
}

func childNodes(n *html.Node) []*html.Node {
	var out []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, c)
	}
	return out
}

func nodeAttr(n *html.Node, name string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val, true
		}
	}
	return "", false
}

// NodeText returns the concatenated text of a node (or its subtree).
func NodeText(n *html.Node) string {
	if n == nil {
		return ""
	}
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.ElementNode && (cur.Data == "script" || cur.Data == "style") {
			return
		}
		if cur.Type == html.TextNode {
			b.WriteString(cur.Data)
			return
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.TrimSpace(b.String())
}

// OwnText returns only direct text children of an element.
func OwnText(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	}
	return strings.TrimSpace(b.String())
}

var (
	xpPosition    = regexp.MustCompile(`^position\(\)\s*([<>=!]+)\s*(\d+)$`)
	xpNot         = regexp.MustCompile(`(?s)^not\((.*)\)$`)
	xpTagOnly     = regexp.MustCompile(`^[\w*:-]+$`)
	xpAttrCompare = regexp.MustCompile(`(?s)^@([\w:-]+)\s*(=|!=)\s*['"]([^'"]*)['"]$`)
	xpAttrExists  = regexp.MustCompile(`^@([\w:-]+)$`)
	xpTextCompare = regexp.MustCompile(`(?s)^(text\(\)|string\(\)|\.)\s*(=|!=|contains|starts-with)\s*['"]([^'"]*)['"]$`)
	xpContainsAt  = regexp.MustCompile(`(?s)^contains\(@([\w:-]+),\s*['"]([^'"]*)['"]\)$`)
	xpStartsAt    = regexp.MustCompile(`(?s)^starts-with\(@([\w:-]+),\s*['"]([^'"]*)['"]\)$`)
	xpContainsTxt = regexp.MustCompile(`(?s)^contains\((text\(\)|string\(\)|\.),\s*['"]([^'"]*)['"]\)$`)
	xpRelative    = regexp.MustCompile(`^(\.//|\./)([\w*:-]+)$`)
)

func applyXPathPredicate(nodes []*html.Node, predicate string) ([]*html.Node, error) {
	predicate = strings.TrimSpace(predicate)
	if predicate == "" {
		return nodes, nil
	}
	if parts := splitTopLevelText(predicate, " or "); len(parts) > 1 {
		var out []*html.Node
		seen := make(map[*html.Node]bool)
		for _, part := range parts {
			sub, err := applyXPathPredicate(nodes, part)
			if err != nil {
				return nil, err
			}
			for _, n := range sub {
				if !seen[n] {
					seen[n] = true
					out = append(out, n)
				}
			}
		}
		return out, nil
	}
	if parts := splitTopLevelText(predicate, " and "); len(parts) > 1 {
		cur := nodes
		for _, part := range parts {
			var err error
			cur, err = applyXPathPredicate(cur, part)
			if err != nil {
				return nil, err
			}
		}
		return cur, nil
	}
	if predicate == "last()" {
		if len(nodes) == 0 {
			return nodes, nil
		}
		return []*html.Node{nodes[len(nodes)-1]}, nil
	}
	if idx, err := strconv.Atoi(predicate); err == nil {
		idx--
		if idx >= 0 && idx < len(nodes) {
			return []*html.Node{nodes[idx]}, nil
		}
		return nil, nil
	}
	if m := xpPosition.FindStringSubmatch(predicate); m != nil {
		val, _ := strconv.Atoi(m[2])
		var out []*html.Node
		for i, n := range nodes {
			if compareInt(i+1, m[1], val) {
				out = append(out, n)
			}
		}
		return out, nil
	}
	if m := xpNot.FindStringSubmatch(predicate); m != nil {
		excluded, err := applyXPathPredicate(nodes, m[1])
		if err != nil {
			return nil, err
		}
		ex := make(map[*html.Node]bool, len(excluded))
		for _, n := range excluded {
			ex[n] = true
		}
		var out []*html.Node
		for _, n := range nodes {
			if !ex[n] {
				out = append(out, n)
			}
		}
		return out, nil
	}
	if xpTagOnly.MatchString(predicate) {
		var out []*html.Node
		for _, n := range nodes {
			if n.Type != html.ElementNode {
				continue
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.ElementNode &&
					(predicate == "*" || strings.EqualFold(c.Data, predicate) ||
						strings.EqualFold(c.Data, strings.Split(predicate, ":")[len(strings.Split(predicate, ":"))-1])) {
					out = append(out, n)
					break
				}
			}
		}
		return out, nil
	}
	if m := xpAttrCompare.FindStringSubmatch(predicate); m != nil {
		var out []*html.Node
		for _, n := range nodes {
			if n.Type != html.ElementNode {
				continue
			}
			v, _ := nodeAttr(n, m[1])
			if stringCompare(strings.TrimSpace(v), m[2], m[3]) {
				out = append(out, n)
			}
		}
		return out, nil
	}
	if m := xpAttrExists.FindStringSubmatch(predicate); m != nil {
		var out []*html.Node
		for _, n := range nodes {
			if _, ok := nodeAttr(n, m[1]); ok {
				out = append(out, n)
			}
		}
		return out, nil
	}
	if m := xpTextCompare.FindStringSubmatch(predicate); m != nil {
		var out []*html.Node
		for _, n := range nodes {
			if stringCompare(strings.TrimSpace(NodeText(n)), m[2], m[3]) {
				out = append(out, n)
			}
		}
		return out, nil
	}
	if m := xpContainsAt.FindStringSubmatch(predicate); m != nil {
		var out []*html.Node
		for _, n := range nodes {
			if v, ok := nodeAttr(n, m[1]); ok && strings.Contains(v, m[2]) {
				out = append(out, n)
			}
		}
		return out, nil
	}
	if m := xpStartsAt.FindStringSubmatch(predicate); m != nil {
		var out []*html.Node
		for _, n := range nodes {
			if v, ok := nodeAttr(n, m[1]); ok && strings.HasPrefix(v, m[2]) {
				out = append(out, n)
			}
		}
		return out, nil
	}
	if m := xpContainsTxt.FindStringSubmatch(predicate); m != nil {
		var out []*html.Node
		for _, n := range nodes {
			if strings.Contains(NodeText(n), m[2]) {
				out = append(out, n)
			}
		}
		return out, nil
	}
	if m := xpRelative.FindStringSubmatch(predicate); m != nil {
		descendant := m[1] == ".//"
		var out []*html.Node
		for _, n := range nodes {
			if hasDescendantTag(n, m[2], descendant) {
				out = append(out, n)
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("unsupported predicate: %s", predicate)
}

func hasDescendantTag(n *html.Node, tag string, descendant bool) bool {
	if descendant {
		for _, c := range descendants(n) {
			if strings.EqualFold(c.Data, tag) {
				return true
			}
		}
		return false
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && (tag == "*" || strings.EqualFold(c.Data, tag)) {
			return true
		}
	}
	return false
}

func compareInt(l int, op string, r int) bool {
	switch op {
	case "<":
		return l < r
	case "<=":
		return l <= r
	case ">":
		return l > r
	case ">=":
		return l >= r
	case "=":
		return l == r
	case "!=":
		return l != r
	}
	return false
}

func stringCompare(l, op, r string) bool {
	switch op {
	case "=":
		return l == r
	case "!=":
		return l != r
	case "contains":
		return strings.Contains(l, r)
	case "starts-with":
		return strings.HasPrefix(l, r)
	}
	return false
}

func splitTopLevelText(s, sep string) []string {
	var parts []string
	var quote byte
	bracket := 0
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		if c == '(' || c == '[' {
			bracket++
		}
		if c == ')' || c == ']' {
			if bracket > 0 {
				bracket--
			}
		}
		if bracket == 0 && strings.HasPrefix(s[i:], sep) {
			parts = append(parts, s[start:i])
			i += len(sep) - 1
			start = i + 1
		}
	}
	parts = append(parts, s[start:])
	return parts
}
