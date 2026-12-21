package decisiontrace

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestConcurrentTerminalReconciliationAndBoundedDetails(t *testing.T) {
	trace := NewAt(time.Now(), 110, "fixture", 8)
	ctx := WithTrace(context.Background(), trace)
	const attempts = 64
	reasons := []Reason{OK, UnknownPrice, QuoteBudget, ContextCancelled}
	var wg sync.WaitGroup
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, entry := Begin(ctx, "screen", "fixture", "12", 0, true)
			entry.Mark("quoted")
			reason := reasons[i%len(reasons)]
			entry.Finish(ResultFor(reason), reason, reason == OK)
			entry.Finish(Rejected, Policy, false)
		}()
	}
	wg.Wait()
	trace.State(108, false, Incomplete)
	got := trace.Snapshot(111)
	if !got.Active || got.ObservedHead != 110 || got.LatestHead != 111 || got.AppliedState != 108 ||
		got.Total.Started != attempts || got.Total.Terminal != attempts || got.Total.Attempted != attempts ||
		got.Total.Completed != 16 || len(got.Entries) != 8 || got.Total.DetailsLost != 56 ||
		got.Total.Outcomes[Eligible] != 16 || got.Total.Outcomes[Rejected] != 16 ||
		got.Total.Outcomes[Deferred] != 16 || got.Total.Outcomes[Cancelled] != 16 {
		t.Fatalf("trace did not reconcile: %+v", got.Total)
	}
}

func TestEmptyTraceAndOverlappingSpans(t *testing.T) {
	base := time.Now().Add(-100 * time.Millisecond)
	trace := NewAt(base, 12, "fixture", 4)
	trace.Interval(0, "rpc_queue", "", base, base.Add(20*time.Millisecond))
	trace.Interval(0, "quoting", "", base.Add(20*time.Millisecond), base.Add(80*time.Millisecond))
	trace.Interval(0, "rpc_transport", "", base.Add(20*time.Millisecond), base.Add(55*time.Millisecond))
	trace.Interval(0, "rpc_transport", "", base.Add(30*time.Millisecond), base.Add(80*time.Millisecond))
	trace.Interval(0, "simulation", "", base.Add(80*time.Millisecond), base.Add(100*time.Millisecond))
	got := trace.Snapshot(12)
	if got.Active || got.Total.Attempted != 0 || got.WallNS["rpc_transport"] != 60*time.Millisecond ||
		Covered(got.Spans) != 100*time.Millisecond {
		t.Fatalf("empty or interval union telemetry mismatch: %+v", got)
	}
}

func TestReasonPrecedence(t *testing.T) {
	if got := ErrorReason(WithReason(UnknownGas, context.DeadlineExceeded), UnknownEconomics); got != Timeout {
		t.Fatal(got)
	}
	if got := ErrorReason(WithReason(UnknownPrice, errors.New("fixture")), UnknownEconomics); got != UnknownPrice {
		t.Fatal(got)
	}
}
