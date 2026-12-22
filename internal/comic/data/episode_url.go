package data

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// EpisodeRef is the decoded form of a self-describing chapter URL.
type EpisodeRef struct {
	SourceKey string
	ComicID   string
	EpisodeID string
}

// EncodeEpisodeURL builds `mimao-ep:///<key>/<comicId>/<epId>` with every
// segment encoded like JS encodeURIComponent. The empty authority (`///`) keeps
// the first segment from being parsed as a host.
func EncodeEpisodeURL(sourceKey, comicID, episodeID string) string {
	return "mimao-ep:///" + encodeURIComponent(sourceKey) + "/" +
		encodeURIComponent(comicID) + "/" + encodeURIComponent(episodeID)
}

// ParseEpisodeURL decodes a chapter URL exactly once. Decoding a second time
// would corrupt episode IDs containing a literal '%' (or fail on "%1"), so we
// use EscapedPath() + a single PathUnescape per segment.
func ParseEpisodeURL(raw string) (*EpisodeRef, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("章节地址无法解析：%w", err)
	}
	if u.Scheme != "mimao-ep" || u.Host != "" || u.Opaque != "" || u.User != nil {
		return nil, errors.New("不是有效的 mimao-ep 章节地址")
	}
	escaped := u.EscapedPath()
	if !strings.HasPrefix(escaped, "/") {
		return nil, errors.New("章节地址缺少三段路径")
	}
	parts := strings.Split(strings.TrimPrefix(escaped, "/"), "/")
	if len(parts) != 3 {
		return nil, fmt.Errorf("章节地址应为三段，实际 %d 段", len(parts))
	}
	var decoded [3]string
	for i, seg := range parts {
		if seg == "" {
			return nil, errors.New("章节地址含有空段")
		}
		s, err := url.PathUnescape(seg)
		if err != nil {
			return nil, fmt.Errorf("章节地址百分号解码失败：%w", err)
		}
		decoded[i] = s
	}
	return &EpisodeRef{SourceKey: decoded[0], ComicID: decoded[1], EpisodeID: decoded[2]}, nil
}

// encodeURIComponent matches JS encodeURIComponent: unreserved characters
// A-Z a-z 0-9 - _ . ! ~ * ' ( ) stay as-is, everything else is UTF-8 percent
// encoded with uppercase hex.
func encodeURIComponent(s string) string {
	const upper = "0123456789ABCDEF"
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.' || r == '!' || r == '~' || r == '*' ||
			r == '\'' || r == '(' || r == ')' {
			b.WriteRune(r)
			continue
		}
		for _, c := range []byte(string(r)) {
			b.WriteByte('%')
			b.WriteByte(upper[c>>4])
			b.WriteByte(upper[c&0x0f])
		}
	}
	return b.String()
}
