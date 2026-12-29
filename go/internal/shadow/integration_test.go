package shadow

import (
	"context"
	"errors"
	"math/big"
	"path/filepath"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/execution"
	"github.com/titanarb/titanarb-go/internal/funding"
	"github.com/titanarb/titanarb-go/internal/market"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/quotes"
	"github.com/titanarb/titanarb-go/internal/replay"
	"github.com/titanarb/titanarb-go/internal/routes"
	"github.com/titanarb/titanarb-go/internal/runtimev2"
)

// The local source is deliberately incomplete and has no network capability.
type localState struct{}

func (localState) Header(_ context.Context, h common.Hash) (market.StateHeader, error) {
	return market.StateHeader{StateAnchor: market.StateAnchor{Number: 10, Hash: h, Parent: common.Hash{9}}}, nil
}
func (localState) Verify(context.Context, market.StateHeader) error { return nil }
func (localState) Logs(context.Context, market.StateHeader) ([]types.Log, error) {
	return []types.Log{}, nil
}
func (localState) Pool(_ context.Context, _ market.StateAnchor, p pools.Pool, _ bool) (pools.Pool, error) {
	tick := int32(1000)
	p.CurrentTick = &tick
	p.SqrtPriceX96, _ = new(big.Int).SetString("83290069058676223003182343270", 10)
	p.Liquidity = big.NewInt(1000000000000)
	return p, nil
}

type noEvidence struct{}

func (noEvidence) Sizing(context.Context, market.RouteEvaluationID, funding.Source) (market.SizingOptions, error) {
	return market.SizingOptions{}, errors.New("unqualified")
}
func (noEvidence) Qualify(context.Context, market.ExecutionQuote, market.SizingFunding) (runtimev2.Terms, error) {
	return runtimev2.Terms{}, errors.New("unqualified")
}
func (noEvidence) Revalidate(context.Context, execution.PlanSpec, string) error {
	return errors.New("unqualified")
}

func TestRealV2ShadowFailsClosedWithoutWitnesses(t *testing.T) {
	ctx := context.Background()
	a := func(n int64) common.Address { return common.BigToAddress(big.NewInt(n)) }
	block, policy, risk, gas := common.Hash{10}, common.Hash{11}, common.Hash{12}, common.Hash{13}
	ps := []pools.Pool{{Address: a(100).Hex(), Token0: a(1).Hex(), Token1: a(2).Hex(), DEX: pools.UniswapV3, Fee: 10000},
		{Address: a(101).Hex(), Token0: a(1).Hex(), Token1: a(2).Hex(), DEX: pools.UniswapV3, Fee: 10000}}
	dep := routes.Deployment{Factory: a(900), Venue: pools.UniswapV3, Protocol: quotes.UniswapV3CoreV100, Reference: quotes.UniswapV3ReferenceHash()}
	catalog := map[common.Address]routes.Deployment{a(100): dep, a(101): dep}
	gl := routes.GraphLimits{MaxVertices: 1024, MaxEdges: 4096, ByteBudget: 32 << 20}
	rp := routes.RoutePolicy{AavePool: a(501), Funding: []common.Address{a(1)}, AllowedTokens: []common.Address{a(1), a(2)},
		MinHops: 2, MaxHops: 2, MaxCandidates: 100, MaxWork: 1000, ByteBudget: 16 << 20}
	state, err := market.OpenCanonicalState(filepath.Join(t.TempDir(), "state.json"), 998, "fixture", localState{})
	if err != nil {
		t.Fatal(err)
	}
	pub, err := market.NewRouteDiscovery(998, "fixture", catalog, gl, rp)
	if err != nil {
		t.Fatal(err)
	}
	d, err := market.NewIncrementalDiscovery(state, pub, market.IncrementalLimits{MaxCandidates: 128, MaxPostings: 1024, MaxInputs: 256,
		Batch: 2, BurstBatch: 3, PriorityBurst: 2, FullCutoffPercent: 100, ByteBudget: 64 << 20, EvaluationTimeout: time.Second, TraceEntries: 128})
	if err != nil {
		t.Fatal(err)
	}
	engine, err := runtimev2.New(state, d, noEvidence{}, map[string]common.Address{string(pools.UniswapV3): a(600)}, 16)
	if err != nil {
		t.Fatal(err)
	}
	p := runtimev2.Publication{Head: market.HeadObservation{Number: 10, Hash: block}, Pools: ps, Policy: policy,
		Economics: market.OfflineEconomics{RiskVersion: risk, GasVersion: gas}}
	h, err := EconomicsHash(p.Economics)
	if err != nil {
		t.Fatal(err)
	}
	ref := ReferenceFrame{Chain: 998, Policy: policy, RiskVersion: risk, GasVersion: gas, EconomicsHash: h, Source: "unavailable", Result: replay.ReferenceResult{
		Block: replay.BlockRef{Anchor: replay.Anchor{Number: 10, Hash: block}}, Trace: decisiontrace.Snapshot{ObservedHead: 10}}}
	r, err := Run(ctx, engine, p, ref, Limits{Candidates: 16, Evaluations: 128, Cycles: 2})
	if err != nil || r.Complete || r.ObservedPlans != 0 || r.ScreeningRPC != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}
