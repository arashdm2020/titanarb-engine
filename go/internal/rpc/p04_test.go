package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
)

func TestEstimateRevertIsTerminalAcrossWrapping(t *testing.T) {
	primary := rpcServer(t, http.StatusOK, `{"jsonrpc":"2.0","id":1,"error":{"code":3,"message":"execution reverted","data":"0x12345678"}}`)
	var second atomic.Int32
	backup := countingRPCServer(t, &second, `{"jsonrpc":"2.0","id":1,"result":"0x5208"}`)
	c := NewManaged([]ProviderConfig{{Name: "primary", HTTP: primary.URL}, {Name: "backup", HTTP: backup.URL}}, time.Second, 2, nil)
	n, err := c.EstimateGas(context.Background(), CallMessage{Data: "0xabcdef00"})
	wrapped := fmt.Errorf("screening estimate: %w", err)
	var remote *Error
	if err == nil || n != 0 || !errors.As(wrapped, &remote) || remote.RPCCode != 3 || string(remote.RPCData) != `"0x12345678"` ||
		DecisionReason(wrapped, decisiontrace.UnknownGas) != decisiontrace.Reason("SIM_REVERT") || second.Load() != 0 || c.Snapshots()[0].Failures != 0 {
		t.Fatalf("revert estimate=%d reason=%s backup=%d err=%v", n, DecisionReason(wrapped, decisiontrace.UnknownGas), second.Load(), err)
	}
}

func TestP04FailureClasses(t *testing.T) {
	for _, trial := range []struct {
		name   string
		status int
		body   string
		reason decisiontrace.Reason
	}{
		{"application", 200, `{"id":1,"error":{"code":-32602,"message":"invalid params"}}`, decisiontrace.RPCApplication},
		{"unsupported selector", 200, `{"id":1,"error":{"code":-32602,"message":"cannot unmarshal object into Go value of type string"}}`, decisiontrace.RPCUnsupported},
		{"unsupported method", 200, `{"id":1,"error":{"code":-32601,"message":"method not found"}}`, decisiontrace.RPCUnsupported},
		{"quota", 429, `{"id":1,"error":{"code":429,"message":"quota exhausted"}}`, decisiontrace.Quota},
		{"wrong id", 200, `{"id":9,"result":"0x1"}`, decisiontrace.RPCInconsistent},
		{"missing result", 200, `{"id":1}`, decisiontrace.RPCInconsistent},
		{"null scalar", 200, `{"id":1,"result":null}`, decisiontrace.RPCInconsistent},
		{"server error", 503, ``, decisiontrace.RPCFailure},
	} {
		t.Run(trial.name, func(t *testing.T) {
			server := rpcServer(t, trial.status, trial.body)
			client := New(server.URL, time.Second, 0, nil)
			got, err := client.BlockNumber(context.Background())
			if got != 0 || err == nil || DecisionReason(err, "") != trial.reason {
				t.Fatalf("got %d, %s: %v", got, DecisionReason(err, ""), err)
			}
		})
	}
}

func TestP04TransportInterruptionAndClientTimeout(t *testing.T) {
	for _, trial := range []struct {
		name   string
		reason decisiontrace.Reason
	}{
		{"disconnect", decisiontrace.RPCFailure},
		{"client timeout", decisiontrace.Timeout},
	} {
		t.Run(trial.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if trial.name == "client timeout" {
					_, _ = io.Copy(io.Discard, r.Body)
					<-r.Context().Done()
					return
				}
				conn, _, err := w.(http.Hijacker).Hijack()
				if err == nil {
					_ = conn.Close()
				}
			}))
			defer server.Close()
			got, err := New(server.URL, 200*time.Millisecond, 0, nil).BlockNumber(context.Background())
			if got != 0 || DecisionReason(err, "") != trial.reason {
				t.Fatalf("block=%d reason=%s err=%v", got, DecisionReason(err, ""), err)
			}
		})
	}
}

func TestP04PinnedUnsupportedRoutesOnlyToCanonicalBackup(t *testing.T) {
	var counters [2]atomic.Int32
	servers := make([]*httptest.Server, 2)
	for i := range servers {
		servers[i] = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Method string
				Params []json.RawMessage
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Method == "eth_chainId" {
				fmt.Fprint(w, `{"id":1,"result":"0x1"}`)
				return
			}
			counters[i].Add(1)
			if len(req.Params) != 2 || !json.Valid(req.Params[1]) || string(req.Params[1])[0] != '{' {
				http.Error(w, "unpinned read", 500)
				return
			}
			if i == 0 {
				fmt.Fprint(w, `{"id":1,"error":{"code":-32602,"message":"cannot unmarshal object into Go value of type string"}}`)
				return
			}
			fmt.Fprint(w, `{"id":1,"result":"0x12"}`)
		}))
		defer servers[i].Close()
	}
	c := NewManaged([]ProviderConfig{{Name: "first", HTTP: servers[0].URL}, {Name: "backup", HTTP: servers[1].URL}}, time.Second, 1, nil)
	for i := 0; i < 2; i++ {
		got, err := c.EthCallPinned(context.Background(), 1, common.HexToHash("0x1"), map[string]string{"data": "0xab"})
		if got != "0x12" || err != nil {
			t.Fatalf("value=%q err=%v", got, err)
		}
	}
	s := c.Snapshots()
	if counters[0].Load() != 1 || counters[1].Load() != 2 || s[0].Failures != 0 || s[0].Capabilities["eth_call:hash_canonical"] != Unsupported {
		t.Fatalf("capability routing: %+v", s)
	}
}

func TestP04SharedQuotaAndReserve(t *testing.T) {
	a := rpcServer(t, 200, `{"id":1,"result":"0x1"}`)
	b := rpcServer(t, 200, `{"id":1,"result":"0x1"}`)
	c := NewManaged([]ProviderConfig{
		{Name: "a", HTTP: a.URL, QuotaGroup: "account", GroupItemsPerMinute: 3, GroupCriticalReserve: 1},
		{Name: "b", HTTP: b.URL, QuotaGroup: "account"},
	}, time.Second, 2, nil)
	ctx := context.Background()
	if _, err := c.BlockNumber(ctx); err != nil {
		t.Fatal(err)
	}
	// Force the second read onto the peer. Selection normally considers
	// measured latency, so two consecutive reads need not use both peers.
	c.mu.Lock()
	c.providers[0].cooldownUntil = time.Now().Add(time.Minute)
	c.mu.Unlock()
	if _, err := c.BlockNumber(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.BlockNumber(ctx); DecisionReason(err, "") != decisiontrace.Quota {
		t.Fatal(err)
	}
	if _, err := c.BlockNumber(WithRequestClass(ctx, Critical)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.BlockNumber(WithRequestClass(ctx, Critical)); DecisionReason(err, "") != decisiontrace.Quota {
		t.Fatal(err)
	}
	s := c.Snapshots()
	if s[0].Requests+s[1].Requests != 3 || s[0].Requests == 0 || s[1].Requests == 0 {
		t.Fatalf("shared quota did not cover both endpoints: %+v", s)
	}
}

func TestP04RetryAfterRecoveryAndBound(t *testing.T) {
	var requests atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(429)
	}))
	defer primary.Close()
	backup := rpcServer(t, 503, "")
	c := NewManaged([]ProviderConfig{{Name: "a", HTTP: primary.URL}, {Name: "b", HTTP: backup.URL}}, time.Second, 1, nil)
	_, err := c.BlockNumber(context.Background())
	s := c.Snapshots()
	if err == nil || requests.Load() != 1 || s[1].Requests != 1 || s[0].CooldownRemaining < 80*time.Second {
		t.Fatalf("retry count/cooldown: %v %+v", err, s)
	}
}

func TestP04CanonicalChecks(t *testing.T) {
	hash := common.HexToHash("0x01")
	for _, trial := range []struct {
		name, chain, reply string
		reason             decisiontrace.Reason
	}{
		{"different EVM chain", "0x2", `"0x"`, decisiontrace.RPCInconsistent},
		{"wrong canonical hash", "0x1", `{"number":"0x10","hash":"0x02"}`, decisiontrace.RPCInconsistent},
	} {
		t.Run(trial.name, func(t *testing.T) {
			var state atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Method string }
				_ = json.NewDecoder(r.Body).Decode(&req)
				if req.Method == "eth_chainId" {
					fmt.Fprintf(w, `{"id":1,"result":%q}`, trial.chain)
					return
				}
				state.Add(1)
				fmt.Fprintf(w, `{"id":1,"result":%s}`, trial.reply)
			}))
			defer server.Close()
			c := New(server.URL, time.Second, 1, nil)
			_, err := c.VerifyCanonicalBlock(context.Background(), 1, 16, hash)
			if DecisionReason(err, "") != trial.reason || (trial.chain == "0x2" && state.Load() != 0) {
				t.Fatalf("canonical result: %v (state requests %d)", err, state.Load())
			}
		})
	}
}

func TestP04PinnedIdentityCapacityAndCancellation(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Method string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Method == "eth_chainId" {
			fmt.Fprint(w, `{"id":1,"result":"0x1"}`)
			return
		}
		calls.Add(1)
		<-r.Context().Done()
	}))
	defer server.Close()
	c := New(server.URL, 2*time.Second, 0, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, b := common.HexToHash("0x1"), common.HexToHash("0x2")
	done := make(chan error, 4)
	for _, spec := range []struct {
		hash common.Hash
		from string
	}{
		{a, "0x1"}, {a, "0x1"}, {b, "0x1"}, {a, "0x2"},
	} {
		go func() {
			_, err := c.EthCallPinned(ctx, 1, spec.hash, map[string]string{"data": "0xab", "from": spec.from})
			done <- err
		}()
	}
	deadline := time.Now().Add(time.Second)
	for {
		c.mu.Lock()
		keys, waiters := len(c.flights), 0
		for _, f := range c.flights {
			waiters += f.waiters
		}
		c.mu.Unlock()
		if keys == 3 && waiters == 4 && calls.Load() == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("keys=%d waiters=%d calls=%d", keys, waiters, calls.Load())
		}
		time.Sleep(time.Millisecond)
	}
	for i := 0; i < cap(c.readSlots)-3; i++ {
		c.readSlots <- struct{}{}
	}
	if _, err := c.BlockNumber(ctx); DecisionReason(err, "") != decisiontrace.Quota {
		t.Fatal(err)
	}
	cancel()
	for i := 0; i < 4; i++ {
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.flights) != 0 {
		t.Fatal("cancelled flights retained")
	}
}
