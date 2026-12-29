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
	"github.com/titanarb/titanarb-go/internal/optimizer"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/replay"
	"github.com/titanarb/titanarb-go/internal/runtimev2"
)

type testPlanner struct {
	cycles   []runtimev2.Cycle
	ingested bool
	calls    int
}

func (f *testPlanner) Ingest(context.Context, market.HeadObservation, []pools.Pool, common.Hash, market.OfflineEconomics) error {
	f.ingested = true
	return nil
}
func (f *testPlanner) PlanCycle(_ context.Context, _ int, _ *optimizer.SizeBudget) (runtimev2.Cycle, error) {
	if !f.ingested || f.calls >= len(f.cycles) {
		return runtimev2.Cycle{}, errors.New("unexpected cycle")
	}
	c := f.cycles[f.calls]
	f.calls++
	return c, nil
}

func testPlan(t *testing.T, block, policy, risk, gas, route common.Hash) *execution.Plan {
	t.Helper()
	asset, other, adapter := common.Address{1}, common.Address{2}, common.Address{3}
	now := time.Now().UTC()
	expiry := now.Add(time.Hour)
	s := execution.PlanSpec{Chain: 998, Signer: common.Address{4}, Destination: common.Address{5}, Funding: asset,
		Candidate: common.Hash{1}, Route: route, Block: block, Deployment: common.Hash{4}, EconomicFrame: common.Hash{5},
		RiskVersion: risk, GasVersion: gas, FundingProof: common.Hash{7}, QuoteProof: common.Hash{8}, BlockNumber: 10,
		Generation: 1, Created: now, Expires: expiry, Trace: "synthetic", Gas: 100, FeeCap: big.NewInt(10),
		TipCap: big.NewInt(1), MaxLoss: big.NewInt(1000), Expected: big.NewInt(100), Conservative: big.NewInt(90), Required: big.NewInt(10),
		Request: execution.Request{Asset: asset, Amount: big.NewInt(100), Deadline: big.NewInt(expiry.Unix()), MinProfit: big.NewInt(20),
			Steps: []execution.SwapStep{{Adapter: adapter, TokenIn: asset, TokenOut: other, AmountOutMinimum: big.NewInt(1)},
				{Adapter: adapter, TokenIn: other, TokenOut: asset, AmountOutMinimum: big.NewInt(1)}}}}
	if err := execution.BindFunding(&s, funding.LegacySource(998, common.Address{6}, asset), policy, policy, big.NewInt(101)); err != nil {
		t.Fatal(err)
	}
	p, err := execution.NewPlan(s)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func fixture(t *testing.T) (runtimev2.Publication, ReferenceFrame, runtimev2.Cycle) {
	t.Helper()
	block, policy, risk, gas, route := common.Hash{10}, common.Hash{11}, common.Hash{12}, common.Hash{13}, common.Hash{14}
	p := runtimev2.Publication{Head: market.HeadObservation{Number: 10, Hash: block}, Policy: policy, Economics: market.OfflineEconomics{RiskVersion: risk, GasVersion: gas}}
	trace := decisiontrace.NewReplay("reference", time.Now(), 10, 4)
	_, a := decisiontrace.Begin(decisiontrace.WithTrace(context.Background(), trace), "reference", route.Hex(), "100", 0, true)
	a.Finish(decisiontrace.Eligible, decisiontrace.OK, true)
	trace.End()
	ref := ReferenceFrame{Chain: 998, Policy: policy, RiskVersion: risk, GasVersion: gas, Source: "offline_reference", Complete: true,
		Assets: map[common.Hash]common.Address{route: {1}}, Result: replay.ReferenceResult{Block: replay.BlockRef{Anchor: replay.Anchor{Number: 10, Hash: block}},
			Best: []replay.Selection{{Route: route.Hex(), Amount: "100", Net: "100"}}, Trace: trace.Snapshot(10)}}
	ref.EconomicsHash, _ = EconomicsHash(p.Economics)
	c := runtimev2.Cycle{Plans: []*execution.Plan{testPlan(t, block, policy, risk, gas, route)},
		Discovery: market.DiscoveryProgress{Ref: market.DiscoveryRef{Chain: 998, Block: block, Policy: policy}, EnumerationComplete: true}}
	return p, ref, c
}

func TestCompareBoundedAndIncomplete(t *testing.T) {
	p, ref, cycle := fixture(t)
	limits := Limits{Candidates: 16, Evaluations: 128, Cycles: 2}
	f := &testPlanner{cycles: []runtimev2.Cycle{cycle}}
	r, err := Run(context.Background(), f, p, ref, limits)
	if err != nil || !r.Complete || r.Matched != 1 || r.Missing != 0 || r.Extra != 0 || r.Stages["planning_cycle"].Count != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	ref.Result.Best[0].Amount = "101"
	r, err = Run(context.Background(), &testPlanner{cycles: []runtimev2.Cycle{cycle}}, p, ref, limits)
	if err != nil || r.SizeDifferences != 1 || r.ProfitDifferences != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	ref.Result.Best[0].Amount, ref.Result.Best[0].Net = "100", "99"
	r, err = Run(context.Background(), &testPlanner{cycles: []runtimev2.Cycle{cycle}}, p, ref, limits)
	if err != nil || r.ProfitDifferences != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	cycle.Plans = nil
	cycle.Discovery.Pending = 1
	r, err = Run(context.Background(), &testPlanner{cycles: []runtimev2.Cycle{cycle, cycle}}, p, ref, limits)
	if err != nil || r.Complete || r.Unknown != 1 || r.Missing != 0 || r.Cycles != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	cycle.Discovery.Pending = 0
	r, err = Run(context.Background(), &testPlanner{cycles: []runtimev2.Cycle{cycle}}, p, ref, limits)
	if err != nil || r.Missing != 1 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestRejectMismatchedAndLostEvidence(t *testing.T) {
	p, ref, cycle := fixture(t)
	limits := Limits{16, 128, 1}
	ref.Result.Block.Hash = common.Hash{99}
	f := &testPlanner{cycles: []runtimev2.Cycle{cycle}}
	if _, err := Run(context.Background(), f, p, ref, limits); err == nil || f.ingested {
		t.Fatal("mismatched reference reached planner")
	}
	_, ref, cycle = fixture(t)
	cycle.Discovery.LocalRPC = 1
	cycle.Discovery.Trace.RPCRequests = map[string]uint64{"screening": 1}
	r, err := Run(context.Background(), &testPlanner{cycles: []runtimev2.Cycle{cycle}}, p, ref, limits)
	if err != nil || r.Complete || r.ScreeningRPC != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	_, ref, cycle = fixture(t)
	cycle.Plans = append(cycle.Plans, cycle.Plans[0])
	if _, err = Run(context.Background(), &testPlanner{cycles: []runtimev2.Cycle{cycle}}, p, ref, limits); err == nil {
		t.Fatal("duplicate plan accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = Run(ctx, &testPlanner{cycles: []runtimev2.Cycle{cycle}}, p, ref, limits); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestWindowAndCostEvidence(t *testing.T) {
	w, err := NewWindow(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	h := market.StateAnchor{Number: 1, Hash: common.Hash{1}}
	record := func(h market.StateAnchor, at time.Time) {
		t.Helper()
		if err := w.Record(998, h, at, Report{Chain: 998, Block: h.Hash, Complete: true}); err != nil {
			t.Fatal(err)
		}
	}
	record(h, at)
	record(h, at.Add(time.Second))
	h = market.StateAnchor{Number: 2, Hash: common.Hash{2}, Parent: h.Hash}
	record(h, at.Add(2*time.Second))
	if s := w.Snapshot(); s.Continuous != 2*time.Second || s.Duplicates != 1 {
		t.Fatal(s)
	}
	h.Hash = common.Hash{3}
	record(h, at.Add(3*time.Second))
	h = market.StateAnchor{Number: 3, Hash: common.Hash{4}, Parent: h.Hash}
	record(h, at.Add(2*time.Minute))
	if s := w.Snapshot(); s.Continuous != 0 || s.Reorgs != 1 || s.Gaps != 1 {
		t.Fatal(s)
	}
	i := execution.Intent{Hash: common.Hash{5}, Candidate: common.Hash{6}, Spec: execution.PlanSpec{Chain: 998}}
	s := execution.Settlement{Hash: i.Hash, Candidate: i.Candidate, Chain: 998, Block: common.Hash{7}, Number: 11, Canonical: true, Confirmed: true, NativeCost: big.NewInt(120)}
	cost, err := CompareCost(i, s, big.NewInt(100), big.NewInt(110))
	if err != nil || cost.SignedWei.Int64() != 20 || cost.AbsoluteWei.Int64() != 20 || !cost.CapBreached {
		t.Fatal(cost, err)
	}
	receipt := &types.Receipt{TxHash: s.Hash, BlockHash: s.Block, BlockNumber: big.NewInt(11), GasUsed: 60, EffectiveGasPrice: big.NewInt(2)}
	gas, err := CompareGas(i, s, receipt, 50, 55)
	if err != nil || gas.SignedUnits.Int64() != 10 || gas.AbsoluteUnits.Int64() != 10 || !gas.CapBreached {
		t.Fatal(gas, err)
	}
	receipt.TxHash = common.Hash{99}
	if _, err := CompareGas(i, s, receipt, 50, 55); err == nil {
		t.Fatal("unmatched gas accepted")
	}
	s.Canonical = false
	if _, err := CompareCost(i, s, big.NewInt(100), big.NewInt(110)); err == nil {
		t.Fatal("orphaned cost accepted")
	}
}

func TestPinnedComparisonRequiresExactScope(t *testing.T) {
	p, ref, cycle := fixture(t)
	r, err := Run(context.Background(), &testPlanner{cycles: []runtimev2.Cycle{cycle}}, p, ref, Limits{16, 128, 1})
	if err != nil {
		t.Fatal(err)
	}
	pinned := PinnedFrame{Revision: "2818273804e674bbdd4cd9dfe927ab6bb5c92c54", Chain: r.Chain, Block: r.Block,
		Policy: r.Policy, EconomicsHash: r.EconomicsHash, Complete: true, Decisions: append([]Decision(nil), r.Decisions...)}
	c, err := ComparePinned(r, pinned)
	if err != nil || !c.Complete || c.Matched != 1 {
		t.Fatal(c, err)
	}
	pinned.Decisions[0].Net = "99"
	c, err = ComparePinned(r, pinned)
	if err != nil || c.Changed != 1 {
		t.Fatal(c, err)
	}
	pinned.Decisions = append(pinned.Decisions, pinned.Decisions[0])
	if _, err = ComparePinned(r, pinned); err == nil {
		t.Fatal("duplicate accepted")
	}
	pinned.Decisions = nil
	pinned.Complete = false
	c, err = ComparePinned(r, pinned)
	if err != nil || c.Complete || c.Extra != 0 || c.Unknown != 1 {
		t.Fatal(c, err)
	}
	pinned.Block = common.Hash{99}
	if _, err = ComparePinned(r, pinned); err == nil {
		t.Fatal("wrong block accepted")
	}
}

// No method can produce a signature or submit a transaction.
type unavailableExecution struct{ calls int }

func (u *unavailableExecution) Validate(context.Context, execution.PlanSpec, string) error {
	u.calls++
	return errors.New("unavailable")
}
func (u *unavailableExecution) Simulate(context.Context, execution.PlanSpec, *types.Transaction) error {
	u.calls++
	return errors.New("unavailable")
}
func (u *unavailableExecution) Sign(context.Context, *types.Transaction) (*types.Transaction, error) {
	u.calls++
	return nil, errors.New("unavailable")
}
func (u *unavailableExecution) PendingNonce(context.Context, int64, common.Address) (uint64, error) {
	u.calls++
	return 0, errors.New("unavailable")
}
func (u *unavailableExecution) Submit(context.Context, []byte) (common.Hash, error) {
	u.calls++
	return common.Hash{}, errors.New("unavailable")
}

func TestOfflineStopPersistsAcrossRestart(t *testing.T) {
	_, ref, cycle := fixture(t)
	plan := cycle.Plans[0]
	path := filepath.Join(t.TempDir(), "intent.json")
	limits := execution.RiskLimits{Version: ref.RiskVersion, MaxBorrow: map[common.Address]*big.Int{{1}: big.NewInt(1000)},
		MaxGas: big.NewInt(2000), MaxLoss: big.NewInt(5000), MaxInflight: 1, MaxFailures: 1}
	open := func() *execution.Lifecycle {
		t.Helper()
		l, err := execution.OpenLifecycle(path, 998, plan.Spec().Signer, limits)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	l := open()
	if err := l.Stop("offline drill"); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	l = open()
	u := &unavailableExecution{}
	if _, err := l.Execute(context.Background(), plan, u, u, u, u); err == nil || u.calls != 0 {
		t.Fatal("stopped lifecycle reached services", err, u.calls)
	}
	if err := l.Resume(""); err == nil {
		t.Fatal("anonymous resume accepted")
	}
	if err := l.Resume("offline-drill"); err != nil {
		t.Fatal(err)
	}
	if err := l.Stop("offline drill complete"); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
}
