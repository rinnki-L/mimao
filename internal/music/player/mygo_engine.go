package player

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
	// Decoder registrations: importing for their side effect lets MyGo decode
	// the formats Kugou serves (mp3 / flac / aac / mp4 / vorbis).
	_ "github.com/egoist/mygo/audio/aac"
	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/mp4"
	_ "github.com/egoist/mygo/audio/vorbis"
)

// mygoEngine plays a resolved song URL through MyGo's own audio package: it
// downloads the track to a temporary file, streams it, and publishes snapshots.
type mygoEngine struct {
	client *http.Client

	mu      sync.Mutex
	player  *audio.Player
	file    *os.File
	path    string
	subs    map[int]func(Snapshot)
	nextSub int
	stop    chan struct{}
	done    chan struct{}
}

// NewMyGoEngineFactory returns a player.Factory backed by MyGo audio. It loads
// no decoder until the first Open, matching the lazy-engine contract.
func NewMyGoEngineFactory(client *http.Client) Factory {
	if client == nil {
		client = http.DefaultClient
	}
	return func() Engine {
		return &mygoEngine{client: client, subs: map[int]func(Snapshot){}}
	}
}

func (e *mygoEngine) Subscribe(fn func(Snapshot)) func() {
	e.mu.Lock()
	defer e.mu.Unlock()
	id := e.nextSub
	e.nextSub++
	e.subs[id] = fn
	return func() {
		e.mu.Lock()
		delete(e.subs, id)
		e.mu.Unlock()
	}
}

func (e *mygoEngine) snapshotLocked() Snapshot {
	if e.player == nil {
		return Snapshot{}
	}
	return Snapshot{
		Position: e.player.Position(),
		Duration: e.player.Duration(),
		Playing:  e.player.Playing(),
	}
}

func (e *mygoEngine) publish(s Snapshot) {
	e.mu.Lock()
	subs := make([]func(Snapshot), 0, len(e.subs))
	for _, fn := range e.subs {
		subs = append(subs, fn)
	}
	e.mu.Unlock()
	for _, fn := range subs {
		fn(s)
	}
}

func (e *mygoEngine) Open(ctx context.Context, url string, startAt time.Duration) error {
	if url == "" {
		return fmt.Errorf("player: empty media url")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return fmt.Errorf("player: fetch media: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("player: fetch media: HTTP %d", resp.StatusCode)
	}
	f, err := os.CreateTemp("", "mimao-track-*")
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return fmt.Errorf("player: write media: %w", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return err
	}
	p, err := audio.OpenStream(f)
	if err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return fmt.Errorf("player: open audio: %w", err)
	}

	e.mu.Lock()
	e.disposeLocked()
	e.player = p
	e.file = f
	e.path = f.Name()
	vol := 1.0
	p.SetVolume(vol)
	e.mu.Unlock()

	if startAt > 0 {
		p.Seek(startAt)
	}
	p.OnEnd(func() {
		s := e.currentSnapshot()
		s.Position = s.Duration
		s.Playing = false
		s.Completed = true
		e.publish(s)
	})
	e.startTicker()
	return nil
}

func (e *mygoEngine) currentSnapshot() Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.snapshotLocked()
}

func (e *mygoEngine) startTicker() {
	e.mu.Lock()
	if e.stop != nil {
		close(e.stop)
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	e.stop, e.done = stop, done
	e.mu.Unlock()
	go func() {
		defer close(done)
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				e.publish(e.currentSnapshot())
			}
		}
	}()
}

func (e *mygoEngine) Play(ctx context.Context) error {
	e.mu.Lock()
	p := e.player
	e.mu.Unlock()
	if p == nil {
		return fmt.Errorf("player: nothing open")
	}
	p.Play()
	return nil
}

func (e *mygoEngine) Pause(ctx context.Context) error {
	e.mu.Lock()
	p := e.player
	e.mu.Unlock()
	if p == nil {
		return nil
	}
	p.Pause()
	return nil
}

func (e *mygoEngine) Seek(ctx context.Context, position time.Duration) error {
	e.mu.Lock()
	p := e.player
	e.mu.Unlock()
	if p == nil {
		return fmt.Errorf("player: nothing open")
	}
	p.Seek(position)
	return nil
}

func (e *mygoEngine) SetSpeed(ctx context.Context, speed float64) error {
	e.mu.Lock()
	p := e.player
	e.mu.Unlock()
	if p == nil || speed <= 0 {
		return nil
	}
	p.SetSpeed(speed)
	return nil
}

func (e *mygoEngine) SetVolume(ctx context.Context, volume float64) error {
	e.mu.Lock()
	p := e.player
	e.mu.Unlock()
	if p == nil {
		return nil
	}
	if volume < 0 {
		volume = 0
	}
	if volume > 1 {
		volume = 1
	}
	p.SetVolume(volume)
	return nil
}

func (e *mygoEngine) Dispose() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.disposeLocked()
	return nil
}

func (e *mygoEngine) disposeLocked() {
	if e.stop != nil {
		close(e.stop)
		e.stop = nil
	}
	if e.player != nil {
		e.player.Close()
		e.player = nil
	}
	if e.file != nil {
		_ = e.file.Close()
		e.file = nil
	}
	if e.path != "" {
		_ = os.Remove(e.path)
		e.path = ""
	}
}
