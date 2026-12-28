package main

import (
	"context"
	"errors"
	"sync"

	"github.com/titanarb/titanarb-go/internal/orchestration"
)

type chainWorker struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// supervisor owns worker lifetimes. Stopping waits for the old worker to
// release its journal before a replacement can start.
type supervisor struct {
	mu          sync.Mutex
	ctx         context.Context
	coordinator *orchestration.Coordinator
	entries     map[int64]bundleEntry
	workers     map[int64]*chainWorker
	run         func(context.Context, int64, bundleEntry, chan<- bool)
}

func (s *supervisor) start(id int64, hold ...bool) (<-chan bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[id]
	if !ok || s.workers[id] != nil || s.ctx.Err() != nil {
		return nil, errors.New("chain unavailable or already running")
	}
	paused := len(hold) > 0 && hold[0]
	if err := s.coordinator.Pause(id, paused); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(s.ctx)
	w := &chainWorker{cancel: cancel, done: make(chan struct{})}
	s.workers[id] = w
	ready := make(chan bool, 1)
	go func() {
		defer func() {
			cancel()
			s.mu.Lock()
			_ = s.coordinator.Pause(id, true)
			s.coordinator.UnknownExposure(id)
			delete(s.workers, id)
			close(w.done)
			s.mu.Unlock()
		}()
		s.run(ctx, id, e, ready)
	}()
	return ready, nil
}
func (s *supervisor) stop(ctx context.Context, id int64) error {
	s.mu.Lock()
	w := s.workers[id]
	if w == nil {
		s.mu.Unlock()
		return errors.New("chain not running")
	}
	_ = s.coordinator.Pause(id, true)
	w.cancel()
	s.mu.Unlock()
	select {
	case <-w.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (s *supervisor) shutdown() {
	s.mu.Lock()
	ws := make([]*chainWorker, 0, len(s.workers))
	for id, w := range s.workers {
		_ = s.coordinator.Pause(id, true)
		w.cancel()
		ws = append(ws, w)
	}
	s.mu.Unlock()
	for _, w := range ws {
		<-w.done
	}
}
