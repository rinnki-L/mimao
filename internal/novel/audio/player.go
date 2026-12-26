package audio

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"

	_ "github.com/egoist/mygo/audio/aac"
	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/mp4"
	_ "github.com/egoist/mygo/audio/vorbis"
)

// Snapshot is the playback state the UI renders.
type Snapshot struct {
	Book         Book
	Chapter      Chapter
	ChapterIndex int
	Position     time.Duration
	Duration     time.Duration
	Playing      bool
	Error        string
}

// Player plays one audiobook chapter at a time through MyGo's audio package.
// It owns its own decoder and temp file; no state is shared with the music
// module.
type Player struct {
	client *http.Client

	mu       sync.Mutex
	book     Book
	chapters []Chapter
	index    int
	source   Source
	player   *audio.Player
	file     *os.File
	path     string
	subs     map[int]func(Snapshot)
	nextSub  int
	stop     chan struct{}
}

// NewPlayer creates a Player. It is safe to construct before any UI exists.
func NewPlayer(client *http.Client) *Player {
	if client == nil {
		client = http.DefaultClient
	}
	return &Player{client: client, subs: map[int]func(Snapshot){}}
}

// Subscribe receives snapshots on playback changes and progress ticks.
func (p *Player) Subscribe(fn func(Snapshot)) func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	id := p.nextSub
	p.nextSub++
	p.subs[id] = fn
	return func() {
		p.mu.Lock()
		delete(p.subs, id)
		p.mu.Unlock()
	}
}

func (p *Player) snapshotLocked() Snapshot {
	s := Snapshot{Book: p.book, ChapterIndex: p.index}
	if p.index >= 0 && p.index < len(p.chapters) {
		s.Chapter = p.chapters[p.index]
	}
	if p.player != nil {
		s.Position = p.player.Position()
		s.Duration = p.player.Duration()
		s.Playing = p.player.Playing()
	}
	return s
}

// Snapshot returns the current playback state.
func (p *Player) Snapshot() Snapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.snapshotLocked()
}

func (p *Player) publish() {
	p.mu.Lock()
	s := p.snapshotLocked()
	subs := make([]func(Snapshot), 0, len(p.subs))
	for _, fn := range p.subs {
		subs = append(subs, fn)
	}
	p.mu.Unlock()
	for _, fn := range subs {
		fn(s)
	}
}

// PlayChapter resolves and starts one chapter.
func (p *Player) PlayChapter(ctx context.Context, src Source, book Book, chapters []Chapter, index int, startAt time.Duration) error {
	if src == nil {
		return fmt.Errorf("audio: 缺少听书源")
	}
	if index < 0 || index >= len(chapters) {
		return fmt.Errorf("audio: 章节不存在")
	}
	stream, err := src.Stream(ctx, book, chapters[index])
	if err != nil {
		return err
	}
	if stream == "" {
		return fmt.Errorf("audio: 该章节没有音频地址")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, stream, nil)
	if err != nil {
		return err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("audio: 下载音频: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("audio: 下载音频 HTTP %d", resp.StatusCode)
	}
	f, err := os.CreateTemp("", "mimao-audio-*")
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return fmt.Errorf("audio: 保存音频: %w", err)
	}
	ap, usedFile, err := openAudioFile(ctx, f)
	if err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return fmt.Errorf("audio: 解码音频: %w", err)
	}
	p.mu.Lock()
	p.disposeLocked()
	p.source, p.book, p.chapters, p.index = src, book, chapters, index
	p.player, p.file, p.path = ap, usedFile, usedFile.Name()
	p.mu.Unlock()

	if startAt > 0 {
		ap.Seek(startAt)
	}
	ap.OnEnd(func() {
		s := p.Snapshot()
		s.Position = s.Duration
		s.Playing = false
		p.publish()
	})
	p.startTicker()
	ap.Play()
	return nil
}

// openAudioFile decodes the downloaded chapter. MyGo's pure-Go decoders don't
// handle every codec Chinese audiobook sites serve (HE-AAC/SBR, MPEG-2.5), so on
// a decode failure it transcodes once with ffmpeg to MP3 and decodes that. It
// returns the player and the file that owns the bytes (the original is removed
// when a transcode happened). ffmpeg is optional: without it the original
// decode error is returned so the UI can show why the chapter won't play.
func openAudioFile(ctx context.Context, f *os.File) (*audio.Player, *os.File, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, nil, err
	}
	if ap, err := audio.OpenStream(f); err == nil {
		return ap, f, nil
	} else {
		srcPath := f.Name()
		dstPath := srcPath + "-t.mp3"
		if terr := transcodeToMP3(ctx, srcPath, dstPath); terr != nil {
			return nil, nil, fmt.Errorf("%w（转码兜底不可用：%v）", err, terr)
		}
		df, derr := os.Open(dstPath)
		if derr != nil {
			return nil, nil, derr
		}
		ap2, aerr := audio.OpenStream(df)
		if aerr != nil {
			_ = df.Close()
			_ = os.Remove(dstPath)
			return nil, nil, aerr
		}
		// Original bytes are no longer needed once we have the transcoded file.
		_ = f.Close()
		_ = os.Remove(srcPath)
		return ap2, df, nil
	}
}

// transcodeToMP3 converts src to a standard MP3 via ffmpeg so MyGo's decoder
// can always play it regardless of the upstream codec.
func transcodeToMP3(ctx context.Context, src, dst string) error {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return fmt.Errorf("未找到 ffmpeg")
	}
	cmd := exec.CommandContext(ctx, ffmpeg,
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", src, "-c:a", "libmp3lame", "-q:a", "4", "-f", "mp3", dst)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg 转码失败：%v %s", err, stderr.String())
	}
	info, statErr := os.Stat(dst)
	if statErr != nil || info.Size() == 0 {
		return fmt.Errorf("ffmpeg 转码输出为空")
	}
	return nil
}

// Toggle pauses a playing chapter or resumes a paused one.
func (p *Player) Toggle(ctx context.Context) error {
	p.mu.Lock()
	ap := p.player
	p.mu.Unlock()
	if ap == nil {
		return fmt.Errorf("audio: 尚未选择章节")
	}
	if ap.Playing() {
		ap.Pause()
	} else {
		ap.Play()
	}
	p.publish()
	return nil
}

// Seek moves within the current chapter.
func (p *Player) Seek(ctx context.Context, position time.Duration) error {
	p.mu.Lock()
	ap := p.player
	p.mu.Unlock()
	if ap == nil {
		return nil
	}
	ap.Seek(position)
	p.publish()
	return nil
}

// SetSpeed changes playback speed, clamped to [0.5, 2.0].
func (p *Player) SetSpeed(ctx context.Context, speed float64) error {
	if speed < 0.5 {
		speed = 0.5
	}
	if speed > 2.0 {
		speed = 2.0
	}
	p.mu.Lock()
	ap := p.player
	p.mu.Unlock()
	if ap != nil {
		ap.SetSpeed(speed)
	}
	return nil
}

// Close releases the decoder and temp file.
func (p *Player) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.disposeLocked()
}

func (p *Player) disposeLocked() {
	if p.stop != nil {
		close(p.stop)
		p.stop = nil
	}
	if p.player != nil {
		p.player.Close()
		p.player = nil
	}
	if p.file != nil {
		_ = p.file.Close()
		p.file = nil
	}
	if p.path != "" {
		_ = os.Remove(p.path)
		p.path = ""
	}
}

func (p *Player) startTicker() {
	p.mu.Lock()
	if p.stop != nil {
		close(p.stop)
	}
	stop := make(chan struct{})
	p.stop = stop
	p.mu.Unlock()
	go func() {
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				p.publish()
			}
		}
	}()
}
