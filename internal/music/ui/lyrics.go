package musicui

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/rinnki-L/mimao/internal/core"
	"github.com/rinnki-L/mimao/internal/music/api"
	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

type lyricLine struct {
	At   time.Duration
	Text string
}

type lyricCandidate struct {
	ID         string
	Accesskey  string
	Song       string
	Singer     string
	DurationMs int
}

var (
	krcXorKey    = []byte{0x40, 0x47, 0x61, 0x77, 0x5e, 0x32, 0x74, 0x47, 0x51, 0x36, 0x31, 0x2d, 0xce, 0xd2, 0x6e, 0x69}
	krcLineRe    = regexp.MustCompile(`^\[(\d+),(\d+)\](.*)$`)
	krcWordTagRe = regexp.MustCompile(`<\d+,\d+,-?\d+>`)
	lrcTimeRe    = regexp.MustCompile(`\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]`)
)

func (p *Page) loadLyrics(svc ui.Services, songKey, title string) {
	p.lyricGen++
	gen := p.lyricGen
	p.lyricLoading = true
	p.lyricErr = ""
	p.lyricLines = nil
	go func() {
		a := p.access.api()
		if a == nil || a.Session == nil {
			p.publish(svc, func(cur *Page) bool { return cur.lyricGen != gen }, func(cur *Page) {
				cur.lyricLoading = false
				cur.lyricErr = "音乐 API 尚未初始化，无法加载歌词。"
			})
			return
		}
		var song models.Song
		if st := p.access.player(); st != nil {
			if cur, ok := st.CurrentSong(); ok {
				song = cur
			}
		}
		lines, err := fetchAndParseLyrics(context.Background(), a.Session, song, title)
		p.publish(svc, func(cur *Page) bool { return cur.lyricGen != gen || cur.lyricSongKey != songKey }, func(cur *Page) {
			cur.lyricLoading = false
			if err != nil {
				cur.lyricErr = actionableError(err)
				return
			}
			cur.lyricLines = lines
		})
	}()
}

func fetchAndParseLyrics(ctx context.Context, s *api.Session, song models.Song, title string) ([]lyricLine, error) {
	keyword := strings.TrimSpace(title)
	if keyword == "" {
		keyword = song.Title
	}
	artist := song.ArtistText()
	durationMs := 0
	if song.DurationMs != nil {
		durationMs = *song.DurationMs
	}
	candidates, err := fetchLyricCandidates(ctx, s, keyword, artist, durationMs)
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	best := candidates[0]
	for _, c := range candidates {
		if c.Song != "" && strings.Contains(strings.ToLower(c.Song), strings.ToLower(keyword)) {
			best = c
			break
		}
	}
	dl, err := api.FetchLyricDownload(ctx, s, api.LyricDownloadQuery{
		ID:        best.ID,
		Accesskey: best.Accesskey,
	})
	if err != nil {
		return nil, err
	}
	return parseLyricDownload(dl), nil
}

// fetchLyricCandidates calls the lyrics.kugou.com /v1/search endpoint through
// the existing Kugou transport, so FetchLyricDownload gets its id/accesskey.
func fetchLyricCandidates(ctx context.Context, s *api.Session, title, artist string, durationMs int) ([]lyricCandidate, error) {
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return nil, err
	}
	keyword := strings.TrimSpace(title + " " + artist)
	if keyword == "" {
		return nil, nil
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginLyrics,
		Path:   "/v1/search",
		Method: "GET",
		Params: map[string]string{
			"album_audio_id": "0",
			"appid":          "3116",
			"clientver":      "11440",
			"duration":       strconv.Itoa(durationMs),
			"hash":           "",
			"keyword":        keyword,
			"lrctxt":         "1",
			"man":            "no",
		},
	}, false, true)
	if err != nil {
		return nil, err
	}
	env, err := api.DecodeEnvelope(resp.Bytes)
	if err != nil {
		return nil, err
	}
	if env.Status != 200 && !(env.Status == 404 && env.ErrorCode == 0) {
		return nil, client.NewAPIErrorWithCode(client.KindBusiness, "歌词搜索失败", env.Status)
	}
	root, err := api.RequiredWireMap(env.Data, "歌词搜索 data")
	if err != nil {
		return nil, err
	}
	items, err := api.WireList(root["candidates"], "candidates")
	if err != nil {
		return nil, nil
	}
	var out []lyricCandidate
	for _, raw := range items {
		wire := api.WireMap(raw)
		if wire == nil {
			continue
		}
		out = append(out, lyricCandidate{
			ID:         api.WireText(wire["id"]),
			Accesskey:  api.WireText(wire["accesskey"]),
			Song:       api.WireText(wire["song"]),
			Singer:     api.WireText(wire["singer"]),
			DurationMs: derefInt(api.OptionalInt(wire["duration"])),
		})
	}
	return out, nil
}

func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func parseLyricDownload(dl models.LyricDownload) []lyricLine {
	packed, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(dl.Content), ""))
	if err != nil {
		return nil
	}
	switch strings.ToLower(dl.Format) {
	case "krc":
		plain, err := decryptKrc(packed)
		if err != nil {
			return nil
		}
		return parseKrc(string(plain))
	case "lrc":
		return parseLrc(string(packed))
	case "text":
		var out []lyricLine
		for _, s := range strings.Split(string(packed), "\n") {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, lyricLine{Text: s})
			}
		}
		return out
	default:
		return nil
	}
}

func decryptKrc(packed []byte) ([]byte, error) {
	if len(packed) <= 4 || !bytes.Equal(packed[:4], []byte("krc1")) {
		return nil, fmt.Errorf("invalid krc header")
	}
	body := make([]byte, len(packed)-4)
	for i := range body {
		body[i] = packed[i+4] ^ krcXorKey[i%len(krcXorKey)]
	}
	zr, err := zlib.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(zr)
}

func parseKrc(plain string) []lyricLine {
	var out []lyricLine
	for _, raw := range strings.Split(plain, "\n") {
		line := strings.TrimRight(raw, "\r")
		m := krcLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		start, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil {
			continue
		}
		text := strings.TrimSpace(krcWordTagRe.ReplaceAllString(m[3], ""))
		if text == "" || strings.HasPrefix(line, "[language:") {
			continue
		}
		out = append(out, lyricLine{At: time.Duration(start) * time.Millisecond, Text: text})
	}
	sortLyricLines(out)
	return out
}

func parseLrc(plain string) []lyricLine {
	var out []lyricLine
	for _, raw := range strings.Split(plain, "\n") {
		line := strings.TrimRight(raw, "\r")
		matches := lrcTimeRe.FindAllStringSubmatch(line, -1)
		if len(matches) == 0 {
			continue
		}
		text := strings.TrimSpace(lrcTimeRe.ReplaceAllString(line, ""))
		if text == "" {
			continue
		}
		for _, m := range matches {
			min, _ := strconv.Atoi(m[1])
			sec, _ := strconv.Atoi(m[2])
			frac := 0
			if m[3] != "" {
				f, _ := strconv.Atoi(m[3])
				switch len(m[3]) {
				case 1:
					frac = f * 100
				case 2:
					frac = f * 10
				default:
					frac = f
				}
			}
			at := time.Duration(min*60+sec)*time.Second + time.Duration(frac)*time.Millisecond
			out = append(out, lyricLine{At: at, Text: text})
		}
	}
	sortLyricLines(out)
	return out
}

func sortLyricLines(lines []lyricLine) {
	for i := 1; i < len(lines); i++ {
		for j := i; j > 0 && lines[j].At < lines[j-1].At; j-- {
			lines[j], lines[j-1] = lines[j-1], lines[j]
		}
	}
}

func (p *Page) lyricsView(c *ui.Context) {
	t := c.Theme()
	w, _ := c.Size()
	grid := core.BentoGrid(c, w).FillWidth()
	grid.Children(func() {
		hero := core.BentoAccentCard(c, "lyrics-hero", w, 8, t.Accent)
		hero.Children(func() {
			ui.Text(c, "歌词"+" · "+p.lyricTitle).FontSize(22).Bold()
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if ui.Button(c, "刷新歌词").Clicked() {
					p.loadLyrics(svcOf(c), p.lyricSongKey, p.lyricTitle)
				}
				if ui.Button(c, "返回播放页").Clicked() {
					p.section = secPlayer
				}
			})
		})
		side := core.BentoCard(c, "lyrics-summary", w, 4)
		side.Children(func() {
			if p.lyricTitle != "" {
				ui.Text(c, p.lyricTitle).FontSize(12).TextColor(t.TextMuted)
			}
			if len(p.lyricLines) > 0 {
				ui.Text(c, fmt.Sprintf("共 %d 行", len(p.lyricLines))).Bold()
			}
			if st := p.access.player(); st != nil && !st.State().CanPlay {
				ui.Text(c, noEngineNotice+" 进度不会自动前进。").TextColor(t.TextMuted)
			}
		})
		if p.lyricSongKey == "" && p.lyricErr == "" {
			p.emptyState(c, w, 12, "还没有选中要显示歌词的曲目",
				"先在搜索结果或播放队列里点「播放」，歌词会按当前进度高亮对应行。")
			return
		}
		if p.lyricErr != "" {
			p.errorState(c, w, 12, fmt.Errorf("%s", p.lyricErr), func() {
				p.loadLyrics(svcOf(c), p.lyricSongKey, p.lyricTitle)
			})
			return
		}
		if p.lyricLoading {
			p.loadingState(c, w, 12, "lyrics-loading-card", "lyrics-loading", "正在加载歌词…")
			return
		}
		if len(p.lyricLines) == 0 {
			p.emptyState(c, w, 12, "没有获取到歌词",
				"该曲目可能未提供歌词，或歌词服务暂不可用；点「刷新歌词」重试。")
			return
		}
		pos := time.Duration(0)
		if st := p.access.player(); st != nil {
			pos = st.State().Snapshot.Position
		}
		active := -1
		for i, line := range p.lyricLines {
			if line.At <= pos {
				active = i
			}
		}
		for i, line := range p.lyricLines {
			idx := i
			var card ui.Element
			if i == active {
				card = core.BentoAccentCard(c, fmt.Sprintf("lyric-line-%d", idx), w, 6, t.Accent)
			} else {
				card = core.BentoCard(c, fmt.Sprintf("lyric-line-%d", idx), w, 6)
			}
			card.Padding(10, 12).Gap(4)
			card.Children(func() {
				c.Key(fmt.Sprintf("lyric-%d", idx))
				txt := ui.Text(c, line.Text)
				color := t.TextMuted
				if idx == active {
					txt = txt.Bold()
					color = t.Accent
				}
				txt = txt.TextColor(core.AnimatedColor(txt, fmt.Sprintf("lyric-color-%d", idx), color))
				txt = txt.Padding(4, 8).Transition(core.RowTransition())
			})
		}
	})
}
