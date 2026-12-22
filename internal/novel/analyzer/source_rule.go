package analyzer

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type RuleMode int

const (
	ModeDefault RuleMode = iota
	ModeXPath
	ModeJSON
	ModeJS
	ModeRegex
	ModeWebJS
)

// SourceRuleHost supplies JS / nested-rule evaluation to a SourceRule.
type SourceRuleHost interface {
	EvalJS(snippet string, result any) (any, error)
	EvalRule(rule string, result any) (any, error)
	GetRuleVariable(key string) string
}

// SourceRule is one parsed segment of a Legado rule string.
type SourceRule struct {
	Mode         RuleMode
	Rule         string
	ReplaceRegex string
	Replacement  string
	ReplaceFirst bool
	PutMap       map[string]string

	params []string
	types  []int
	isJSON bool
}

const (
	typeGetRule     = -2
	typeJSRule      = -1
	typeDefaultRule = 0
)

var (
	putPattern  = regexp.MustCompile(`(?i)@put:(\{[^}]+?\})`)
	evalPattern = regexp.MustCompile(`(?i)@get:\{[^}]+?\}|\{\{[\s\S]*?\}\}`)
	regexGroup  = regexp.MustCompile(`\$\d{1,2}`)
)

func NewSourceRule(ruleStr string, mode RuleMode, isJSON bool) *SourceRule {
	sr := &SourceRule{Mode: mode, PutMap: make(map[string]string), isJSON: isJSON}
	sr.parse(ruleStr)
	return sr
}

func (sr *SourceRule) parse(ruleStr string) {
	text := strings.TrimSpace(ruleStr)
	if sr.Mode == ModeJS || sr.Mode == ModeRegex {
		sr.applyReplaceParts(text)
		return
	}
	lower := strings.ToLower(text)
	switch {
	case strings.HasPrefix(lower, "@css:"):
		sr.Mode = ModeDefault
	case strings.HasPrefix(text, "@@"):
		sr.Mode = ModeDefault
		text = text[2:]
	case strings.HasPrefix(lower, "@xpath:"):
		sr.Mode = ModeXPath
		text = text[7:]
	case strings.HasPrefix(lower, "@json:"):
		sr.Mode = ModeJSON
		text = text[6:]
	case sr.isJSON || strings.HasPrefix(text, "$.") || strings.HasPrefix(text, "$["):
		sr.Mode = ModeJSON
	case strings.HasPrefix(text, "/"):
		sr.Mode = ModeXPath
	}

	text = sr.splitPutRule(text)
	if loc := evalPattern.FindStringIndex(text); loc != nil {
		if sr.Mode != ModeJS && sr.Mode != ModeRegex &&
			(loc[0] == 0 || !strings.Contains(text[:loc[0]], "##")) {
			sr.Mode = ModeRegex
		}
	}
	index := 0
	for _, loc := range evalPattern.FindAllStringIndex(text, -1) {
		if loc[0] > index {
			sr.splitRegex(text[index:loc[0]])
		}
		token := text[loc[0]:loc[1]]
		if strings.HasPrefix(strings.ToLower(token), "@get:") {
			sr.types = append(sr.types, typeGetRule)
			sr.params = append(sr.params, token[6:len(token)-1])
		} else {
			sr.types = append(sr.types, typeJSRule)
			sr.params = append(sr.params, token[2:len(token)-2])
		}
		index = loc[1]
	}
	if index < len(text) {
		sr.splitRegex(text[index:])
	}
	if len(sr.params) == 0 && text != "" {
		sr.types = append(sr.types, typeDefaultRule)
		sr.params = append(sr.params, text)
	}
}

func (sr *SourceRule) splitPutRule(text string) string {
	for _, loc := range putPattern.FindAllStringIndex(text, -1) {
		token := text[loc[0]:loc[1]]
		if m := putPattern.FindStringSubmatch(token); len(m) > 1 {
			for k, v := range lenientStringMap(m[1]) {
				sr.PutMap[k] = v
			}
		}
		text = strings.Replace(text, token, "", 1)
	}
	return text
}

func lenientStringMap(s string) map[string]string {
	m := LenientJSONMap(s)
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = ValueToString(v)
	}
	return out
}

func (sr *SourceRule) splitRegex(segment string) {
	if regexGroup.MatchString(strings.Split(segment, "##")[0]) &&
		sr.Mode != ModeJS && sr.Mode != ModeRegex {
		sr.Mode = ModeRegex
	}
	start := 0
	for _, loc := range regexGroup.FindAllStringIndex(segment, -1) {
		if loc[0] > start {
			sr.types = append(sr.types, typeDefaultRule)
			sr.params = append(sr.params, segment[start:loc[0]])
		}
		token := segment[loc[0]:loc[1]]
		n, _ := strconv.Atoi(token[1:])
		sr.types = append(sr.types, n)
		sr.params = append(sr.params, token)
		start = loc[1]
	}
	if start < len(segment) {
		sr.types = append(sr.types, typeDefaultRule)
		sr.params = append(sr.params, segment[start:])
	}
}

// MakeUpRuleSync substitutes $n / @get / literals without executing JS.
func (sr *SourceRule) MakeUpRuleSync(host SourceRuleHost, result any) {
	if len(sr.params) == 0 || sr.Mode == ModeJS {
		return
	}
	var b strings.Builder
	for i, typ := range sr.types {
		param := sr.params[i]
		switch {
		case typ > typeDefaultRule:
			if list, ok := result.([]any); ok && typ < len(list) {
				b.WriteString(ValueToString(list[typ]))
			} else {
				b.WriteString(param)
			}
		case typ == typeGetRule:
			b.WriteString(host.GetRuleVariable(strings.TrimSpace(param)))
		case typ == typeJSRule:
			// Synchronous JS callbacks must not recurse into JS.
		default:
			b.WriteString(param)
		}
	}
	sr.applyReplaceParts(b.String())
}

// MakeUpRule substitutes $n / @get / {{js}} and splits the ## replace suffix.
func (sr *SourceRule) MakeUpRule(host SourceRuleHost, result any) error {
	if len(sr.params) > 0 {
		var b strings.Builder
		for i, typ := range sr.types {
			param := sr.params[i]
			switch {
			case typ > typeDefaultRule:
				if list, ok := result.([]any); ok && typ < len(list) {
					b.WriteString(ValueToString(list[typ]))
				} else {
					b.WriteString(param)
				}
			case typ == typeJSRule:
				if looksLikeRule(param) {
					val, err := host.EvalRule(NewSourceRule(param, ModeDefault, false).Rule, result)
					if err != nil {
						return err
					}
					b.WriteString(ValueToString(val))
				} else {
					val, err := host.EvalJS(param, result)
					if err != nil {
						return err
					}
					b.WriteString(jsValueToString(val))
				}
			case typ == typeGetRule:
				b.WriteString(host.GetRuleVariable(strings.TrimSpace(param)))
			default:
				b.WriteString(param)
			}
		}
		sr.applyReplaceParts(b.String())
		return nil
	}
	sr.applyReplaceParts(sr.Rule)
	return nil
}

func (sr *SourceRule) applyReplaceParts(assembled string) {
	parts := strings.Split(assembled, "##")
	sr.Rule = strings.TrimSpace(parts[0])
	if len(parts) > 1 {
		sr.ReplaceRegex = parts[1]
	}
	if len(parts) > 2 {
		sr.Replacement = parts[2]
	}
	if len(parts) > 3 {
		sr.ReplaceFirst = true
	}
}

func looksLikeRule(s string) bool {
	return strings.HasPrefix(s, "@") || strings.HasPrefix(s, "$.") ||
		strings.HasPrefix(s, "$[") || strings.HasPrefix(s, "//")
}

// ApplyRegex applies a legado ##match##replace suffix.
func (sr *SourceRule) ApplyRegex(input string) string {
	if sr.ReplaceRegex == "" {
		return input
	}
	re, err := regexp.Compile("(?m)" + sr.ReplaceRegex)
	if err != nil {
		return strings.ReplaceAll(input, sr.ReplaceRegex, sr.Replacement)
	}
	if sr.ReplaceFirst {
		loc := re.FindStringSubmatchIndex(input)
		if loc == nil {
			return ""
		}
		matched := input[loc[0]:loc[1]]
		return strings.Replace(matched, sr.ReplaceRegex, expandReplacement(sr.Replacement, re, loc, input), 1)
	}
	return string(re.ReplaceAllFunc([]byte(input), func(match []byte) []byte {
		loc := re.FindSubmatchIndex(match)
		return []byte(expandReplacement(sr.Replacement, re, loc, string(match)))
	}))
}

func expandReplacement(tmpl string, re *regexp.Regexp, loc []int, input string) string {
	var b strings.Builder
	for i := 0; i < len(tmpl); i++ {
		c := tmpl[i]
		if c == '\\' && i+1 < len(tmpl) {
			i++
			b.WriteByte(tmpl[i])
			continue
		}
		if c != '$' {
			b.WriteByte(c)
			continue
		}
		if i+1 < len(tmpl) && tmpl[i+1] == '{' {
			if end := strings.IndexByte(tmpl[i+2:], '}'); end >= 0 {
				name := tmpl[i+2 : i+2+end]
				if idx, err := strconv.Atoi(name); err == nil {
					writeGroup(&b, input, loc, idx)
				}
				i = i + 2 + end
				continue
			}
		}
		j := i + 1
		for j < len(tmpl) && j < i+3 && tmpl[j] >= '0' && tmpl[j] <= '9' {
			j++
		}
		if j > i+1 {
			idx, _ := strconv.Atoi(tmpl[i+1 : j])
			writeGroup(&b, input, loc, idx)
			i = j - 1
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func writeGroup(b *strings.Builder, input string, loc []int, idx int) {
	if 2*idx+1 >= len(loc) || loc[2*idx] < 0 {
		return
	}
	b.WriteString(input[loc[2*idx]:loc[2*idx+1]])
}

func jsValueToString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(b)
	}
}

// ValueToString converts any rule result to displayable text.
func ValueToString(v any) string { return jsValueToString(v) }
