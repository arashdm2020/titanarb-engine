package runtimev2

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/titanarb/titanarb-go/internal/config"
)

func mockRPC(t *testing.T, chain int64) *httptest.Server {
	return mockRPCWithHash(t, chain, 100)
}

func mockRPCWithHash(t *testing.T, chain int64, hash int) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Method string `json:"method"`
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			http.Error(w, "bad", 400)
			return
		}
		var result any = "0x64"
		if q.Method == "eth_getBlockByNumber" {
			result = map[string]any{"number": "0x64", "hash": fmt.Sprintf("0x%064x", hash), "timestamp": fmt.Sprintf("0x%x", time.Now().Unix())}
		}
		if q.Method == "eth_chainId" {
			result = fmt.Sprintf("0x%x", chain)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": result})
	}))
	t.Cleanup(s.Close)
	return s
}

func TestRuntimeContextOfflineIsolationAndReload(t *testing.T) {
	a, b := mockRPC(t, 42161), mockRPC(t, 31337)
	witness := mockRPC(t, 42161)
	urls := map[string]string{"a": a.URL, "b": b.URL, "w": witness.URL, "w2": mockRPC(t, 31337).URL}
	resolve := func(ref string) (string, error) {
		u, ok := urls[ref]
		if !ok {
			return "", fmt.Errorf("unknown")
		}
		return u, nil
	}
	raw := func(chain int64, ref string) []byte {
		name := "evm-receipts-v1"
		if chain == 42161 {
			name = "arbitrum-nitro-v1"
		}
		p, err := config.ResolveChainProfile(chain, name)
		if err != nil {
			t.Fatal(err)
		}
		v, err := json.Marshal(config.RuntimeConfig{Schema: 1, WitnessRef: func() string {
			if chain == 42161 {
				return "w"
			}
			return "w2"
		}(), Chain: p, Providers: []config.ProviderProfile{{Name: "primary", SecretRef: ref, ChainID: chain, RequestsPerSecond: 100, TimeoutMillis: 1000, Enabled: true}}})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	ctx := context.Background()
	dir := t.TempDir()
	x, err := NewRuntimeContext(ctx, raw(42161, "a"), dir, "test", "token", resolve)
	if err != nil {
		t.Fatal(err)
	}
	y, err := NewRuntimeContext(ctx, raw(31337, "b"), dir, "test", "token", resolve)
	if err != nil {
		t.Fatal(err)
	}
	if x.Namespace == y.Namespace {
		t.Fatal("shared namespace")
	}
	if err = x.Update(ctx, "bad", raw(42161, "a")); err == nil {
		t.Fatal("unauthorized")
	}
	if err = x.Update(ctx, "token", raw(42161, "b")); err == nil {
		t.Fatal("wrong chain accepted")
	}
	urls["a2"] = mockRPC(t, 42161).URL
	if err = x.Update(ctx, "token", raw(42161, "a2")); err != nil {
		t.Fatal(err)
	}
	if err = x.Rollback(ctx, "token"); err != nil {
		t.Fatal(err)
	}
	if err = x.Stop("token"); err != nil || !x.Stopped() || y.Stopped() {
		t.Fatal("stop not isolated")
	}
	if id, err := y.RPC.ChainID(ctx); err != nil || id != 31337 {
		t.Fatal(id, err)
	}
}
