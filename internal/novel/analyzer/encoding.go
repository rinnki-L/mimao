package analyzer

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

// TextEncoding identifies a local-book or HTTP response text encoding.
type TextEncoding string

const (
	EncUTF8    TextEncoding = "utf-8"
	EncUTF16LE TextEncoding = "utf-16le"
	EncUTF16BE TextEncoding = "utf-16be"
	EncGBK     TextEncoding = "gbk"
	EncGB18030 TextEncoding = "gb18030"
	EncBig5    TextEncoding = "big5"
)

func (e TextEncoding) IsUTF16() bool {
	return e == EncUTF16LE || e == EncUTF16BE
}

func (e TextEncoding) Label() string {
	switch e {
	case EncUTF16LE:
		return "UTF-16 LE"
	case EncUTF16BE:
		return "UTF-16 BE"
	case EncGBK:
		return "GBK"
	case EncGB18030:
		return "GB18030"
	case EncBig5:
		return "Big5"
	default:
		return "UTF-8"
	}
}

func TextEncodingFromKey(key string) (TextEncoding, bool) {
	switch key {
	case "utf-8", "utf8", "":
		return EncUTF8, true
	case "utf-16le", "utf16le":
		return EncUTF16LE, true
	case "utf-16be", "utf16be":
		return EncUTF16BE, true
	case "gbk", "gb2312", "cp936":
		return EncGBK, true
	case "gb18030":
		return EncGB18030, true
	case "big5", "cp950":
		return EncBig5, true
	}
	return "", false
}

const SniffWindow = 64 * 1024

// EncodingGuess is the result of sniffing a byte sample.
type EncodingGuess struct {
	Encoding TextEncoding
	Lossy    bool
	Warning  string
}

// SniffEncoding follows BOM -> strict UTF-8 -> BOM-less UTF-16 -> Chinese
// candidate plausibility scoring -> lossy UTF-8 fallback.
func SniffEncoding(data []byte) EncodingGuess {
	if len(data) == 0 {
		return EncodingGuess{Encoding: EncUTF8}
	}
	if bom := bomEncoding(data); bom != "" {
		return EncodingGuess{Encoding: bom}
	}
	sample := data
	if len(sample) > SniffWindow {
		sample = sample[:SniffWindow]
	}
	if utf8.Valid(sample) {
		return EncodingGuess{Encoding: EncUTF8}
	}
	if enc := guessUTF16WithoutBOM(sample); enc != "" {
		return EncodingGuess{Encoding: enc}
	}
	type candidate struct {
		enc   TextEncoding
		score float64
	}
	best := candidate{}
	for _, item := range []struct {
		enc TextEncoding
		dec transform.Transformer
	}{
		{EncGBK, simplifiedchinese.GBK.NewDecoder()},
		{EncGB18030, simplifiedchinese.GB18030.NewDecoder()},
		{EncBig5, traditionalchinese.Big5.NewDecoder()},
	} {
		text, err := transformOne(item.dec, sample)
		if err != nil {
			continue
		}
		score := plausibility(text)
		if score > best.score {
			best = candidate{enc: item.enc, score: score}
		}
	}
	if best.score >= 0.55 {
		return EncodingGuess{Encoding: best.enc}
	}
	return EncodingGuess{
		Encoding: EncUTF8,
		Lossy:    true,
		Warning: "没能识别出文件编码（不是 UTF-8/UTF-16/GBK/GB18030/Big5），" +
			"已按 UTF-8 宽松解码，个别字可能显示成「�」。",
	}
}

// DecodeText decodes a byte slice with the given encoding, optionally lossy.
func DecodeText(data []byte, enc TextEncoding, lossy bool) string {
	var dec transform.Transformer
	switch enc {
	case EncUTF16LE:
		dec = unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM).NewDecoder()
	case EncUTF16BE:
		dec = unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM).NewDecoder()
	case EncGBK:
		dec = simplifiedchinese.GBK.NewDecoder()
	case EncGB18030:
		dec = simplifiedchinese.GB18030.NewDecoder()
	case EncBig5:
		dec = traditionalchinese.Big5.NewDecoder()
	default:
		if lossy {
			return stringsStripBOM(string(bytesReplaceInvalid(data)))
		}
		return stringsStripBOM(string(data))
	}
	if !lossy {
		out, err := transformOne(dec, data)
		if err == nil {
			return stringsStripBOM(out)
		}
	}
	// Fall back to a lenient decoder for legacy encodings: replace invalid bytes
	// with U+FFFD instead of returning an empty chapter.
	return stringsStripBOM(lossyDecode(dec, data))
}

func lossyDecode(t transform.Transformer, data []byte) string {
	var out strings.Builder
	for offset := 0; offset < len(data); {
		part, n, err := transform.Bytes(t, data[offset:])
		out.Write(part)
		if err == nil {
			break
		}
		out.WriteRune(utf8.RuneError)
		step := n
		if step <= 0 {
			step = 1
		}
		offset += step
		t.Reset()
	}
	return out.String()
}

func bytesReplaceInvalid(data []byte) []byte {
	var out bytes.Buffer
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && size == 1 {
			out.WriteRune(utf8.RuneError)
			i++
			continue
		}
		out.Write(data[i : i+size])
		i += size
	}
	return out.Bytes()
}

func stringsStripBOM(s string) string {
	if len(s) >= 3 && s[:3] == "\ufeff" {
		return s[3:]
	}
	return s
}

func transformOne(t transform.Transformer, b []byte) (string, error) {
	out, _, err := transform.Bytes(t, b)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func bomEncoding(b []byte) TextEncoding {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return EncUTF8
	}
	if len(b) >= 2 {
		if b[0] == 0xFF && b[1] == 0xFE {
			return EncUTF16LE
		}
		if b[0] == 0xFE && b[1] == 0xFF {
			return EncUTF16BE
		}
	}
	return ""
}

func guessUTF16WithoutBOM(sample []byte) TextEncoding {
	usable := len(sample) - len(sample)%2
	if usable < 16 {
		return ""
	}
	limit := usable
	if limit > 4096 {
		limit = 4096
	}
	var zeroEven, zeroOdd int
	for i := 0; i < limit; i += 2 {
		if sample[i] == 0 {
			zeroEven++
		}
		if sample[i+1] == 0 {
			zeroOdd++
		}
	}
	pairs := float64(limit / 2)
	if pairs == 0 {
		return ""
	}
	if float64(zeroOdd)/pairs > 0.3 && float64(zeroEven)/pairs < 0.05 {
		return EncUTF16LE
	}
	if float64(zeroEven)/pairs > 0.3 && float64(zeroOdd)/pairs < 0.05 {
		return EncUTF16BE
	}
	return ""
}

// Plausibility scores how much a decoded string looks like Chinese prose (0..1).
func Plausibility(text string) float64 {
	if text == "" {
		return 0
	}
	good, bad := 0, 0
	for _, r := range text {
		switch {
		case r == utf8.RuneError:
			bad += 3
		case r >= 0x4E00 && r <= 0x9FFF:
			good += 2
		case r >= 0x3400 && r <= 0x4DBF, r >= 0x3000 && r <= 0x303F:
			good += 1
		case r >= 0xFF00 && r <= 0xFFEF, r == '\n' || r == '\r' || r == '\t', r >= 0x20 && r <= 0x7E:
			good++
		case r >= 0xE000 && r <= 0xF8FF, r < 0x20, r >= 0x7F && r <= 0x9F:
			bad += 4
		default:
			bad++
		}
	}
	total := good + bad
	if total == 0 {
		return 0
	}
	score := float64(good-bad) / float64(total)
	if score < 0 {
		return 0
	}
	if score > 1 {
		return 1
	}
	return score
}

func plausibility(text string) float64 { return Plausibility(text) }

// SafeDecodeEnd trims a byte range end so a multi-byte character is not cut in half.
func SafeDecodeEnd(data []byte, start, end int, enc TextEncoding) int {
	if end <= start || end > len(data) {
		return end
	}
	if enc.IsUTF16() {
		if (end-start)%2 != 0 {
			return end - 1
		}
		return end
	}
	switch enc {
	case EncUTF8:
		idx := end - 1
		for back := 0; idx > start && back < 3; {
			b := data[idx]
			if b&0xC0 == 0x80 {
				idx--
				back++
				continue
			}
			need := 1
			if b >= 0xF0 {
				need = 4
			} else if b >= 0xE0 {
				need = 3
			} else if b >= 0xC0 {
				need = 2
			}
			if end-idx >= need {
				return end
			}
			return idx
		}
		return end
	default:
		last := data[end-1]
		if last >= 0x81 && last <= 0xFE {
			return end - 1
		}
		return end
	}
}
