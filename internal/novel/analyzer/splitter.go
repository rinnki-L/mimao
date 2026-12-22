package analyzer

import "strings"

// RuleSplitter splits Legado rules only at top-level separators, skipping
// quoted strings and balanced bracket groups so `a[title="A&&B"]` stays intact.
type RuleSplitter struct {
	Source       string
	Code         bool // JSON / JS segments also balance '{}'
	ElementsType string
}

func NewRuleSplitter(source string, code bool) *RuleSplitter {
	return &RuleSplitter{Source: source, Code: code}
}

func (s *RuleSplitter) SplitRule(separators []string) []string {
	s.ElementsType = ""
	if len(separators) == 0 || s.Source == "" {
		return []string{s.Source}
	}
	idx := 0
	found := -1
	for idx < len(s.Source) {
		for i, sep := range separators {
			if sep != "" && stringsHasPrefixAt(s.Source, idx, sep) {
				found = i
				break
			}
		}
		if found >= 0 {
			break
		}
		idx = s.skipUnit(idx)
	}
	if found < 0 {
		return []string{s.Source}
	}
	sep := separators[found]
	s.ElementsType = sep
	var parts []string
	start := 0
	for i := 0; i < len(s.Source); {
		if stringsHasPrefixAt(s.Source, i, sep) {
			parts = append(parts, s.Source[start:i])
			i += len(sep)
			start = i
			continue
		}
		i = s.skipUnit(i)
	}
	parts = append(parts, s.Source[start:])
	return parts
}

// InnerRule replaces each balanced open/close pair with onInner's result.
// A nil result leaves the original text untouched.
func (s *RuleSplitter) InnerRule(open, close string, onInner func(string) *string) string {
	if s.Source == "" {
		return s.Source
	}
	var out strings.Builder
	copied := 0
	replaced := false
	for i := 0; i < len(s.Source); {
		if stringsHasPrefixAt(s.Source, i, open) {
			if end := s.balancedEnd(i+len(open), open, close); end >= 0 {
				inner := s.Source[i+len(open) : end]
				if value := onInner(inner); value != nil {
					out.WriteString(s.Source[copied:i])
					out.WriteString(*value)
					copied = end + len(close)
					replaced = true
				}
				i = end + len(close)
				continue
			}
		}
		i = s.skipUnit(i)
	}
	if !replaced {
		return s.Source
	}
	out.WriteString(s.Source[copied:])
	return out.String()
}

func (s *RuleSplitter) balancedEnd(from int, open, close string) int {
	depth := 1
	for i := from; i < len(s.Source); {
		if stringsHasPrefixAt(s.Source, i, close) {
			depth--
			if depth == 0 {
				return i
			}
			i += len(close)
			continue
		}
		if stringsHasPrefixAt(s.Source, i, open) {
			depth++
			i += len(open)
			continue
		}
		i = s.skipUnit(i)
	}
	return -1
}

func (s *RuleSplitter) skipUnit(i int) int {
	if i >= len(s.Source) {
		return len(s.Source)
	}
	c := s.Source[i]
	switch c {
	case '\'', '"':
		return s.skipQuoted(i, c)
	case '\\':
		if i+2 <= len(s.Source) {
			return i + 2
		}
		return len(s.Source)
	case '[':
		return s.skipBalanced(i, ']')
	case '(':
		return s.skipBalanced(i, ')')
	case '{':
		if s.Code {
			return s.skipBalanced(i, '}')
		}
	}
	return i + 1
}

func (s *RuleSplitter) skipQuoted(i int, quote byte) int {
	for j := i + 1; j < len(s.Source); j++ {
		if s.Source[j] == quote {
			return j + 1
		}
	}
	return len(s.Source)
}

func (s *RuleSplitter) skipBalanced(i int, close byte) int {
	open := s.Source[i]
	depth := 0
	for j := i; j < len(s.Source); {
		c := s.Source[j]
		if c == '\'' || c == '"' {
			j = s.skipQuoted(j, c)
			continue
		}
		if c == '\\' {
			j += 2
			continue
		}
		if c == open {
			depth++
		}
		if c == close {
			depth--
			if depth == 0 {
				return j + 1
			}
		}
		j++
	}
	return len(s.Source)
}

func stringsHasPrefixAt(s string, i int, prefix string) bool {
	return i+len(prefix) <= len(s) && s[i:i+len(prefix)] == prefix
}
