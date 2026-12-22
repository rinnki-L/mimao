package engine

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/net/html"
)

// DOM is a handle-based HTML DOM bridge. Venera source scripts receive integer
// keys instead of Go pointers, matching the Flutter HtmlDomBridge semantics.
// CSS selectors support a practical subset (tag/#id/.class/[attr]/combinators/
// :first-child/:last-child/:nth-child); unsupported syntax returns a readable
// error rather than panicking.
type DOM struct {
	mu     sync.Mutex
	nodes  map[int]*html.Node
	docs   map[int]bool
	nextID int
}

func NewDOM() *DOM {
	return &DOM{
		nodes:  make(map[int]*html.Node),
		docs:   make(map[int]bool),
		nextID: 1,
	}
}

func (d *DOM) dispatch(msg map[string]any) (any, error) {
	fn := asString(msg["function"])
	key := asInt(msg["key"])
	switch fn {
	case "parse":
		doc, err := html.Parse(strings.NewReader(asString(msg["data"])))
		if err != nil {
			return nil, fmt.Errorf("HtmlDocument: %w", err)
		}
		return d.register(doc, true), nil
	case "dispose":
		d.mu.Lock()
		delete(d.docs, key)
		delete(d.nodes, key)
		d.mu.Unlock()
		return nil, nil
	case "querySelector", "dom_querySelector":
		root := d.node(key)
		if root == nil {
			return nil, nil
		}
		found, err := queryOne(root, asString(msg["query"]))
		if err != nil || found == nil {
			return nil, err
		}
		docKey := asInt(msg["doc"])
		if docKey == 0 {
			docKey = key
		}
		return d.register(found, false), nil
	case "querySelectorAll", "dom_querySelectorAll":
		root := d.node(key)
		if root == nil {
			return []int{}, nil
		}
		found, err := queryAll(root, asString(msg["query"]))
		if err != nil {
			return []int{}, err
		}
		docKey := asInt(msg["doc"])
		if docKey == 0 {
			docKey = key
		}
		keys := make([]int, 0, len(found))
		for _, n := range found {
			keys = append(keys, d.register(n, false))
		}
		return keys, nil
	case "getElementById":
		root := d.node(key)
		if root == nil {
			return nil, nil
		}
		id := asString(msg["id"])
		found, err := queryOne(root, "#"+cssEscape(id))
		if err != nil || found == nil {
			return nil, err
		}
		return d.register(found, false), nil
	case "getText", "node_text":
		return nodeText(d.node(key)), nil
	case "getAttributes":
		n := d.node(key)
		if n == nil || n.Type != html.ElementNode {
			return map[string]string{}, nil
		}
		attrs := make(map[string]string, len(n.Attr))
		for _, a := range n.Attr {
			attrs[a.Key] = a.Val
		}
		return attrs, nil
	case "getChildren":
		n := d.node(key)
		keys := []int{}
		if n == nil {
			return keys, nil
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode {
				keys = append(keys, d.register(c, false))
			}
		}
		return keys, nil
	case "getNodes":
		n := d.node(key)
		keys := []int{}
		if n == nil {
			return keys, nil
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			keys = append(keys, d.register(c, false))
		}
		return keys, nil
	case "getInnerHTML":
		n := d.node(key)
		if n == nil {
			return "", nil
		}
		var buf bytes.Buffer
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			_ = html.Render(&buf, c)
		}
		return buf.String(), nil
	case "getParent":
		n := d.node(key)
		if n == nil || n.Parent == nil {
			return nil, nil
		}
		return d.register(n.Parent, false), nil
	case "getClassNames":
		n := d.node(key)
		if n == nil || n.Type != html.ElementNode {
			return []string{}, nil
		}
		return strings.Fields(nodeAttr(n, "class")), nil
	case "getId":
		n := d.node(key)
		if n == nil || n.Type != html.ElementNode {
			return nil, nil
		}
		return nodeAttr(n, "id"), nil
	case "getLocalName":
		n := d.node(key)
		if n == nil || n.Type != html.ElementNode {
			return nil, nil
		}
		return n.Data, nil
	case "getPreviousSibling":
		n := d.node(key)
		if n == nil || n.Type != html.ElementNode {
			return nil, nil
		}
		for p := n.PrevSibling; p != nil; p = p.PrevSibling {
			if p.Type == html.ElementNode {
				return d.register(p, false), nil
			}
		}
		return nil, nil
	case "getNextSibling":
		n := d.node(key)
		if n == nil || n.Type != html.ElementNode {
			return nil, nil
		}
		for s := n.NextSibling; s != nil; s = s.NextSibling {
			if s.Type == html.ElementNode {
				return d.register(s, false), nil
			}
		}
		return nil, nil
	case "node_type":
		n := d.node(key)
		if n == nil {
			return "unknown", nil
		}
		switch n.Type {
		case html.TextNode:
			return "text", nil
		case html.ElementNode:
			return "element", nil
		case html.CommentNode:
			return "comment", nil
		case html.DocumentNode:
			return "document", nil
		default:
			return "unknown", nil
		}
	case "node_toElement":
		n := d.node(key)
		if n == nil || n.Type != html.ElementNode {
			return nil, nil
		}
		return d.register(n, false), nil
	default:
		return nil, fmt.Errorf("HtmlDocument: 不支持的 DOM 操作 %q", fn)
	}
}

func (d *DOM) register(n *html.Node, document bool) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	k := d.nextID
	d.nextID++
	d.nodes[k] = n
	if document {
		d.docs[k] = true
	}
	return k
}

func (d *DOM) node(key int) *html.Node {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.nodes[key]
}

func nodeAttr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) {
			return a.Val
		}
	}
	return ""
}

func nodeText(n *html.Node) string {
	if n == nil {
		return ""
	}
	if n.Type == html.TextNode {
		return n.Data
	}
	var buf strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		buf.WriteString(nodeText(c))
	}
	return buf.String()
}

func queryOne(root *html.Node, selector string) (*html.Node, error) {
	found, err := queryAll(root, selector)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return found[0], nil
}

// queryAll evaluates a comma-separated CSS selector subset in document order.
func queryAll(root *html.Node, selector string) ([]*html.Node, error) {
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return nil, nil
	}
	groups := splitSelectorGroups(selector)
	seen := make(map[*html.Node]bool)
	var out []*html.Node
	for _, group := range groups {
		nodes, err := matchChain(root, strings.TrimSpace(group))
		if err != nil {
			return nil, err
		}
		for _, n := range nodes {
			if !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	return out, nil
}

func splitSelectorGroups(s string) []string {
	var groups []string
	depth, quote := 0, byte(0)
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case ',':
			if depth == 0 {
				groups = append(groups, s[start:i])
				start = i + 1
			}
		}
	}
	return append(groups, s[start:])
}

type selectorStep struct {
	combinator byte // 0 = descendant, '>' child, '+' adjacent, '~' general sibling
	simple     string
}

func matchChain(root *html.Node, chain string) ([]*html.Node, error) {
	var steps []selectorStep
	cur := selectorStep{}
	depth, quote := 0, byte(0)
	flush := func() {
		if s := strings.TrimSpace(cur.simple); s != "" {
			cur.simple = s
			steps = append(steps, cur)
		}
		cur = selectorStep{}
	}
	for i := 0; i < len(chain); i++ {
		c := chain[i]
		if quote != 0 {
			cur.simple += string(c)
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
			cur.simple += string(c)
		case '[', '(':
			depth++
			cur.simple += string(c)
		case ']', ')':
			depth--
			cur.simple += string(c)
		case ' ', '\t', '\n', '\r', '>', '+', '~':
			if depth == 0 {
				flush()
				if c == '>' || c == '+' || c == '~' {
					cur.combinator = c
				}
			} else {
				cur.simple += string(c)
			}
		default:
			cur.simple += string(c)
		}
	}
	flush()
	if len(steps) == 0 {
		return nil, nil
	}
	// Start from all descendant elements of root (or root itself if it is an element).
	candidates := descendants(root)
	for _, step := range steps {
		var next []*html.Node
		for _, n := range candidates {
			switch step.combinator {
			case 0: // descendant
				for _, d := range descendants(n) {
					ok, err := matchesSimple(d, step.simple)
					if err != nil {
						return nil, err
					}
					if ok {
						next = append(next, d)
					}
				}
			case '>':
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.Type != html.ElementNode {
						continue
					}
					ok, err := matchesSimple(c, step.simple)
					if err != nil {
						return nil, err
					}
					if ok {
						next = append(next, c)
					}
				}
			case '+', '~':
				for s := n.NextSibling; s != nil; s = s.NextSibling {
					if s.Type != html.ElementNode {
						continue
					}
					ok, err := matchesSimple(s, step.simple)
					if err != nil {
						return nil, err
					}
					if ok {
						next = append(next, s)
					}
					if step.combinator == '+' {
						break
					}
				}
			}
		}
		candidates = next
	}
	return candidates, nil
}

func descendants(root *html.Node) []*html.Node {
	if root == nil {
		return nil
	}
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
	if root.Type == html.ElementNode {
		out = append(out, root)
	}
	walk(root)
	return out
}

func matchesSimple(n *html.Node, simple string) (bool, error) {
	if n.Type != html.ElementNode {
		return false, nil
	}
	// Parse tag, #id, .class, [attr...], :pseudo segments in any order.
	for len(simple) > 0 {
		switch simple[0] {
		case '#':
			end := identEnd(simple[1:])
			if end == 0 {
				return false, fmt.Errorf("CSS 选择器语法错误: %q", simple)
			}
			id := simple[1 : 1+end]
			if nodeAttr(n, "id") != id {
				return false, nil
			}
			simple = simple[1+end:]
		case '.':
			end := identEnd(simple[1:])
			if end == 0 {
				return false, fmt.Errorf("CSS 选择器语法错误: %q", simple)
			}
			class := simple[1 : 1+end]
			if !strings.Contains(" "+nodeAttr(n, "class")+" ", " "+class+" ") {
				return false, nil
			}
			simple = simple[1+end:]
		case '[':
			end := strings.IndexByte(simple, ']')
			if end < 0 {
				return false, fmt.Errorf("CSS 选择器属性未闭合: %q", simple)
			}
			ok, err := matchAttr(n, simple[1:end])
			if err != nil || !ok {
				return false, err
			}
			simple = simple[end+1:]
		case ':':
			name, rest, err := parsePseudo(simple)
			if err != nil {
				return false, err
			}
			ok, err := matchPseudo(n, name)
			if err != nil || !ok {
				return false, err
			}
			simple = rest
		default:
			end := identEnd(simple)
			if end == 0 {
				return false, fmt.Errorf("CSS 选择器不支持的语法: %q", simple)
			}
			tag := strings.ToLower(simple[:end])
			if !strings.EqualFold(n.Data, tag) && tag != "*" {
				return false, nil
			}
			simple = simple[end:]
		}
	}
	return true, nil
}

func identEnd(s string) int {
	i := 0
	for i < len(s) {
		c := s[i]
		if c == '-' || c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c >= 0x80 {
			i++
			continue
		}
		break
	}
	return i
}

func cssEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, `#`, `\#`, `.`, `\.`).Replace(s)
}

func matchAttr(n *html.Node, expr string) (bool, error) {
	expr = strings.TrimSpace(expr)
	for _, op := range []string{"~=", "|=", "^=", "$=", "*=", "=", ""} {
		if op == "" {
			if nodeAttr(n, expr) != "" {
				return true, nil
			}
			continue
		}
		idx := strings.Index(expr, op)
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(expr[:idx])
		want := strings.Trim(strings.TrimSpace(expr[idx+len(op):]), `"'`)
		got := nodeAttr(n, key)
		switch op {
		case "=":
			return got == want, nil
		case "~=":
			return strings.Contains(" "+got+" ", " "+want+" "), nil
		case "|=":
			return got == want || strings.HasPrefix(got, want+"-"), nil
		case "^=":
			return want != "" && strings.HasPrefix(got, want), nil
		case "$=":
			return want != "" && strings.HasSuffix(got, want), nil
		case "*=":
			return want != "" && strings.Contains(got, want), nil
		}
	}
	return false, fmt.Errorf("CSS 选择器属性表达式不支持: %q", expr)
}

func parsePseudo(s string) (name, rest string, err error) {
	if len(s) < 2 || s[0] != ':' {
		return "", "", fmt.Errorf("CSS 选择器伪类语法错误: %q", s)
	}
	if len(s) > 1 && s[1] == ':' {
		return "", "", fmt.Errorf("CSS 选择器不支持伪元素: %q", s)
	}
	i := 2
	for i < len(s) && (identEnd(s[i:]) > 0 || s[i] == '-') {
		i++
	}
	name = strings.ToLower(s[1:i])
	if i < len(s) && s[i] == '(' {
		end := strings.IndexByte(s[i:], ')')
		if end < 0 {
			return "", "", fmt.Errorf("CSS 选择器伪类未闭合: %q", s)
		}
		arg := s[i+1 : i+end]
		name += "(" + arg + ")"
		i += end + 1
	}
	return name, s[i:], nil
}

func matchPseudo(n *html.Node, pseudo string) (bool, error) {
	switch pseudo {
	case "first-child":
		for s := n.PrevSibling; s != nil; s = s.PrevSibling {
			if s.Type == html.ElementNode {
				return false, nil
			}
		}
		return true, nil
	case "last-child":
		for s := n.NextSibling; s != nil; s = s.NextSibling {
			if s.Type == html.ElementNode {
				return false, nil
			}
		}
		return true, nil
	default:
		if strings.HasPrefix(pseudo, "nth-child(") && strings.HasSuffix(pseudo, ")") {
			arg := strings.TrimSpace(pseudo[len("nth-child(") : len(pseudo)-1])
			idx := 1
			for s := n.PrevSibling; s != nil; s = s.PrevSibling {
				if s.Type == html.ElementNode {
					idx++
				}
			}
			nth, err := strconv.Atoi(arg)
			if err != nil {
				return false, fmt.Errorf("CSS 选择器不支持 :nth-child(%s)", arg)
			}
			return idx == nth, nil
		}
		return false, fmt.Errorf("CSS 选择器不支持伪类 %q", pseudo)
	}
}
