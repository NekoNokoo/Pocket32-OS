package bridge

import (
	"sync"
	"time"
)

type windowsCounterQuery[T any] interface {
	collect() bool
	value() T
	close()
}

type windowsCounterSampler[T any] struct {
	open func() windowsCounterQuery[T]

	mu       sync.Mutex
	query    windowsCounterQuery[T]
	next     time.Time
	reported T
}

func (s *windowsCounterSampler[T]) sample(now time.Time) T {
	s.mu.Lock()
	defer s.mu.Unlock()

	if now.Before(s.next) {
		return s.reported
	}
	// Allow a baseline collection for PDH rate counters before reading the query.
	var unavailable T
	s.next, s.reported = now.Add(time.Second), unavailable
	hasBaseline := s.query != nil
	if !hasBaseline {
		s.query = s.open()
	}
	if s.query == nil || !s.query.collect() {
		if s.query != nil {
			s.query.close()
			s.query = nil
		}
		s.next = now.Add(10 * time.Second)
		return s.reported
	}
	if hasBaseline {
		s.reported = s.query.value()
	}
	return s.reported
}
