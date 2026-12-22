package js

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func md5Hex16(s string) string {
	h := md5Hex(s)
	if len(h) >= 24 {
		return h[8:24]
	}
	return h
}

func base64DecodeText(s string) string {
	b, err := decodeBase64(s)
	if err != nil {
		return ""
	}
	return string(b)
}

func decodeBase64(s string) ([]byte, error) {
	s = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\n', '\r', '\t':
			return -1
		case '-':
			return '+'
		case '_':
			return '/'
		}
		return r
	}, s)
	for len(s)%4 != 0 {
		s += "="
	}
	return base64.StdEncoding.DecodeString(s)
}

func hexDecodeText(s string) string {
	clean := strings.Map(func(r rune) rune {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F') {
			return r
		}
		return -1
	}, s)
	if len(clean) == 0 || len(clean)%2 != 0 {
		return ""
	}
	b, err := hex.DecodeString(clean)
	if err != nil {
		return ""
	}
	return string(b)
}

func newHash(algorithm string) hash.Hash {
	switch strings.ToUpper(strings.ReplaceAll(algorithm, "-", "")) {
	case "SHA1":
		return sha1.New()
	case "SHA224":
		return sha256.New224()
	case "SHA256":
		return sha256.New()
	case "SHA384":
		return sha512.New384()
	case "SHA512":
		return sha512.New()
	default:
		return md5.New()
	}
}

func digestHex(data, algorithm string) string {
	h := newHash(algorithm)
	_, _ = h.Write([]byte(data))
	return hex.EncodeToString(h.Sum(nil))
}

func digestBase64(data, algorithm string) string {
	h := newHash(algorithm)
	_, _ = h.Write([]byte(data))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func hmacHex(data, algorithm, key string) string {
	h := hmac.New(newHashAlgorithm(algorithm), []byte(key))
	_, _ = h.Write([]byte(data))
	return hex.EncodeToString(h.Sum(nil))
}

func hmacBase64(data, algorithm, key string) string {
	h := hmac.New(newHashAlgorithm(algorithm), []byte(key))
	_, _ = h.Write([]byte(data))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func newHashAlgorithm(algorithm string) func() hash.Hash {
	return func() hash.Hash { return newHash(algorithm) }
}

// jsEscape matches Java's URLDecoder/EncoderUtils.escape: non-ASCII becomes %uXXXX.
func jsEscape(s string) string {
	var b strings.Builder
	for _, r := range utf16.Encode([]rune(s)) {
		ch := rune(r)
		if (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') ||
			strings.ContainsRune("@*_+-./", ch) {
			b.WriteRune(ch)
		} else if ch < 256 {
			fmt.Fprintf(&b, "%%%02X", r)
		} else {
			fmt.Fprintf(&b, "%%u%04X", r)
		}
	}
	return b.String()
}

func encodeURIComponent(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') ||
			strings.ContainsRune("*-._", r) {
			b.WriteRune(r)
			continue
		}
		var buf [utf8.UTFMax]byte
		n := utf8.EncodeRune(buf[:], r)
		for _, c := range buf[:n] {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func formatTime(ms int64) string {
	return time.UnixMilli(ms).Format("2006-01-02 15:04:05")
}

var chineseDigits = map[rune]int{
	'零': 0, '〇': 0, '一': 1, '二': 2, '两': 2, '三': 3, '四': 4,
	'五': 5, '六': 6, '七': 7, '八': 8, '九': 9,
}

var chineseUnits = map[rune]int{'十': 10, '百': 100, '千': 1000, '万': 10000}

func chineseToInt(s string) (int, bool) {
	total, section, number := 0, 0, 0
	for _, r := range s {
		if d, ok := chineseDigits[r]; ok {
			number = d
			continue
		}
		u, ok := chineseUnits[r]
		if !ok {
			continue
		}
		if u == 10000 {
			section += number
			if section == 0 {
				section = 1
			}
			total += section * u
			section, number = 0, 0
		} else {
			if number == 0 {
				number = 1
			}
			section += number * u
			number = 0
		}
	}
	result := total + section + number
	if result == 0 && !strings.ContainsAny(s, "零〇") {
		return 0, false
	}
	return result, true
}

var numChapterRE = regexp.MustCompile(`^([^\d]*?)([零〇一二三四五六七八九十百千万两]+)(.*)$`)

func toNumChapter(title string) string {
	m := numChapterRE.FindStringSubmatch(title)
	if m == nil {
		return title
	}
	n, ok := chineseToInt(m[2])
	if !ok {
		return title
	}
	return m[1] + strconv.Itoa(n) + m[3]
}

var s2tMap = map[rune]rune{
	'万': '萬', '与': '與', '书': '書', '买': '買', '乱': '亂', '云': '雲',
	'亲': '親', '仅': '僅', '从': '從', '们': '們', '传': '傳', '伟': '偉',
	'儿': '兒', '内': '內', '写': '寫', '军': '軍', '农': '農', '决': '決',
	'几': '幾', '刘': '劉', '则': '則', '刚': '剛', '创': '創', '别': '別',
	'制': '製', '剧': '劇', '议': '議', '讯': '訊', '记': '記', '认': '認',
	'让': '讓', '训': '訓', '许': '許', '设': '設', '证': '證', '词': '詞',
	'诗': '詩', '诚': '誠', '话': '話', '说': '說', '读': '讀', '请': '請',
	'诸': '諸', '谋': '謀', '谦': '謙', '谷': '穀', '丰': '豐', '丽': '麗',
	'举': '舉', '义': '義', '乌': '烏', '乐': '樂', '习': '習', '乡': '鄉',
	'对': '對', '导': '導', '寿': '壽', '将': '將', '尔': '爾', '尘': '塵',
	'属': '屬', '岁': '歲', '岛': '島', '广': '廣', '庄': '莊', '庆': '慶',
	'库': '庫', '应': '應', '庙': '廟', '开': '開', '异': '異', '强': '強',
	'归': '歸', '当': '當', '录': '錄', '单': '單', '卖': '賣', '卫': '衛',
	'齐': '齊', '龄': '齡', '龙': '龍', '龟': '龜',
}

var t2sMap = func() map[rune]rune {
	out := make(map[rune]rune, len(s2tMap))
	for s, t := range s2tMap {
		out[t] = s
	}
	return out
}()

func convertChinese(s string, table map[rune]rune) string {
	return strings.Map(func(r rune) rune {
		if v, ok := table[r]; ok {
			return v
		}
		return r
	}, s)
}

func randomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
