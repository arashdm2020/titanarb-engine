package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/registry"
)

func TestDaemonMarketRegistryUpdateRollback(t *testing.T) {
	addr := func(n int) string { return fmt.Sprintf("0x%040x", n) }
	calls := make(chan string, 128)
	server := func() *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var q struct {
				Method string              `json:"method"`
				ID     json.RawMessage     `json:"id"`
				Params []map[string]string `json:"-"`
			}
			var raw struct {
				Method string            `json:"method"`
				ID     json.RawMessage   `json:"id"`
				Params []json.RawMessage `json:"params"`
			}
			if json.NewDecoder(r.Body).Decode(&raw) != nil {
				http.Error(w, "bad", 400)
				return
			}
			q.Method, q.ID = raw.Method, raw.ID
			var result any = "0x64"
			switch q.Method {
			case "eth_chainId":
				result = "0x7a69"
			case "eth_getBlockByNumber":
				result = map[string]any{"number": "0x64", "hash": fmt.Sprintf("0x%064x", 100), "timestamp": fmt.Sprintf("0x%x", time.Now().Unix())}
			case "eth_call":
				var call map[string]string
				if len(raw.Params) > 0 {
					_ = json.Unmarshal(raw.Params[0], &call)
				}
				select {
				case calls <- strings.ToLower(call["to"]) + ":" + strings.ToLower(call["data"]):
				default:
				}
				result = fmt.Sprintf("0x%064x", 0)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": result})
		}))
		t.Cleanup(s.Close)
		return s
	}
	primary, witness := server(), server()
	t.Setenv("REG_TEST_RPC", primary.URL)
	t.Setenv("REG_TEST_WITNESS", witness.URL)
	t.Setenv("REG_TEST_TOKEN", "fixture")
	chain, _ := config.ResolveChainProfile(31337, "evm-receipts-v1")
	m := registry.Market{Version: 1, Chain: 31337, AavePool: addr(40),
		Assets: []registry.Asset{{Address: addr(1), Symbol: "same", Decimals: 6, Behavior: "erc20-standard-v1", Enabled: true, Observe: true, Route: true, Funding: true, Execution: true},
			{Address: addr(2), Symbol: "same", Decimals: 18, Behavior: "erc20-standard-v1", Enabled: true, Observe: true, Route: true, Execution: true}},
		Deployments: []registry.Deployment{{ID: "first", Protocol: registry.UniswapV3, Factory: addr(10), Router: addr(11), Quoter: addr(12), ExecutionAdapter: addr(13), FeeTiers: []uint32{500}, Enabled: true, Discovery: true}}}
	profile := config.RuntimeConfig{Schema: 1, Chain: chain, WitnessRef: "env:REG_TEST_WITNESS", Market: &m,
		Providers: []config.ProviderProfile{{Name: "primary", SecretRef: "env:REG_TEST_RPC", ChainID: 31337, RequestsPerSecond: 100, TimeoutMillis: 1000, Enabled: true}}}
	dir := t.TempDir()
	write := func(name string, v any) string {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		if err = os.WriteFile(p, b, 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	path := write("profile.json", profile)
	bundle := write("bundle.json", []bundleEntry{{Profile: path, Market: filepath.Join("..", "..", "..", "config", "arbitrum.json"),
		Directory: filepath.Join(dir, "state"), Executor: addr(50), ControlTokenRef: "env:REG_TEST_TOKEN"}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in, send := io.Pipe()
	read, out := io.Pipe()
	defer in.Close()
	defer send.Close()
	defer read.Close()
	defer out.Close()
	done := make(chan error, 1)
	go func() { done <- runRuntimeBundleControlled(ctx, bundle, in, out) }()
	waitCall := func(match func(string) bool) {
		t.Helper()
		timer := time.NewTimer(20 * time.Second)
		defer timer.Stop()
		for {
			select {
			case s := <-calls:
				if match(s) {
					return
				}
			case <-timer.C:
				t.Fatal("daemon discovery did not reflect registry")
				return
			}
		}
	}
	waitCall(func(s string) bool { return strings.HasPrefix(s, addr(10)+":") })
	enc, dec := json.NewEncoder(send), json.NewDecoder(read)
	command := func(op, token string, cfg *config.RuntimeConfig, want bool) {
		t.Helper()
		req := map[string]any{"chain": 31337, "operation": op, "token": token}
		if cfg != nil {
			req["config"] = cfg
		}
		if err := enc.Encode(req); err != nil {
			t.Fatal(err)
		}
		var reply struct {
			OK bool `json:"ok"`
		}
		if err := dec.Decode(&reply); err != nil || reply.OK != want {
			t.Fatal(op, reply, err)
		}
	}
	next := m
	next.AavePool = ""
	next.Assets = append(append([]registry.Asset(nil), m.Assets...), registry.Asset{Address: addr(3), Symbol: "same", Decimals: 6, Behavior: "erc20-standard-v1", Enabled: true, Observe: true, Route: true, Execution: true})
	next.Deployments = append(append([]registry.Deployment(nil), m.Deployments...), registry.Deployment{ID: "second", Protocol: registry.UniswapV3, Factory: addr(20), Router: addr(21), Quoter: addr(22), ExecutionAdapter: addr(23), FeeTiers: []uint32{500}, Enabled: true, Discovery: true})
	updated := profile
	updated.Market = &next
	updated.Funding = &registry.FundingConfig{Version: 1, Chain: 31337, Providers: []registry.FundingProvider{
		{ID: "credit", Deployment: addr(41), Adapter: registry.FixtureCredit, Enabled: true, Assets: []registry.FundingAsset{{Address: addr(1)}}},
	}}
	updated.Routing = &registry.RoutingConfig{Version: 1, Chain: 31337, MinHops: 2, MaxHops: 2, MaxCandidates: 100, MaxWork: 1000, ByteBudget: 32 << 20}
	invalid := updated
	bad := *updated.Routing
	bad.MaxHops = 5
	invalid.Routing = &bad
	command("update", "fixture", &invalid, false)
	command("update", "wrong", &updated, false)
	command("update", "fixture", &updated, true)
	waitCall(func(s string) bool {
		return strings.HasPrefix(s, addr(20)+":") && strings.Contains(s, fmt.Sprintf("%064x", 2)) && strings.Contains(s, fmt.Sprintf("%064x", 3))
	})
	command("rollback", "fixture", nil, true)
	waitCall(func(s string) bool { return strings.HasPrefix(s, addr(10)+":") })
	command("stop", "fixture", nil, true)
	// The supervisor remains available for an authorized restart after the
	// last chain stops. Verify the scoped worker actually exits first.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if err := enc.Encode(map[string]any{"chain": 31337, "operation": "inspect", "token": "fixture"}); err != nil {
			t.Fatal(err)
		}
		var reply struct {
			OK bool `json:"ok"`
		}
		if err := dec.Decode(&reply); err != nil {
			t.Fatal(err)
		}
		if !reply.OK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("chain worker did not stop")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not stop")
	}
}
