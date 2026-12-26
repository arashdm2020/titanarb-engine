package rpc

import (
	"context"
	"errors"
	"fmt"
	"github.com/titanarb/titanarb-go/internal/metrics"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMockSuccess(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"0xa4b1"}`))
	}))
	defer s.Close()
	id, err := New(s.URL, time.Second, 0, nil).ChainID(context.Background())
	if err != nil || id != 42161 {
		t.Fatalf("id=%d err=%v", id, err)
	}
}

func TestContextCanceledIsNotProviderFailure(t *testing.T) {
	err := classify(context.Canceled)
	if providerFailure(err) {
		t.Fatal("context cancellation must not mark an RPC provider unhealthy")
	}
	if got := failureReason(err); got != "canceled" {
		t.Fatalf("reason=%s", got)
	}
	err = classify(&url.Error{Op: "Post", URL: "https://provider.example/secret", Err: context.Canceled})
	if providerFailure(err) {
		t.Fatal("wrapped URL context cancellation must not mark an RPC provider unhealthy")
	}
	if strings.Contains(err.Error(), "provider.example") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("provider URL leaked through classified error: %v", err)
	}
}

func TestFailureEventCarriesSafeRequestMetadataFields(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`provider unavailable`))
	}))
	defer server.Close()
	client := NewManaged([]ProviderConfig{{Name: "p1", HTTP: server.URL}}, time.Second, 0, nil)
	var event FailureEvent
	client.SetFailureObserver(func(observed FailureEvent) { event = observed })
	ctx := WithRequestMetadata(context.Background(), "pool_refresh", 123)
	ctx = WithRequestMetadataFields(ctx, map[string]string{
		"pool_address":      "0xpool",
		"calldata_selector": "0x3850c7bd",
		"dex":               "uniswap_v3",
	})
	var out string
	_ = client.Call(ctx, "eth_call", []any{map[string]string{"to": "0xpool", "data": "0x3850c7bd"}, "latest"}, &out)
	if event.Stage != "pool_refresh" || event.Block != 123 {
		t.Fatalf("metadata not propagated: %#v", event)
	}
	if event.Fields["pool_address"] != "0xpool" || event.Fields["calldata_selector"] != "0x3850c7bd" || event.Fields["dex"] != "uniswap_v3" {
		t.Fatalf("failure fields not propagated: %#v", event.Fields)
	}
}

func TestTimingObserverSeparatesLimiterWaitAndTransport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(5 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"0x1"}`))
	}))
	defer server.Close()
	client := NewManagedWithReadBudget([]ProviderConfig{{Name: "p1", HTTP: server.URL, TargetRPS: 1}}, 1, 2*time.Second, 0, nil)
	observer := &testTimingObserver{}
	ctx := WithTimingObserver(context.Background(), observer)
	var out string
	if err := client.Call(ctx, "eth_blockNumber", []any{}, &out); err != nil {
		t.Fatal(err)
	}
	if observer.transport <= 0 || observer.completed != 1 {
		t.Fatalf("transport timing not observed: %+v", observer)
	}
	if observer.wait < 0 {
		t.Fatalf("invalid wait timing: %+v", observer)
	}
}

type testTimingObserver struct {
	wait      time.Duration
	transport time.Duration
	completed int
}

func (o *testTimingObserver) ObserveRPCWait(wait time.Duration) {
	o.wait += wait
}

func (o *testTimingObserver) ObserveRPCTransport(elapsed time.Duration, completed bool) {
	o.transport += elapsed
	if completed {
		o.completed++
	}
}

func TestRetryBehavior(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "temporary", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"0x123"}`))
	}))
	defer s.Close()
	m := metrics.New()
	n, err := New(s.URL, time.Second, 1, m).BlockNumber(context.Background())
	if err != nil || n != 0x123 || calls.Load() != 2 || m.Snapshot().RPCErrors != 1 {
		t.Fatalf("n=%d calls=%d metrics=%+v err=%v", n, calls.Load(), m.Snapshot(), err)
	}
}
func TestMockFailure(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "bad", http.StatusBadGateway) }))
	defer s.Close()
	if _, err := New(s.URL, time.Second, 0, nil).BlockNumber(context.Background()); err == nil {
		t.Fatal("expected failure")
	}
}

func TestManagedClientSelectsPrimaryHTTP(t *testing.T) {
	s := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"result":"0x123"}`)
	client := NewManaged([]ProviderConfig{{Name: "quicknode", HTTP: s.URL}, {Name: "chainstack", HTTP: s.URL}}, time.Second, 0, nil)
	if got := client.ActiveProvider(); got != "quicknode" {
		t.Fatalf("active provider=%s", got)
	}
	if block, err := client.BlockNumber(context.Background()); err != nil || block != 0x123 {
		t.Fatalf("block=%d err=%v", block, err)
	}
}

func TestManagedClientFailoverOn429(t *testing.T) {
	primary := rpcServer(t, http.StatusTooManyRequests, `rate limited`)
	secondary := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"result":"0x456"}`)
	client := NewManaged([]ProviderConfig{{Name: "quicknode", HTTP: primary.URL}, {Name: "chainstack", HTTP: secondary.URL}}, time.Second, 1, nil)
	var event Event
	client.SetObserver(func(e Event) { event = e })
	block, err := client.BlockNumber(context.Background())
	if err != nil || block != 0x456 {
		t.Fatalf("block=%d err=%v", block, err)
	}
	if client.ActiveProvider() != "chainstack" || event.Name != "rpc_failover" || event.Reason != "rate_limit" {
		t.Fatalf("failover mismatch provider=%s event=%+v", client.ActiveProvider(), event)
	}
}

func TestManagedClientFailoverOnJSONRPCRateLimit(t *testing.T) {
	primary := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"error":{"code":-32001,"message":"You've reached the usage limit for your current plan"}}`)
	secondary := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"result":"0x456"}`)
	client := NewManaged([]ProviderConfig{{Name: "one_rpc", HTTP: primary.URL}, {Name: "arbitrum_official", HTTP: secondary.URL}}, time.Second, 1, nil)
	block, err := client.BlockNumber(context.Background())
	if err != nil || block != 0x456 {
		t.Fatalf("block=%d err=%v", block, err)
	}
	if client.ActiveProvider() != "arbitrum_official" {
		t.Fatalf("JSON-RPC rate limit did not fail over: %s", client.ActiveProvider())
	}
}

func TestManagedClientFailoverOn5xx(t *testing.T) {
	primary := rpcServer(t, http.StatusBadGateway, `bad gateway`)
	secondary := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"result":"0x789"}`)
	client := NewManaged([]ProviderConfig{{Name: "quicknode", HTTP: primary.URL}, {Name: "chainstack", HTTP: secondary.URL}}, time.Second, 1, nil)
	block, err := client.BlockNumber(context.Background())
	if err != nil || block != 0x789 || client.ActiveProvider() != "chainstack" {
		t.Fatalf("failover failed block=%d provider=%s err=%v", block, client.ActiveProvider(), err)
	}
}

func TestManagedClientDistributesHealthyReadTraffic(t *testing.T) {
	var quicknodeCalls atomic.Int32
	var chainstackCalls atomic.Int32
	quicknode := countingRPCServer(t, &quicknodeCalls, `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
	chainstack := countingRPCServer(t, &chainstackCalls, `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
	client := NewManaged([]ProviderConfig{
		{Name: "quicknode", HTTP: quicknode.URL, TargetRPS: 100},
		{Name: "chainstack", HTTP: chainstack.URL, TargetRPS: 300},
	}, time.Second, 0, nil)
	for i := 0; i < 20; i++ {
		if _, err := client.BlockNumber(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if quicknodeCalls.Load() == 0 || chainstackCalls.Load() == 0 {
		t.Fatalf("expected both providers to receive reads, quicknode=%d chainstack=%d", quicknodeCalls.Load(), chainstackCalls.Load())
	}
	if chainstackCalls.Load() <= quicknodeCalls.Load() {
		t.Fatalf("higher capacity provider was not favored, quicknode=%d chainstack=%d", quicknodeCalls.Load(), chainstackCalls.Load())
	}
}

func TestManagedClientReadTrafficSkipsUnhealthyProvider(t *testing.T) {
	var quicknodeCalls atomic.Int32
	var chainstackCalls atomic.Int32
	quicknode := rpcServer(t, http.StatusTooManyRequests, `rate limited`)
	chainstack := countingRPCServer(t, &chainstackCalls, `{"jsonrpc":"2.0","id":1,"result":"0x2"}`)
	client := NewManaged([]ProviderConfig{
		{Name: "quicknode", HTTP: quicknode.URL, TargetRPS: 100},
		{Name: "chainstack", HTTP: chainstack.URL, TargetRPS: 100},
	}, time.Second, 1, nil)
	if _, err := client.BlockNumber(context.Background()); err != nil {
		t.Fatal(err)
	}
	quicknodeCalls.Store(int32(client.Snapshots()[0].Requests))
	for i := 0; i < 3; i++ {
		if _, err := client.BlockNumber(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if got := client.Snapshots()[0].Requests; got != uint64(quicknodeCalls.Load()) {
		t.Fatalf("cooldown provider received normal reads before recovery: before=%d after=%d", quicknodeCalls.Load(), got)
	}
	if chainstackCalls.Load() < 4 {
		t.Fatalf("fallback provider did not continue reads, chainstack=%d", chainstackCalls.Load())
	}
}

func TestManagedClientDeprioritizesLaggingProvider(t *testing.T) {
	var quicknodeCalls atomic.Int32
	var chainstackCalls atomic.Int32
	quicknode := countingRPCServer(t, &quicknodeCalls, `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
	chainstack := countingRPCServer(t, &chainstackCalls, `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
	client := NewManaged([]ProviderConfig{
		{Name: "quicknode", HTTP: quicknode.URL, TargetRPS: 100, MaxBlockLag: 2},
		{Name: "chainstack", HTTP: chainstack.URL, TargetRPS: 300, MaxBlockLag: 2},
	}, time.Second, 0, nil)
	client.mu.Lock()
	client.providers[0].latestBlock = 100
	client.providers[0].latestBlockAt = time.Now()
	client.providers[1].latestBlock = 90
	client.providers[1].latestBlockAt = time.Now()
	client.mu.Unlock()
	for i := 0; i < 5; i++ {
		var out string
		if err := client.Call(context.Background(), "eth_call", []any{}, &out); err != nil {
			t.Fatal(err)
		}
	}
	if chainstackCalls.Load() != 0 {
		t.Fatalf("lagging provider received read traffic: chainstack=%d", chainstackCalls.Load())
	}
	if quicknodeCalls.Load() == 0 {
		t.Fatal("fresh provider did not receive reads")
	}
}

func TestManagedClientStaleBlockObservationDoesNotStarveProvider(t *testing.T) {
	var quicknodeCalls atomic.Int32
	var chainstackCalls atomic.Int32
	quicknode := countingRPCServer(t, &quicknodeCalls, `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
	chainstack := countingRPCServer(t, &chainstackCalls, `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
	client := NewManaged([]ProviderConfig{
		{Name: "quicknode", HTTP: quicknode.URL, TargetRPS: 100, MaxBlockLag: 2},
		{Name: "chainstack", HTTP: chainstack.URL, TargetRPS: 300, MaxBlockLag: 2},
	}, time.Second, 0, nil)
	client.mu.Lock()
	client.providers[0].latestBlock = 90
	client.providers[0].latestBlockAt = time.Now().Add(-time.Minute)
	client.providers[1].latestBlock = 100
	client.providers[1].latestBlockAt = time.Now()
	client.mu.Unlock()
	for i := 0; i < 12; i++ {
		var out string
		if err := client.Call(context.Background(), "eth_call", []any{}, &out); err != nil {
			t.Fatal(err)
		}
	}
	if quicknodeCalls.Load() == 0 {
		t.Fatal("provider with stale block observation was permanently starved")
	}
	if chainstackCalls.Load() == 0 {
		t.Fatal("fresh provider did not receive reads")
	}
}

func TestManagedClientRPCRevertDoesNotMarkProviderUnhealthy(t *testing.T) {
	primary := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"error":{"message":"execution reverted"}}`)
	secondary := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
	client := NewManaged([]ProviderConfig{{Name: "quicknode", HTTP: primary.URL}, {Name: "chainstack", HTTP: secondary.URL}}, time.Second, 1, nil)
	var raw string
	err := client.Call(context.Background(), "eth_call", []any{}, &raw)
	var rpcErr *Error
	if !errors.As(err, &rpcErr) || rpcErr.Kind != Revert {
		t.Fatalf("expected RPC error, got %T %v", err, err)
	}
	if client.ActiveProvider() != "quicknode" {
		t.Fatalf("valid RPC error caused failover to %s", client.ActiveProvider())
	}
}

func TestHTTP400PlanLimitCanFailOver(t *testing.T) {
	primary := rpcServer(t, http.StatusBadRequest, `{"jsonrpc":"2.0","id":1,"error":{"code":-32600,"message":"Free tier allows requests up to a 10 block range"}}`)
	secondary := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"result":[]}`)
	client := NewManaged([]ProviderConfig{{Name: "alchemy_1", HTTP: primary.URL}, {Name: "ankr_1", HTTP: secondary.URL}}, time.Second, 1, nil)
	var logs []map[string]any
	if err := client.Call(context.Background(), "eth_getLogs", []any{map[string]any{"fromBlock": "0x1", "toBlock": "0x20"}}, &logs); err != nil {
		t.Fatalf("plan limit did not fail over: %v", err)
	}
	if got := client.ActiveProvider(); got != "ankr_1" {
		t.Fatalf("provider=%s want ankr_1", got)
	}
}

func TestHTTP400MalformedRequestIsTerminal(t *testing.T) {
	var secondaryCalls atomic.Int32
	primary := rpcServer(t, http.StatusBadRequest, `{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"invalid params: malformed filter"}}`)
	secondary := countingRPCServer(t, &secondaryCalls, `{"jsonrpc":"2.0","id":1,"result":[]}`)
	client := NewManaged([]ProviderConfig{{Name: "alchemy_1", HTTP: primary.URL}, {Name: "ankr_1", HTTP: secondary.URL}}, time.Second, 1, nil)
	var logs []map[string]any
	err := client.Call(context.Background(), "eth_getLogs", []any{map[string]any{"fromBlock": "bad"}}, &logs)
	var rpcErr *Error
	if !errors.As(err, &rpcErr) || rpcErr.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400 error, got %T %v", err, err)
	}
	if secondaryCalls.Load() != 0 {
		t.Fatalf("malformed 400 retried on secondary %d times", secondaryCalls.Load())
	}
}

func TestManagedClientCallerContextTimeoutDoesNotFailover(t *testing.T) {
	var secondaryCalls atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"0x1"}`))
	}))
	defer primary.Close()
	secondary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondaryCalls.Add(1)
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"0x2"}`))
	}))
	defer secondary.Close()

	client := NewManaged([]ProviderConfig{{Name: "quicknode", HTTP: primary.URL}, {Name: "chainstack", HTTP: secondary.URL}}, time.Second, 1, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := client.BlockNumber(ctx); err == nil {
		t.Fatal("expected caller context timeout")
	}
	if got := client.ActiveProvider(); got != "quicknode" {
		t.Fatalf("caller context timeout caused failover to %s", got)
	}
	if secondaryCalls.Load() != 0 {
		t.Fatalf("caller context timeout retried on secondary %d times", secondaryCalls.Load())
	}
}

func TestManagedClientRateLimiter(t *testing.T) {
	s := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
	client := NewManaged([]ProviderConfig{{Name: "quicknode", HTTP: s.URL, MaxRPS: 2}}, time.Second, 0, nil)
	started := time.Now()
	for i := 0; i < 3; i++ {
		if _, err := client.BlockNumber(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(started); elapsed < 900*time.Millisecond {
		t.Fatalf("rate limiter did not enforce provider RPS: %s", elapsed)
	}
}

func TestRateLimiterConfigurableBurst(t *testing.T) {
	limiter := newRateLimiterWithBurst(2, 2)
	if delay := limiter.ReserveDelay(); delay != 0 {
		t.Fatalf("first token delayed: %s", delay)
	}
	if delay := limiter.ReserveDelay(); delay != 0 {
		t.Fatalf("second burst token delayed: %s", delay)
	}
	if delay := limiter.ReserveDelay(); delay < 400*time.Millisecond {
		t.Fatalf("burst exceeded configured capacity: %s", delay)
	}
}

func TestReadSelectionAtomicallyReservesProviderCapacity(t *testing.T) {
	client := NewManaged([]ProviderConfig{
		{Name: "quicknode", HTTP: "http://quicknode.invalid", TargetRPS: 2, Burst: 1},
		{Name: "chainstack", HTTP: "http://chainstack.invalid", TargetRPS: 4, Burst: 1},
	}, time.Second, 0, nil)
	selected := map[string]int{}
	for i := 0; i < 6; i++ {
		provider, _, _ := client.chooseReadProvider()
		selected[provider.cfg.Name]++
	}
	if selected["quicknode"] == 0 || selected["chainstack"] == 0 {
		t.Fatalf("both providers must receive reserved work: %+v", selected)
	}
	if selected["chainstack"] <= selected["quicknode"] {
		t.Fatalf("larger provider budget did not receive more reservations: %+v", selected)
	}
}

func TestRecent429PenaltySpillsReadsToHealthyProvider(t *testing.T) {
	client := NewManaged([]ProviderConfig{
		{Name: "quicknode", HTTP: "http://quicknode.invalid", TargetRPS: 10},
		{Name: "chainstack", HTTP: "http://chainstack.invalid", TargetRPS: 10},
	}, time.Second, 0, nil)
	client.providers[0].recent429Until = time.Now().Add(time.Minute)
	provider, _, _ := client.chooseReadProvider()
	if provider.cfg.Name != "chainstack" {
		t.Fatalf("recently rate-limited provider was selected: %s", provider.cfg.Name)
	}
}

func TestRateLimitCooldownIsExponentialAndBounded(t *testing.T) {
	want := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 4 * time.Minute}
	for i, expected := range want {
		if got := exponentialRateLimitCooldown(uint64(i + 1)); got != expected {
			t.Fatalf("streak=%d cooldown=%s want=%s", i+1, got, expected)
		}
	}
}

func TestDailyQuotaExhaustionUsesLongCooldown(t *testing.T) {
	primary := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"error":{"code":-32001,"message":"daily request limit reached"}}`)
	secondary := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"result":"0x2"}`)
	client := NewManaged([]ProviderConfig{{Name: "quicknode", HTTP: primary.URL}, {Name: "chainstack", HTTP: secondary.URL}}, time.Second, 1, nil)
	if _, err := client.BlockNumber(context.Background()); err != nil {
		t.Fatal(err)
	}
	quotaErr := fmt.Errorf("rpc error -32001: daily request limit reached")
	client.recordFailure(client.providers[0], quotaErr)
	client.recordFailure(client.providers[0], quotaErr)
	snapshot := client.Snapshots()[0]
	if snapshot.CooldownRemaining < 5*time.Hour {
		t.Fatalf("quota-exhausted provider cooldown too short: %s", snapshot.CooldownRemaining)
	}
}

func TestManagedClientGlobalReadLimiter(t *testing.T) {
	var quicknodeCalls atomic.Int32
	var chainstackCalls atomic.Int32
	quicknode := countingRPCServer(t, &quicknodeCalls, `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
	chainstack := countingRPCServer(t, &chainstackCalls, `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
	client := NewManagedWithReadBudget([]ProviderConfig{
		{Name: "quicknode", HTTP: quicknode.URL, TargetRPS: 100},
		{Name: "chainstack", HTTP: chainstack.URL, TargetRPS: 100},
	}, 2, time.Second, 0, nil)
	started := time.Now()
	for i := 0; i < 3; i++ {
		if _, err := client.BlockNumber(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(started); elapsed < 900*time.Millisecond {
		t.Fatalf("global read limiter did not enforce aggregate RPS: %s", elapsed)
	}
	if quicknodeCalls.Load() == 0 || chainstackCalls.Load() == 0 {
		t.Fatalf("global limiting should not force a single provider quicknode=%d chainstack=%d", quicknodeCalls.Load(), chainstackCalls.Load())
	}
}

func TestManagedClientCooldownAvoidsFlapping(t *testing.T) {
	primary := rpcServer(t, http.StatusTooManyRequests, `rate limited`)
	secondary := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"result":"0x2"}`)
	client := NewManaged([]ProviderConfig{{Name: "quicknode", HTTP: primary.URL}, {Name: "chainstack", HTTP: secondary.URL}}, time.Second, 1, nil)
	if _, err := client.BlockNumber(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := client.BlockNumber(context.Background()); err != nil {
		t.Fatal(err)
	}
	if client.ActiveProvider() != "chainstack" {
		t.Fatalf("provider flapped back to %s during cooldown", client.ActiveProvider())
	}
}

func TestManagedClientPrimaryRecoveryHysteresis(t *testing.T) {
	var primaryStatus atomic.Int32
	primaryStatus.Store(http.StatusTooManyRequests)
	var primaryCalls atomic.Int32
	var secondaryCalls atomic.Int32

	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryCalls.Add(1)
		if !strings.Contains(r.Header.Get("Content-Type"), "application/json") {
			t.Fatalf("missing JSON content type")
		}
		if primaryStatus.Load() != http.StatusOK {
			http.Error(w, "rate limited", http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"0x3"}`))
	}))
	defer primary.Close()

	secondary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondaryCalls.Add(1)
		if !strings.Contains(r.Header.Get("Content-Type"), "application/json") {
			t.Fatalf("missing JSON content type")
		}
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"0x2"}`))
	}))
	defer secondary.Close()

	client := NewManaged([]ProviderConfig{{Name: "quicknode", HTTP: primary.URL}, {Name: "chainstack", HTTP: secondary.URL}}, time.Second, 1, nil)
	if block, err := client.BlockNumber(context.Background()); err != nil || block != 0x2 {
		t.Fatalf("initial failover block=%d err=%v", block, err)
	}
	if got := client.ActiveProvider(); got != "chainstack" {
		t.Fatalf("expected fallback provider, got %s", got)
	}

	primaryStatus.Store(http.StatusOK)
	if block, err := client.BlockNumber(context.Background()); err != nil || block != 0x2 {
		t.Fatalf("hysteresis fallback block=%d err=%v", block, err)
	}
	if got := client.ActiveProvider(); got != "chainstack" {
		t.Fatalf("primary recovered too early, active=%s", got)
	}

	client.mu.Lock()
	client.lastSwitch = time.Now().Add(-3 * time.Minute)
	client.providers[0].cooldownUntil = time.Now().Add(-time.Second)
	client.providers[0].recent429Until = time.Now().Add(-time.Second)
	client.providers[0].probationUntil = time.Now().Add(-time.Second)
	client.providers[0].consecutiveFailure = 0
	client.providers[1].inflight = 10
	client.mu.Unlock()

	if block, err := client.BlockNumber(context.Background()); err != nil || block != 0x3 {
		t.Fatalf("primary recovery block=%d err=%v", block, err)
	}
	if got := client.ActiveProvider(); got != "quicknode" {
		t.Fatalf("primary did not recover after hysteresis window, active=%s", got)
	}
	if primaryCalls.Load() != 2 || secondaryCalls.Load() != 2 {
		t.Fatalf("unexpected request distribution primary=%d secondary=%d", primaryCalls.Load(), secondaryCalls.Load())
	}
}

func TestAlchemyPremiumPoolDistributesHotPathAcrossThreeEndpoints(t *testing.T) {
	counts := []*atomic.Int32{{}, {}, {}}
	servers := make([]*httptest.Server, 0, 3)
	configs := make([]ProviderConfig, 0, 3)
	for i := range counts {
		server := countingRPCServer(t, counts[i], `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
		servers = append(servers, server)
		configs = append(configs, ProviderConfig{Name: fmt.Sprintf("alchemy_%d", i+1), HTTP: server.URL, Tier: "premium", TargetRPS: 100, Burst: 1})
	}
	client := NewManaged(configs, time.Second, 0, nil)
	ctx := WithRequestClass(context.Background(), HotPath)
	for i := 0; i < 12; i++ {
		if _, err := client.BlockNumber(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for i, count := range counts {
		if count.Load() == 0 {
			t.Fatalf("alchemy endpoint %d received no hot-path reads", i+1)
		}
	}
}

func TestBackgroundTrafficUsesProviderPriorityAndSpillsWhenPremiumSaturated(t *testing.T) {
	var secondaryCalls, premiumCalls atomic.Int32
	secondary := countingRPCServer(t, &secondaryCalls, `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
	premium := countingRPCServer(t, &premiumCalls, `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
	client := NewManaged([]ProviderConfig{
		{Name: "ankr_1", HTTP: secondary.URL, Tier: "secondary", TargetRPS: 100},
		{Name: "alchemy_1", HTTP: premium.URL, Tier: "premium", TargetRPS: 100},
	}, time.Second, 0, nil)
	ctx := WithRequestClass(context.Background(), Background)
	for i := 0; i < 3; i++ {
		if _, err := client.BlockNumber(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if premiumCalls.Load() == 0 {
		t.Fatalf("background reads did not prefer premium tier: premium=%d secondary=%d", premiumCalls.Load(), secondaryCalls.Load())
	}
	saturateProvider(client.providers[1], time.Second)
	for i := 0; i < 3; i++ {
		if _, err := client.BlockNumber(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if secondaryCalls.Load() == 0 {
		t.Fatalf("saturated premium tier did not spill background reads to secondary: premium=%d secondary=%d", premiumCalls.Load(), secondaryCalls.Load())
	}
}

func TestHotPathPrefersUnsaturatedPremiumAndFallsBackWhenUnavailable(t *testing.T) {
	client := NewManaged([]ProviderConfig{
		{Name: "chainstack", HTTP: "http://cheap.invalid", Tier: "cheap", TargetRPS: 100},
		{Name: "alchemy_1", HTTP: "http://premium.invalid", Tier: "premium", TargetRPS: 1},
	}, time.Second, 0, nil)
	provider, _, _ := client.chooseReadProvider(HotPath)
	if provider.cfg.Name != "alchemy_1" {
		t.Fatalf("unsaturated premium tier was bypassed: %s", provider.cfg.Name)
	}
	client.providers[1].cooldownUntil = time.Now().Add(time.Minute)
	provider, _, _ = client.chooseReadProvider(HotPath)
	if provider.cfg.Name != "chainstack" {
		t.Fatalf("cheap fallback not selected during premium cooldown: %s", provider.cfg.Name)
	}
}

func TestAnkrSecondaryEndpointsReceiveIndependentBackgroundTraffic(t *testing.T) {
	counts := []*atomic.Int32{{}, {}}
	configs := make([]ProviderConfig, 0, 2)
	for i := range counts {
		server := countingRPCServer(t, counts[i], `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
		configs = append(configs, ProviderConfig{Name: fmt.Sprintf("ankr_%d", i+1), HTTP: server.URL, Tier: "secondary", TargetRPS: 100, Burst: 1})
	}
	client := NewManaged(configs, time.Second, 0, nil)
	ctx := WithRequestClass(context.Background(), Background)
	for i := 0; i < 8; i++ {
		if _, err := client.BlockNumber(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if counts[0].Load() == 0 || counts[1].Load() == 0 {
		t.Fatalf("Ankr endpoints were not independently used: %d/%d", counts[0].Load(), counts[1].Load())
	}
}

func TestSaturatedPremiumHotPathSpillsToHealthySecondary(t *testing.T) {
	client := NewManaged([]ProviderConfig{
		{Name: "alchemy_1", HTTP: "http://alchemy.invalid", Tier: "premium", TargetRPS: 1},
		{Name: "ankr_1", HTTP: "http://ankr.invalid", Tier: "secondary", TargetRPS: 4},
		{Name: "quicknode", HTTP: "http://quicknode.invalid", Tier: "limited", TargetRPS: 10},
		{Name: "official", HTTP: "http://official.invalid", Tier: "emergency", TargetRPS: 10},
	}, time.Second, 0, nil)
	saturateProvider(client.providers[0], time.Second)
	client.providers[1].latencyEMA = 25 * time.Millisecond
	provider, _, _ := client.chooseReadProvider(HotPath)
	if provider.cfg.Name != "ankr_1" {
		t.Fatalf("saturated premium traffic did not spill to Ankr: %s", provider.cfg.Name)
	}
	provider, _, _ = client.chooseReadProvider(Critical)
	if provider.cfg.Name != "alchemy_1" {
		t.Fatalf("critical traffic lost premium priority: %s", provider.cfg.Name)
	}
}

func TestReadProviderTierPriorityOrder(t *testing.T) {
	client := NewManaged([]ProviderConfig{
		{Name: "quicknode", HTTP: "http://quicknode.invalid", Tier: "limited", TargetRPS: 100},
		{Name: "chainstack", HTTP: "http://chainstack.invalid", Tier: "secondary", TargetRPS: 100},
		{Name: "official", HTTP: "http://official.invalid", Tier: "emergency", TargetRPS: 100},
		{Name: "alchemy_1", HTTP: "http://alchemy.invalid", Tier: "premium", TargetRPS: 100},
	}, time.Second, 0, nil)
	provider, _, _ := client.chooseReadProvider(Background)
	if provider.cfg.Name != "alchemy_1" {
		t.Fatalf("premium tier was not first priority for background reads: %s", provider.cfg.Name)
	}
	client.providers[3].cooldownUntil = time.Now().Add(time.Minute)
	provider, _, _ = client.chooseReadProvider(HotPath)
	if provider.cfg.Name != "chainstack" {
		t.Fatalf("secondary tier was not second priority after premium cooldown: %s", provider.cfg.Name)
	}
	client.providers[1].cooldownUntil = time.Now().Add(time.Minute)
	provider, _, _ = client.chooseReadProvider(Standard)
	if provider.cfg.Name != "quicknode" {
		t.Fatalf("limited tier was not third available priority before emergency: %s", provider.cfg.Name)
	}
	client.providers[0].cooldownUntil = time.Now().Add(time.Minute)
	provider, _, _ = client.chooseReadProvider(Standard)
	if provider.cfg.Name != "official" {
		t.Fatalf("emergency tier was not last fallback: %s", provider.cfg.Name)
	}
}

func saturateProvider(provider *providerState, delay time.Duration) {
	provider.limiter.mu.Lock()
	provider.limiter.next = time.Now().Add(delay)
	provider.limiter.mu.Unlock()
}

func TestProviderSnapshotTracksMethodLatencyAndHealthCounters(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(time.Millisecond)
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"0x1"}`))
	}))
	t.Cleanup(server.Close)
	client := NewManaged([]ProviderConfig{{Name: "ankr_1", HTTP: server.URL, Tier: "secondary", TargetRPS: 100}}, time.Second, 0, nil)
	var out string
	if err := client.Call(WithRequestClass(context.Background(), HotPath), "eth_call", []any{}, &out); err != nil {
		t.Fatal(err)
	}
	snapshot := client.Snapshots()[0]
	if snapshot.EthCallRequests != 1 || snapshot.QuoteRequests != 1 || snapshot.Successes != 1 || snapshot.SuccessRatePct != 100 || snapshot.LatencyP95 <= 0 {
		t.Fatalf("incomplete provider telemetry: %+v", snapshot)
	}
}

func TestPremiumAggregateBudgetPacesThreeEndpoints(t *testing.T) {
	server := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
	client := NewManagedWithBudgets([]ProviderConfig{
		{Name: "alchemy_1", HTTP: server.URL, Tier: "premium", TargetRPS: 100},
		{Name: "alchemy_2", HTTP: server.URL, Tier: "premium", TargetRPS: 100},
		{Name: "alchemy_3", HTTP: server.URL, Tier: "premium", TargetRPS: 100},
	}, 0, 2, 0, 0, time.Second, 0, nil)
	ctx := WithRequestClass(context.Background(), HotPath)
	started := time.Now()
	for i := 0; i < 3; i++ {
		if _, err := client.BlockNumber(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(started); elapsed < 900*time.Millisecond {
		t.Fatalf("aggregate premium RPS was not bounded: %s", elapsed)
	}
}

func TestProviderProbationExcludesRecoveredEndpoint(t *testing.T) {
	client := NewManaged([]ProviderConfig{
		{Name: "alchemy_1", HTTP: "http://alchemy-1.invalid", Tier: "premium", TargetRPS: 10},
		{Name: "alchemy_2", HTTP: "http://alchemy-2.invalid", Tier: "premium", TargetRPS: 10},
	}, time.Second, 0, nil)
	client.providers[0].probationUntil = time.Now().Add(time.Minute)
	provider, _, _ := client.chooseReadProvider(HotPath)
	if provider.cfg.Name != "alchemy_2" {
		t.Fatalf("probation endpoint selected while healthy peer exists: %s", provider.cfg.Name)
	}
}

func TestHotPathMinuteBudgetShedsQuotesButCriticalBypasses(t *testing.T) {
	server := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"result":"0x1"}`)
	client := NewManagedWithBudgets([]ProviderConfig{{Name: "alchemy_1", HTTP: server.URL, Tier: "premium", TargetRPS: 100}}, 0, 0, 0, 1, time.Second, 0, nil)
	var out string
	if err := client.Call(WithRequestClass(context.Background(), HotPath), "eth_call", []any{}, &out); err != nil {
		t.Fatal(err)
	}
	if err := client.Call(WithRequestClass(context.Background(), HotPath), "eth_call", []any{}, &out); err == nil || !strings.Contains(err.Error(), "hot-path minute budget") {
		t.Fatalf("second hot-path call was not shed: %v", err)
	}
	if err := client.Call(WithRequestClass(context.Background(), Critical), "eth_call", []any{}, &out); err != nil {
		t.Fatalf("critical RPC was starved by quote budget: %v", err)
	}
}

func TestManagedClientSnapshotsTrackProviderBlocks(t *testing.T) {
	s := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"result":"0xabc"}`)
	client := NewManaged([]ProviderConfig{{Name: "quicknode", HTTP: s.URL}}, time.Second, 0, nil)
	_, _ = client.BlockNumber(context.Background())
	snapshots := client.Snapshots()
	if len(snapshots) != 1 || snapshots[0].LatestBlock != 0xabc || !snapshots[0].Active {
		t.Fatalf("snapshot mismatch: %+v", snapshots)
	}
}

func TestFailureTelemetryIncludesProviderStageAndRPCDetails(t *testing.T) {
	server := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"execution reverted"}}`)
	defer server.Close()
	client := NewManaged([]ProviderConfig{{Name: "secondary-a", HTTP: server.URL, Tier: "secondary"}}, time.Second, 0, nil)
	var observed FailureEvent
	client.SetFailureObserver(func(event FailureEvent) { observed = event })
	ctx := WithRequestMetadata(WithRequestClass(context.Background(), HotPath), "quote", 123)
	var out string
	if err := client.Call(ctx, "eth_call", []any{}, &out); err == nil {
		t.Fatal("expected RPC error")
	}
	if observed.Provider != "secondary-a" || observed.Endpoint != "secondary-a" || observed.Tier != "secondary" || observed.Method != "eth_call" || observed.Stage != "quote" || observed.Block != 123 {
		t.Fatalf("incomplete failure identity: %+v", observed)
	}
	if observed.RPCCode != -32000 || observed.RPCMessage != "execution reverted" || observed.Retryable || observed.RateLimited {
		t.Fatalf("incorrect RPC classification: %+v", observed)
	}
	if got := client.Snapshots()[0].RequestsByStage["quote"]; got != 1 {
		t.Fatalf("quote stage requests = %d, want 1", got)
	}
}

func TestFailureTelemetryClassifiesHTTPRateLimit(t *testing.T) {
	server := rpcServer(t, http.StatusTooManyRequests, `{"error":"too many requests"}`)
	defer server.Close()
	client := NewManaged([]ProviderConfig{{Name: "limited", HTTP: server.URL, Tier: "limited"}}, time.Second, 0, nil)
	var observed FailureEvent
	client.SetFailureObserver(func(event FailureEvent) { observed = event })
	var out string
	_ = client.Call(WithRequestMetadata(context.Background(), "pool_refresh", 456), "eth_blockNumber", []any{}, &out)
	if observed.HTTPStatus != http.StatusTooManyRequests || !observed.Retryable || !observed.RateLimited || observed.Cooldown <= 0 {
		t.Fatalf("incorrect rate-limit telemetry: %+v", observed)
	}
}

func TestManagedClientDoesNotDuplicateTransactionBroadcast(t *testing.T) {
	var primaryCalls atomic.Int32
	var secondaryCalls atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryCalls.Add(1)
		http.Error(w, "temporary", http.StatusBadGateway)
	}))
	defer primary.Close()
	secondary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondaryCalls.Add(1)
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"0xhash"}`))
	}))
	defer secondary.Close()
	client := NewManaged([]ProviderConfig{{Name: "quicknode", HTTP: primary.URL}, {Name: "chainstack", HTTP: secondary.URL}}, time.Second, 1, nil)
	if _, err := client.SendRawTransaction(context.Background(), "0xdead"); err == nil {
		t.Fatal("expected primary broadcast failure")
	}
	if primaryCalls.Load() != 1 || secondaryCalls.Load() != 0 {
		t.Fatalf("broadcast was duplicated primary=%d secondary=%d", primaryCalls.Load(), secondaryCalls.Load())
	}
}

func rpcServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Content-Type"), "application/json") {
			t.Fatalf("missing JSON content type")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}

func countingRPCServer(t *testing.T, calls *atomic.Int32, body string) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if !strings.Contains(r.Header.Get("Content-Type"), "application/json") {
			t.Fatalf("missing JSON content type")
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}
