package runtimev2

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/market"
	"github.com/titanarb/titanarb-go/internal/registry"
)

func mockRPC(t *testing.T, chain int64) *httptest.Server {
	return mockRPCWithHash(t, chain, 100)
}

func TestMarketRegistryIsolationAndRetirement(t *testing.T) {
	addr := func(n int) string { return fmt.Sprintf("0x%040x", n) }
	servers := map[string]string{
		"a": mockRPC(t, 31337).URL, "aw": mockRPC(t, 31337).URL,
		"b": mockRPC(t, 31338).URL, "bw": mockRPC(t, 31338).URL,
	}
	resolve := func(ref string) (string, error) {
		if u, ok := servers[ref]; ok {
			return u, nil
		}
		return "", fmt.Errorf("unknown reference")
	}
	raw := func(chain int64, ref, witness string, enabled bool) []byte {
		p, err := config.ResolveChainProfile(chain, "evm-receipts-v1")
		if err != nil {
			t.Fatal(err)
		}
		m := registry.Market{Version: 1, Chain: chain, AavePool: addr(50),
			Assets: []registry.Asset{
				{Address: addr(1), Behavior: "erc20-standard-v1", Enabled: enabled, Observe: true, Route: true, Funding: true, Execution: true},
				{Address: addr(2), Behavior: "erc20-standard-v1", Enabled: true, Observe: true, Route: true, Execution: true}},
			Deployments: []registry.Deployment{{ID: "venue", Protocol: registry.UniswapV3, Factory: addr(10), Router: addr(11), Quoter: addr(12), ExecutionAdapter: addr(13), FeeTiers: []uint32{500}, Enabled: true, Discovery: true}}}
		b, err := json.Marshal(config.RuntimeConfig{Schema: 1, Chain: p, Market: &m, WitnessRef: witness,
			Providers: []config.ProviderProfile{{Name: "primary", SecretRef: ref, ChainID: chain, RequestsPerSecond: 100, TimeoutMillis: 1000, Enabled: true}}})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	ctx := context.Background()
	dir := t.TempDir()
	a, err := NewRuntimeContext(ctx, raw(31337, "a", "aw", true), dir, "market-a", "token", resolve)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewRuntimeContext(ctx, raw(31338, "b", "bw", true), dir, "market-b", "token", resolve)
	if err != nil {
		t.Fatal(err)
	}
	_, oldWork := a.MarketRevision()
	_, otherWork := b.MarketRevision()
	if err = a.Update(ctx, "token", raw(31337, "a", "aw", false)); err != nil {
		t.Fatal(err)
	}
	if oldWork.Err() == nil || otherWork.Err() != nil ||
		a.State.Observe(market.HeadObservation{Number: 1, Hash: common.Hash{1}}) ||
		!b.State.Observe(market.HeadObservation{Number: 1, Hash: common.Hash{1}}) {
		t.Fatal("registry retirement crossed chain boundary")
	}
	if err = a.Rollback(ctx, "token"); err != nil {
		t.Fatal(err)
	}
	ma, _ := a.MarketRevision()
	mb, _ := b.MarketRevision()
	if !ma.Assets[0].Enabled || !mb.Assets[0].Enabled || ma.Chain == mb.Chain {
		t.Fatal("rollback or isolation failed")
	}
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
