package analyzer

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// JSONPathQuery evaluates the Legado JSONPath subset (RFC 9535 core plus
// Jayway filter syntax). Returns all matched values in document order.
func JSONPathQuery(content any, path string) []any {
	root := normalizeJSON(content)
	if root == nil || strings.TrimSpace(path) == "" {
		return nil
	}
	path = NormalizeJayway(strings.TrimSpace(path))
	if !strings.HasPrefix(path, "$") {
		path = "$" + path
	}
	steps, err := parseJSONPath(path)
	if err != nil {
		return nil
	}
	current := []any{root}
	for _, step := range steps {
		var next []any
		for _, node := range current {
			next = append(next, step.apply(node)...)
		}
		current = next
		if len(current) == 0 {
			break
		}
	}
	return current
}

func normalizeJSON(v any) any {
	if s, ok := v.(string); ok {
		var parsed any
		if err := json.Unmarshal([]byte(s), &parsed); err == nil {
			return parsed
		}
		return s
	}
	switch x := v.(type) {
	case nil, float64, bool, int, int64:
		return x
	case []any:
		return x
	case map[string]any:
		return x
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return v
		}
		var out any
		if err := json.Unmarshal(b, &out); err != nil {
			return v
		}
		return out
	}
}

// NormalizeJayway converts `[?(@.x == 'y')]` into `[?@.x == 'y']`.
func NormalizeJayway(rule string) string {
	if !strings.Contains(rule, "?(") {
		return rule
	}
	var b strings.Builder
	for i := 0; i < len(rule); {
		start := strings.Index(rule[i:], "?(")
		if start < 0 {
			b.WriteString(rule[i:])
			break
		}
		start += i
		b.WriteString(rule[i:start])
		depth := 0
		end := -1
		for j := start + 1; j < len(rule); j++ {
			if rule[j] == '(' {
				depth++
			}
			if rule[j] == ')' {
				depth--
				if depth == 0 {
					end = j
					break
				}
			}
		}
		if end < 0 {
			b.WriteString(rule[start:])
			break
		}
		b.WriteByte('?')
		b.WriteString(rule[start+2 : end])
		i = end + 1
	}
	return b.String()
}

type jpStep struct {
	recursive bool
	kind      string // "key", "wildcard", "index", "slice", "filter"
	key       string
	index     int
	start     int
	end       int
	filter    string
	hasEnd    bool
}

func parseJSONPath(path string) ([]jpStep, error) {
	var steps []jpStep
	i := 1 // skip '$'
	for i < len(path) {
		c := path[i]
		switch c {
		case '.':
			if i+1 < len(path) && path[i+1] == '.' {
				i += 2
				key, next := readJPKey(path, i)
				if key == "" {
					return nil, fmt.Errorf("empty recursive key")
				}
				steps = append(steps, jpStep{recursive: true, kind: "key", key: key})
				i = next
			} else if i+1 < len(path) && path[i+1] == '*' {
				steps = append(steps, jpStep{kind: "wildcard"})
				i += 2
			} else {
				key, next := readJPKey(path, i+1)
				if key == "" {
					return nil, fmt.Errorf("empty key")
				}
				steps = append(steps, jpStep{kind: "key", key: key})
				i = next
			}
		case '[':
			end := matchingBracket(path, i)
			if end < 0 {
				return nil, fmt.Errorf("unbalanced bracket")
			}
			inner := strings.TrimSpace(path[i+1 : end])
			step, err := parseJPBracket(inner)
			if err != nil {
				return nil, err
			}
			steps = append(steps, step)
			i = end + 1
		default:
			return nil, fmt.Errorf("unexpected char %q", c)
		}
	}
	return steps, nil
}

func readJPKey(s string, i int) (string, int) {
	start := i
	for i < len(s) && !strings.ContainsRune(".[", rune(s[i])) {
		i++
	}
	return s[start:i], i
}

func parseJPBracket(inner string) (jpStep, error) {
	if strings.HasPrefix(inner, "?") {
		return jpStep{kind: "filter", filter: strings.TrimSpace(inner[1:])}, nil
	}
	if inner == "*" {
		return jpStep{kind: "wildcard"}, nil
	}
	if (strings.HasPrefix(inner, "'") && strings.HasSuffix(inner, "'")) ||
		(strings.HasPrefix(inner, `"`) && strings.HasSuffix(inner, `"`)) {
		return jpStep{kind: "key", key: inner[1 : len(inner)-1]}, nil
	}
	if idx, err := strconv.Atoi(inner); err == nil {
		return jpStep{kind: "index", index: idx}, nil
	}
	if strings.Contains(inner, ":") {
		parts := strings.Split(inner, ":")
		step := jpStep{kind: "slice", start: 0, end: -1}
		if parts[0] != "" {
			step.start, _ = strconv.Atoi(parts[0])
		}
		if len(parts) > 1 && parts[1] != "" {
			step.end, _ = strconv.Atoi(parts[1])
			step.hasEnd = true
		}
		return step, nil
	}
	return jpStep{}, fmt.Errorf("unsupported bracket %q", inner)
}

func (s jpStep) apply(node any) []any {
	switch s.kind {
	case "key":
		if s.recursive {
			return recursiveKey(node, s.key)
		}
		if m, ok := node.(map[string]any); ok {
			if v, exists := m[s.key]; exists {
				return []any{v}
			}
		}
		return nil
	case "wildcard":
		switch x := node.(type) {
		case map[string]any:
			out := make([]any, 0, len(x))
			for _, v := range x {
				out = append(out, v)
			}
			return out
		case []any:
			return x
		}
		return nil
	case "index":
		if list, ok := node.([]any); ok {
			idx := s.index
			if idx < 0 {
				idx += len(list)
			}
			if idx >= 0 && idx < len(list) {
				return []any{list[idx]}
			}
		}
		return nil
	case "slice":
		if list, ok := node.([]any); ok {
			start, end := s.start, s.end
			if start < 0 {
				start += len(list)
			}
			if !s.hasEnd {
				end = len(list)
			} else if end < 0 {
				end += len(list)
			}
			if start < 0 {
				start = 0
			}
			if end > len(list) {
				end = len(list)
			}
			if end < start {
				return nil
			}
			return list[start:end]
		}
		return nil
	case "filter":
		if list, ok := node.([]any); ok {
			var out []any
			for _, item := range list {
				if jpFilterMatch(item, s.filter) {
					out = append(out, item)
				}
			}
			return out
		}
		return nil
	}
	return nil
}

func recursiveKey(node any, key string) []any {
	var out []any
	var walk func(any)
	walk = func(cur any) {
		switch x := cur.(type) {
		case map[string]any:
			for k, v := range x {
				if k == key {
					out = append(out, v)
				}
				walk(v)
			}
		case []any:
			for _, v := range x {
				walk(v)
			}
		}
	}
	walk(node)
	return out
}

var jpFilterExpr = regexp.MustCompile(`(?s)^@(.+?)\s*(==|!=|>=|<=|>|<)\s*(.+)$`)

func jpFilterMatch(item any, expr string) bool {
	m := jpFilterExpr.FindStringSubmatch(strings.TrimSpace(expr))
	if m == nil {
		return false
	}
	vals := JSONPathQuery(item, "$"+strings.TrimSpace(m[1]))
	if len(vals) == 0 {
		return false
	}
	lhs := strings.TrimSpace(ValueToString(vals[0]))
	rhs := strings.Trim(strings.TrimSpace(m[3]), `"'`)
	op := m[2]
	switch op {
	case "==":
		return lhs == rhs
	case "!=":
		return lhs != rhs
	case ">", ">=", "<", "<=":
		lf, err1 := strconv.ParseFloat(lhs, 64)
		rf, err2 := strconv.ParseFloat(rhs, 64)
		if err1 != nil || err2 != nil {
			return false
		}
		return compareInt(int(lf*1000), op, int(rf*1000))
	}
	return false
}

// JSONPathString extracts joined text values for a rule.
func JSONPathString(content any, rule string) string {
	vals := JSONPathQuery(content, rule)
	parts := make([]string, 0, len(vals))
	for _, v := range vals {
		if s := JSONStringify(v); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n")
}

// JSONPathStringList extracts a list of text values for a rule.
func JSONPathStringList(content any, rule string) []string {
	vals := JSONPathQuery(content, rule)
	parts := make([]string, 0, len(vals))
	for _, v := range vals {
		if list, ok := v.([]any); ok {
			for _, item := range list {
				parts = append(parts, JSONStringify(item))
			}
		} else {
			parts = append(parts, JSONStringify(v))
		}
	}
	return parts
}

// JSONPathList expands matched arrays into an element list.
func JSONPathList(content any, rule string) []any {
	var out []any
	for _, v := range JSONPathQuery(content, rule) {
		if list, ok := v.([]any); ok {
			out = append(out, list...)
		} else {
			out = append(out, v)
		}
	}
	return out
}

func JSONStringify(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64, int, int64:
		return ValueToString(x)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(b)
	}
}
