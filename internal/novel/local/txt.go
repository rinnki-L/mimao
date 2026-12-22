package local

import (
	"regexp"
	"strings"

	"github.com/rinnki-L/mimao/internal/novel/analyzer"
	"github.com/rinnki-L/mimao/internal/novel/data"
)

const (
	TitleMaxLength = 40
	ScanChunk      = 256 * 1024
)

type SplitResult struct {
	Chapters []Chapter
	UsedRule string
	Warning  string
}

type heading struct {
	start int64
	title string
}

type activeRule struct {
	name string
	re   *regexp.Regexp
}

func compileRules(rules []data.TxtTocRule) []activeRule {
	var out []activeRule
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		re, err := r.Compile()
		if err != nil {
			continue
		}
		out = append(out, activeRule{name: r.Name, re: re})
	}
	return out
}

// SplitTXT scans the byte stream line by line, recording chapter byte ranges.
func SplitTXT(src Bytes, enc analyzer.TextEncoding, rules []data.TxtTocRule) (SplitResult, error) {
	total, err := src.Length()
	if err != nil {
		return SplitResult{}, err
	}
	if total == 0 {
		return SplitResult{Warning: "文件是空的，没有可导入的内容。"}, nil
	}
	active := compileRules(rules)
	var headings []heading
	matched := make(map[string]bool)
	err = scanLines(src, enc, total, 0, nil, func(start int64, line string) {
		if len(active) == 0 || line == "" || len([]rune(line)) > TitleMaxLength {
			return
		}
		for _, r := range active {
			if r.re.MatchString(line) {
				headings = append(headings, heading{start: start, title: line})
				matched[r.name] = true
				return
			}
		}
	})
	if err != nil {
		return SplitResult{}, err
	}
	if len(headings) == 0 {
		warning := "没有匹配到任何章节标题，已按整本一章导入；可以在「TXT 目录规则」里调整后重新分章。"
		if len(active) == 0 {
			warning = "没有可用的目录规则（全部停用或正则写错），已按整本一章导入。"
		}
		return SplitResult{
			Chapters: []Chapter{{Title: "全文", Start: 0, End: int(total)}},
			Warning:  warning,
		}, nil
	}
	var chapters []Chapter
	if first := headings[0].start; first > 0 {
		head, err := src.Read(0, int(first))
		if err == nil && strings.TrimSpace(analyzer.DecodeText(head, enc, true)) != "" {
			chapters = append(chapters, Chapter{Title: "前言", Start: 0, End: int(first)})
		}
	}
	for i, h := range headings {
		end := total
		if i+1 < len(headings) {
			end = headings[i+1].start
		}
		if end <= h.start {
			continue
		}
		chapters = append(chapters, Chapter{Title: h.title, Start: int(h.start), End: int(end)})
	}
	var names []string
	for name := range matched {
		names = append(names, name)
	}
	return SplitResult{Chapters: chapters, UsedRule: strings.Join(names, " · ")}, nil
}

var markdownHeadingRE = regexp.MustCompile(`^\s{0,3}(#{1,6})\s+\S`)

// SplitMarkdown splits at the shallowest heading level.
func SplitMarkdown(src Bytes, enc analyzer.TextEncoding) (SplitResult, error) {
	total, err := src.Length()
	if err != nil {
		return SplitResult{}, err
	}
	if total == 0 {
		return SplitResult{Warning: "文件是空的，没有可导入的内容。"}, nil
	}
	shallowest := 0
	levelOf := func(line string) int {
		m := markdownHeadingRE.FindStringSubmatch(line)
		if m == nil {
			return 0
		}
		return len(m[1])
	}
	if err := scanLines(src, enc, total, 0, nil, func(_ int64, line string) {
		if lvl := levelOf(line); lvl > 0 && (shallowest == 0 || lvl < shallowest) {
			shallowest = lvl
		}
	}); err != nil {
		return SplitResult{}, err
	}
	if shallowest == 0 {
		return SplitResult{
			Chapters: []Chapter{{Title: "全文", Start: 0, End: int(total)}},
			Warning:  "Markdown 里没有标题（`#` 开头的行），已按整本一章导入。",
		}, nil
	}
	var headings []heading
	if err := scanLines(src, enc, total, 0, nil, func(start int64, line string) {
		if levelOf(line) != shallowest {
			return
		}
		title := strings.TrimSpace(regexp.MustCompile(`^\s*#+\s*`).ReplaceAllString(line, ""))
		if title == "" {
			title = "未命名章节"
		}
		headings = append(headings, heading{start: start, title: title})
	}); err != nil {
		return SplitResult{}, err
	}
	var chapters []Chapter
	for i, h := range headings {
		end := total
		if i+1 < len(headings) {
			end = headings[i+1].start
		}
		if end <= h.start {
			continue
		}
		chapters = append(chapters, Chapter{Title: h.title, Start: int(h.start), End: int(end)})
	}
	if len(chapters) == 0 {
		return SplitResult{
			Chapters: []Chapter{{Title: "全文", Start: 0, End: int(total)}},
			Warning:  "没能按标题分章，已按整本一章导入。",
		}, nil
	}
	return SplitResult{Chapters: chapters, UsedRule: "Markdown 标题（" + string(rune('0'+shallowest)) + " 级）"}, nil
}

// scanLines streams through src with a fixed-size buffer, calling onLine with
// the absolute byte offset of each line and its decoded, trimmed text.
func scanLines(src Bytes, enc analyzer.TextEncoding, total, maxBytes int64, stop func() bool,
	onLine func(start int64, line string)) error {
	limit := total
	if maxBytes > 0 && maxBytes < total {
		limit = maxBytes
	}
	var scanned int64
	var pending []byte
	var pendingStart int64
	for scanned < limit {
		if stop != nil && stop() {
			return nil
		}
		want := limit - scanned
		chunkLen := ScanChunk
		if want < int64(chunkLen) {
			chunkLen = int(want)
		}
		chunk, err := src.Read(scanned, chunkLen)
		if err != nil {
			return err
		}
		if len(chunk) == 0 {
			break
		}
		buf := append(append([]byte(nil), pending...), chunk...)
		base := scanned
		if len(pending) > 0 {
			base = pendingStart
		}
		lineStart := 0
		for i := 0; i < len(buf); {
			nlen := newlineLengthAt(buf, i, enc)
			if nlen == 0 {
				i++
				continue
			}
			lineBytes := buf[lineStart:i]
			onLine(base+int64(lineStart), strings.TrimSpace(analyzer.DecodeText(lineBytes, enc, true)))
			i += nlen
			lineStart = i
			if stop != nil && stop() {
				return nil
			}
		}
		pending = append([]byte(nil), buf[lineStart:]...)
		pendingStart = base + int64(lineStart)
		scanned += int64(len(chunk))
		if chunkLen < ScanChunk {
			break
		}
	}
	if len(pending) > 0 && (stop == nil || !stop()) {
		onLine(pendingStart, strings.TrimSpace(analyzer.DecodeText(pending, enc, true)))
	}
	return nil
}

func newlineLengthAt(b []byte, i int, enc analyzer.TextEncoding) int {
	if enc.IsUTF16() {
		if i+1 >= len(b) {
			return 0
		}
		low, high := b[i], b[i+1]
		if enc == analyzer.EncUTF16BE {
			low, high = high, low
		}
		if low == 0x0A && high == 0 {
			return 2
		}
		return 0
	}
	if b[i] == 0x0A {
		return 1
	}
	return 0
}

// ParagraphsFromText splits decoded chapter text into paragraphs.
func ParagraphsFromText(text string) []string {
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	var out []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	for _, line := range strings.Split(normalized, "\n") {
		trimmed := strings.TrimRight(line, " \t")
		if strings.TrimSpace(trimmed) == "" {
			flush()
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(trimmed)
	}
	flush()
	return out
}
