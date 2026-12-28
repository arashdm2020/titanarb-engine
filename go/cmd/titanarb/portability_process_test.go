package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/core/types"
	"github.com/gorilla/websocket"
	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/orchestration"
	"github.com/titanarb/titanarb-go/internal/registry"
)

// The executable is built once outside this test. All endpoints are loopback
// fixtures; no signing or production qualification authority is installed.
func TestDaemonSameBinaryPortability(t *testing.T) {
	binary := os.Getenv("TITANARB_M05_DAEMON")
	if binary == "" {
		t.Skip("set TITANARB_M05_DAEMON to the single offline-built daemon")
	}
	dir := t.TempDir()
	addr := func(n int64) string { return fixtureAddress(n).Hex() }
	word := func(n *big.Int) string { return fmt.Sprintf("0x%064x", n) }
	var entries []bundleEntry
	type counters struct {
		calls, slots, sockets, head, secondary atomic.Int64
		failure                                atomic.Int32
		fork, qualified                        atomic.Bool
		mu                                     sync.Mutex
		connections                            map[*websocket.Conn]bool
	}
	var stats []*counters
	var profiles []config.RuntimeConfig
	write := func(name string, v any) string {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		if err = os.WriteFile(p, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for i, chain := range []int64{42161, 1, 8453} {
		st := &counters{connections: make(map[*websocket.Conn]bool)}
		st.head.Store(10)
		stats = append(stats, st)
		block := func(n int64) map[string]any {
			hash := fixtureHash(n)
			if n == 11 && st.fork.Load() {
				hash = fixtureHash(1011)
			}
			return map[string]any{"number": fmt.Sprintf("0x%x", n), "hash": hash.Hex(), "parentHash": fixtureHash(n - 1).Hex(),
				"receiptsRoot": types.EmptyReceiptsHash.Hex(), "transactions": []string{}, "timestamp": fmt.Sprintf("0x%x", time.Now().Unix())}
		}
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/ws" {
				conn, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, r, nil)
				if err != nil {
					return
				}
				defer conn.Close()
				st.mu.Lock()
				st.connections[conn] = true
				st.mu.Unlock()
				defer func() { st.mu.Lock(); delete(st.connections, conn); st.mu.Unlock() }()
				st.sockets.Add(1)
				for {
					var q struct {
						ID     int    `json:"id"`
						Method string `json:"method"`
					}
					if conn.ReadJSON(&q) != nil {
						return
					}
					var result any
					switch q.Method {
					case "eth_chainId":
						result = fmt.Sprintf("0x%x", chain)
					case "eth_getBlockByNumber":
						result = block(st.head.Load())
					case "eth_subscribe":
						result = "0x1"
					default:
						return
					}
					if conn.WriteJSON(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": result}) != nil {
						return
					}
				}
			}
			var q struct {
				ID     json.RawMessage   `json:"id"`
				Method string            `json:"method"`
				Params []json.RawMessage `json:"params"`
			}
			if json.NewDecoder(r.Body).Decode(&q) != nil {
				http.Error(w, "invalid", 400)
				return
			}
			st.calls.Add(1)
			var result any
			switch q.Method {
			case "eth_chainId":
				result = fmt.Sprintf("0x%x", chain)
			case "eth_blockNumber":
				result = fmt.Sprintf("0x%x", st.head.Load())
			case "eth_getBlockByNumber", "eth_getBlockByHash":
				n := st.head.Load()
				if len(q.Params) > 0 {
					var value string
					_ = json.Unmarshal(q.Params[0], &value)
					if q.Method == "eth_getBlockByHash" {
						if h, ok := new(big.Int).SetString(strings.TrimPrefix(value, "0x"), 16); ok {
							n = h.Int64()
							if n == 1011 {
								n = 11
							}
						}
					} else if value != "latest" {
						if v, err := strconv.ParseInt(strings.TrimPrefix(value, "0x"), 16, 64); err == nil {
							n = v
						}
					}
				}
				result = block(n)
			case "eth_getBlockReceipts", "eth_getLogs":
				result = []any{}
			case "eth_call":
				var call struct{ To, Data string }
				if len(q.Params) == 0 || json.Unmarshal(q.Params[0], &call) != nil {
					http.Error(w, "invalid call", 400)
					return
				}
				to := strings.ToLower(call.To)
				selector := call.Data
				if len(selector) > 10 {
					selector = selector[:10]
				}
				switch selector {
				case dex.StaticCall("getPool(address,address,uint24)"):
					fee := int64(500)
					if strings.HasSuffix(call.Data, fmt.Sprintf("%064x", 3000)) {
						fee = 3000
					}
					pool := int64(100)
					if fee == 3000 {
						pool = 101
					}
					if st.qualified.Load() {
						pool = 100
						if strings.HasSuffix(call.Data, fmt.Sprintf("%064x", 10000)) {
							pool = 101
						}
					}
					result = word(big.NewInt(pool))
				case dex.StaticCall("token0()"):
					result = word(big.NewInt(1))
				case dex.StaticCall("token1()"):
					result = word(big.NewInt(2))
				case dex.StaticCall("decimals()"):
					n := int64(6)
					if to == strings.ToLower(addr(2)) {
						n = 18
					}
					result = word(big.NewInt(n))
				case dex.StaticCall("fee()"):
					n := int64(500)
					if to == strings.ToLower(addr(101)) {
						n = 3000
					}
					if st.qualified.Load() {
						n = 3000
						if to == strings.ToLower(addr(101)) {
							n = 10000
						}
					}
					result = word(big.NewInt(n))
				case dex.StaticCall("liquidity()"):
					result = word(big.NewInt(1000000000000))
				case dex.StaticCall("slot0()"):
					st.slots.Add(1)
					result = word(new(big.Int).Lsh(big.NewInt(1), 96)) + fmt.Sprintf("%064x", 0)
				case dex.StaticCall("tickSpacing()"):
					spacing := int64(10)
					if st.qualified.Load() {
						spacing = 60
						if to == strings.ToLower(addr(101)) {
							spacing = 200
						}
					}
					result = word(big.NewInt(spacing))
				case dex.StaticCall("tickBitmap(int16)"):
					result = word(big.NewInt(0))
				default:
					http.Error(w, "unsupported call", 400)
					return
				}
			default:
				http.Error(w, "unsupported method", 400)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": result})
		})
		primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch st.failure.Load() {
			case 1:
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			case 2:
				http.Error(w, "limited", http.StatusTooManyRequests)
				return
			}
			handler.ServeHTTP(w, r)
		}))
		secondary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			st.secondary.Add(1)
			handler.ServeHTTP(w, r)
		}))
		witness := httptest.NewServer(handler)
		t.Cleanup(primary.Close)
		t.Cleanup(secondary.Close)
		t.Cleanup(witness.Close)
		rpcRef, witnessRef, tokenRef := fmt.Sprintf("M05_RPC_%d", i), fmt.Sprintf("M05_WITNESS_%d", i), fmt.Sprintf("M05_TOKEN_%d", i)
		t.Setenv(rpcRef, primary.URL)
		t.Setenv(witnessRef, witness.URL)
		t.Setenv(tokenRef, "fixture")
		name := "evm-receipts-v1"
		if chain == 42161 {
			name = "arbitrum-nitro-v1"
		}
		profile, err := config.ResolveChainProfile(chain, name)
		if err != nil {
			t.Fatal(err)
		}
		market := registry.Market{Version: 1, Chain: chain, AavePool: addr(50),
			Assets: []registry.Asset{{Address: addr(1), Behavior: "erc20-standard-v1", Decimals: 6, Enabled: true, Observe: true, Route: true, Funding: true, Execution: true},
				{Address: addr(2), Behavior: "erc20-standard-v1", Decimals: 18, Enabled: true, Observe: true, Route: true, Execution: true}},
			Deployments: []registry.Deployment{{ID: "uni", Protocol: registry.UniswapV3, Factory: addr(10), Router: addr(11), Quoter: addr(12),
				ExecutionAdapter: addr(13), FeeTiers: []uint32{500, 3000}, Enabled: true, Discovery: true}}}
		rc := config.RuntimeConfig{Schema: 1, Chain: profile, Market: &market, WitnessRef: "env:" + witnessRef,
			Providers: []config.ProviderProfile{{Name: "primary", SecretRef: "env:" + rpcRef, WebSocketRef: "env:" + rpcRef + "_WS",
				ChainID: chain, RequestsPerSecond: 100, TimeoutMillis: 2000, Enabled: true}}}
		t.Setenv(rpcRef+"_WS", "ws"+strings.TrimPrefix(primary.URL, "http")+"/ws")
		t.Setenv(rpcRef+"_SECOND", secondary.URL)
		t.Setenv(rpcRef+"_SECOND_WS", "ws"+strings.TrimPrefix(secondary.URL, "http")+"/ws")
		rc.Providers = append(rc.Providers, config.ProviderProfile{Name: "secondary", SecretRef: "env:" + rpcRef + "_SECOND",
			WebSocketRef: "env:" + rpcRef + "_SECOND_WS", ChainID: chain, Priority: 1, RequestsPerSecond: 100, TimeoutMillis: 2000, Enabled: true})
		profiles = append(profiles, rc)
		entries = append(entries, bundleEntry{Profile: write(fmt.Sprintf("profile-%d.json", i), rc), Directory: filepath.Join(dir, fmt.Sprintf("state-%d", i)),
			Executor: addr(50), UniswapAdapter: addr(13), CamelotAdapter: addr(14), ControlTokenRef: "env:" + tokenRef})
	}
	t.Setenv("M05_GLOBAL", "fixture")
	initialPolicy := orchestration.DefaultPolicy()
	initialPolicy.RPCPerSecond, initialPolicy.ChainRPCPerSecond = 1000, 500
	if os.Getenv("TITANARB_M05_RECOVERY_ONLY") == "1" {
		for i := range stats {
			stats[i].head.Store(10)
			stats[i].qualified.Store(true)
			profiles[i].Market.Assets[0].PriceSource = "fixture"
			profiles[i].Market.Deployments[0].FeeTiers = []uint32{3000, 10000}
			profiles[i].Market.Deployments[0].ExecutionEnabled = true
			entries[i].Profile = write(fmt.Sprintf("qualified-profile-%d.json", i), profiles[i])
			entries[i].Directory = filepath.Join(dir, fmt.Sprintf("recovery-state-%d", i))
		}
		bundle := write("recovery-bundle.json", map[string]any{"version": 1, "orchestration": initialPolicy,
			"control_token_ref": "env:M05_GLOBAL", "chains": entries})
		testRecoveryClosure(t, dir, bundle, entries, profiles, func() { stats[2].head.Store(11) })
		return
	}
	bundle := write("bundle.json", map[string]any{"version": 1, "orchestration": initialPolicy, "control_token_ref": "env:M05_GLOBAL", "chains": entries})
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	start := func() (*exec.Cmd, *json.Encoder, *json.Decoder, *os.File) {
		t.Helper()
		cmd := exec.CommandContext(ctx, binary)
		cmd.Env = append(os.Environ(), "TITANARB_RUNTIME_BUNDLE="+bundle, "TITANARB_CONTROL_STDIO=1")
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		log, err := os.CreateTemp(dir, "daemon-*.log")
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stderr = log
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd, json.NewEncoder(in), json.NewDecoder(bufio.NewReader(out)), log
	}
	control := func(enc *json.Encoder, dec *json.Decoder, chain int64, op string, cfg any) map[string]json.RawMessage {
		t.Helper()
		req := map[string]any{"chain": chain, "operation": op, "token": "fixture"}
		if cfg != nil {
			req["config"] = cfg
		}
		if err := enc.Encode(req); err != nil {
			t.Fatal(err)
		}
		var reply map[string]json.RawMessage
		if err := dec.Decode(&reply); err != nil || string(reply["ok"]) != "true" {
			t.Fatalf("%s: %v %v", op, reply, err)
		}
		return reply
	}
	cmd, enc, dec, log := start()
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		_ = log.Close()
	}()
	deadline := time.Now().Add(45 * time.Second)
	for {
		ready := true
		for i, e := range entries {
			files, _ := filepath.Glob(filepath.Join(e.Directory, fmt.Sprintf("chain-%d", profiles[i].Chain.ChainID), "markets", "*", "canonical.json"))
			if len(files) == 0 || stats[i].slots.Load() < 2 || stats[i].sockets.Load() < 1 {
				ready = false
			}
		}
		if ready {
			break
		}
		if time.Now().After(deadline) {
			raw, _ := os.ReadFile(log.Name())
			if len(raw) > 4000 {
				raw = raw[len(raw)-4000:]
			}
			for i, s := range stats {
				t.Logf("chain %d calls=%d slots=%d sockets=%d", profiles[i].Chain.ChainID, s.calls.Load(), s.slots.Load(), s.sockets.Load())
			}
			t.Fatalf("daemon did not acquire all fixture states; fixture log %s", raw)
		}
		time.Sleep(100 * time.Millisecond)
	}
	control(enc, dec, 0, "global_inspect", nil)
	p := initialPolicy
	p.PlanningSlots = 1
	p.PerChainSlots = 1
	p.Reporting = &orchestration.ReportingPolicy{Currency: "EUR", Precision: 2, USDPerUnit: "5/4",
		Source: "offline fixture", Revision: fixtureHash(10), ObservedAt: time.Now().UTC(), MaxAgeSeconds: 3600}
	control(enc, dec, 0, "global_update", p)
	control(enc, dec, 1, "pause", nil)
	control(enc, dec, 0, "global_stop", nil)
	control(enc, dec, 0, "global_resume", nil)
	control(enc, dec, 1, "resume", nil)
	// Fail the primary for one chain, including its subscriptions. The
	// secondary remains available while the other chains advance.
	beforeSecondary := stats[0].secondary.Load()
	stats[0].failure.Store(2)
	stats[0].mu.Lock()
	for conn := range stats[0].connections {
		_ = conn.Close()
	}
	stats[0].mu.Unlock()
	for _, s := range stats {
		s.head.Store(11)
	}
	waitApplied := func(index int, height int64, hashes ...int64) {
		t.Helper()
		hash := height
		if len(hashes) != 0 {
			hash = hashes[0]
		}
		deadline := time.Now().Add(40 * time.Second)
		for time.Now().Before(deadline) {
			files, _ := filepath.Glob(filepath.Join(entries[index].Directory, fmt.Sprintf("chain-%d", profiles[index].Chain.ChainID), "markets", "*", "canonical.json"))
			for _, file := range files {
				raw, _ := os.ReadFile(file)
				if strings.Contains(string(raw), fixtureHash(hash).Hex()) {
					return
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("chain %d did not apply height %d", profiles[index].Chain.ChainID, height)
	}
	for i := range stats {
		waitApplied(i, 11)
	}
	if stats[0].secondary.Load() <= beforeSecondary {
		t.Fatal("secondary failover not observed")
	}
	stats[0].failure.Store(0)
	stats[2].fork.Store(true)
	waitApplied(2, 11, 1011)
	// Persist a scoped change while the other runtimes remain active.
	changed := profiles[1]
	marketCopy := *changed.Market
	marketCopy.Assets = append([]registry.Asset(nil), marketCopy.Assets...)
	marketCopy.Assets[1].Execution = false
	marketCopy.Deployments = append([]registry.Deployment(nil), marketCopy.Deployments...)
	marketCopy.Deployments = append(marketCopy.Deployments, registry.Deployment{
		ID: "second", Protocol: registry.UniswapV3, Factory: addr(20), Router: addr(21), Quoter: addr(22),
		ExecutionAdapter: addr(23), FeeTiers: []uint32{500}, Enabled: false})
	marketCopy.Pools = []registry.Pool{{Address: addr(100), Deployment: "uni", Token0: addr(1), Token1: addr(2), Fee: 500, Enabled: true, Quarantined: true}}
	changed.Market = &marketCopy
	changed.Providers = append([]config.ProviderProfile(nil), changed.Providers[1:]...)
	changed.Funding = &registry.FundingConfig{Version: 1, Chain: 1, Providers: []registry.FundingProvider{{
		ID: "aave", Deployment: addr(50), Adapter: registry.AaveV3, Enabled: false, Assets: []registry.FundingAsset{{Address: addr(1)}}}}}
	changed.Routing = &registry.RoutingConfig{Version: 1, Chain: 1, MinHops: 2, MaxHops: 2, MaxCandidates: 100, MaxWork: 1000, ByteBudget: 1 << 20}
	changed.EconomicPolicy = &config.EconomicPolicy{Version: 1, RiskVersion: fixtureHash(1).Hex(), MinimumUSDMicros: 5000000, MaxPriceAgeSeconds: 120}
	control(enc, dec, 1, "update", changed)
	marketCopy.Deployments[1].Enabled = true
	marketCopy.Pools[0].Quarantined = false
	control(enc, dec, 1, "update", changed)
	marketCopy.Deployments[1].Enabled = false
	marketCopy.Pools[0].Quarantined = true
	control(enc, dec, 1, "update", changed)
	bad := changed
	bad.Routing = &registry.RoutingConfig{Version: 1, Chain: 1, MinHops: 2, MaxHops: 99, MaxCandidates: 100, MaxWork: 1000, ByteBudget: 1 << 20}
	if err := enc.Encode(map[string]any{"chain": 1, "operation": "update", "token": "fixture", "config": bad}); err != nil {
		t.Fatal(err)
	}
	var rejected map[string]json.RawMessage
	if err := dec.Decode(&rejected); err != nil || string(rejected["ok"]) != "false" {
		t.Fatal("invalid configuration accepted", err)
	}
	control(enc, dec, 8453, "inspect", nil)
	control(enc, dec, 8453, "stop", nil)
	control(enc, dec, 0, "global_stop", nil)
	// Terminate only the test-owned child and restart with the same binary.
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	_ = log.Close()
	cmd, enc, dec, log = start()
	reply := control(enc, dec, 0, "global_inspect", nil)
	if !strings.Contains(string(reply["config"]), `"planning_slots":1`) || !strings.Contains(string(reply["config"]), `"currency":"EUR"`) {
		t.Fatal("persisted policy missing after restart")
	}
	var inspection struct {
		Inspection struct {
			Status struct{ Stopped bool }
			Chains map[int64]struct{ Paused bool }
		}
	}
	if json.Unmarshal(reply["config"], &inspection) != nil || !inspection.Inspection.Status.Stopped || !inspection.Inspection.Chains[8453].Paused {
		t.Fatal("stop latches not restored")
	}
	control(enc, dec, 0, "global_resume", nil)
	reply = control(enc, dec, 0, "global_inspect", nil)
	if json.Unmarshal(reply["config"], &inspection) != nil || inspection.Inspection.Status.Stopped || !inspection.Inspection.Chains[8453].Paused {
		t.Fatal("global resume cleared scoped stop")
	}
	control(enc, dec, 0, "global_rollback", nil)
	reply = control(enc, dec, 0, "global_inspect", nil)
	if strings.Contains(string(reply["config"]), `"currency":"EUR"`) {
		t.Fatal("reporting rollback did not restore previous revision")
	}
	deadline = time.Now().Add(30 * time.Second)
	for {
		req := map[string]any{"chain": int64(1), "operation": "inspect", "token": "fixture"}
		if err := enc.Encode(req); err != nil {
			t.Fatal(err)
		}
		var reply map[string]json.RawMessage
		if err := dec.Decode(&reply); err != nil {
			t.Fatal(err)
		}
		if string(reply["ok"]) == "true" {
			var restored config.RuntimeConfig
			if json.Unmarshal(reply["config"], &restored) != nil || restored.Market == nil || restored.Market.Assets[1].Execution ||
				len(restored.Providers) != 1 || restored.Funding == nil || restored.Routing == nil || restored.EconomicPolicy == nil ||
				len(restored.Market.Pools) != 1 || !restored.Market.Pools[0].Quarantined {
				t.Fatal("scoped revision not restored")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scoped runtime did not restart")
		}
		time.Sleep(100 * time.Millisecond)
	}
	deadline = time.Now().Add(30 * time.Second)
	for {
		if err := enc.Encode(map[string]any{"chain": int64(8453), "operation": "inspect", "token": "fixture"}); err != nil {
			t.Fatal(err)
		}
		var reply map[string]json.RawMessage
		if err := dec.Decode(&reply); err != nil {
			t.Fatal(err)
		}
		if string(reply["ok"]) == "true" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("stopped chain recovery runtime did not start")
		}
		time.Sleep(100 * time.Millisecond)
	}
	control(enc, dec, 8453, "resume", nil)
	control(enc, dec, 1, "rollback", nil)
	reply = control(enc, dec, 1, "inspect", nil)
	var rolled config.RuntimeConfig
	if json.Unmarshal(reply["config"], &rolled) != nil || rolled.Market == nil ||
		!rolled.Market.Deployments[1].Enabled || rolled.Market.Pools[0].Quarantined {
		t.Fatal("scoped rollback did not restore previous revision")
	}
	// Reuse the loopback providers with complete synthetic tick witnesses and
	// no-send recovery sessions for the qualified daemon-path witness.
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	_ = log.Close()
	for i := range stats {
		stats[i].head.Store(10)
		stats[i].fork.Store(false)
		stats[i].failure.Store(0)
		stats[i].qualified.Store(true)
		profiles[i].Market.Assets[0].PriceSource = "fixture"
		profiles[i].Market.Deployments[0].FeeTiers = []uint32{3000, 10000}
		profiles[i].Market.Deployments[0].ExecutionEnabled = true
		entries[i].Profile = write(fmt.Sprintf("qualified-profile-%d.json", i), profiles[i])
		entries[i].Directory = filepath.Join(dir, fmt.Sprintf("qualified-state-%d", i))
	}
	qualifiedBundle := write("qualified-bundle.json", map[string]any{"version": 1, "orchestration": initialPolicy,
		"control_token_ref": "env:M05_GLOBAL", "chains": entries})
	testQualifiedBundle(t, qualifiedBundle, entries, profiles, func(chain int64) bool {
		for i, p := range profiles {
			if p.Chain.ChainID == chain {
				return stats[i].failure.Load() != 0
			}
		}
		return true
	}, func() {
		stats[0].failure.Store(1)
		stats[0].head.Store(11)
		stats[1].head.Store(11)
		stats[2].head.Store(11)
	})
	for i := range stats {
		stats[i].failure.Store(0)
		stats[i].head.Store(10)
		entries[i].Directory = filepath.Join(dir, fmt.Sprintf("recovery-state-%d", i))
	}
	recoveryBundle := write("recovery-bundle.json", map[string]any{"version": 1, "orchestration": initialPolicy,
		"control_token_ref": "env:M05_GLOBAL", "chains": entries})
	testRecoveryClosure(t, dir, recoveryBundle, entries, profiles, func() { stats[2].head.Store(11) })
}
