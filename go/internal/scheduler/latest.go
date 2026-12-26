// Package scheduler coalesces high-frequency chain-head triggers. It retains
// at most one pending trigger and always replaces it with the newest state.
package scheduler

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

type Trigger struct {
	Block      uint64
	Hash       string
	ObservedAt time.Time
	EnqueuedAt time.Time
	StartedAt  time.Time
	Provider   string
}

type Handler func(context.Context, Trigger)

type Latest struct {
	mu         sync.Mutex
	pending    *Trigger
	wake       chan struct{}
	handler    Handler
	coalesced  atomic.Uint64
	latest     atomic.Uint64
	latestHash string
	stopped    bool
	discard    func(Trigger, string)
}

// SetDiscardObserver is called before running the scheduler.
func (s *Latest) SetDiscardObserver(fn func(Trigger, string)) { s.discard = fn }

func (s *Latest) discarded(trigger Trigger, reason string) {
	if s.discard != nil {
		s.discard(trigger, reason)
	}
}

func New(handler Handler) *Latest {
	return &Latest{wake: make(chan struct{}, 1), handler: handler}
}

// Submit never blocks and never creates a per-block queue. If a trigger is
// already pending, it is superseded by this newer state.
func (s *Latest) Submit(trigger Trigger) {
	if trigger.ObservedAt.IsZero() {
		trigger.ObservedAt = time.Now()
	}
	trigger.EnqueuedAt = time.Now()
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		s.discarded(trigger, "cancelled")
		return
	}
	latest := s.latest.Load()
	if trigger.Block < latest || trigger.Block == latest && (trigger.Hash == "" || trigger.Hash == s.latestHash) {
		s.mu.Unlock()
		s.discarded(trigger, "stale")
		return
	}
	previous := s.pending
	if previous != nil {
		s.coalesced.Add(1)
	}
	s.latest.Store(trigger.Block)
	s.latestHash = trigger.Hash
	s.pending = &trigger
	s.mu.Unlock()
	if previous != nil {
		s.discarded(*previous, "superseded")
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Latest) Run(ctx context.Context) {
	defer func() {
		s.mu.Lock()
		s.stopped = true
		pending := s.pending
		s.pending = nil
		s.mu.Unlock()
		if pending != nil {
			s.discarded(*pending, "cancelled")
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
			for {
				if ctx.Err() != nil {
					return
				}
				trigger, ok := s.take()
				if !ok {
					break
				}
				if s.handler != nil {
					trigger.StartedAt = time.Now()
					s.handler(ctx, trigger)
				}
			}
		}
	}
}

func (s *Latest) LatestBlock() uint64     { return s.latest.Load() }
func (s *Latest) BlocksCoalesced() uint64 { return s.coalesced.Load() }

func (s *Latest) take() (Trigger, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return Trigger{}, false
	}
	trigger := *s.pending
	s.pending = nil
	return trigger, true
}
