package cli

import (
	"context"
	"sync"
	"time"
)

// Stats is what one tool call spent on sessions, for its log line:
// time waiting for a free session, how many sessions it had to start,
// the longest idle time of a session it reused, and read retries.
// It holds no argument, result, or error text.
type Stats struct {
	mu      sync.Mutex
	wait    time.Duration
	cold    int
	idle    time.Duration
	retries int
}

// StatsSnapshot is a copy of Stats.
type StatsSnapshot struct {
	Wait    time.Duration
	Cold    int
	Idle    time.Duration
	Retries int
}

type statsKey struct{}

// WithStats returns a context whose session work is recorded in the
// returned Stats.
func WithStats(ctx context.Context) (context.Context, *Stats) {
	st := &Stats{}
	return context.WithValue(ctx, statsKey{}, st), st
}

// StatsFrom is the Stats WithStats put in ctx, or nil.
func StatsFrom(ctx context.Context) *Stats {
	st, _ := ctx.Value(statsKey{}).(*Stats)
	return st
}

// Snapshot copies the counters. A nil Stats is all zero.
func (s *Stats) Snapshot() StatsSnapshot {
	if s == nil {
		return StatsSnapshot{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return StatsSnapshot{Wait: s.wait, Cold: s.cold, Idle: s.idle, Retries: s.retries}
}

func (s *Stats) addWait(d time.Duration) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.wait += d
	s.mu.Unlock()
}

func (s *Stats) addCold() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.cold++
	s.mu.Unlock()
}

func (s *Stats) noteIdle(d time.Duration) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if d > s.idle {
		s.idle = d
	}
	s.mu.Unlock()
}

func (s *Stats) addRetry() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.retries++
	s.mu.Unlock()
}
