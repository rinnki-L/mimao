package analyzer

import (
	"strings"

	"golang.org/x/net/html"
)

// CSSSelect implements the Legado CSS selector subset on an html.Node tree.
// Supported: tag, *, #id, .class, [attr], [attr=val], [attr^=val],
// [attr$=val], [attr*=val], [attr~=val], descendant and '>' child combinators,
// and comma-separated groups.
func CSSSelect(root *html.Node, selector string) []*html.Node {
	if root == nil || strings.TrimSpace(selector) == "" {
		return nil
	}
	var out []*html.Node
	seen := make(map[*html.Node]bool)
	for _, group := range splitTopLevel(selector, ',') {
		group = strings.TrimSpace(group)
		if group == "" {
			continue
		}
		for _, node := range evalCSSGroup(root, group) {
			if !seen[node] {
				seen[node] = true
				out = append(out, node)
			}
		}
	}
	return out
}

type cssStep struct {
	descendant bool // true = descendant, false = direct child
	tag        string
	id         string
	classes    []string
	attrs      []cssAttr
}

type cssAttr struct {
	key   string
	op    string // "", "=", "^=", "$=", "*=", "~="
	value string
}

func splitTopLevel(s string, sep byte) []string {
	var parts []string
	start := 0
	var quote byte
	bracket := 0
	for i := 0; i < len(s); i++ {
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
		switch c {
		case '\'', '"':
			quote = c
		case '[', '(':
			bracket++
		case ']', ')':
			if bracket > 0 {
				bracket--
			}
		default:
			if c == sep && bracket == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func parseCSSGroup(group string) []cssStep {
	tokens := strings.Fields(group)
	var steps []cssStep
	childNext := false
	for _, tok := range tokens {
		if tok == ">" {
			childNext = true
			continue
		}
		if strings.HasPrefix(tok, ">") {
			childNext = true
			tok = strings.TrimPrefix(tok, ">")
			if tok == "" {
				continue
			}
		}
		step := cssStep{descendant: !childNext}
		childNext = false
		// Split leading tag name from compound selectors.
		i := 0
		for i < len(tok) && !strings.ContainsRune("#.[:", rune(tok[i])) {
			i++
		}
		step.tag = strings.ToLower(tok[:i])
		rest := tok[i:]
		for rest != "" {
			switch rest[0] {
			case '#':
				j := 1
				for j < len(rest) && !strings.ContainsRune("#.[:", rune(rest[j])) {
					j++
				}
				step.id = rest[1:j]
				rest = rest[j:]
			case '.':
				j := 1
				for j < len(rest) && !strings.ContainsRune("#.[:", rune(rest[j])) {
					j++
				}
				if j > 1 {
					step.classes = append(step.classes, rest[1:j])
				}
				rest = rest[j:]
			case '[':
				end := findClosingBracket(rest)
				if end < 0 {
					rest = ""
					break
				}
				step.attrs = append(step.attrs, parseCSSAttr(rest[1:end]))
				rest = rest[end+1:]
			default:
				rest = rest[1:]
			}
		}
		steps = append(steps, step)
	}
	return steps
}

func findClosingBracket(s string) int {
	var quote byte
	for i := 1; i < len(s); i++ {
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
		if c == ']' {
			return i
		}
	}
	return -1
}

func parseCSSAttr(s string) cssAttr {
	s = strings.TrimSpace(s)
	for _, op := range []string{"^=", "$=", "*=", "~=", "!=", "="} {
		if idx := strings.Index(s, op); idx >= 0 {
			val := strings.TrimSpace(s[idx+len(op):])
			val = strings.Trim(val, `"'`)
			return cssAttr{key: strings.ToLower(strings.TrimSpace(s[:idx])), op: op, value: val}
		}
	}
	return cssAttr{key: strings.ToLower(s)}
}

func evalCSSGroup(root *html.Node, group string) []*html.Node {
	steps := parseCSSGroup(group)
	if len(steps) == 0 {
		return nil
	}
	current := []*html.Node{root}
	for _, step := range steps {
		var pool []*html.Node
		for _, node := range current {
			if step.descendant {
				pool = append(pool, descendants(node)...)
			} else {
				for c := node.FirstChild; c != nil; c = c.NextSibling {
					if c.Type == html.ElementNode {
						pool = append(pool, c)
					}
				}
			}
		}
		var next []*html.Node
		for _, node := range pool {
			if matchesCSSStep(node, step) {
				next = append(next, node)
			}
		}
		current = next
		if len(current) == 0 {
			break
		}
	}
	return current
}

func descendants(root *html.Node) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode {
				out = append(out, c)
			}
			walk(c)
		}
	}
	walk(root)
	return out
}

func matchesCSSStep(n *html.Node, step cssStep) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if step.tag != "" && step.tag != "*" && strings.ToLower(n.Data) != step.tag {
		return false
	}
	attr := func(name string) (string, bool) {
		for _, a := range n.Attr {
			if strings.ToLower(a.Key) == name {
				return a.Val, true
			}
		}
		return "", false
	}
	if step.id != "" {
		v, ok := attr("id")
		if !ok || v != step.id {
			return false
		}
	}
	if len(step.classes) > 0 {
		cls, _ := attr("class")
		classes := strings.Fields(cls)
		for _, want := range step.classes {
			found := false
			for _, c := range classes {
				if c == want {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
	}
	for _, a := range step.attrs {
		v, ok := attr(a.key)
		if !ok {
			return false
		}
		switch a.op {
		case "=", "!=":
			eq := v == a.value
			if (a.op == "=") != eq {
				return false
			}
		case "^=":
			if !strings.HasPrefix(v, a.value) {
				return false
			}
		case "$=":
			if !strings.HasSuffix(v, a.value) {
				return false
			}
		case "*=":
			if !strings.Contains(v, a.value) {
				return false
			}
		case "~=":
			found := false
			for _, part := range strings.Fields(v) {
				if part == a.value {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
	}
	return true
}
