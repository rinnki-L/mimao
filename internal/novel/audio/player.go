package audio

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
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
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return err
	}
	ap, err := audio.OpenStream(f)
	if err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return fmt.Errorf("audio: 解码音频: %w", err)
	}
	p.mu.Lock()
	p.disposeLocked()
	p.source, p.book, p.chapters, p.index = src, book, chapters, index
	p.player, p.file, p.path = ap, f, f.Name()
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
