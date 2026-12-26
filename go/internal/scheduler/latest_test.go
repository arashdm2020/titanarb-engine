package scheduler

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestLatestStateWinsWithoutBlockQueue(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	var mu sync.Mutex
	var processed []uint64
	s := New(func(_ context.Context, trigger Trigger) {
		mu.Lock()
		processed = append(processed, trigger.Block)
		first := len(processed) == 1
		mu.Unlock()
		if first {
			close(started)
			<-release
		} else {
			close(done)
		}
	})
	go s.Run(ctx)
	s.Submit(Trigger{Block: 100})
	<-started
	s.Submit(Trigger{Block: 101})
	s.Submit(Trigger{Block: 102})
	s.Submit(Trigger{Block: 103})
	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("latest trigger was not processed")
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(processed, []uint64{100, 103}) {
		t.Fatalf("intermediate blocks were queued: %v", processed)
	}
	if s.BlocksCoalesced() != 2 || s.LatestBlock() != 103 {
		t.Fatalf("scheduler stats coalesced=%d latest=%d", s.BlocksCoalesced(), s.LatestBlock())
	}
}

func TestP05SameHeightReplacementSurvivesCoalescing(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	next := make(chan Trigger, 1)
	s := New(func(_ context.Context, trigger Trigger) {
		if trigger.Block == 9 {
			close(started)
			<-release
			return
		}
		next <- trigger
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)
	s.Submit(Trigger{Block: 9, Hash: "parent"})
	<-started
	s.Submit(Trigger{Block: 10, Hash: "original"})
	s.Submit(Trigger{Block: 10, Hash: "replacement"})
	close(release)
	if got := <-next; got.Hash != "replacement" {
		t.Fatalf("processed %s instead of the replacement", got.Hash)
	}
}

func TestEverySubmittedHeadIsDispatchedOrExplicitlyDiscarded(t *testing.T) {
	var mu sync.Mutex
	discarded := make(map[string]int)
	triggered := make(chan Trigger, 1)
	s := New(func(_ context.Context, trigger Trigger) { triggered <- trigger })
	s.SetDiscardObserver(func(_ Trigger, reason string) {
		mu.Lock()
		defer mu.Unlock()
		discarded[reason]++
	})
	var writers sync.WaitGroup
	for block := uint64(1); block <= 64; block++ {
		writers.Add(1)
		go func() { defer writers.Done(); s.Submit(Trigger{Block: block, ObservedAt: time.Now()}) }()
	}
	writers.Wait()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	defer cancel()
	select {
	case trigger := <-triggered:
		if trigger.Block != 64 || trigger.StartedAt.Before(trigger.EnqueuedAt) || trigger.EnqueuedAt.Before(trigger.ObservedAt) {
			t.Fatalf("newest trigger or timing lost: %+v", trigger)
		}
	case <-time.After(time.Second):
		t.Fatal("scheduler did not dispatch")
	}
	cancel()
	<-done
	s.Submit(Trigger{Block: 65})
	mu.Lock()
	defer mu.Unlock()
	if discarded["stale"]+discarded["superseded"] != 63 || discarded["cancelled"] != 1 {
		t.Fatalf("head accounting mismatch: %+v", discarded)
	}
}
