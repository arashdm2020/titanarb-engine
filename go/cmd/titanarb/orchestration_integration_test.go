package main

import (
	"context"
	"math/big"
	"path/filepath"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/execution"
	"github.com/titanarb/titanarb-go/internal/fees"
	"github.com/titanarb/titanarb-go/internal/funding"
	"github.com/titanarb/titanarb-go/internal/market"
	"github.com/titanarb/titanarb-go/internal/optimizer"
	"github.com/titanarb/titanarb-go/internal/orchestration"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/pricing"
	"github.com/titanarb/titanarb-go/internal/quotes"
	"github.com/titanarb/titanarb-go/internal/routes"
	"github.com/titanarb/titanarb-go/internal/runtimev2"
)

func fixtureAddress(n int64) common.Address { return common.BigToAddress(big.NewInt(n)) }
func fixtureHash(n int64) common.Hash       { return common.BigToHash(big.NewInt(n)) }

type orchestrationState struct{}

func (orchestrationState) Header(_ context.Context, h common.Hash) (market.StateHeader, error) {
	return market.StateHeader{StateAnchor: market.StateAnchor{Number: 10, Hash: h, Parent: fixtureHash(9)}}, nil
}
func (orchestrationState) Verify(context.Context, market.StateHeader) error { return nil }
func (orchestrationState) Logs(context.Context, market.StateHeader) ([]types.Log, error) {
	return []types.Log{}, nil
}
func (orchestrationState) Pool(_ context.Context, _ market.StateAnchor, p pools.Pool, _ bool) (pools.Pool, error) {
	tick := int32(1000)
	if p.Address == fixtureAddress(101).Hex() {
		tick = -1000
	}
	p.CurrentTick = &tick
	p.SqrtPriceX96, _ = dex.SqrtRatioAtTick(int(tick))
	p.Liquidity = big.NewInt(1000000000000)
	return p, nil
}
func (orchestrationState) Ticks(_ context.Context, h market.StateAnchor, _ pools.Pool) (*pools.TickState, error) {
	s := &pools.TickState{Hash: h.Hash, Spacing: 200, FirstWord: -18, Words: make([]common.Hash, 36)}
	for _, i := range []int{-20000, 20000} {
		n := i / 200
		word, bit := n>>8, n&255
		s.Words[word-s.FirstWord][31-bit/8] |= 1 << uint(bit%8)
		net := big.NewInt(1000000000000)
		if i > 0 {
			net.Neg(net)
		}
		s.Ticks = append(s.Ticks, pools.InitializedTick{Index: i, LiquidityGross: big.NewInt(1000000000000), LiquidityNet: net})
	}
	return s, nil
}

type orchestrationEvidence struct{ chain int64 }

func (f orchestrationEvidence) Sizing(_ context.Context, id market.RouteEvaluationID, s funding.Source) (market.SizingOptions, error) {
	return market.SizingOptions{Min: big.NewInt(10000), Max: big.NewInt(10006), MaxEvaluations: 8,
		Funding: market.SizingFunding{Chain: f.chain, Provider: s.Deployment, Asset: s.Asset, Block: id.Snapshot.Block, Policy: fixtureHash(1),
			Provenance: fixtureHash(9), Expires: time.Now().Add(time.Hour), Verified: true, Active: true, FlashEnabled: true, Allowed: true,
			Available: big.NewInt(1000000), PolicyCap: big.NewInt(1000000), RiskCap: big.NewInt(1000000), PremiumBPS: 5}}, nil
}
func (f orchestrationEvidence) Qualify(_ context.Context, q market.ExecutionQuote, _ market.SizingFunding) (runtimev2.Terms, error) {
	return runtimev2.Terms{Signer: fixtureAddress(700), Destination: fixtureAddress(701), Deployment: fixtureHash(3),
		RiskVersion: fixtureHash(1), GasVersion: fixtureHash(2), Gas: 100, FundingProvider: q.FundingSource.ID,
		FundingDeployment: q.FundingSource.Deployment, FundingAdapter: q.FundingSource.Adapter,
		FeeCap: big.NewInt(10), TipCap: big.NewInt(1), MaxLoss: big.NewInt(1000), Expires: time.Now().Add(time.Minute),
		Ordering: fees.OrderingPolicy{Chain: f.chain, Regime: "eip1559", MaxPriority: big.NewInt(2)}, BaseFee: big.NewInt(5)}, nil
}
func (orchestrationEvidence) Revalidate(context.Context, execution.PlanSpec, string) error {
	return nil
}

// Exercises the real canonical state, discovery, sizing, plan construction,
// publication and allocator on two overlapping-address chain fixtures.
func TestDaemonEconomicOrchestrationIntegration(t *testing.T) {
	ctx := context.Background()
	c, _ := orchestration.New(orchestration.DefaultPolicy())
	for _, chain := range []int64{42161, 1, 8453} {
		if err := c.Register(chain); err != nil {
			t.Fatal(err)
		}
		ps := []pools.Pool{
			{Address: fixtureAddress(100).Hex(), Token0: fixtureAddress(1).Hex(), Token1: fixtureAddress(2).Hex(), DEX: pools.UniswapV3, Fee: 10000},
			{Address: fixtureAddress(101).Hex(), Token0: fixtureAddress(1).Hex(), Token1: fixtureAddress(2).Hex(), DEX: pools.UniswapV3, Fee: 10000}}
		dep := routes.Deployment{Factory: fixtureAddress(900), Venue: pools.UniswapV3, Protocol: quotes.UniswapV3CoreV100, Reference: quotes.UniswapV3ReferenceHash()}
		catalog := map[common.Address]routes.Deployment{}
		var topology []routes.PoolTopology
		for _, p := range ps {
			a := common.HexToAddress(p.Address)
			catalog[a] = dep
			topology = append(topology, routes.PoolTopology{Address: a, Token0: fixtureAddress(1), Token1: fixtureAddress(2), Deployment: dep, FixedFee: 10000})
		}
		limits := routes.GraphLimits{MaxVertices: 1024, MaxEdges: 4096, ByteBudget: 32 << 20}
		policy := routes.RoutePolicy{AavePool: fixtureAddress(501), Funding: []common.Address{fixtureAddress(1)},
			AllowedTokens: []common.Address{fixtureAddress(1), fixtureAddress(2)}, MinHops: 2, MaxHops: 2, MaxCandidates: 100, MaxWork: 1000, ByteBudget: 16 << 20}
		graph, err := routes.BuildTopology(ctx, chain, topology, limits)
		if err != nil {
			t.Fatal(err)
		}
		scan, err := graph.Enumerate(ctx, policy)
		if err != nil || !scan.Complete() {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		econ := market.OfflineEconomics{Now: now, MaxPriceAge: time.Hour, Floor: 10, SlippageBPS: 50, RiskVersion: fixtureHash(1), GasVersion: fixtureHash(2),
			Prices: map[common.Address]pricing.Rate{}, Funding: map[common.Address]market.OfflineFunding{}, Costs: map[common.Hash]market.OfflineCost{}}
		for _, a := range []common.Address{{}, fixtureAddress(1)} {
			decimals := uint8(6)
			if a == (common.Address{}) {
				decimals = 18
			}
			econ.Prices[a] = pricing.Rate{Asset: pricing.Asset{ChainID: chain, Address: a, Decimals: decimals}, USDBound: big.NewRat(chain+1000, 1001), UpdatedAt: now, Source: "fixture"}
			econ.Funding[a] = market.OfflineFunding{Amount: big.NewInt(10000), Available: big.NewInt(1000000), RiskCap: big.NewInt(1000000), PremiumBPS: 5}
		}
		for _, candidate := range scan.Candidates {
			econ.Costs[candidate.ID] = market.OfflineCost{L1: big.NewInt(1000000000000), L2: big.NewInt(2000000000000), Calibration: fixtureHash(1), Block: fixtureHash(10)}
		}
		state, err := market.OpenCanonicalState(filepath.Join(t.TempDir(), "state.json"), chain, "fixture", orchestrationState{})
		if err != nil {
			t.Fatal(err)
		}
		pub, err := market.NewRouteDiscovery(chain, "fixture", catalog, limits, policy)
		if err != nil {
			t.Fatal(err)
		}
		discovery, err := market.NewIncrementalDiscovery(state, pub, market.IncrementalLimits{MaxCandidates: 128, MaxPostings: 1024, MaxInputs: 256, Batch: 2, BurstBatch: 3, PriorityBurst: 2, FullCutoffPercent: 100, ByteBudget: 64 << 20, EvaluationTimeout: time.Second, TraceEntries: 2})
		if err != nil {
			t.Fatal(err)
		}
		engine, err := runtimev2.New(state, discovery, orchestrationEvidence{chain}, map[string]common.Address{string(pools.UniswapV3): fixtureAddress(600)}, 16)
		if err != nil {
			t.Fatal(err)
		}
		head := market.HeadObservation{Number: 10, Hash: fixtureHash(10)}
		if !state.Observe(head) {
			t.Fatal("head")
		}
		if err = c.SetExposure(chain, nil); err != nil {
			t.Fatal(err)
		}
		epoch := c.Observe(chain, head.Hash, fixtureHash(20))
		d := &v2Daemon{state: state, engine: engine, policy: fixtureHash(1), universe: ps, discovered: head,
			services: v2Services{Economics: func(context.Context, market.HeadObservation, []pools.Pool) (market.OfflineEconomics, error) {
				return econ, nil
			}}}
		published := 0
		publish := func(cycle runtimev2.Cycle, e market.OfflineEconomics) {
			n, _ := publishOpportunities(c, epoch, fixtureHash(20), cycle, e)
			published += n
		}
		if _, err = d.process(ctx, head, publish); err != nil {
			t.Fatalf("chain %d: %v", chain, err)
		}
		for i := 0; i < 20 && published == 0; i++ {
			cycle, err := engine.PlanCycle(ctx, 16, optimizer.NewSizeBudget(128))
			if err != nil {
				t.Fatal(err)
			}
			publish(cycle, econ)
		}
		if published == 0 {
			t.Fatal("no qualified fixture plan", chain)
		}
	}
	if got := c.Allocate(time.Now()); len(got) != 3 || got[0].Chain != 42161 {
		t.Fatal("cross-chain recommendation", got)
	}
}
