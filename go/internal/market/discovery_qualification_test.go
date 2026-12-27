package market

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/routes"
)

func TestP073SeededFullIncrementalParity(t *testing.T) {
	ctx := context.Background()
	const seed = 7070301
	rng := rand.New(rand.NewSource(seed))
	var compared, evaluated, reused int
	for fixture := 0; fixture < 16; fixture++ {
		t.Run(fmt.Sprint(fixture), func(t *testing.T) {
			var all []pools.Pool
			for i, pair := range [][2]int{{1, 2}, {1, 2}, {2, 3}, {3, 4}, {1, 4}, {1, 3}, {2, 4}, {3, 4}} {
				p := pools.Pool{Address: strings.ToLower(discoveryAddress(300 + i).Hex()), Token0: discoveryAddress(pair[0]).Hex(),
					Token1: discoveryAddress(pair[1]).Hex(), DEX: pools.UniswapV3, Fee: 10000}
				if i == 1 || i == 3 && fixture%2 == 0 {
					p.DEX, p.Fee = pools.CamelotV3, 0
				}
				all = append(all, p)
			}
			limits := discoveryLimits()
			limits.MaxCandidates, limits.MaxPostings, limits.MaxInputs = 512, 6000, 1024
			limits.Batch, limits.BurstBatch = 3+fixture%5, 8
			limits.TraceEntries = limits.BurstBatch
			limits.PriorityBurst = 1 + fixture%4
			if fixture%2 == 1 {
				limits.FullCutoffPercent = 65
			}
			d, source := discoverySetup(t, all, discoveryPolicy(), limits)
			values := map[string]int{}
			for _, p := range all {
				values[p.Address] = rng.Intn(250) - 125
			}
			number, id := uint64(10), uint64(10)
			advanceDiscovery(t, d, source, all[:7], number, id, 9, values, false)
			check := func(e OfflineEconomics, c []routes.Candidate, policy byte) {
				t.Helper()
				p, err := d.Publish(ctx, common.Hash{policy}, e)
				if err != nil {
					t.Fatal(err)
				}
				var terminal []decisiontrace.Entry
				for {
					batch, err := d.Run(ctx)
					if err != nil || batch.LocalRPC != 0 || batch.Trace.Total.Terminal != uint64(batch.Evaluated) ||
						len(batch.Trace.Entries) != batch.Evaluated {
						t.Fatalf("batch ledger did not reconcile: %+v %v", batch.Trace.Total, err)
					}
					terminal = append(terminal, batch.Trace.Entries...)
					if batch.Pending == 0 && batch.EnumerationComplete {
						break
					}
				}
				r, err := d.Results()
				unresolved := 0
				for _, result := range r {
					if result.Sample.Expected == "" {
						unresolved++
					}
				}
				if err != nil && !(errors.Is(err, ErrDiscoveryIncomplete) && unresolved > 0) || err == nil && unresolved > 0 {
					t.Fatal(err)
				}
				n := len(terminal)
				evaluated += n
				reused += p.Reused
				if len(r) != len(c) || len(c) != p.Reused+n {
					t.Fatalf("work reconciliation results=%d universe=%d reused=%d evaluated=%d", len(r), len(c), p.Reused, n)
				}
				ids := make(map[common.Hash]DiscoveryResult, len(r))
				for _, x := range r {
					ids[x.Current.Candidate] = x
				}
				if len(ids) != len(r) {
					t.Fatal("duplicate candidate")
				}
				expected := make(map[common.Hash]DiscoverySample, len(c))
				for _, x := range c {
					want := referenceDiscovery(t, d, x, e)
					expected[x.ID] = want
					got, ok := ids[x.ID]
					if !ok || got.Current.Snapshot != p.Ref || got.Current.EconomicFrame != p.EconomicFrame || got.Sample.Origin.Candidate != x.ID ||
						got.Sample.Expected != want.Expected || got.Sample.Conservative != want.Conservative ||
						got.Sample.RequiredOutput != want.RequiredOutput || got.Sample.SlackMicros != want.SlackMicros ||
						got.Sample.Reason != want.Reason || got.Sample.FeasibleAtSample != want.FeasibleAtSample ||
						got.Sample.Conditions&DiscoveryExecutionUnauthorized == 0 {
						t.Fatalf("candidate %s got %+v want %+v", x.ID, got, want)
					}
					compared++
				}
				for _, entry := range terminal {
					want, ok := expected[common.HexToHash(entry.Route)]
					outcome, reason := decisiontrace.Deferred, want.Reason
					if want.Expected != "" {
						outcome = decisiontrace.Rejected
						if reason == decisiontrace.OK {
							reason = decisiontrace.AnalysisOnly
						}
					}
					if !ok || entry.Outcome != outcome || entry.Reason != reason {
						t.Fatalf("ledger terminal %+v, want %s %s", entry, outcome, reason)
					}
				}
			}
			e, c := fixtureEconomics(t, d, 100)
			check(e, c, 1)
			for stage := 0; stage < 9; stage++ {
				switch stage {
				case 0: // Same-block route-cost change.
					key := c[rng.Intn(len(c))].ID
					b := e.Costs[key]
					b.L1 = new(big.Int).Add(b.L1, big.NewInt(int64(rng.Intn(990)+10)))
					e.Costs[key] = b
				case 1:
					b := e.Funding[discoveryAddress(3)]
					b.PremiumBPS = uint16(4 + rng.Intn(80))
					e.Funding[discoveryAddress(3)] = b
					r := e.Prices[discoveryAddress(1)]
					r.USDBound = big.NewRat(int64(14+rng.Intn(10)), 19)
					e.Prices[discoveryAddress(1)] = r
				case 2:
					e.Now = e.Now.Add(2 * time.Hour)
				case 3, 4:
					parent := id
					id++
					number++
					values[all[rng.Intn(7)].Address] += 3
					if stage == 4 {
						source.incomplete[fixtureHash(id)] = all[0].Address
					}
					advanceDiscovery(t, d, source, all[:7], number, id, parent, values, true)
					e, c = fixtureEconomics(t, d, 180)
				case 5:
					e, c = fixtureEconomics(t, d, uint16(400+rng.Intn(80)))
					e.GasVersion = common.Hash{2}
					e.Floor++
				case 6:
					parent := id
					id++
					number++
					advanceDiscovery(t, d, source, all, number, id, parent, values, true)
					e, c = fixtureEconomics(t, d, 180)
				case 7:
					// Same-height replacement with one pool removed.
					advanceDiscovery(t, d, source, all[:7], number, id+100, id-1, values, true)
					e, c = fixtureEconomics(t, d, 190)
				case 8:
					delete(e.Costs, c[len(c)/2].ID)
				}
				check(e, c, byte(1+stage/5))
			}
		})
	}
	t.Logf("seed %d: 16 fixtures, 160 publications, %d candidate comparisons, %d evaluated, %d reused, zero discrepancies", seed, compared, evaluated, reused)
}

func TestP073SameBlockEconomicIdentity(t *testing.T) {
	ctx := context.Background()
	ps := discoveryPools()[:4]
	d, f := discoverySetup(t, ps, discoveryPolicy(), discoveryLimits())
	advanceDiscovery(t, d, f, ps, 10, 10, 9, nil, true)
	e, c := fixtureEconomics(t, d, 100)
	policy := common.Hash{1}
	if _, err := d.Publish(ctx, policy, e); err != nil {
		t.Fatal(err)
	}
	first, _ := drainDiscovery(t, d)
	changed := c[0].ID
	cost := e.Costs[changed]
	cost.L1 = new(big.Int).Mul(cost.L1, big.NewInt(100))
	e.Costs[changed] = cost
	if _, err := d.Publish(ctx, policy, e); err != nil {
		t.Fatal(err)
	}
	second, n := drainDiscovery(t, d)
	if n != 1 {
		t.Fatal("localized work", n)
	}
	for i, a := range first {
		b := second[i]
		if a.Current.Candidate != b.Current.Candidate || a.Current.Snapshot != b.Current.Snapshot || a.Current == b.Current {
			t.Fatal("same-block economic frames alias or structural identity changed")
		}
		if b.Current.Candidate == changed {
			if a.Sample.Expected == b.Sample.Expected || b.Sample.Origin != b.Current {
				t.Fatal("new result provenance invalid")
			}
		} else if a.Sample.Origin != b.Sample.Origin {
			t.Fatal("reuse lost original provenance")
		}
	}
}

func TestP073CapacityAccountingRecovery(t *testing.T) {
	ctx := context.Background()
	ps := discoveryPools()[:4]
	l := discoveryLimits()
	l.MaxInputs = 16
	d, f := discoverySetup(t, ps, discoveryPolicy(), l)
	advanceDiscovery(t, d, f, ps, 10, 10, 9, nil, true)
	e, _ := fixtureEconomics(t, d, 100)
	policy := common.Hash{1}
	initial, err := d.Publish(ctx, policy, e)
	if err != nil || initial.Pending == 0 {
		t.Fatal("expected queued work", err)
	}
	tooLarge := e
	tooLarge.Costs = map[common.Hash]OfflineCost{}
	for n := 0; n < 17; n++ {
		tooLarge.Costs[common.Hash{byte(n)}] = OfflineCost{}
	}
	for i, want := range []int{initial.Pending, 0} {
		p, err := d.Publish(ctx, policy, tooLarge)
		if !errors.Is(err, ErrDiscoveryCapacity) || p.Obsoleted != want {
			t.Errorf("overload %d obsolete=%d want %d err %v", i, p.Obsoleted, want, err)
		}
	}
	if r, err := d.Results(); len(r) != 0 || err == nil {
		t.Fatal("blocked publication returned complete results")
	}
	next, err := d.Publish(ctx, policy, e)
	if err != nil || next.Obsoleted != 0 {
		t.Fatalf("recovery counted obsolete work again: %d %v", next.Obsoleted, err)
	}
	drainDiscovery(t, d)
}

func TestP073PriorityProgressUnderSustainedLoad(t *testing.T) {
	ctx := context.Background()
	ps, policy := discoveryBenchmarkUniverse(35)
	limits := discoveryLimits()
	limits.Batch, limits.BurstBatch, limits.PriorityBurst = 1, 1, 3
	d, f := discoverySetup(t, ps, policy, limits)
	advanceDiscovery(t, d, f, ps, 10, 10, 9, nil, false)
	e, c := fixtureEconomics(t, d, 100)
	if _, err := d.Publish(ctx, common.Hash{1}, e); err != nil {
		t.Fatal(err)
	}
	drainDiscovery(t, d)
	e.GasVersion = common.Hash{2}
	hot := c[len(c)-1].ID
	first := map[common.Hash]int{}
	var oldest, priorityAttempts, fifo int
	for turn := 1; turn <= len(c)*(limits.PriorityBurst+1); turn++ {
		b := e.Costs[hot]
		b.L2 = new(big.Int).Add(b.L2, big.NewInt(1))
		e.Costs[hot] = b
		p, err := d.Publish(ctx, common.Hash{1}, e)
		if err != nil {
			t.Fatal(err)
		}
		if p.Pending > len(c) {
			t.Fatal("duplicate pending work")
		}
		if _, err := d.Results(); !errors.Is(err, ErrDiscoveryIncomplete) {
			t.Fatal("pending frame looked complete", err)
		}
		p, err = d.Run(ctx)
		if err != nil || p.Evaluated != 1 || p.Trace.Total.Terminal != 1 || len(p.Trace.Entries) != 1 {
			t.Fatal("unreconciled batch", err)
		}
		eid := common.HexToHash(p.Trace.Entries[0].Route)
		if _, ok := first[eid]; !ok {
			first[eid] = turn
		}
		fifo += p.Exploration
		priorityAttempts += 1 - p.Exploration
		oldest = max(oldest, p.OldestAge)
	}
	for i, c := range c {
		if first[c.ID] == 0 || first[c.ID] > (i+1)*(limits.PriorityBurst+1) {
			t.Fatalf("candidate %d missed FIFO service bound: %d", i, first[c.ID])
		}
	}
	if priorityAttempts == 0 || fifo == 0 {
		t.Fatal("fixture did not exercise both queues")
	}
	t.Logf("%d candidate IDs, %d priority and %d oldest-work attempts, maximum pending age %d turns", len(first), priorityAttempts, fifo, oldest)
}

func TestP073SupersessionAfterEconomicPublication(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ps := discoveryPools()[:4]
	d, f := discoverySetup(t, ps, discoveryPolicy(), discoveryLimits())
	advanceDiscovery(t, d, f, ps, 10, 10, 9, nil, true)
	e, _ := fixtureEconomics(t, d, 50)
	if _, err := d.Publish(ctx, common.Hash{1}, e); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	type completion struct {
		p   DiscoveryProgress
		err error
	}
	done := make(chan completion, 1)
	go func() {
		p, err := d.run(ctx, func(f *offlineFrame, ctx context.Context, c routes.Candidate) DiscoverySample {
			r := f.evaluate(ctx, c)
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
			}
			return r
		})
		done <- completion{p, err}
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	e.Floor++
	if _, err := d.Publish(ctx, common.Hash{1}, e); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Run(ctx); !errors.Is(err, ErrDiscoveryBusy) {
		t.Fatal("second worker entered", err)
	}
	close(release)
	select {
	case x := <-done:
		if !errors.Is(x.err, errOfflineSuperseded) || x.p.Trace.Total.Reasons[decisiontrace.Superseded] != 1 {
			t.Fatal(x.err, x.p.Trace.Total)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	r, n := drainDiscovery(t, d)
	if len(r) != n {
		t.Fatal("new publication reused superseded output")
	}
}
