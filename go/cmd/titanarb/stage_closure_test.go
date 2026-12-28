package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/market"
	"github.com/titanarb/titanarb-go/internal/optimizer"
	"github.com/titanarb/titanarb-go/internal/orchestration"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/pricing"
	"github.com/titanarb/titanarb-go/internal/quotes"
	"github.com/titanarb/titanarb-go/internal/routes"
	"github.com/titanarb/titanarb-go/internal/rpc"
	"github.com/titanarb/titanarb-go/internal/runtimev2"
)

type stageState struct{ orchestrationState }

func (stageState) Header(_ context.Context, h common.Hash) (market.StateHeader, error) {
	n := h.Big().Uint64()
	return market.StateHeader{StateAnchor: market.StateAnchor{Number: n, Hash: h, Parent: fixtureHash(int64(n - 1))}}, nil
}

type stageSample struct {
	stages                                    map[string]time.Duration
	evaluated, deferred, reused, queue, plans int
}

func stagePercentiles(values []time.Duration) string {
	if len(values) == 0 {
		return "unmeasured"
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	return fmt.Sprintf("%v/%v/%v", values[(len(values)-1)*50/100], values[(len(values)-1)*95/100], values[(len(values)-1)*99/100])
}

// TestM05StageMeasurements measures the same bounded fixture per chain.
// Nested stage wall times overlap and must not be added together.
func TestM05StageMeasurements(t *testing.T) {
	if os.Getenv("TITANARB_M05_STAGE") != "1" {
		t.Skip("opt-in offline measurement")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": "0xa"})
	}))
	defer server.Close()
	client := rpc.New(server.URL, time.Second, 0, nil)
	for _, mode := range []string{"incremental", "global-invalidation"} {
		for _, count := range []int{1, 3} {
			for trial := 0; trial < 3; trial++ {
				coord, err := orchestration.New(orchestration.DefaultPolicy())
				if err != nil {
					t.Fatal(err)
				}
				fs := make([]stageFixture, count)
				for i := range fs {
					fs[i] = newStageFixture(t, int64(i+1))
					if err = coord.Register(int64(i + 1)); err != nil {
						t.Fatal(err)
					}
					if err = coord.SetExposure(int64(i+1), nil); err != nil {
						t.Fatal(err)
					}
				}
				// Enumerate the retained topology separately from the warm
				// publication path measured below.
				var enumeration []time.Duration
				for n := 0; n < 60; n++ {
					start := time.Now()
					scan, e := fs[0].graph.Enumerate(context.Background(), fs[0].policy)
					enumeration = append(enumeration, time.Since(start))
					if e != nil || !scan.Complete() {
						t.Fatal("enumeration", e)
					}
				}
				var before, after runtime.MemStats
				runtime.GC()
				runtime.ReadMemStats(&before)
				peak := before.HeapAlloc
				cpu := []metrics.Sample{{Name: "/cpu/classes/user:cpu-seconds"}}
				metrics.Read(cpu)
				cpuStart := cpu[0].Value.Float64()
				start := time.Now()
				results := make(chan stageSample, count*60)
				var workers sync.WaitGroup
				for i := range fs {
					workers.Add(1)
					go func(i int) {
						defer workers.Done()
						f, chain := &fs[i], int64(i+1)
						for n := 0; n < 60; n++ {
							head := market.HeadObservation{Number: uint64(10 + n), Hash: fixtureHash(int64(10 + n)), At: time.Now()}
							for k, v := range f.economics.Costs {
								v.Block = head.Hash
								if mode == "global-invalidation" {
									v.L1 = new(big.Int).Add(big.NewInt(1000000000000), big.NewInt(int64(n)))
								}
								f.economics.Costs[k] = v
							}
							f.economics.Now = time.Now().UTC()
							trace := decisiontrace.NewAt(time.Now(), head.Number, "offline", 1024)
							ctx := decisiontrace.WithTrace(context.Background(), trace)
							all := decisiontrace.Start(ctx, "end_to_end", "offline")
							if _, e := client.BlockNumber(ctx); e != nil {
								t.Error(e)
								return
							}
							epoch := coord.Observe(chain, head.Hash, fixtureHash(20))
							queueStart := time.Now()
							release, e := coord.Acquire(ctx, chain)
							queue := time.Since(queueStart)
							if e != nil {
								t.Error(e)
								return
							}
							if !f.state.Observe(head) {
								release()
								t.Error("head rejected")
								return
							}
							if e = f.engine.IngestObserved(ctx, head, f.pools, fixtureHash(1), f.economics); e != nil {
								release()
								t.Error(e)
								return
							}
							cycle, e := f.engine.PlanCycle(ctx, 16, optimizer.NewSizeBudget(128))
							if e != nil {
								release()
								t.Error(e)
								return
							}
							endPublish := decisiontrace.Start(ctx, "opportunity_publication", "offline")
							published, _ := publishOpportunities(coord, epoch, fixtureHash(20), cycle, f.economics)
							endPublish()
							endAllocate := decisiontrace.Start(ctx, "allocation", "offline")
							_ = coord.Allocate(time.Now())
							endAllocate()
							depth := coord.Status().Queued
							release()
							all()
							trace.End()
							snap := trace.Snapshot(head.Number)
							snap.WallNS["scheduler_queue"] = queue
							// Discovery owns a nested P02 trace. Its stage wall
							// unions are reported separately from the outer trace.
							for stage, duration := range cycle.Discovery.Trace.WallNS {
								snap.WallNS[stage] = duration
							}
							results <- stageSample{snap.WallNS, cycle.Discovery.Evaluated, cycle.Deferred, cycle.Discovery.Reused, depth, published}
						}
					}(i)
				}
				workers.Wait()
				elapsed := time.Since(start)
				close(results)
				runtime.ReadMemStats(&after)
				if after.HeapAlloc > peak {
					peak = after.HeapAlloc
				}
				metrics.Read(cpu)
				cpuUsed := cpu[0].Value.Float64() - cpuStart
				stages := map[string][]time.Duration{}
				evaluated, deferred, reused, depth, plans, samples := 0, 0, 0, 0, 0, 0
				for s := range results {
					samples++
					evaluated += s.evaluated
					deferred += s.deferred
					reused += s.reused
					plans += s.plans
					if s.queue > depth {
						depth = s.queue
					}
					for k, v := range s.stages {
						stages[k] = append(stages[k], v)
					}
				}
				if samples != count*60 || plans == 0 || evaluated == 0 {
					t.Fatal("incomplete stage workload", samples, plans, evaluated)
				}
				t.Logf("mode=%s chains=%d trial=%d blocks=%d elapsed=%v blocks/s=%.1f evaluated=%d plans=%d deferred=%d reused=%d max_queue=%d cpu_user_s=%.3f alloc_bytes=%d allocs=%d gc=%d gc_pause=%v heap_sample_peak=%d rpc_http=%d enumeration_p50/95/99=%s",
					mode, count, trial, samples, elapsed, float64(samples)/elapsed.Seconds(), evaluated, plans, deferred, reused, depth, cpuUsed,
					after.TotalAlloc-before.TotalAlloc, after.Mallocs-before.Mallocs, after.NumGC-before.NumGC,
					time.Duration(after.PauseTotalNs-before.PauseTotalNs), peak, samples, stagePercentiles(enumeration))
				keys := make([]string, 0, len(stages))
				for k := range stages {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					t.Logf("mode=%s chains=%d trial=%d stage=%s n=%d p50/95/99=%s", mode, count, trial, k, len(stages[k]), stagePercentiles(stages[k]))
				}
				var held []func()
				for i := 1; i <= min(count, 2); i++ {
					release, e := coord.Acquire(context.Background(), int64(i))
					if e != nil {
						t.Fatal(e)
					}
					held = append(held, release)
				}
				var cancellations []time.Duration
				for n := 0; n < 20; n++ {
					ctx, cancel := context.WithTimeout(context.Background(), 2*time.Millisecond)
					start := time.Now()
					release, e := coord.Acquire(ctx, int64(count))
					cancellations = append(cancellations, time.Since(start))
					cancel()
					if e == nil {
						release()
						t.Fatal("saturated queue unexpectedly admitted work")
					}
				}
				for _, release := range held {
					release()
				}
				t.Logf("mode=%s chains=%d trial=%d saturated_cancel_p50/95/99=%s", mode, count, trial, stagePercentiles(cancellations))
			}
		}
	}
}

type stageFixture struct {
	state     *market.CanonicalState
	discovery *market.IncrementalDiscovery
	engine    *runtimev2.Engine
	economics market.OfflineEconomics
	pools     []pools.Pool
	graph     *routes.Topology
	policy    routes.RoutePolicy
}

func newStageFixture(t *testing.T, chain int64) stageFixture {
	t.Helper()
	ctx := context.Background()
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
	state, err := market.OpenCanonicalState(filepath.Join(t.TempDir(), "state.json"), chain, "fixture", stageState{})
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
	return stageFixture{state, discovery, engine, econ, ps, graph, policy}
}
