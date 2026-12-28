package runtimev2

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/logger"
	"github.com/titanarb/titanarb-go/internal/metrics"
	"github.com/titanarb/titanarb-go/internal/rpc"
	ws "github.com/titanarb/titanarb-go/internal/websocket"
)

func TestTrustedWitnessRejectsStaleAndFutureHeaders(t *testing.T) {
	for _, offset := range []time.Duration{-time.Hour, time.Hour, 0} {
		t.Run(offset.String(), func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var q struct {
					Method string `json:"method"`
				}
				_ = json.NewDecoder(r.Body).Decode(&q)
				var result any = "0x64"
				if q.Method == "eth_getBlockByNumber" {
					result = map[string]any{"number": "0x64", "hash": fmt.Sprintf("0x%064x", 100),
						"timestamp": fmt.Sprintf("0x%x", time.Now().Add(offset).Unix())}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": result})
			}))
			defer s.Close()
			client := rpc.NewManaged([]rpc.ProviderConfig{{Name: "witness", HTTP: s.URL, MaxRPS: 100}}, time.Second, 0, nil)
			_, err := trustedHead(context.Background(), client, 120)
			if (err == nil) != (offset == 0) {
				t.Fatalf("offset %v: %v", offset, err)
			}
		})
	}
}

func TestIndependentWitnessRejectsCanonicalDisagreement(t *testing.T) {
	primary, witness := mockRPCWithHash(t, 31337, 100), mockRPCWithHash(t, 31337, 101)
	profile, _ := config.ResolveChainProfile(31337, "evm-receipts-v1")
	raw, _ := json.Marshal(config.RuntimeConfig{Schema: 1, Chain: profile, WitnessRef: "witness",
		Providers: []config.ProviderProfile{{Name: "primary", SecretRef: "primary", ChainID: 31337,
			RequestsPerSecond: 100, TimeoutMillis: 1000, Enabled: true}}})
	resolve := func(ref string) (string, error) {
		if ref == "primary" {
			return primary.URL, nil
		}
		return witness.URL, nil
	}
	if _, err := NewRuntimeContext(context.Background(), raw, t.TempDir(), "deployment", "token", resolve); err == nil {
		t.Fatal("accepted conflicting canonical headers")
	}
}

func TestProviderConfiguredRequestTimeout(t *testing.T) {
	release := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer s.Close()
	defer close(release)
	c := rpc.NewManaged([]rpc.ProviderConfig{{Name: "slow", HTTP: s.URL, MaxRPS: 100, TimeoutMillis: 30}}, time.Second, 0, nil)
	if _, err := c.ChainID(context.Background()); err == nil {
		t.Fatal("configured provider timeout ignored")
	}
}

func socketFixture(t *testing.T, chain int64, height uint64, rejectSubscription ...bool) string {
	t.Helper()
	up := websocket.Upgrader{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			var q struct {
				ID     int    `json:"id"`
				Method string `json:"method"`
			}
			if c.ReadJSON(&q) != nil {
				return
			}
			var result any
			switch q.Method {
			case "eth_chainId":
				result = fmt.Sprintf("0x%x", chain)
			case "eth_getBlockByNumber":
				result = map[string]any{"number": fmt.Sprintf("0x%x", height), "hash": fmt.Sprintf("0x%064x", height)}
			case "eth_subscribe":
				if len(rejectSubscription) > 0 && rejectSubscription[0] {
					_ = c.WriteJSON(map[string]any{"jsonrpc": "2.0", "id": q.ID, "error": map[string]any{"code": -32601, "message": "unsupported"}})
					continue
				}
				result = "heads"
			default:
				return
			}
			if c.WriteJSON(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": result}) != nil {
				return
			}
			if q.Method == "eth_subscribe" {
				if c.WriteJSON(map[string]any{"jsonrpc": "2.0", "method": "eth_subscription", "params": map[string]any{
					"subscription": "heads", "result": map[string]any{"number": fmt.Sprintf("0x%x", height), "hash": fmt.Sprintf("0x%064x", height)}}}) != nil {
					return
				}
			}
		}
	}))
	t.Cleanup(s.Close)
	return "ws" + strings.TrimPrefix(s.URL, "http")
}

func TestReloadSocketAndScopedCancellation(t *testing.T) {
	httpRPC, witness := mockRPC(t, 42161), mockRPC(t, 42161)
	urls := map[string]string{"http": httpRPC.URL, "witness": witness.URL,
		"first": socketFixture(t, 42161, 100), "second": socketFixture(t, 42161, 100),
		"stale": socketFixture(t, 42161, 90), "wrong": socketFixture(t, 31337, 100),
		"unsupported": socketFixture(t, 42161, 100, true)}
	resolve := func(ref string) (string, error) {
		if v, ok := urls[ref]; ok {
			return v, nil
		}
		return "", fmt.Errorf("unknown reference")
	}
	chain, _ := config.ResolveChainProfile(42161, "")
	raw := func(socket string) []byte {
		b, err := json.Marshal(config.RuntimeConfig{Schema: 1, Chain: chain, WitnessRef: "witness",
			Providers: []config.ProviderProfile{{Name: socket, SecretRef: "http", WebSocketRef: socket,
				ChainID: 42161, RequestsPerSecond: 100, TimeoutMillis: 1000, Enabled: true}}})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, err := NewRuntimeContext(ctx, raw("first"), t.TempDir(), "deployment", "token", resolve)
	if err != nil {
		t.Fatal(err)
	}
	other, err := NewRuntimeContext(ctx, raw("first"), t.TempDir(), "deployment", "token", resolve)
	if err != nil {
		t.Fatal(err)
	}
	stream := ws.StartReloadable(ctx, r.WebSocketEndpoints, r.Changes(), logger.New(true, io.Discard), metrics.New(),
		func(ctx context.Context, c *websocket.Conn) error {
			return ws.CheckIdentity(ctx, c, r.Chain, r.ValidateHead)
		})
	receive := func() ws.NewBlockEvent {
		t.Helper()
		select {
		case e, ok := <-stream:
			if !ok {
				t.Fatal("stream closed")
			}
			return e
		case <-time.After(5 * time.Second):
			t.Fatal("subscription timeout")
		}
		return ws.NewBlockEvent{}
	}
	if e := receive(); e.Provider != "first" {
		t.Fatal(e)
	}
	for _, bad := range []string{"stale", "wrong", "unsupported"} {
		if err = r.Update(ctx, "token", raw(bad)); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	if err = r.Update(ctx, "token", raw("second")); err != nil {
		t.Fatal(err)
	}
	if e := receive(); e.Provider != "second" {
		t.Fatal("old subscription survived", e)
	}
	if err = r.Stop("token"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.Done():
	default:
		t.Fatal("stop not signalled")
	}
	if other.Stopped() {
		t.Fatal("unrelated runtime stopped")
	}
	cancel()
	select {
	case _, ok := <-stream:
		if ok {
			t.Fatal("unexpected event")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("subscription did not stop")
	}
}

func TestStopCancelsInFlightConfigurationProbe(t *testing.T) {
	primary, witness := mockRPC(t, 31337), mockRPC(t, 31337)
	entered := make(chan struct{})
	release := make(chan struct{})
	hung := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer hung.Close()
	defer close(release)
	resolve := func(ref string) (string, error) {
		switch ref {
		case "primary":
			return primary.URL, nil
		case "witness":
			return witness.URL, nil
		case "hung":
			return hung.URL, nil
		}
		return "", fmt.Errorf("unknown")
	}
	chain, _ := config.ResolveChainProfile(31337, "evm-receipts-v1")
	raw := func(ref string) []byte {
		b, _ := json.Marshal(config.RuntimeConfig{Schema: 1, Chain: chain, WitnessRef: "witness",
			Providers: []config.ProviderProfile{{Name: "primary", SecretRef: ref, ChainID: 31337,
				RequestsPerSecond: 100, TimeoutMillis: 1000, Enabled: true}}})
		return b
	}
	r, err := NewRuntimeContext(context.Background(), raw("primary"), t.TempDir(), "deployment", "token", resolve)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.Update(context.Background(), "token", raw("hung")) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("probe did not start")
	}
	if err = r.Stop("token"); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
		if err == nil {
			t.Fatal("cancelled update activated")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("probe survived scoped stop")
	}
}
