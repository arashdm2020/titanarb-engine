package market

import (
	"context"
	"fmt"
	"math/big"
	"math/rand"
	"os"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

type p073Sample struct {
	publish, evaluate, oldest time.Duration
	work, depth, reused       int
}

func p073Measure(t *testing.T, name string, n, wave int, run func() p073Sample) {
	t.Helper()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	times := make([]time.Duration, n)
	var pub, eval, oldest time.Duration
	var work, depth, reused int
	for i := range times {
		start := time.Now()
		for range wave {
			p := run()
			pub += p.publish
			eval += p.evaluate
			oldest = max(oldest, p.oldest)
			work += p.work
			depth = max(depth, p.depth)
			reused += p.reused
		}
		times[i] = time.Since(start) / time.Duration(wave)
	}
	runtime.ReadMemStats(&after)
	slices.Sort(times)
	pct := func(p int) float64 { return float64(times[(p*n+99)/100-1]) / float64(time.Millisecond) }
	ops := n * wave
	var total time.Duration
	for _, tt := range times {
		total += tt
	}
	avg := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) / float64(ops) }
	t.Logf("%s n=%d wave=%d p50/p95/p99=%.3f/%.3f/%.3f ms mean=%.3f ms publish/eval=%.3f/%.3f ms work/reused=%d/%d depth=%d oldest=%s bytes/allocs=%d/%d GC=%d pause=%s",
		name, n, wave, pct(50), pct(95), pct(99), avg(total*time.Duration(wave)), avg(pub), avg(eval), work/ops, reused/ops, depth, oldest,
		(after.TotalAlloc-before.TotalAlloc)/uint64(ops), (after.Mallocs-before.Mallocs)/uint64(ops),
		after.NumGC-before.NumGC, time.Duration(after.PauseTotalNs-before.PauseTotalNs))
}

// TestP073Crossover is an opt-in end-to-end timing experiment. The direct full
// driver repeats publication, fresh local preparation and enumeration, and
// then computes every candidate using the same offline economic kernel.
func TestP073Crossover(t *testing.T) {
	if os.Getenv("TITANARB_P073_CROSSOVER") != "1" {
		t.Skip("opt-in synthetic qualification timing")
	}
	ctx := context.Background()
	policyVersion := common.Hash{1}
	for _, scale := range []int{35, 90, 180} {
		t.Run(fmt.Sprint(scale), func(t *testing.T) {
			ps, policy := discoveryBenchmarkUniverse(scale)
			l := IncrementalLimits{MaxCandidates: 50000, MaxPostings: 500000, MaxInputs: 51000, Batch: 1024, BurstBatch: 2048,
				PriorityBurst: 3, FullCutoffPercent: 100, ByteBudget: 480 << 20, EvaluationTimeout: time.Second, TraceEntries: 0}
			d, source := discoverySetup(t, ps, policy, l)
			advanceDiscovery(t, d, source, ps, 10, 10, 9, nil, false)
			e, candidates := fixtureEconomics(t, d, 1)
			order := rand.New(rand.NewSource(7070302)).Perm(len(candidates))
			if _, err := d.Publish(ctx, policyVersion, e); err != nil {
				t.Fatal(err)
			}
			drainDiscovery(t, d)
			direct, err := NewRouteDiscovery(d.publisher.chain, d.publisher.deployment, d.publisher.catalog, d.publisher.graphLimits, policy)
			if err != nil {
				t.Fatal(err)
			}
			wave, fullSamples := 1, 13
			if scale == 35 {
				wave, fullSamples = 12, 31
			}
			if scale == 90 {
				fullSamples = 101
			}
			t.Logf("%d pools %d funding assets, %d candidates", scale, len(policy.Funding), len(candidates))
			p073Measure(t, "direct-full", fullSamples, wave, func() p073Sample {
				start := time.Now()
				s := d.state.Snapshot()
				v, err := direct.Publish(ctx, s, policyVersion)
				if err != nil {
					t.Fatal(err)
				}
				f := offlineFrame{view: v, snapshot: s, economics: ownEconomics(e), pools: make(map[common.Address]int, len(s.Pools)), local: make(map[common.Address]localDiscoveryQuoter), localMu: new(sync.Mutex)}
				for i, p := range s.Pools {
					f.pools[common.HexToAddress(p.Address)] = i
				}
				p := p073Sample{publish: time.Since(start)}
				scan, err := v.Scan(ctx)
				if err != nil || !scan.Complete() {
					t.Fatal("direct full scan incomplete", err)
				}
				start = time.Now()
				for _, c := range scan.Candidates {
					if f.evaluate(ctx, c).Expected == "" {
						t.Fatal("unqualified fixture sample")
					}
				}
				p.evaluate, p.work = time.Since(start), len(scan.Candidates)
				return p
			})
			increment := func(from, to int) {
				for _, i := range order[from:to] {
					key := candidates[i].ID
					b := e.Costs[key]
					b.L1 = new(big.Int).Add(b.L1, big.NewInt(100_000_000_000))
					e.Costs[key] = b
				}
			}
			run := func(burst, changed int, global bool) p073Sample {
				var r p073Sample
				if global {
					e.GasVersion[1]++
				}
				for step := 0; step < burst; step++ {
					increment(step*changed/burst, (step+1)*changed/burst)
					begin := time.Now()
					p, err := d.Publish(ctx, policyVersion, e)
					if err != nil {
						t.Fatal(err)
					}
					r.publish += time.Since(begin)
					r.depth = max(r.depth, p.Pending)
					r.reused = p.Reused
				}
				for {
					p, err := d.Run(ctx)
					if err != nil {
						t.Fatal(err)
					}
					r.work += p.Evaluated
					r.evaluate += p.EvaluationTime
					r.oldest = max(r.oldest, p.OldestWait)
					if p.Pending == 0 && p.EnumerationComplete {
						break
					}
				}
				want := changed
				if global || changed*100 >= len(candidates)*d.limits.FullCutoffPercent {
					want = len(candidates)
				}
				if r.work != want || r.reused+r.work != len(candidates) {
					t.Fatal("crossover workload accounting", r.work, r.reused, want)
				}
				return r
			}
			// Pool fan-outs are covered separately by the P07.2 control.
			// This sweep isolates the supported route-bound cost dependency.
			fractions := []int{0, 25, 50, 65, 75, 85, 95, 100}
			if scale == 180 {
				fractions = []int{25, 75, 95, 100}
			}
			for _, fraction := range fractions {
				n := 9
				if scale == 90 && fraction == 25 {
					n = 101
				}
				p073Measure(t, fmt.Sprintf("incremental/%02d", fraction), n, wave, func() p073Sample {
					return run(1, len(candidates)*fraction/100, false)
				})
			}
			p073Measure(t, "global", 9, wave, func() p073Sample { return run(1, 0, true) })
			p073Measure(t, "three-publication-burst", 9, wave, func() p073Sample { return run(3, len(candidates)*75/100, false) })
			if scale == 90 {
				d.limits.FullCutoffPercent = 65
				p073Measure(t, "cutoff-65-at-75", 9, 1, func() p073Sample { return run(1, len(candidates)*75/100, false) })
			}
		})
	}
}
