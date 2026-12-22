// Package search owns source selection, cross-source merge/sort and the
// rate-limited cancellable search session. All three are pure/IO-injected.
package search

import (
	"sort"
	"strings"

	"github.com/rinnki-L/mimao/internal/novel/source"
)

type ScopeMode int

const (
	ScopeAll ScopeMode = iota
	ScopeGroup
	ScopeManual
)

type Scope struct {
	Mode       ScopeMode
	Groups     map[string]bool
	SourceKeys map[string]bool
}

func DefaultScope() Scope {
	return Scope{Groups: map[string]bool{}, SourceKeys: map[string]bool{}}
}

func (s Scope) IsNarrowed() bool {
	switch s.Mode {
	case ScopeGroup:
		return len(s.Groups) > 0
	case ScopeManual:
		return len(s.SourceKeys) > 0
	}
	return false
}

func (s Scope) WithMode(m ScopeMode) Scope {
	s.Mode = m
	return s
}

func (s Scope) ToggleGroup(group string) Scope {
	s.Groups = cloneSet(s.Groups)
	if !s.Groups[group] {
		s.Groups[group] = true
	} else {
		delete(s.Groups, group)
	}
	s.Mode = ScopeGroup
	return s
}

func (s Scope) ToggleSource(key string) Scope {
	s.SourceKeys = cloneSet(s.SourceKeys)
	if !s.SourceKeys[key] {
		s.SourceKeys[key] = true
	} else {
		delete(s.SourceKeys, key)
	}
	s.Mode = ScopeManual
	return s
}

func cloneSet(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// Select picks searchable sources by weight desc then name asc.
func (s Scope) Select(sources []source.BookSource) []source.BookSource {
	var filtered []source.BookSource
	for _, src := range sources {
		if !source.IsSearchable(src) {
			continue
		}
		switch s.Mode {
		case ScopeGroup:
			if len(s.Groups) > 0 && !matchesAnyGroup(src, s.Groups) {
				continue
			}
		case ScopeManual:
			if len(s.SourceKeys) > 0 && !s.SourceKeys[src.Key] {
				continue
			}
		}
		filtered = append(filtered, src)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		if filtered[i].Weight() != filtered[j].Weight() {
			return filtered[i].Weight() > filtered[j].Weight()
		}
		return filtered[i].Name < filtered[j].Name
	})
	return filtered
}

func matchesAnyGroup(src source.BookSource, groups map[string]bool) bool {
	g := src.Groups()
	if len(g) == 0 {
		return groups[source.UngroupedLabel]
	}
	for _, name := range g {
		if groups[name] {
			return true
		}
	}
	return false
}

func (s Scope) Describe(total int) string {
	suffix := ""
	if total > 0 {
		suffix = "（" + itoa(total) + "）"
	}
	switch s.Mode {
	case ScopeGroup:
		if len(s.Groups) == 0 {
			return "全部分组" + suffix
		}
		var names []string
		for g := range s.Groups {
			names = append(names, g)
		}
		sort.Strings(names)
		return "分组：" + strings.Join(names, " · ") + suffix
	case ScopeManual:
		if len(s.SourceKeys) == 0 {
			return "全部源" + suffix
		}
		return "手选 " + itoa(len(s.SourceKeys)) + " 个源" + suffix
	}
	return "全部源" + suffix
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
