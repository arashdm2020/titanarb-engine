package market

import (
	"context"
	"errors"
	"math/big"
	"math/rand"
	"path/filepath"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/pricing"
	"github.com/titanarb/titanarb-go/internal/quotes"
	"github.com/titanarb/titanarb-go/internal/routes"
)

func discoveryAddress(n int) common.Address {
	var a common.Address
	a[18], a[19] = byte(n>>8), byte(n)
	return a
}

type discoverySource struct {
	*stateFixture
	values     map[common.Hash]map[string]int
	incomplete map[common.Hash]string
}

func (f discoverySource) Pool(ctx context.Context, h StateAnchor, p pools.Pool, _ bool) (pools.Pool, error) {
	tick := int32(f.values[h.Hash][p.Address])
	p.CurrentTick = &tick
	p.SqrtPriceX96, _ = dex.SqrtRatioAtTick(int(tick))
	p.Liquidity = big.NewInt(1_000_000_000_000)
	return p, ctx.Err()
}

func (f discoverySource) Ticks(ctx context.Context, h StateAnchor, p pools.Pool) (*pools.TickState, error) {
	if p.Address == f.incomplete[h.Hash] {
		return nil, nil
	}
	spacing, first, words, edge := 200, -18, 36, 20000
	if p.DEX == pools.CamelotV3 {
		spacing, first, words, edge = 1, -2, 4, 500
	}
	s := &pools.TickState{Hash: h.Hash, Spacing: spacing, FirstWord: first, Words: make([]common.Hash, words)}
	for _, i := range []int{-edge, edge} {
		n := i / spacing
		word, bit := n>>8, n&255
		s.Words[word-first][31-bit/8] |= 1 << uint(bit%8)
		liq := big.NewInt(1_000_000_000_000)
		net := new(big.Int).Set(liq)
		if i > 0 {
			net.Neg(net)
		}
		s.Ticks = append(s.Ticks, pools.InitializedTick{Index: i, LiquidityGross: liq, LiquidityNet: net})
	}
	return s, ctx.Err()
}

func discoveryPools() []pools.Pool {
	var out []pools.Pool
	for i, ends := range [][2]int{{1, 2}, {1, 2}, {3, 4}, {3, 4}, {1, 2}, {3, 4}} {
		p := pools.Pool{Address: discoveryAddress(100 + i).Hex(), Token0: discoveryAddress(ends[0]).Hex(),
			Token1: discoveryAddress(ends[1]).Hex(), DEX: pools.UniswapV3, Fee: 10000}
		if i == 4 {
			p.DEX, p.Fee = pools.CamelotV3, 0
		}
		out = append(out, p)
	}
	return out
}

func discoverySetup(t testing.TB, all []pools.Pool, policy routes.RoutePolicy, limits IncrementalLimits) (*IncrementalDiscovery, discoverySource) {
	t.Helper()
	f := discoverySource{newStateFixture(), map[common.Hash]map[string]int{}, map[common.Hash]string{}}
	s := openFixtureState(t, filepath.Join(t.TempDir(), "state.json"), f)
	catalog := make(map[common.Address]routes.Deployment)
	for _, p := range all {
		v := routes.Deployment{Factory: discoveryAddress(900), Venue: p.DEX, Protocol: quotes.UniswapV3CoreV100, Reference: quotes.UniswapV3ReferenceHash()}
		if p.Address == discoveryAddress(105).Hex() {
			v.Protocol = "unsupported"
		}
		if p.DEX == pools.CamelotV3 {
			v.Protocol, v.Reference = quotes.AlgebraV19Directional, quotes.AlgebraV19ReferenceHash()
		}
		catalog[common.HexToAddress(p.Address)] = v
	}
	g, err := NewRouteDiscovery(998, "fixture-deployment", catalog, routes.GraphLimits{MaxVertices: 1024, MaxEdges: 4096, ByteBudget: 32 << 20}, policy)
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewIncrementalDiscovery(s, g, limits)
	if err != nil {
		t.Fatal(err)
	}
	return d, f
}

func discoveryPolicy() routes.RoutePolicy {
	return routes.RoutePolicy{AavePool: discoveryAddress(501), Funding: []common.Address{discoveryAddress(1), discoveryAddress(3)},
		AllowedTokens: []common.Address{discoveryAddress(1), discoveryAddress(2), discoveryAddress(3), discoveryAddress(4)},
		MinHops:       2, MaxHops: 4, MaxCandidates: 8, MaxWork: 13, ByteBudget: 16 << 20}
}
func discoveryLimits() IncrementalLimits {
	return IncrementalLimits{MaxCandidates: 128, MaxPostings: 1024, MaxInputs: 256, Batch: 2, BurstBatch: 3,
		PriorityBurst: 2, FullCutoffPercent: 100, ByteBudget: 64 << 20, EvaluationTimeout: time.Second, TraceEntries: 2}
}

func advanceDiscovery(t testing.TB, d *IncrementalDiscovery, f discoverySource, ps []pools.Pool, number, id, parent uint64, values map[string]int, refresh bool) {
	t.Helper()
	h := f.add(number, id, parent, 0, false)
	f.values[h.Hash] = values
	if refresh {
		for i, p := range ps {
			f.logs[h.Hash] = append(f.logs[h.Hash], types.Log{BlockHash: h.Hash, BlockNumber: number, TxHash: fixtureHash(888), Index: uint(i), Address: common.HexToAddress(p.Address)})
		}
	}
	if !d.state.Observe(h) {
		t.Fatal("failed to observe fixture")
	}
	if _, err := d.state.Advance(context.Background(), ps); err != nil {
		t.Fatal(err)
	}
}

func fixtureEconomics(t testing.TB, d *IncrementalDiscovery, fee uint16) (OfflineEconomics, []routes.Candidate) {
	t.Helper()
	s := d.state.Snapshot()
	v, err := d.publisher.Publish(context.Background(), s, common.Hash{1})
	if err == nil { // Fixture inventories the complete structural universe independently of scheduler pages.
		p := v.policy
		p.MaxWork, p.MaxCandidates = 5_000_000, 100_000
		all, err := v.topology.Enumerate(context.Background(), p)
		if err != nil || !all.Complete() {
			t.Fatalf("fixture inventory %+v %v", all.Stop, err)
		}
		now := time.Unix(1_800_000_000, 0).Add(time.Duration(s.Status.Applied.Number) * time.Second)
		e := OfflineEconomics{Now: now, MaxPriceAge: time.Hour, Floor: 10, SlippageBPS: 50, RiskVersion: common.Hash{1}, GasVersion: common.Hash{1},
			Prices: map[common.Address]pricing.Rate{}, Funding: map[common.Address]OfflineFunding{}, Costs: map[common.Hash]OfflineCost{},
			Algebra: map[common.Address]quotes.AlgebraFeeWitness{}}
		for _, a := range append([]common.Address{{}}, p.Funding...) {
			dec := uint8(6)
			if a == (common.Address{}) {
				dec = 18
			}
			e.Prices[a] = pricing.Rate{Asset: pricing.Asset{ChainID: s.ChainID, Address: a, Decimals: dec}, USDBound: big.NewRat(1, 1), UpdatedAt: time.Unix(1_800_000_000, 0)}
			e.Funding[a] = OfflineFunding{big.NewInt(100_000), big.NewInt(1_000_000), big.NewInt(1_000_000), 5}
		}
		for _, c := range all.Candidates {
			e.Costs[c.ID] = OfflineCost{big.NewInt(1_000_000_000_000), big.NewInt(2_000_000_000_000), common.Hash{1}, s.Status.Applied.Hash}
		}
		for _, pool := range s.Pools {
			if pool.DEX == pools.CamelotV3 {
				a := common.HexToAddress(pool.Address)
				e.Algebra[a] = quotes.AlgebraFeeWitness{ChainID: s.ChainID, Deployment: s.Deployment, Generation: s.Generation, Block: s.Status.Applied.Hash,
					Pool: a, Operator: discoveryAddress(901), Verified: true, Unlocked: true, LastInitialized: true, Timestamp: 1, LastTimestamp: 1,
					TickSpacing: 60, FeeZto: fee, FeeOtz: fee + 1}
			}
		}
		return e, all.Candidates
	}
	t.Fatal(err)
	return OfflineEconomics{}, nil
}

func drainDiscovery(t testing.TB, d *IncrementalDiscovery) ([]DiscoveryResult, int) {
	t.Helper()
	evaluated := 0
	for range 200000 {
		p, err := d.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		evaluated += p.Evaluated
		if p.Trace.Total.Started != p.Trace.Total.Terminal || len(p.Trace.Entries) > d.limits.TraceEntries || len(p.Trace.RPCRequests) > 0 {
			t.Fatalf("trace failed reconciliation: %+v", p.Trace.Total)
		}
		if p.Pending == 0 && p.EnumerationComplete {
			r, err := d.Results()
			if err != nil && !(errors.Is(err, ErrDiscoveryIncomplete) && p.Unresolved > 0) {
				t.Fatal(err)
			}
			return r, evaluated
		}
	}
	t.Fatal("discovery did not drain")
	return nil, 0
}

// Independently call the P06 snapshot quoters and apply P01 settlement to the
// full P07.1 universe without using incremental selection or evaluate().
func referenceDiscovery(t testing.TB, d *IncrementalDiscovery, c routes.Candidate, e OfflineEconomics) DiscoverySample {
	t.Helper()
	s := d.state.Snapshot()
	v := d.frame.view
	if v.Conditions(c)&DiscoveryMathUnsupported != 0 {
		return DiscoverySample{Reason: decisiontrace.UnsupportedMath}
	}
	f := e.Funding[c.Funding]
	if f.Amount.Cmp(f.Available) > 0 || f.Amount.Cmp(f.RiskCap) > 0 {
		return DiscoverySample{Reason: decisiontrace.Funding}
	}
	native, fund := e.Prices[common.Address{}], e.Prices[c.Funding]
	if !native.Valid(e.Now, e.MaxPriceAge) || !fund.Valid(e.Now, e.MaxPriceAge) {
		return DiscoverySample{Reason: decisiontrace.UnknownPrice}
	}
	b := e.Costs[c.ID]
	if b.Block != s.Status.Applied.Hash || b.L1 == nil || b.L2 == nil {
		return DiscoverySample{Reason: decisiontrace.UnknownGas}
	}
	out := f.Amount
	for _, i := range c.Edges[:c.Hops] {
		edge, _ := v.Graph().Edge(i)
		req := quotes.LocalRequest{TokenIn: edge.From.Hex(), TokenOut: edge.To.Hex(), AmountIn: out}
		var result quotes.LocalResult
		if edge.Pool.Deployment.Venue == pools.CamelotV3 {
			q, err := s.BoundedOfflineAlgebraQuote(edge.Pool.Address.Hex(), e.Algebra[edge.Pool.Address])
			if err != nil {
				return DiscoverySample{Reason: decisiontrace.Incomplete}
			}
			result, err = q.QuoteExactInput(context.Background(), req)
			if err != nil {
				return DiscoverySample{Reason: decisiontrace.LocalQuoteFailure}
			}
		} else {
			q, err := s.BoundedOfflineV3Quote(edge.Pool.Address.Hex(), edge.Pool.Deployment.Protocol, edge.Pool.Deployment.Reference)
			if err != nil || v.poolFlags[edge.Pool.Address]&DiscoveryTicksIncomplete != 0 {
				return DiscoverySample{Reason: decisiontrace.Incomplete}
			}
			result, err = q.QuoteExactInput(context.Background(), req)
			if err != nil {
				return DiscoverySample{Reason: decisiontrace.LocalQuoteFailure}
			}
		}
		if result.InputConsumed.Cmp(out) != 0 || result.AmountOut.Sign() <= 0 {
			return DiscoverySample{Reason: decisiontrace.LocalQuoteFailure}
		}
		out = result.AmountOut
	}
	minimum := new(big.Int).Quo(new(big.Int).Mul(out, big.NewInt(int64(10_000-e.SlippageBPS))), big.NewInt(10_000))
	gas, err := pricing.NewRawAmount(native.Asset, new(big.Int).Add(b.L1, b.L2))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := pricing.ConvertCost(gas, native, fund, e.Now, e.MaxPriceAge)
	if err != nil {
		t.Fatal(err)
	}
	floor, err := e.Floor.Raw(fund, e.Now, e.MaxPriceAge)
	if err != nil {
		t.Fatal(err)
	}
	premium, err := pricing.FundingPremium(f.Amount, big.NewInt(int64(f.PremiumBPS)))
	if err != nil {
		t.Fatal(err)
	}
	actual := pricing.Evaluate(pricing.Inputs{AmountIn: f.Amount, AmountOut: out, AavePremium: premium, L2Fee: raw.Units(), MinProfit: floor.Units()})
	worst := pricing.Evaluate(pricing.Inputs{AmountIn: f.Amount, AmountOut: minimum, AavePremium: premium, L2Fee: raw.Units(), MinProfit: floor.Units()})
	reason := decisiontrace.NetProfit
	if worst.Profitable {
		reason = decisiontrace.OK
	}
	slack, err := pricing.ValueUSDMicros(new(big.Int).Sub(worst.ExpectedProfit, floor.Units()), fund, e.Now, e.MaxPriceAge)
	if err != nil {
		t.Fatal(err)
	}
	return DiscoverySample{Expected: actual.ExpectedProfit.String(), Conservative: worst.ExpectedProfit.String(),
		RequiredOutput: worst.RequiredOutput.String(), SlackMicros: slack.String(), FeasibleAtSample: worst.Profitable, Reason: reason}
}

func TestIncrementalDiscoveryParity(t *testing.T) {
	all := discoveryPools()
	d, f := discoverySetup(t, all, discoveryPolicy(), discoveryLimits())
	ctx := context.Background()
	values := map[string]int{all[1].Address: 400, all[3].Address: 600, all[4].Address: 100}
	advanceDiscovery(t, d, f, all[:4], 10, 10, 9, values, false)
	var compared, full, incremental int
	check := func(policy byte, e OfflineEconomics, candidates []routes.Candidate, want int) {
		t.Helper()
		if _, err := d.Publish(ctx, common.Hash{policy}, e); err != nil {
			t.Fatal(err)
		}
		rs, n := drainDiscovery(t, d)
		if want >= 0 && n != want {
			t.Fatalf("evaluation count %d want %d", n, want)
		}
		full += len(candidates)
		incremental += n
		by := make(map[common.Hash]DiscoveryResult, len(rs))
		for _, r := range rs {
			by[r.Current.Candidate] = r
		}
		if len(rs) != len(by) || len(by) != len(candidates) {
			t.Fatal("missing or duplicate result")
		}
		for _, c := range candidates {
			want := referenceDiscovery(t, d, c, e)
			r, ok := by[c.ID]
			if !ok || r.Sample.Expected != want.Expected || r.Sample.Conservative != want.Conservative ||
				r.Sample.RequiredOutput != want.RequiredOutput || r.Sample.SlackMicros != want.SlackMicros ||
				r.Sample.FeasibleAtSample != want.FeasibleAtSample || r.Sample.Reason != want.Reason ||
				r.Sample.Conditions&DiscoveryExecutionUnauthorized == 0 {
				t.Fatalf("candidate %x result %+v want %+v", c.ID, r.Sample, want)
			}
			compared++
		}
	}
	e, c := fixtureEconomics(t, d, 80)
	check(1, e, c, 4)
	check(1, e, c, 0)
	values[all[1].Address] += 100
	advanceDiscovery(t, d, f, all[:4], 11, 11, 10, values, true)
	e, c = fixtureEconomics(t, d, 80)
	check(1, e, c, 2)
	v := e.Funding[discoveryAddress(1)]
	v.PremiumBPS++
	e.Funding[discoveryAddress(1)] = v
	check(1, e, c, 2)
	v.Available = big.NewInt(1)
	e.Funding[discoveryAddress(1)] = v
	check(1, e, c, 2)
	v.Available = big.NewInt(2_000_000)
	v.RiskCap = big.NewInt(1_500_000)
	e.Funding[discoveryAddress(1)] = v
	check(1, e, c, 2)
	rate := e.Prices[discoveryAddress(3)]
	rate.USDBound = big.NewRat(3, 2)
	e.Prices[discoveryAddress(3)] = rate
	check(1, e, c, 2)
	e.Now = e.Now.Add(2 * time.Hour)
	check(1, e, c, 4)
	e, c = fixtureEconomics(t, d, 80)
	e.GasVersion = common.Hash{2}
	check(1, e, c, 4)
	e.Floor++
	check(2, e, c, 4)
	cost := e.Costs[c[0].ID]
	cost.L1 = new(big.Int).Mul(cost.L1, big.NewInt(2))
	e.Costs[c[0].ID] = cost
	check(2, e, c, 1)
	rng := rand.New(rand.NewSource(70702))
	for i := uint64(12); i < 24; i++ {
		j := rng.Intn(4)
		values[all[j].Address] += rng.Intn(8) + 1
		if i == 12 {
			values[all[(j+2)%4].Address] += 5
		}
		advanceDiscovery(t, d, f, all[:4], i, i, i-1, values, true)
		e, c = fixtureEconomics(t, d, 80)
		check(2, e, c, -1)
	}
	advanceDiscovery(t, d, f, all, 24, 24, 23, values, true)
	e, c = fixtureEconomics(t, d, 80)
	check(2, e, c, -1)
	beforeAlgebra := map[common.Hash]string{}
	oldResults, _ := d.Results()
	for _, r := range oldResults {
		beforeAlgebra[r.Current.Candidate] = r.Sample.Expected
	}
	e, c = fixtureEconomics(t, d, 250)
	check(2, e, c, -1)
	newResults, _ := d.Results()
	feeAffected := false
	for _, r := range newResults {
		old := beforeAlgebra[r.Current.Candidate]
		if old != "" && r.Sample.Expected != "" && old != r.Sample.Expected {
			feeAffected = true
		}
	}
	if !feeAffected {
		t.Fatal("dynamic fee fixture did not change any supported economic result")
	}
	f.incomplete[fixtureHash(25)] = all[0].Address
	advanceDiscovery(t, d, f, all, 25, 25, 24, values, true)
	e, c = fixtureEconomics(t, d, 250)
	check(2, e, c, -1)
	advanceDiscovery(t, d, f, all[:4], 25, 125, 24, values, true)
	e, c = fixtureEconomics(t, d, 80)
	check(2, e, c, -1)
	t.Logf("%d candidate comparisons, full %d / incremental %d evaluations, zero discrepancies (seed 70702)", compared, full, incremental)
}

func TestIncrementalDiscoverySupersedesAndRecovers(t *testing.T) {
	all := discoveryPools()[:4]
	d, f := discoverySetup(t, all, discoveryPolicy(), discoveryLimits())
	advanceDiscovery(t, d, f, all, 10, 10, 9, nil, true)
	e, _ := fixtureEconomics(t, d, 80)
	ctx := context.Background()
	if _, err := d.Publish(ctx, common.Hash{1}, e); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Results(); !errors.Is(err, ErrDiscoveryIncomplete) {
		t.Fatal("unfinished coverage surfaced as a complete result", err)
	}
	entered, resume := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		p, err := d.run(ctx, func(f *offlineFrame, ctx context.Context, c routes.Candidate) DiscoverySample {
			r := f.evaluate(ctx, c)
			close(entered)
			<-resume
			return r
		})
		if p.Trace.Total.Reasons[decisiontrace.Superseded] != 1 {
			err = errors.New("missing supersession attribution")
		}
		done <- err
	}()
	<-entered
	h := f.add(11, 11, 10, 0, false)
	if !d.state.Observe(h) {
		t.Fatal("observe")
	}
	if _, err := d.Results(); !errors.Is(err, errOfflineSuperseded) {
		t.Fatal("old result visible")
	}
	close(resume)
	if err := <-done; !errors.Is(err, errOfflineSuperseded) {
		t.Fatal(err)
	}
	f.reject = h.Hash
	if _, err := d.state.Advance(ctx, all); err == nil {
		t.Fatal("expected quarantine")
	}
	if _, err := d.Publish(ctx, common.Hash{1}, e); err != nil {
		t.Fatal(err)
	}
	if p, err := d.Run(ctx); !errors.Is(err, errOfflineSuperseded) || !p.StateBlocked {
		t.Fatal("quarantine ran evaluation", err)
	}
	f.reject = common.Hash{}
	advanceDiscovery(t, d, f, all, 11, 12, 10, nil, true)
	e, _ = fixtureEconomics(t, d, 80)
	if _, err := d.Publish(ctx, common.Hash{1}, e); err != nil {
		t.Fatal(err)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	p, err := d.run(cancelCtx, func(f *offlineFrame, ctx context.Context, c routes.Candidate) DiscoverySample {
		cancel()
		return f.evaluate(ctx, c)
	})
	if !errors.Is(err, context.Canceled) || p.Cancelled != 1 || p.Pending == 0 {
		t.Fatal("cancelled work lost", err)
	}
	drainDiscovery(t, d)
	e.GasVersion = common.Hash{2}
	p, err = d.Publish(ctx, common.Hash{1}, e)
	if err != nil || p.Pending != 4 {
		t.Fatal("expected queued invalidation", err)
	}
	advanceDiscovery(t, d, f, all[:3], 12, 13, 12, nil, true)
	e, _ = fixtureEconomics(t, d, 80)
	replaced, err := d.Publish(ctx, common.Hash{1}, e)
	if err != nil || replaced.Obsoleted != p.Pending {
		t.Fatal("topology replacement did not account for old pending work", err)
	}
	drainDiscovery(t, d)
}

func TestIncrementalDiscoveryExplorationAndCapacity(t *testing.T) {
	all := discoveryPools()[:4]
	limits := discoveryLimits()
	limits.Batch, limits.BurstBatch = 1, 1
	d, f := discoverySetup(t, all, discoveryPolicy(), limits)
	advanceDiscovery(t, d, f, all, 10, 10, 9, nil, true)
	e, c := fixtureEconomics(t, d, 80)
	ctx := context.Background()
	if _, err := d.Publish(ctx, common.Hash{1}, e); err != nil {
		t.Fatal(err)
	}
	drainDiscovery(t, d)
	e.GasVersion = common.Hash{2}
	seen := map[common.Hash]bool{}
	var exploration, maxAge int
	for range len(c) * (limits.PriorityBurst + 1) {
		b := e.Costs[c[0].ID]
		b.L2 = new(big.Int).Add(b.L2, big.NewInt(1))
		e.Costs[c[0].ID] = b
		if _, err := d.Publish(ctx, common.Hash{1}, e); err != nil {
			t.Fatal(err)
		}
		p, err := d.run(ctx, func(f *offlineFrame, ctx context.Context, c routes.Candidate) DiscoverySample {
			seen[c.ID] = true
			return f.evaluate(ctx, c)
		})
		if err != nil {
			t.Fatal(err)
		}
		exploration += p.Exploration
		maxAge = max(maxAge, p.OldestAge)
	}
	if len(seen) != len(c) || exploration < 2 {
		t.Fatalf("priority traffic starved backlog: %d / %d", len(seen), len(c))
	}
	t.Logf("%d candidate IDs serviced, %d exploration attempts, maximum pending age %d publication/attempt turns", len(seen), exploration, maxAge)

	limits.MaxCandidates = 2
	limited, source := discoverySetup(t, all, discoveryPolicy(), limits)
	advanceDiscovery(t, limited, source, all, 10, 10, 9, nil, true)
	input, _ := fixtureEconomics(t, limited, 80)
	if _, err := limited.Publish(ctx, common.Hash{1}, input); err != nil {
		t.Fatal(err)
	}
	for range 30 {
		p, err := limited.Run(ctx)
		if errors.Is(err, ErrDiscoveryCapacity) {
			if p.EnumerationComplete || !p.CapacityBlocked || p.Indexed != 2 || !p.StarvationRisk {
				t.Fatal("index saturation silently lost coverage")
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("expected index saturation")
}
