package search

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/rinnki-L/mimao/internal/novel/engine"
	"github.com/rinnki-L/mimao/internal/novel/models"
	"github.com/rinnki-L/mimao/internal/novel/source"
)

type SourceState struct {
	Source         source.BookSource
	Books          []models.Summary
	Page           int
	Loading        bool
	Error          string
	Exhausted      bool
	LastDurationMS int64
}

func (s *SourceState) HasResult() bool { return len(s.Books) > 0 }
func (s *SourceState) Failed() bool    { return s.Error != "" }

// Session runs cross-source searches with bounded concurrency, per-source
// timeout, paging, single-source retry and cancellation.
type Session struct {
	Engine        engine.NovelOnlineEngine
	Concurrency   int
	SourceTimeout time.Duration
	OnChanged     func()

	mu        sync.Mutex
	states    []*SourceState
	keyword   string
	token     uint64
	running   bool
	cancelled bool
}

func NewSession(e engine.NovelOnlineEngine) *Session {
	return &Session{Engine: e, Concurrency: 6, SourceTimeout: 15 * time.Second}
}

func (s *Session) States() []*SourceState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*SourceState(nil), s.states...)
}

func (s *Session) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

func (s *Session) Cancelled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancelled
}

func (s *Session) Keyword() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keyword
}

func (s *Session) Hits() []Hit {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Hit
	for _, st := range s.states {
		for _, b := range st.Books {
			out = append(out, Hit{Source: st.Source, Book: b, Page: st.Page})
		}
	}
	return out
}

func (s *Session) Merged(mode SortMode) []MergedBook {
	s.mu.Lock()
	kw := s.keyword
	s.mu.Unlock()
	return MergeHits(s.Hits(), mode, kw)
}

func (s *Session) FailedStates() []*SourceState {
	var out []*SourceState
	for _, st := range s.States() {
		if st.Failed() {
			out = append(out, st)
		}
	}
	return out
}

func (s *Session) CanLoadMore() bool {
	for _, st := range s.States() {
		if !st.Exhausted && !st.Failed() {
			return true
		}
	}
	return false
}

func (s *Session) Cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelled = true
	s.token++
	s.running = false
}

func (s *Session) Start(sources []source.BookSource, keyword string) error {
	s.mu.Lock()
	token := s.token + 1
	s.token = token
	s.keyword = keyword
	s.cancelled = false
	s.states = make([]*SourceState, 0, len(sources))
	for _, src := range sources {
		s.states = append(s.states, &SourceState{Source: src})
	}
	s.running = true
	states := append([]*SourceState(nil), s.states...)
	s.mu.Unlock()
	s.notify()
	err := s.runPages(token, 1, states)
	s.mu.Lock()
	if token == s.token {
		s.running = false
	}
	s.mu.Unlock()
	s.notify()
	return err
}

func (s *Session) LoadMore() error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil
	}
	token := s.token
	var targets []*SourceState
	for _, st := range s.states {
		if !st.Exhausted && !st.Failed() {
			targets = append(targets, st)
		}
	}
	if len(targets) == 0 {
		s.mu.Unlock()
		return nil
	}
	s.running = true
	s.mu.Unlock()
	s.notify()
	err := s.runPages(token, 0, targets)
	s.mu.Lock()
	if token == s.token {
		s.running = false
	}
	s.mu.Unlock()
	s.notify()
	return err
}

func (s *Session) RetrySource(key string) error {
	var target *SourceState
	for _, st := range s.States() {
		if st.Source.Key == key {
			target = st
			break
		}
	}
	if target == nil {
		return nil
	}
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil
	}
	token := s.token
	target.Error = ""
	target.Exhausted = false
	target.Page = 0
	target.Books = nil
	s.running = true
	s.mu.Unlock()
	s.notify()
	err := s.runPages(token, 1, []*SourceState{target})
	s.mu.Lock()
	if token == s.token {
		s.running = false
	}
	s.mu.Unlock()
	s.notify()
	return err
}

func (s *Session) RetryFailed() error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil
	}
	token := s.token
	var targets []*SourceState
	for _, st := range s.states {
		if st.Failed() {
			st.Error = ""
			st.Exhausted = false
			st.Page = 0
			st.Books = nil
			targets = append(targets, st)
		}
	}
	if len(targets) == 0 {
		s.mu.Unlock()
		return nil
	}
	s.running = true
	s.mu.Unlock()
	s.notify()
	err := s.runPages(token, 1, targets)
	s.mu.Lock()
	if token == s.token {
		s.running = false
	}
	s.mu.Unlock()
	s.notify()
	return err
}

func (s *Session) runPages(token uint64, fixedPage int, states []*SourceState) error {
	concurrency := s.Concurrency
	if concurrency <= 0 {
		concurrency = 6
	}
	if concurrency > len(states) {
		concurrency = len(states)
	}
	queue := append([]*SourceState(nil), states...)
	var qmu sync.Mutex
	var firstErr error
	var wg sync.WaitGroup
	worker := func() {
		defer wg.Done()
		for {
			qmu.Lock()
			if len(queue) == 0 {
				qmu.Unlock()
				return
			}
			st := queue[0]
			queue = queue[1:]
			qmu.Unlock()

			s.mu.Lock()
			if token != s.token {
				s.mu.Unlock()
				return
			}
			kw := s.keyword
			st.Loading = true
			s.mu.Unlock()
			s.notify()

			targetPage := fixedPage
			if targetPage == 0 {
				s.mu.Lock()
				targetPage = st.Page + 1
				s.mu.Unlock()
			}
			start := time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), s.timeout())
			books, err := s.Engine.SearchSource(ctx, st.Source, kw, targetPage)
			elapsed := time.Since(start).Milliseconds()
			cancel()

			s.mu.Lock()
			if token != s.token {
				s.mu.Unlock()
				return
			}
			st.Loading = false
			st.LastDurationMS = elapsed
			if err != nil {
				st.Error = readableError(err)
			} else {
				known := make(map[string]bool, len(st.Books))
				for _, b := range st.Books {
					known[b.BookURL] = true
				}
				var fresh []models.Summary
				for _, b := range books {
					if b.Type == 0 && !known[b.BookURL] {
						known[b.BookURL] = true
						fresh = append(fresh, b)
					}
				}
				st.Page = targetPage
				st.Error = ""
				st.Books = append(st.Books, fresh...)
				st.Exhausted = len(books) == 0 || len(fresh) == 0
			}
			s.mu.Unlock()
			s.notify()
		}
	}
	wg.Add(concurrency)
	for i := 0; i < concurrency; i++ {
		go worker()
	}
	wg.Wait()
	return firstErr
}

func (s *Session) timeout() time.Duration {
	if s.SourceTimeout > 0 {
		return s.SourceTimeout
	}
	return 15 * time.Second
}

func readableError(err error) string {
	if err == nil {
		return ""
	}
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return "超时"
	}
	text := strings.TrimSpace(err.Error())
	if text == "" {
		return "未知错误"
	}
	return text
}

func (s *Session) notify() {
	s.mu.Lock()
	cancelled := s.cancelled
	s.mu.Unlock()
	if !cancelled && s.OnChanged != nil {
		s.OnChanged()
	}
}
