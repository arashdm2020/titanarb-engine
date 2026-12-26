package rpc

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/titanarb/titanarb-go/internal/decisiontrace"
)

func TestControlledRPCWaitTransportAndFailureAttribution(t *testing.T) {
	for _, trial := range []struct {
		name         string
		queue, delay time.Duration
		status       int
		reason       decisiontrace.Reason
	}{
		{"queue intervention", 80 * time.Millisecond, 5 * time.Millisecond, http.StatusOK, decisiontrace.OK},
		{"transport intervention", 0, 80 * time.Millisecond, http.StatusOK, decisiontrace.OK},
		{"rate limit", 0, 0, http.StatusTooManyRequests, decisiontrace.Quota},
		{"transport failure", 0, 0, http.StatusServiceUnavailable, decisiontrace.RPCFailure},
	} {
		t.Run(trial.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				time.Sleep(trial.delay)
				w.WriteHeader(trial.status)
				_, _ = fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":"0x12"}`)
			}))
			defer server.Close()
			client := New(server.URL, time.Second, 0, nil)
			if trial.queue > 0 {
				client.readLimiter = &rateLimiter{interval: time.Second, burst: 1, next: time.Now().Add(trial.queue)}
			}
			trace := decisiontrace.NewAt(time.Now(), 18, "fixture", 8)
			ctx := decisiontrace.WithTrace(context.Background(), trace)
			ctx, attempt := decisiontrace.Begin(ctx, "probe", "fixture", "", 0, true)
			ctx = WithRequestMetadata(ctx, "fixture", 18)
			reqStarted := time.Now()
			got, err := client.BlockNumber(ctx)
			elapsed := time.Since(reqStarted)
			reason := decisiontrace.OK
			if err != nil {
				reason = DecisionReason(err, decisiontrace.RPCFailure)
			}
			attempt.Finish(decisiontrace.ResultFor(reason), reason, reason == decisiontrace.OK)
			s := trace.Snapshot(18)
			queue, wire := s.WallNS["rpc_queue"], s.WallNS["rpc_transport"]
			residual := max(0, elapsed-decisiontrace.Covered(s.Spans))
			t.Logf("case=%s queue=%s request=%s total=%s residual=%s", trial.name, queue, wire, elapsed, residual)
			if reason != trial.reason || s.RPCRequests["fixture"] != 1 || s.RPCExchanges != 1 || s.Total.Terminal != 1 ||
				len(s.Spans) != 5 || wire < trial.delay {
				t.Fatalf("attribution reason=%s block=%d trace=%+v", reason, got, s.Total)
			}
			for _, span := range s.Spans {
				if span.Decision != attempt.ID() {
					t.Fatalf("uncorrelated span: %+v", span)
				}
			}
			if trial.queue > 0 && queue <= wire || trial.delay >= 80*time.Millisecond && wire <= queue {
				t.Fatalf("intervention did not rank the injected source: queue=%s transport=%s", queue, wire)
			}
			if (trial.queue > 0 || trial.delay >= 80*time.Millisecond) && residual > elapsed/20 {
				t.Fatalf("controlled request wall-time residual exceeds 5%%: %s of %s", residual, elapsed)
			}
		})
	}
	// Force cancellation while the limiter owns the first dispatch slot.
	client := New("http://fixture.invalid", time.Second, 0, nil)
	client.readLimiter = &rateLimiter{interval: time.Second, burst: 1, next: time.Now().Add(time.Hour)}
	trace := decisiontrace.NewAt(time.Now(), 19, "fixture", 8)
	ctx, cancel := context.WithCancel(decisiontrace.WithTrace(context.Background(), trace))
	cancel()
	_, err := client.BlockNumber(ctx)
	if got := DecisionReason(err, decisiontrace.RPCFailure); got != decisiontrace.ContextCancelled {
		t.Fatal(got)
	}
	if s := trace.Snapshot(19); len(s.Spans) != 1 || s.Spans[0].Stage != "rpc_queue" || len(s.RPCRequests) != 0 {
		t.Fatalf("cancelled request reported as transport: %+v", s)
	}
}
