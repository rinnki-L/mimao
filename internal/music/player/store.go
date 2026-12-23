package player

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"time"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// ProgressWriteInterval is the playing-state progress throttle (10 seconds).
const ProgressWriteInterval = 10 * time.Second

// PlayMode controls automatic track selection.
type PlayMode string

const (
	PlayModeListLoop  PlayMode = "listLoop"
	PlayModeRepeatOne PlayMode = "repeatOne"
	PlayModeShuffle   PlayMode = "shuffle"
)

// Resolver resolves a playable URL set for a song.
type Resolver interface {
	ResolvePlayback(ctx context.Context, song models.Song, quality models.Quality, authorization string) (models.PlaybackSource, error)
}

// ProgressSink persists playback position (called on forced points and on the
// 10-second throttle while playing).
type ProgressSink func(song models.Song, position, duration time.Duration)

// Store is the playback state machine. All operations are serialized with opMu;
// state reads are guarded by mu.
type Store struct {
	opMu sync.Mutex
	mu   sync.Mutex

	resolver      Resolver
	engineFactory Factory
	progressSink  ProgressSink
	clock         func() time.Time
	random        *rand.Rand
	quality       models.Quality

	engine            Engine
	unsubscribe       func()
	queue             []models.Song
	index             int
	snapshot          Snapshot
	resolving         bool
	errorText         string
	lastProgressAt    time.Time
	completionWritten bool
	disposed          bool

	playMode         PlayMode
	playbackSpeed    float64
	volume           float64
	muted            bool
	volumeBeforeMute float64
}

// Options configures a Store. All hook parameters are optional.
type Options struct {
	Resolver      Resolver
	EngineFactory Factory
	ProgressSink  ProgressSink
	Clock         func() time.Time
	Random        *rand.Rand
	Quality       models.Quality
	PlayMode      PlayMode
	Speed         float64
}

func NewStore(opts Options) *Store {
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	if opts.Random == nil {
		opts.Random = rand.New(rand.NewSource(time.Now().UnixNano()))
	}
	if opts.Quality == "" {
		opts.Quality = models.QualityHigher
	}
	if opts.PlayMode == "" {
		opts.PlayMode = PlayModeListLoop
	}
	if opts.Speed <= 0 {
		opts.Speed = 1.0
	}
	return &Store{
		resolver:         opts.Resolver,
		engineFactory:    opts.EngineFactory,
		progressSink:     opts.ProgressSink,
		clock:            opts.Clock,
		random:           opts.Random,
		quality:          opts.Quality,
		index:            -1,
		playMode:         opts.PlayMode,
		playbackSpeed:    opts.Speed,
		volume:           1.0,
		volumeBeforeMute: 1.0,
	}
}

// State exposes a consistent copy of the current state.
type State struct {
	Queue         []models.Song
	Index         int
	Snapshot      Snapshot
	Resolving     bool
	Error         string
	PlayMode      PlayMode
	PlaybackSpeed float64
	Volume        float64
	Muted         bool
	CanPlay       bool
}

func (s *Store) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	queue := make([]models.Song, len(s.queue))
	copy(queue, s.queue)
	return State{
		Queue:         queue,
		Index:         s.index,
		Snapshot:      s.snapshot,
		Resolving:     s.resolving,
		Error:         s.errorText,
		PlayMode:      s.playMode,
		PlaybackSpeed: s.playbackSpeed,
		Volume:        s.volume,
		Muted:         s.muted,
		CanPlay:       s.engineFactory != nil,
	}
}

// CurrentSong returns the track at the current index, or zero value.
func (s *Store) CurrentSong() (models.Song, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.index < 0 || s.index >= len(s.queue) {
		return models.Song{}, false
	}
	return s.queue[s.index], true
}

// PlaySong resolves and starts a single song, appending it to the queue when
// not already present.
func (s *Store) PlaySong(ctx context.Context, song models.Song, startAt time.Duration) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.start(ctx, song, startAt, -1, true)
}

// PlayAt starts the track at target index.
func (s *Store) PlayAt(ctx context.Context, target int) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.Lock()
	if target < 0 || target >= len(s.queue) {
		s.mu.Unlock()
		return nil
	}
	song := s.queue[target]
	s.mu.Unlock()
	return s.start(ctx, song, 0, target, true)
}

// PlayList replaces the queue and starts at startIndex (clamped).
func (s *Store) PlayList(ctx context.Context, songs []models.Song, startIndex int, startAt time.Duration) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if len(songs) == 0 || s.disposed {
		return nil
	}
	engine, err := s.ensureEngine()
	if err != nil {
		return err
	}
	_ = engine
	s.mu.Lock()
	if s.index >= 0 && s.index < len(s.queue) {
		s.writeCurrentProgressLocked(s.snapshot.Position, s.snapshot.Duration)
	}
	s.mu.Unlock()
	target := startIndex
	if target < 0 {
		target = 0
	}
	if target >= len(songs) {
		target = len(songs) - 1
	}
	s.mu.Lock()
	copied := make([]models.Song, len(songs))
	copy(copied, songs)
	s.queue = copied
	s.index = target
	s.mu.Unlock()
	return s.start(ctx, songs[target], startAt, target, false)
}

// Toggle pauses when playing, resumes otherwise.
func (s *Store) Toggle(ctx context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.Lock()
	if s.disposed || s.index < 0 || s.index >= len(s.queue) {
		s.mu.Unlock()
		return nil
	}
	engine, err := s.ensureEngineLocked()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	playing := s.snapshot.Playing
	s.mu.Unlock()
	if playing {
		if err := engine.Pause(ctx); err != nil {
			return err
		}
		s.mu.Lock()
		s.snapshot.Playing = false
		s.writeCurrentProgressLocked(s.snapshot.Position, s.snapshot.Duration)
		s.mu.Unlock()
		return nil
	}
	if err := engine.Play(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	s.snapshot.Playing = true
	s.mu.Unlock()
	return nil
}

// SeekTo moves to an absolute position and forces a progress write.
func (s *Store) SeekTo(ctx context.Context, position time.Duration) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.seekToLocked(ctx, position)
}

func (s *Store) seekToLocked(ctx context.Context, position time.Duration) error {
	s.mu.Lock()
	if s.disposed || s.engine == nil {
		s.mu.Unlock()
		return nil
	}
	engine := s.engine
	s.mu.Unlock()
	if position < 0 {
		position = 0
	}
	if err := engine.Seek(ctx, position); err != nil {
		return err
	}
	s.mu.Lock()
	s.snapshot.Position = position
	s.writeCurrentProgressLocked(position, s.snapshot.Duration)
	s.mu.Unlock()
	return nil
}

// SeekBy moves relative to the current position, clamped to [0, duration].
func (s *Store) SeekBy(ctx context.Context, delta time.Duration) error {
	s.mu.Lock()
	target := s.snapshot.Position + delta
	duration := s.snapshot.Duration
	s.mu.Unlock()
	if duration > 0 && target > duration {
		target = duration
	}
	if target < 0 {
		target = 0
	}
	return s.SeekTo(ctx, target)
}

// Next advances to the next track. At the end of the queue listLoop does not
// wrap: playback stops and the track is marked completed.
func (s *Store) Next(ctx context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.Lock()
	if s.disposed || len(s.queue) == 0 {
		s.mu.Unlock()
		return s.stopAtEnd()
	}
	target, stop := s.nextIndexLocked()
	s.mu.Unlock()
	if stop {
		return s.stopAtEnd()
	}
	s.mu.Lock()
	song := s.queue[target]
	s.mu.Unlock()
	return s.start(ctx, song, 0, target, true)
}

// Previous steps back one track. At index 0 listLoop does not wrap: it seeks
// back to the beginning of the first track.
func (s *Store) Previous(ctx context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.Lock()
	if s.disposed || len(s.queue) == 0 {
		s.mu.Unlock()
		return nil
	}
	target := s.previousIndexLocked()
	atHead := target == s.index && s.index == 0 && s.playMode == PlayModeListLoop
	song := s.queue[target]
	s.mu.Unlock()
	if atHead {
		return s.seekToLocked(ctx, 0)
	}
	return s.start(ctx, song, 0, target, true)
}

// Retry re-resolves the current song without changing the queue.
func (s *Store) Retry(ctx context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.Lock()
	if s.index < 0 || s.index >= len(s.queue) {
		s.mu.Unlock()
		return nil
	}
	song := s.queue[s.index]
	target := s.index
	s.mu.Unlock()
	return s.start(ctx, song, 0, target, false)
}

// SetPlayMode updates the play mode.
func (s *Store) SetPlayMode(mode PlayMode) {
	s.mu.Lock()
	s.playMode = mode
	s.mu.Unlock()
}

// CyclePlayMode cycles listLoop → repeatOne → shuffle → listLoop.
func (s *Store) CyclePlayMode() {
	s.mu.Lock()
	switch s.playMode {
	case PlayModeListLoop:
		s.playMode = PlayModeRepeatOne
	case PlayModeRepeatOne:
		s.playMode = PlayModeShuffle
	default:
		s.playMode = PlayModeListLoop
	}
	s.mu.Unlock()
}

// SetPlaybackSpeed clamps speed to [0.5, 2.0].
func (s *Store) SetPlaybackSpeed(ctx context.Context, speed float64) error {
	if speed < 0.5 {
		speed = 0.5
	}
	if speed > 2.0 {
		speed = 2.0
	}
	s.mu.Lock()
	s.playbackSpeed = speed
	engine := s.engine
	s.mu.Unlock()
	if engine != nil {
		return engine.SetSpeed(ctx, speed)
	}
	return nil
}

// SetVolume clamps volume to [0,1] and clears mute when >0.
func (s *Store) SetVolume(ctx context.Context, volume float64) error {
	if volume < 0 {
		volume = 0
	}
	if volume > 1 {
		volume = 1
	}
	s.mu.Lock()
	s.volume = volume
	if volume > 0 {
		s.muted = false
	}
	engine := s.engine
	s.mu.Unlock()
	if engine != nil {
		return engine.SetVolume(ctx, volume)
	}
	return nil
}

// AdjustVolume changes volume by delta (step 0.1 for shortcuts).
func (s *Store) AdjustVolume(ctx context.Context, delta float64) error {
	s.mu.Lock()
	current := s.volume
	s.mu.Unlock()
	return s.SetVolume(ctx, current+delta)
}

// ToggleMute mutes and restores the previous volume.
func (s *Store) ToggleMute(ctx context.Context) error {
	s.mu.Lock()
	if s.muted {
		s.muted = false
		restore := s.volumeBeforeMute
		if restore <= 0 {
			restore = 1.0
		}
		s.mu.Unlock()
		return s.SetVolume(ctx, restore)
	}
	s.volumeBeforeMute = s.volume
	s.muted = true
	s.mu.Unlock()
	return s.SetVolume(ctx, 0)
}

// Dispose stops playback, writes final progress and releases the engine.
func (s *Store) Dispose() error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.Lock()
	if s.disposed {
		s.mu.Unlock()
		return nil
	}
	s.disposed = true
	s.writeCurrentProgressLocked(s.snapshot.Position, s.snapshot.Duration)
	unsubscribe := s.unsubscribe
	engine := s.engine
	s.unsubscribe = nil
	s.engine = nil
	s.snapshot.Playing = false
	s.mu.Unlock()
	if unsubscribe != nil {
		unsubscribe()
	}
	if engine != nil {
		return engine.Dispose()
	}
	return nil
}

// OnSnapshot is the engine subscription callback. Playing snapshots are
// throttled to 10 seconds; forced transitions always write progress.
func (s *Store) OnSnapshot(next Snapshot) {
	s.mu.Lock()
	if s.disposed || s.resolving {
		s.mu.Unlock()
		return
	}
	wasPlaying := s.snapshot.Playing
	s.snapshot = next
	if next.Error != "" {
		s.errorText = "播放失败：" + next.Error
	}
	if next.Completed {
		s.mu.Unlock()
		_ = s.handleCompletion()
		return
	}
	shouldWrite := false
	if next.Playing {
		if !wasPlaying {
			shouldWrite = true
		} else {
			now := s.clock()
			if s.lastProgressAt.IsZero() || now.Sub(s.lastProgressAt) >= ProgressWriteInterval {
				shouldWrite = true
			}
		}
	}
	if shouldWrite {
		s.writeCurrentProgressLocked(next.Position, next.Duration)
	}
	s.mu.Unlock()
}

func (s *Store) handleCompletion() error {
	s.mu.Lock()
	if s.completionWritten {
		s.mu.Unlock()
		return nil
	}
	s.completionWritten = true
	s.writeCurrentProgressLocked(s.snapshot.Position, s.snapshot.Duration)
	hasCurrent := s.index >= 0 && s.index < len(s.queue)
	s.mu.Unlock()
	if hasCurrent {
		return s.Next(context.Background())
	}
	return s.stopAtEnd()
}

func (s *Store) start(
	ctx context.Context,
	song models.Song,
	startAt time.Duration,
	targetIndex int,
	recordOutgoing bool,
) error {
	s.mu.Lock()
	if s.disposed {
		s.mu.Unlock()
		return nil
	}
	engine, err := s.ensureEngineLocked()
	if err != nil {
		s.errorText = "播放未配置"
		s.mu.Unlock()
		return err
	}
	if recordOutgoing && s.index >= 0 && s.index < len(s.queue) {
		s.writeCurrentProgressLocked(s.snapshot.Position, s.snapshot.Duration)
	}
	if targetIndex >= 0 {
		s.index = targetIndex
	} else {
		found := -1
		for i, item := range s.queue {
			if songKey(item) == songKey(song) {
				found = i
				break
			}
		}
		if found >= 0 {
			s.index = found
		} else {
			s.queue = append(s.queue, song)
			s.index = len(s.queue) - 1
		}
	}
	s.resolving = true
	s.errorText = ""
	s.snapshot = Snapshot{}
	s.completionWritten = false
	s.mu.Unlock()

	var playErr error
	if s.resolver == nil {
		playErr = client.NewAPIError(client.KindInput, "曲目信息不完整")
	} else {
		source, err := s.resolver.ResolvePlayback(ctx, song, s.quality, "")
		if err != nil {
			playErr = err
		} else if source.PrimaryURL() == "" {
			playErr = client.NewAPIError(client.KindBusiness, "音乐服务未返回播放地址")
		} else {
			if err := engine.Open(ctx, source.PrimaryURL(), startAt); err != nil {
				playErr = err
			} else if err := engine.Play(ctx); err != nil {
				playErr = err
			}
		}
	}
	s.mu.Lock()
	s.resolving = false
	if playErr != nil {
		s.snapshot.Playing = false
		s.errorText = playbackErrorMessage(playErr)
	} else {
		s.snapshot.Playing = true
		s.lastProgressAt = time.Time{}
	}
	s.mu.Unlock()
	return playErr
}

func (s *Store) stopAtEnd() error {
	s.mu.Lock()
	engine := s.engine
	s.mu.Unlock()
	if engine != nil {
		_ = engine.Pause(context.Background())
	}
	s.mu.Lock()
	s.snapshot.Playing = false
	s.snapshot.Completed = true
	s.completionWritten = true
	s.writeCurrentProgressLocked(s.snapshot.Position, s.snapshot.Duration)
	s.mu.Unlock()
	return nil
}

func (s *Store) nextIndexLocked() (int, bool) {
	length := len(s.queue)
	switch s.playMode {
	case PlayModeRepeatOne:
		if s.index < 0 {
			return 0, false
		}
		return s.index, false
	case PlayModeShuffle:
		if length <= 1 {
			if s.index < 0 {
				return 0, false
			}
			return s.index, false
		}
		candidate := s.random.Intn(length)
		if candidate == s.index {
			candidate = (candidate + 1) % length
		}
		return candidate, false
	default: // listLoop: no wrap at tail
		if s.index < 0 {
			return 0, false
		}
		if s.index+1 >= length {
			return s.index, true
		}
		return s.index + 1, false
	}
}

func (s *Store) previousIndexLocked() int {
	length := len(s.queue)
	switch s.playMode {
	case PlayModeRepeatOne:
		if s.index < 0 {
			return 0
		}
		return s.index
	case PlayModeShuffle:
		if length <= 1 {
			if s.index < 0 {
				return 0
			}
			return s.index
		}
		candidate := s.random.Intn(length)
		if candidate == s.index {
			candidate = (candidate + 1) % length
		}
		return candidate
	default: // listLoop: no wrap at head
		if s.index <= 0 {
			return 0
		}
		return s.index - 1
	}
}

func (s *Store) writeCurrentProgressLocked(position, duration time.Duration) {
	if s.progressSink == nil || s.disposed || s.index < 0 || s.index >= len(s.queue) {
		return
	}
	s.lastProgressAt = s.clock()
	s.progressSink(s.queue[s.index], position, duration)
}

func (s *Store) ensureEngine() (Engine, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ensureEngineLocked()
}

func (s *Store) ensureEngineLocked() (Engine, error) {
	if s.engine != nil {
		return s.engine, nil
	}
	if s.engineFactory == nil {
		return nil, fmt.Errorf("播放未配置")
	}
	engine := s.engineFactory()
	s.engine = engine
	s.unsubscribe = engine.Subscribe(s.OnSnapshot)
	_ = engine.SetSpeed(context.Background(), s.playbackSpeed)
	return engine, nil
}

func songKey(song models.Song) string {
	if song.ID != "" {
		return song.ID
	}
	return song.Hash
}

// playbackErrorMessage maps an APIError kind to a user-facing message.
func playbackErrorMessage(err error) string {
	if apiErr, ok := client.AsAPIError(err); ok {
		switch apiErr.Kind {
		case client.KindAuthentication:
			return "请先登录酷狗账号后播放"
		case client.KindBusiness:
			code := "未知"
			if apiErr.Code != nil {
				code = fmt.Sprint(*apiErr.Code)
			}
			return "该曲目暂不可播（错误码 " + code + "）"
		case client.KindInput:
			return "曲目信息不完整"
		case client.KindHTTP:
			return "网络错误，请稍后重试"
		case client.KindDecode:
			return "音乐服务响应异常，请稍后重试"
		default:
			return "播放失败：" + apiErr.Message
		}
	}
	message := err.Error()
	if strings.Contains(message, "播放未配置") {
		return "播放未配置"
	}
	return "播放失败：" + message
}
