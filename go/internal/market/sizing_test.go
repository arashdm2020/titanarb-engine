package market

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/optimizer"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/pricing"
	"github.com/titanarb/titanarb-go/internal/quotes"
	"github.com/titanarb/titanarb-go/internal/routes"
)

type sizingLinearQuote struct{}

func TestBoundedVariableHopEconomicQuotes(t *testing.T) {
	asset := pricing.Asset{ChainID: 77, Address: discoveryAddress(1), Decimals: 6}
	floor, _ := pricing.NewRawAmount(asset, big.NewInt(1))
	cost, _ := pricing.NewRawAmount(asset, big.NewInt(3))
	terms, err := pricing.NewTerms(floor, cost, time.Unix(1000, 0))
	if err != nil {
		t.Fatal(err)
	}
	for hops := 2; hops <= 5; hops++ {
		f := sizeFrame{terms: terms, premium: 5, slip: 50}
		for range hops {
			f.hops = append(f.hops, sizingHop{q: sizingLinearQuote{}})
		}
		got, err := f.EvaluateSize(context.Background(), big.NewInt(10000))
		if err != nil {
			t.Fatal(err)
		}
		out := big.NewInt(10000)
		for range hops {
			out.Mul(out, big.NewInt(11)).Quo(out, big.NewInt(10))
		}
		expected := new(big.Int).Sub(out, big.NewInt(10000+5+3))
		lower := new(big.Int).Mul(out, big.NewInt(9950))
		lower.Quo(lower, big.NewInt(10000)).Sub(lower, big.NewInt(10000+5+3))
		if got.Expected.Cmp(expected) != 0 || got.Conservative.Cmp(lower) != 0 {
			t.Fatalf("%d hops: expected %s/%s got %s/%s", hops, expected, lower, got.Expected, got.Conservative)
		}
	}
}

func (sizingLinearQuote) QuoteExactInput(_ context.Context, r quotes.LocalRequest) (quotes.LocalResult, error) {
	out := new(big.Int).Mul(r.AmountIn, big.NewInt(11))
	out.Quo(out, big.NewInt(10))
	return quotes.LocalResult{InputConsumed: new(big.Int).Set(r.AmountIn), AmountOut: out}, nil
}

func TestSizingAssetUnitsAndDepeg(t *testing.T) {
	now := time.Unix(1800000000, 0)
	native := pricing.Asset{ChainID: 42161, Decimals: 18}
	nativeRate := pricing.Rate{Asset: native, USDBound: big.NewRat(3000, 1), UpdatedAt: now}
	for _, tc := range []struct {
		name     string
		decimals uint8
		usd      *big.Rat
	}{
		{"WETH", 18, big.NewRat(3000, 1)}, {"USDC", 6, big.NewRat(1, 1)},
		{"USDT", 6, big.NewRat(4, 5)}, {"ARB", 18, big.NewRat(1, 2)}, {"other", 8, big.NewRat(2, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asset := pricing.Asset{ChainID: 42161, Address: discoveryAddress(77), Decimals: tc.decimals}
			rate := pricing.Rate{Asset: asset, USDBound: tc.usd, UpdatedAt: now}
			wei, _ := pricing.NewRawAmount(native, big.NewInt(1000000000000))
			cost, err := pricing.ConvertCost(wei, nativeRate, rate, now, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			floor, err := pricing.USDMicros(5).Raw(rate, now, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			terms, err := pricing.NewTerms(floor, cost, now)
			if err != nil {
				t.Fatal(err)
			}
			sf := sizeFrame{terms: terms, premium: 5, slip: 50, hops: []sizingHop{{q: sizingLinearQuote{}}}}
			x := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(tc.decimals)), nil)
			v, err := sf.EvaluateSize(context.Background(), x)
			if err != nil {
				t.Fatal(err)
			}
			// Independent integer reconstruction of quote, slippage, premium and cost.
			y := new(big.Int).Quo(new(big.Int).Mul(x, big.NewInt(11)), big.NewInt(10))
			y.Mul(y, big.NewInt(9950)).Quo(y, big.NewInt(10000))
			premium := new(big.Int).Add(new(big.Int).Mul(x, big.NewInt(5)), big.NewInt(9999))
			premium.Quo(premium, big.NewInt(10000))
			y.Sub(y, x).Sub(y, premium).Sub(y, cost.Units())
			if v.Conservative.Cmp(y) != 0 {
				t.Fatalf("got %s want %s", v.Conservative, y)
			}
			if _, err = pricing.ConvertCost(wei, nativeRate, rate, now.Add(2*time.Hour), time.Hour); err == nil {
				t.Fatal("stale price accepted")
			}
		})
	}
}

func sizingFixture(t testing.TB) (*IncrementalDiscovery, discoverySource, OfflineEconomics, SizingItem) {
	t.Helper()
	ps := discoveryPools()[:2]
	d, source := discoverySetup(t, ps, discoveryPolicy(), discoveryLimits())
	values := map[string]int{ps[0].Address: 1000, ps[1].Address: -1000}
	advanceDiscovery(t, d, source, ps, 10, 10, 9, values, true)
	e, cs := fixtureEconomics(t, d, 80)
	if len(cs) == 0 {
		t.Fatal("no structural routes")
	}
	c := cs[0]
	fund := e.Funding[c.Funding]
	fund.Available = big.NewInt(10004)
	e.Funding[c.Funding] = fund
	if _, err := d.Publish(context.Background(), common.Hash{1}, e); err != nil {
		t.Fatal(err)
	}
	s := d.state.Snapshot()
	w := SizingFunding{Chain: s.ChainID, Provider: discoveryPolicy().AavePool, Asset: c.Funding, Block: s.Status.Applied.Hash,
		Policy: e.RiskVersion, Provenance: common.Hash{9}, Expires: e.Now.Add(time.Hour), Verified: true, Active: true,
		FlashEnabled: true, Allowed: true, Available: fund.Available, PolicyCap: big.NewInt(20000), RiskCap: fund.RiskCap, PremiumBPS: fund.PremiumBPS}
	return d, source, e, SizingItem{ID: c.ID, Options: SizingOptions{Min: big.NewInt(10000), Max: big.NewInt(10006),
		MaxEvaluations: 8, Cycle: optimizer.NewSizeBudget(8), Funding: w}}
}

func TestSizingResourceSample(t *testing.T) {
	d, _, _, item := sizingFixture(t)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	cpuBefore := processCPU()
	times := make([]time.Duration, 0, 100)
	evals := 0
	for i := 0; i < 100; i++ {
		item.Options.Cycle = optimizer.NewSizeBudget(8)
		at := preciseNow()
		r, err := d.SizeCandidate(context.Background(), item.ID, item.Options)
		times = append(times, preciseElapsed(at))
		if err != nil || r.Search.Best == nil {
			t.Fatal(r, err)
		}
		evals += r.Search.Evaluations
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(d)
	slices.Sort(times)
	t.Logf("warm local samples=100 evaluations=%d p50=%s p95=%s p99=%s heap_delta=%d bytes GC_cycles=%d process_CPU=%s",
		evals, times[49], times[94], times[98], int64(after.HeapAlloc)-int64(before.HeapAlloc), after.NumGC-before.NumGC, processCPU()-cpuBefore)
}

func BenchmarkSizingLocalWarm(b *testing.B) {
	d, _, _, item := sizingFixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		item.Options.Cycle = optimizer.NewSizeBudget(8)
		r, err := d.SizeCandidate(context.Background(), item.ID, item.Options)
		if err != nil || r.Search.Best == nil {
			b.Fatal(r, err)
		}
	}
}

func TestSizingLocalEconomicParityAndFunding(t *testing.T) {
	d, _, e, item := sizingFixture(t)
	idx := d.byID[item.ID]
	c := d.slots[idx].c
	var best *big.Int
	var profit *big.Int
	for x := int64(10000); x <= 10004; x++ {
		f := e.Funding[c.Funding]
		f.Amount = big.NewInt(x)
		e.Funding[c.Funding] = f
		ref := referenceDiscovery(t, d, c, e)
		if !ref.FeasibleAtSample {
			continue
		}
		n, ok := new(big.Int).SetString(ref.Conservative, 10)
		if !ok {
			t.Fatal("invalid reference")
		}
		if profit == nil || n.Cmp(profit) > 0 {
			best, profit = big.NewInt(x), n
		}
	}
	trace := decisiontrace.NewReplay("sizing-test", e.Now, 10, 4)
	ctx := decisiontrace.WithTrace(context.Background(), trace)
	got, err := d.SizeCandidate(ctx, item.ID, item.Options)
	if err != nil || got.Max.Int64() != 10004 || got.ExecutionAuthorized || got.Search.Qualification != "discrete_global" {
		t.Fatalf("%+v %v", got, err)
	}
	if best == nil || got.Search.Best == nil || got.Search.Best.Amount.Cmp(best) != 0 || got.Search.Best.Conservative.Cmp(profit) != 0 {
		t.Fatalf("got %+v ref %v %v", got.Search.Best, best, profit)
	}
	snap := trace.Snapshot(10)
	if len(snap.Entries) != 1 || snap.Entries[0].Sizing == nil || len(snap.RPCRequests) != 0 {
		t.Fatalf("%+v", snap.Total)
	}
	item.Options.Funding.Paused = true
	if r, err := d.SizeCandidate(ctx, item.ID, item.Options); err == nil || r.Reason != decisiontrace.Funding {
		t.Fatal(r, err)
	}
	item.Options.Funding.Paused = false
	item.Options.Funding.Expires = e.Now
	if _, err := d.SizeCandidate(ctx, item.ID, item.Options); err == nil {
		t.Fatal("expired funding accepted")
	}
}

type blockingSizeQuote struct {
	localDiscoveryQuoter
	once             sync.Once
	entered, release chan struct{}
}

func (q *blockingSizeQuote) QuoteExactInput(ctx context.Context, r quotes.LocalRequest) (quotes.LocalResult, error) {
	q.once.Do(func() { close(q.entered); <-q.release })
	return q.localDiscoveryQuoter.QuoteExactInput(ctx, r)
}

func TestSizingSupersessionDuringQuote(t *testing.T) {
	d, source, _, item := sizingFixture(t)
	c := d.slots[d.byID[item.ID]].c
	edge, _ := d.frame.view.topology.Edge(c.Edges[0])
	q, err := d.frame.quoter(edge)
	if err != nil {
		t.Fatal(err)
	}
	block := &blockingSizeQuote{localDiscoveryQuoter: q, entered: make(chan struct{}), release: make(chan struct{})}
	d.frame.localMu.Lock()
	d.frame.local[edge.Pool.Address] = block
	d.frame.localMu.Unlock()
	head := source.add(11, 11, 10, 0, false)
	type outcome struct {
		r   SizingResult
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		r, err := d.SizeCandidate(context.Background(), item.ID, item.Options)
		done <- outcome{r, err}
	}()
	<-block.entered
	if !d.state.Observe(head) {
		t.Fatal("head rejected")
	}
	close(block.release)
	got := <-done
	if !errors.Is(got.err, errOfflineSuperseded) || got.r.Search.Best != nil || got.r.Reason != decisiontrace.Superseded {
		t.Fatalf("%+v %v", got.r, got.err)
	}
}

func TestSizingBatchBounded(t *testing.T) {
	d, _, _, item := sizingFixture(t)
	cycle := optimizer.NewSizeBudget(3)
	items := []SizingItem{item, item, item}
	got, err := d.SizeBatch(context.Background(), items, 0, cycle, time.Second)
	if err != nil || len(got.Results) != 1 || got.Deferred != 2 || got.Next != 1 || cycle.Used() != 3 {
		// Exhaustion may consume the entire cycle without a final check.
		t.Fatalf("%+v %v used=%d", got, err, cycle.Used())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = d.SizeBatch(ctx, items, 1, optimizer.NewSizeBudget(8), time.Second); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestSizingMultiHopLocalReferences(t *testing.T) {
	for _, hops := range []int{2, 3, 4} {
		t.Run(fmt.Sprint(hops), func(t *testing.T) {
			var ps []pools.Pool
			for i := 0; i < hops; i++ {
				a, b := i+1, i+2
				if i == hops-1 {
					a, b = 1, hops
				}
				if a > b {
					a, b = b, a
				}
				ps = append(ps, pools.Pool{Address: discoveryAddress(300 + i).Hex(), Token0: discoveryAddress(a).Hex(),
					Token1: discoveryAddress(b).Hex(), DEX: pools.UniswapV3, Fee: 10000})
			}
			ps[1].DEX, ps[1].Fee = pools.CamelotV3, 0
			policy := discoveryPolicy()
			policy.MinHops, policy.MaxHops = hops, hops
			d, source := discoverySetup(t, ps, policy, discoveryLimits())
			advanceDiscovery(t, d, source, ps, 10, 10, 9, nil, true)
			e, cs := fixtureEconomics(t, d, 80)
			if _, err := d.Publish(context.Background(), common.Hash{1}, e); err != nil {
				t.Fatal(err)
			}
			drainDiscovery(t, d)
			var c routes.Candidate
			for _, v := range cs {
				if v.Funding == discoveryAddress(1) {
					c = v
					break
				}
			}
			if c.Hops == 0 {
				t.Fatal("missing route")
			}
			for _, idx := range c.Edges[:c.Hops] {
				edge, _ := d.frame.view.topology.Edge(idx)
				if _, err := d.frame.quoter(edge); err != nil {
					t.Fatalf("pool %s venue %s: %v", edge.Pool.Address, edge.Pool.Deployment.Venue, err)
				}
			}
			f := e.Funding[c.Funding]
			s := d.state.Snapshot()
			opts := SizingOptions{Min: big.NewInt(10000), Max: big.NewInt(10003), MaxEvaluations: 5, Cycle: optimizer.NewSizeBudget(5),
				Funding: SizingFunding{Chain: s.ChainID, Provider: policy.AavePool, Asset: c.Funding, Block: s.Status.Applied.Hash,
					Policy: e.RiskVersion, Provenance: common.Hash{9}, Expires: e.Now.Add(time.Hour), Verified: true, Active: true,
					FlashEnabled: true, Allowed: true, Available: f.Available, PolicyCap: f.Available, RiskCap: f.RiskCap, PremiumBPS: f.PremiumBPS}}
			var want *big.Int
			for x := int64(10000); x <= 10003; x++ {
				f.Amount = big.NewInt(x)
				e.Funding[c.Funding] = f
				ref := referenceDiscovery(t, d, c, e)
				v, ok := new(big.Int).SetString(ref.Conservative, 10)
				if !ok {
					t.Fatalf("reference unavailable: %+v", ref)
				}
				if want == nil || v.Cmp(want) > 0 {
					want = v
				}
			}
			got, err := d.SizeCandidate(context.Background(), c.ID, opts)
			if err != nil || got.Search.Qualification != "discrete_global" || got.Search.Analytical == nil ||
				got.Search.Analytical.Conservative.Cmp(want) != 0 {
				t.Fatalf("%+v %v want %v", got, err, want)
			}
		})
	}
}
