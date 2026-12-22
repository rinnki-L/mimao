// Package player implements the music playback state machine. Audio decoding
// is injected through the Engine interface; no native decoder is loaded until
// the first play request (lazy engine factory).
package player

import (
	"context"
	"time"
)

// Snapshot is the single state source driving UI and progress writes.
type Snapshot struct {
	Position  time.Duration
	Duration  time.Duration
	Playing   bool
	Buffering bool
	Completed bool
	Error     string
}

// Engine is the audio decoding registration interface. Implementations drive
// Snapshot updates via Subscribe (open with play:false; play() is driven by Store).
// Snapshot callbacks must be delivered outside Open/Play (asynchronously, as
// native media engines do) so Store's serialized playback operations cannot
// deadlock on completion-driven Next.
type Engine interface {
	Subscribe(func(Snapshot)) (unsubscribe func())
	Open(ctx context.Context, url string, startAt time.Duration) error
	Play(ctx context.Context) error
	Pause(ctx context.Context) error
	Seek(ctx context.Context, position time.Duration) error
	SetSpeed(ctx context.Context, speed float64) error
	SetVolume(ctx context.Context, volume float64) error
	Dispose() error
}

// Factory creates an Engine lazily on first playback.
type Factory func() Engine
