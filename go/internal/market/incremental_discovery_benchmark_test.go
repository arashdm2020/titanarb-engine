package market

import (
	"context"
	"fmt"
	"math/big"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/pricing"
	"github.com/titanarb/titanarb-go/internal/routes"
)

func discoveryBenchmarkUniverse(scale int) ([]pools.Pool, routes.RoutePolicy) {
	p := discoveryPolicy()
	p.MaxWork, p.MaxCandidates = 5_000_000, 100_000
	p.Funding = []common.Address{discoveryAddress(1), discoveryAddress(2)}
	p.AllowedTokens = nil
	var ps []pools.Pool
	add := func(x, y int) {
		if x > y {
			x, y = y, x
		}
		ps = append(ps, pools.Pool{Address: discoveryAddress(2000 + len(ps)).Hex(), Token0: discoveryAddress(x).Hex(),
			Token1: discoveryAddress(y).Hex(), DEX: pools.UniswapV3, Fee: 10000})
	}
	tokens := 20
	switch scale {
	case 35:
		for i := 1; i <= 20; i++ {
			add(i, i%20+1)
		}
		for i := 1; i <= 15; i++ {
			add(i, (i+2)%20+1)
		}
	case 90, 180:
		tokens = scale / 9
		for base := 0; base < tokens; base += 10 {
			for i := base + 1; i <= base+10; i++ {
				for j := i + 1; j <= base+10; j++ {
					add(i, j)
					add(i, j)
				}
			}
		}
		if scale == 180 {
			p.Funding = append(p.Funding, discoveryAddress(11), discoveryAddress(12))
		}
	}
	for i := 1; i <= tokens; i++ {
		p.AllowedTokens = append(p.AllowedTokens, discoveryAddress(i))
	}
	return ps, p
}

func BenchmarkIncrementalDiscovery(b *testing.B) {
	ctx := context.Background()
	for _, scale := range []int{35, 90, 180} {
		b.Run(fmt.Sprint(scale), func(b *testing.B) {
			ps, policy := discoveryBenchmarkUniverse(scale)
			l := IncrementalLimits{MaxCandidates: 50000, MaxPostings: 500000, MaxInputs: 51000, Batch: 1024, BurstBatch: 2048,
				PriorityBurst: 3, FullCutoffPercent: 100, ByteBudget: 480 << 20, EvaluationTimeout: time.Second, TraceEntries: 0}
			d, source := discoverySetup(b, ps, policy, l)
			values := map[string]int{}
			// P05 normalizes pool addresses before fetching fixture state.
			advanceDiscovery(b, d, source, ps, 10, 10, 9, values, false)
			e, candidates := fixtureEconomics(b, d, 1)
			hash := common.Hash{1}
			if _, err := d.Publish(ctx, hash, e); err != nil {
				b.Fatal(err)
			}
			drainDiscovery(b, d)
			report := func(b *testing.B, samples []time.Duration, work int) {
				slices.Sort(samples)
				for _, p := range []int{50, 95, 99} {
					i := (len(samples)*p+99)/100 - 1
					b.ReportMetric(float64(samples[i].Nanoseconds()), fmt.Sprintf("p%d_ns", p))
				}
				b.ReportMetric(float64(len(samples)), "samples")
				b.ReportMetric(float64(len(candidates)), "universe")
				b.ReportMetric(float64(work)/float64(b.N), "evaluated/op")
				b.ReportMetric(float64(work)/b.Elapsed().Seconds(), "evaluated/s")
			}
			b.Run("full", func(b *testing.B) {
				var times []time.Duration
				work := 0
				b.ReportAllocs()
				for b.Loop() {
					start := time.Now()
					f := *d.frame
					f.local = make(map[common.Address]localDiscoveryQuoter)
					scan, err := f.view.Scan(ctx)
					if err != nil || !scan.Complete() {
						b.Fatal("full scan incomplete", err)
					}
					for _, c := range scan.Candidates {
						if f.evaluate(ctx, c).Expected == "" {
							b.Fatal("fixture quote/economics incomplete")
						}
					}
					work += len(scan.Candidates)
					times = append(times, time.Since(start))
				}
				report(b, times, work)
			})
			b.Run("index", func(b *testing.B) {
				var times []time.Duration
				var gcBefore, gcAfter runtime.MemStats
				runtime.GC()
				var before, retained runtime.MemStats
				runtime.ReadMemStats(&before)
				hold := &IncrementalDiscovery{frame: d.frame, limits: l}
				hold.reset()
				for !hold.indexDone {
					if err := hold.enumerate(ctx); err != nil {
						b.Fatal(err)
					}
				}
				runtime.GC()
				runtime.ReadMemStats(&retained)
				runtime.KeepAlive(hold)
				runtime.ReadMemStats(&gcBefore)
				b.ReportAllocs()
				for b.Loop() {
					at := time.Now()
					other := IncrementalDiscovery{frame: d.frame, limits: l}
					other.reset()
					for !other.indexDone {
						if err := other.enumerate(ctx); err != nil {
							b.Fatal(err)
						}
					}
					times = append(times, time.Since(at))
				}
				runtime.ReadMemStats(&gcAfter)
				b.ReportMetric(float64(int64(retained.HeapAlloc)-int64(before.HeapAlloc)), "retained_B")
				b.ReportMetric(float64(gcAfter.NumGC-gcBefore.NumGC), "gc_runs")
				report(b, times, 0)
			})
			b.Run("scheduler", func(b *testing.B) {
				var times []time.Duration
				work := 0
				b.ReportAllocs()
				for b.Loop() {
					b.StopTimer()
					for i := range d.slots {
						d.dirty(i, false)
					}
					b.StartTimer()
					at := time.Now()
					for {
						p, err := d.run(ctx, func(_ *offlineFrame, _ context.Context, c routes.Candidate) DiscoverySample {
							return d.slots[d.byID[c.ID]].sample
						})
						if err != nil {
							b.Fatal(err)
						}
						work += p.Evaluated
						if p.Pending == 0 {
							break
						}
					}
					times = append(times, time.Since(at))
				}
				report(b, times, work)
			})
			for _, scenario := range []string{"single", "multi", "global", "burst", "reorg_topology"} {
				b.Run(scenario, func(b *testing.B) {
					var times []time.Duration
					work := 0
					head := d.state.Status().Applied
					n, id := head.Number, head.Hash.Big().Uint64()
					maxAge := 0
					var maxWait time.Duration
					base := ps
					b.ReportAllocs()
					for b.Loop() {
						b.StopTimer()
						count := 1
						if scenario == "burst" {
							count = 3
						}
						for j := 0; j < count; j++ {
							oldID := id
							id++
							if scenario == "reorg_topology" && id%2 == 0 {
								oldID = d.state.Status().Applied.Parent.Big().Uint64()
								base = ps[:len(ps)-1]
							} else {
								n++
								base = ps
							}
							// Refresh all hashes. Only selected raw pool
							// states change, isolating dependency fan-out.
							values[strings.ToLower(ps[0].Address)] = int(id % 25)
							if scenario == "multi" {
								values[strings.ToLower(ps[1].Address)] = int(id % 50)
							}
							advanceDiscovery(b, d, source, base, n, id, oldID, values, true)
						}
						block := d.state.Snapshot().Status.Applied.Hash
						for key, cost := range e.Costs {
							cost.Block = block
							e.Costs[key] = cost
						}
						if scenario == "global" {
							e.GasVersion[1]++
							e.Floor++
							e.Prices[common.Address{}] = pricingFixtureRate(e.Prices[common.Address{}], int64(e.Floor))
						}
						b.StartTimer()
						at := time.Now()
						if _, err := d.Publish(ctx, hash, e); err != nil {
							b.Fatal(err)
						}
						for {
							p, err := d.Run(ctx)
							if err != nil {
								b.Fatal(err)
							}
							work += p.Evaluated
							maxAge = max(maxAge, p.OldestAge)
							maxWait = max(maxWait, p.OldestWait)
							if p.Pending == 0 && p.EnumerationComplete {
								break
							}
						}
						times = append(times, time.Since(at))
					}
					b.ReportMetric(float64(maxAge), "oldest_turns")
					b.ReportMetric(float64(maxWait.Nanoseconds()), "oldest_wait_ns")
					report(b, times, work)
				})
			}
		})
	}
}

func pricingFixtureRate(r pricing.Rate, n int64) pricing.Rate {
	r.USDBound = big.NewRat(n, 10)
	return r
}
