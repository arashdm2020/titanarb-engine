package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/execution"
	"github.com/titanarb/titanarb-go/internal/market"
	"github.com/titanarb/titanarb-go/internal/orchestration"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/pricing"
	"github.com/titanarb/titanarb-go/internal/quotes"
	"github.com/titanarb/titanarb-go/internal/registry"
	"github.com/titanarb/titanarb-go/internal/routes"
	"github.com/titanarb/titanarb-go/internal/runtimev2"
)

// Complete offline state, with protocol-consistent spacing for the two fee
// tiers. It is never installed by the production entry point.
type qualifiedState struct{ orchestrationState }

func (qualifiedState) Header(_ context.Context, h common.Hash) (market.StateHeader, error) {
	n := h.Big().Uint64()
	if n == 1011 {
		n = 11
	}
	if n != 10 && n != 11 {
		return market.StateHeader{}, errors.New("unknown fixture block")
	}
	return market.StateHeader{StateAnchor: market.StateAnchor{Number: n, Hash: h, Parent: fixtureHash(int64(n - 1))}}, nil
}

func (qualifiedState) Ticks(_ context.Context, h market.StateAnchor, p pools.Pool) (*pools.TickState, error) {
	spacing := 60
	if p.Fee == 10000 {
		spacing = 200
	}
	first, last := (pools.MinStateTick/spacing)>>8, (pools.MaxStateTick/spacing)>>8
	s := &pools.TickState{Hash: h.Hash, Spacing: spacing, FirstWord: first, Words: make([]common.Hash, last-first+1)}
	for _, tick := range []int{-24000, 24000} {
		n := tick / spacing
		word, bit := n>>8, n&255
		s.Words[word-first][31-bit/8] |= 1 << uint(bit%8)
		net := big.NewInt(1000000000000)
		if tick > 0 {
			net.Neg(net)
		}
		s.Ticks = append(s.Ticks, pools.InitializedTick{Index: tick, LiquidityGross: big.NewInt(1000000000000), LiquidityNet: net})
	}
	return s, nil
}

type unavailableFixtureReceipt struct{}

func (unavailableFixtureReceipt) VerifyReceipt(context.Context, execution.Intent) (execution.Settlement, error) {
	return execution.Settlement{}, errors.New("fixture receipt unavailable")
}

func testQualifiedBundle(t *testing.T, path string, entries []bundleEntry, profiles []config.RuntimeConfig, failed func(int64) bool, fail func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	input, send := io.Pipe()
	receive, output := io.Pipe()
	done := make(chan error, 1)
	services := qualifiedServices(t, ctx, entries, profiles, failed)
	defer func() {
		cancel()
		_ = send.Close()
		_ = receive.Close()
		_ = input.Close()
		_ = output.Close()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("qualified bundle did not stop")
		}
	}()
	go func() {
		defer output.Close()
		done <- runRuntimeBundleControlled(ctx, path, input, output, services)
	}()
	enc, dec := json.NewEncoder(send), json.NewDecoder(receive)
	waitChains := func(want map[int64]bool) {
		t.Helper()
		deadline := time.Now().Add(40 * time.Second)
		for ctx.Err() == nil && time.Now().Before(deadline) {
			if err := enc.Encode(map[string]any{"chain": 0, "operation": "global_inspect", "token": "fixture"}); err != nil {
				t.Fatal(err)
			}
			var reply map[string]json.RawMessage
			if err := dec.Decode(&reply); err != nil || string(reply["ok"]) != "true" {
				t.Fatal("inspection failed", err)
			}
			var data struct{ Recommendations []struct{ Chain int64 } }
			if json.Unmarshal(reply["config"], &data) != nil {
				t.Fatal("invalid inspection")
			}
			got := map[int64]bool{}
			for _, r := range data.Recommendations {
				got[r.Chain] = true
			}
			match := len(got) == len(want)
			for id := range want {
				match = match && got[id]
			}
			if match {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatal("qualified daemon recommendations did not converge", ctx.Err())
	}
	waitChains(map[int64]bool{42161: true, 1: true, 8453: true})
	var bundle struct {
		Policy orchestration.Policy `json:"orchestration"`
	}
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &bundle) != nil {
		t.Fatal("invalid fixture policy", err)
	}
	control := func(op string, policy *orchestration.Policy) json.RawMessage {
		t.Helper()
		req := map[string]any{"chain": 0, "operation": op, "token": "fixture"}
		if policy != nil {
			req["config"] = policy
		}
		if err := enc.Encode(req); err != nil {
			t.Fatal(err)
		}
		var reply map[string]json.RawMessage
		if err := dec.Decode(&reply); err != nil || string(reply["ok"]) != "true" {
			t.Fatal("reporting control failed", op, err)
		}
		return reply["config"]
	}
	type view struct {
		Recommendations []orchestration.Selection
		Reports         []orchestration.ReportedSelection
	}
	var baseline view
	if json.Unmarshal(control("global_inspect", nil), &baseline) != nil {
		t.Fatal("invalid baseline")
	}
	for _, rate := range []struct {
		currency, usd string
		precision     int
	}{
		{"USD", "1", 2}, {"EUR", "5/4", 2}, {"IRR", "1/500000", 0},
	} {
		p := bundle.Policy
		p.Reporting = &orchestration.ReportingPolicy{Currency: rate.currency, Precision: rate.precision,
			USDPerUnit: rate.usd, Source: "fixture", Revision: fixtureHash(10), ObservedAt: time.Now().UTC(), MaxAgeSeconds: 3600}
		control("global_update", &p)
		var got view
		if json.Unmarshal(control("global_inspect", nil), &got) != nil || len(got.Reports) != 3 ||
			len(got.Recommendations) != len(baseline.Recommendations) {
			t.Fatal("missing reports", rate.currency)
		}
		for i, r := range got.Reports {
			if !r.Available || r.Currency != rate.currency || r.Precision != rate.precision ||
				got.Recommendations[i] != baseline.Recommendations[i] {
				t.Fatal("reporting changed allocation", rate.currency)
			}
		}
	}
	control("global_rollback", nil)
	fail()
	fail()
	waitChains(map[int64]bool{1: true, 8453: true})
}

func qualifiedServices(t *testing.T, ctx context.Context, entries []bundleEntry, profiles []config.RuntimeConfig, failed func(int64) bool) func(int64) v2Services {
	t.Helper()
	type fixture struct {
		state *market.CanonicalState
		costs []common.Hash
		path  string
	}
	fixtures := make(map[int64]fixture)
	for i, p := range profiles {
		chain := p.Chain.ChainID
		mc, err := config.WithTradingRegistry(config.MarketConfig{}, p.Market, nil, nil, chain)
		if err != nil {
			t.Fatal(err)
		}
		cfg := config.Config{ChainID: chain, ChainProfile: p.Chain, FlashExecutorAddress: entries[i].Executor,
			UniswapV3Adapter: entries[i].UniswapAdapter, CamelotV3Adapter: entries[i].CamelotAdapter, PriceMaxStalenessSeconds: 3600}
		deployment, _, err := v2Deployment(cfg, mc)
		if err != nil {
			t.Fatal(err)
		}
		state, err := market.OpenCanonicalState(filepath.Join(entries[i].Directory, "fixture.json"), chain, deployment, qualifiedState{})
		if err != nil {
			t.Fatal(err)
		}
		dep := routes.Deployment{ID: "uni", Factory: fixtureAddress(10), Venue: pools.UniswapV3,
			Protocol: registry.UniswapV3, Reference: quotes.UniswapV3ReferenceHash()}
		top, err := routes.BuildTopology(ctx, chain, []routes.PoolTopology{
			{Address: fixtureAddress(100), Token0: fixtureAddress(1), Token1: fixtureAddress(2), Deployment: dep, FixedFee: 3000},
			{Address: fixtureAddress(101), Token0: fixtureAddress(1), Token1: fixtureAddress(2), Deployment: dep, FixedFee: 10000},
		}, routes.GraphLimits{MaxVertices: 1024, MaxEdges: 8192, ByteBudget: 64 << 20})
		if err != nil {
			t.Fatal(err)
		}
		scan, err := top.Enumerate(ctx, routes.RoutePolicy{AavePool: fixtureAddress(50), Funding: []common.Address{fixtureAddress(1)},
			AllowedTokens: []common.Address{fixtureAddress(1), fixtureAddress(2)}, MinHops: 2, MaxHops: 4,
			MaxCandidates: 4096, MaxWork: 200000, ByteBudget: 32 << 20})
		if err != nil || !scan.Complete() {
			t.Fatal(err)
		}
		f := fixture{state: state, path: filepath.Join(entries[i].Directory, "intent.json")}
		for _, c := range scan.Candidates {
			f.costs = append(f.costs, c.ID)
		}
		fixtures[chain] = f
	}
	return func(chain int64) v2Services {
		f := fixtures[chain]
		return v2Services{State: f.state, Evidence: orchestrationEvidence{chain},
			OpenRecovery: func() (*runtimev2.ExecutionSession, error) {
				signer := fixtureAddress(700)
				if raw, err := os.ReadFile(f.path + ".signer"); err == nil {
					signer = common.HexToAddress(string(raw))
				}
				l, err := execution.OpenLifecycle(f.path, chain, signer, execution.RiskLimits{
					Version: fixtureHash(1), MaxBorrow: map[common.Address]*big.Int{fixtureAddress(1): big.NewInt(1000000)},
					MaxGas: big.NewInt(2000), MaxLoss: big.NewInt(5000), MaxInflight: 3, MaxFailures: 2})
				if err != nil {
					return nil, err
				}
				return &runtimev2.ExecutionSession{Lifecycle: l, Receipts: fixtureReceipt{path: f.path}}, nil
			},
			Economics: func(_ context.Context, h market.HeadObservation, _ []pools.Pool) (market.OfflineEconomics, error) {
				if failed(chain) {
					return market.OfflineEconomics{}, errors.New("fixture economics unavailable")
				}
				now := time.Now().UTC()
				e := market.OfflineEconomics{Now: now, MaxPriceAge: time.Hour, Floor: 10, SlippageBPS: 50,
					RiskVersion: fixtureHash(1), GasVersion: fixtureHash(2), Prices: map[common.Address]pricing.Rate{},
					Funding: map[common.Address]market.OfflineFunding{}, Costs: map[common.Hash]market.OfflineCost{}}
				for _, a := range []common.Address{{}, fixtureAddress(1)} {
					dec := uint8(6)
					if a == (common.Address{}) {
						dec = 18
					}
					e.Prices[a] = pricing.Rate{Asset: pricing.Asset{ChainID: chain, Address: a, Decimals: dec},
						USDBound: big.NewRat(chain+1000, 1001), UpdatedAt: now, Source: "fixture"}
				}
				e.Funding[fixtureAddress(1)] = market.OfflineFunding{Amount: big.NewInt(10000), Available: big.NewInt(1000000), RiskCap: big.NewInt(1000000), PremiumBPS: 5}
				for _, id := range f.costs {
					e.Costs[id] = market.OfflineCost{L1: big.NewInt(1000000000000), L2: big.NewInt(2000000000000), Calibration: fixtureHash(1), Block: h.Hash}
				}
				return e, nil
			}}
	}
}
