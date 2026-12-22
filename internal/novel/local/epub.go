package local

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"

	"golang.org/x/net/html"

	"github.com/rinnki-L/mimao/internal/novel/analyzer"
)

const EpubTitleMaxLength = 60

// FormatException means the file exists but is not a valid EPUB.
type FormatException struct{ Message string }

func (e *FormatException) Error() string { return e.Message }

type EpubBook struct {
	Title    string
	Author   string
	Chapters []Chapter
	Warning  string
}

type zipFile struct {
	name string
	data []byte
}

func readZip(src Bytes) (map[string]zipFile, error) {
	raw, err := src.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, &FormatException{"文件是空的，不是有效的 EPUB。"}
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, &FormatException{"不是有效的 EPUB（zip 解不开）：" + err.Error()}
	}
	files := make(map[string]zipFile, len(zr.File))
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			continue
		}
		files[normalizeEpubPath(f.Name)] = zipFile{name: f.Name, data: data}
	}
	if len(files) == 0 {
		return nil, &FormatException{"不是有效的 EPUB（zip 里没有任何文件）。"}
	}
	return files, nil
}

// ParseEPUB resolves container.xml -> OPF -> metadata/manifest/spine.
func ParseEPUB(src Bytes) (*EpubBook, error) {
	files, err := readZip(src)
	if err != nil {
		return nil, err
	}
	container, ok := files["META-INF/container.xml"]
	if !ok {
		return nil, &FormatException{"EPUB 缺少 META-INF/container.xml，不是完整的电子书文件。"}
	}
	rootfile, err := parseContainer(container.data)
	if err != nil || rootfile == "" {
		return nil, &FormatException{"EPUB 的 container.xml 里没有 rootfile 路径。"}
	}
	opf, ok := files[rootfile]
	if !ok {
		return nil, &FormatException{"EPUB 里找不到 OPF 文件：" + rootfile}
	}
	meta, err := parseOPF(opf.data, path.Dir(rootfile))
	if err != nil {
		return nil, &FormatException{"EPUB 的 OPF 解析失败：" + err.Error()}
	}
	var chapters []Chapter
	for _, itemref := range meta.Spine {
		href := meta.Manifest[itemref]
		if href == "" {
			continue
		}
		file, ok := files[href]
		if !ok {
			continue
		}
		chapters = append(chapters, Chapter{Title: chapterLabel(file.data, href), Href: href})
	}
	warning := ""
	if len(chapters) == 0 {
		// Fallback: manifest HTML files in appearance order.
		for _, href := range meta.ManifestOrder {
			if !isHTML(href) {
				continue
			}
			file, ok := files[href]
			if !ok {
				continue
			}
			chapters = append(chapters, Chapter{Title: chapterLabel(file.data, href), Href: href})
		}
		if len(chapters) > 0 {
			warning = "EPUB 没有 spine，已按 manifest 顺序取章节。"
		}
	}
	if len(chapters) == 0 {
		return nil, &FormatException{"EPUB 的 spine 里没有可读的章节（可能只有封面/图片）。"}
	}
	title := meta.Title
	if title == "" {
		title = strings.TrimSuffix(path.Base(rootfile), path.Ext(rootfile))
	}
	return &EpubBook{Title: title, Author: meta.Author, Chapters: chapters, Warning: warning}, nil
}

// ReadEPUBChapter returns the paragraph list of one spine href.
func ReadEPUBChapter(src Bytes, href string) ([]string, error) {
	files, err := readZip(src)
	if err != nil {
		return nil, err
	}
	target := normalizeEpubPath(href)
	file, ok := files[target]
	if !ok {
		return nil, &FileMissing{Path: href, Err: fmt.Errorf("EPUB 里找不到这一章")}
	}
	return htmlToParagraphs(decodeXMLFile(file.data)), nil
}

type opfMeta struct {
	Title         string
	Author        string
	Manifest      map[string]string // id -> archive path
	ManifestOrder []string
	Spine         []string // idref order
}

func parseContainer(data []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		start, ok := tok.(xml.StartElement)
		if !ok || bareName(start.Name.Local) != "rootfile" {
			continue
		}
		for _, a := range start.Attr {
			if a.Name.Local == "full-path" {
				return normalizeEpubPath(a.Value), nil
			}
		}
	}
}

func parseOPF(data []byte, opfDir string) (*opfMeta, error) {
	dec := xml.NewDecoder(bytes.NewReader(decodeXMLFileAsBytes(data)))
	meta := &opfMeta{Manifest: make(map[string]string)}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return meta, nil
		}
		if err != nil {
			return meta, err
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		name := bareName(start.Name.Local)
		attrs := make(map[string]string, len(start.Attr))
		for _, a := range start.Attr {
			attrs[bareName(a.Name.Local)] = a.Value
		}
		switch name {
		case "title":
			if meta.Title == "" {
				var text string
				_ = dec.DecodeElement(&text, &start)
				meta.Title = strings.TrimSpace(text)
			}
		case "creator":
			if meta.Author == "" {
				var text string
				_ = dec.DecodeElement(&text, &start)
				meta.Author = strings.TrimSpace(text)
			}
		case "item":
			id, href := attrs["id"], attrs["href"]
			if id == "" || href == "" {
				continue
			}
			if _, exists := meta.Manifest[id]; !exists {
				meta.ManifestOrder = append(meta.ManifestOrder, resolveEpubPath(opfDir, href))
			}
			meta.Manifest[id] = resolveEpubPath(opfDir, href)
		case "itemref":
			if idref := attrs["idref"]; idref != "" {
				meta.Spine = append(meta.Spine, idref)
			}
		}
	}
}

func bareName(s string) string {
	if idx := strings.LastIndexByte(s, ':'); idx >= 0 {
		return s[idx+1:]
	}
	return s
}

func normalizeEpubPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	for strings.HasPrefix(p, "./") {
		p = p[2:]
	}
	return strings.TrimPrefix(p, "/")
}

func resolveEpubPath(dir, href string) string {
	href = strings.SplitN(href, "#", 2)[0]
	if unescaped, err := urlPathUnescape(href); err == nil {
		href = unescaped
	}
	if dir == "" || dir == "." {
		return normalizeEpubPath(href)
	}
	return normalizeEpubPath(path.Clean(path.Join(dir, href)))
}

func urlPathUnescape(s string) (string, error) {
	return url.PathUnescape(s)
}

func isHTML(p string) bool {
	lower := strings.ToLower(p)
	return strings.HasSuffix(lower, ".xhtml") || strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm")
}

func chapterLabel(data []byte, href string) string {
	text := decodeXMLFile(data)
	doc, err := html.Parse(strings.NewReader(text))
	if err != nil {
		return strings.TrimSuffix(path.Base(href), path.Ext(href))
	}
	if title := findText(doc, "title"); title != "" && len([]rune(title)) <= EpubTitleMaxLength {
		return title
	}
	for _, tag := range []string{"h1", "h2", "h3"} {
		if t := findText(doc, tag); t != "" && len([]rune(t)) <= EpubTitleMaxLength {
			return t
		}
	}
	return strings.TrimSuffix(path.Base(href), path.Ext(href))
}

func findText(root *html.Node, tag string) string {
	var found *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found != nil {
			return
		}
		if n.Type == html.ElementNode && strings.EqualFold(n.Data, tag) {
			found = n
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	if found == nil {
		return ""
	}
	return strings.TrimSpace(analyzer.NodeText(found))
}

var blockTags = map[string]bool{
	"p": true, "div": true, "section": true, "article": true, "header": true,
	"footer": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true,
	"h6": true, "li": true, "tr": true, "blockquote": true, "pre": true,
}

func htmlToParagraphs(src string) []string {
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return nil
	}
	body := doc
	for c := doc.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && strings.EqualFold(c.Data, "body") {
			body = c
			break
		}
	}
	var out []string
	var b strings.Builder
	flush := func() {
		if t := strings.TrimSpace(b.String()); t != "" {
			out = append(out, t)
		}
		b.Reset()
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			b.WriteString(n.Data)
			return
		case html.CommentNode:
			return
		}
		if n.Type != html.ElementNode {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
			return
		}
		tag := strings.ToLower(n.Data)
		switch tag {
		case "script", "style", "head", "title", "meta", "link":
			return
		case "br":
			b.WriteByte('\n')
			return
		case "img":
			alt := ""
			for _, a := range n.Attr {
				if a.Key == "alt" {
					alt = strings.TrimSpace(a.Val)
				}
			}
			if alt == "" {
				b.WriteString("[图片]")
			} else {
				b.WriteString("[" + alt + "]")
			}
			return
		}
		block := blockTags[tag]
		if block {
			flush()
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if block {
			flush()
		}
	}
	walk(body)
	flush()
	return out
}

// decodeXMLFile handles BOM, XML encoding declaration and UTF-8 fallback.
func decodeXMLFile(data []byte) string {
	return string(decodeXMLFileAsBytes(data))
}

func decodeXMLFileAsBytes(data []byte) []byte {
	if len(data) == 0 {
		return nil
	}
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		return data[3:]
	}
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE {
		return []byte(analyzer.DecodeText(data[2:], analyzer.EncUTF16LE, true))
	}
	if len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF {
		return []byte(analyzer.DecodeText(data[2:], analyzer.EncUTF16BE, true))
	}
	head := string(data[:min(len(data), 200)])
	if idx := strings.Index(strings.ToLower(head), "encoding"); idx >= 0 {
		rest := head[idx:]
		if q1 := strings.IndexAny(rest, `"'`); q1 >= 0 {
			quote := rest[q1]
			if q2 := strings.IndexByte(rest[q1+1:], quote); q2 > 0 {
				declared := strings.ToLower(rest[q1+1 : q1+1+q2])
				if enc, ok := analyzer.TextEncodingFromKey(declared); ok && enc != analyzer.EncUTF8 {
					return []byte(analyzer.DecodeText(data, enc, true))
				}
			}
		}
	}
	return data
}
