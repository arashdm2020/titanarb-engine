package routes

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"testing"
	"time"
)

func sparseRouteFixture() []PoolTopology {
	var result []PoolTopology
	for i := 1; i <= 20; i++ {
		result = append(result, routePool(len(result), i, i%20+1))
	}
	for i := 1; i <= 15; i++ {
		result = append(result, routePool(len(result), i, (i+2)%20+1))
	}
	return result
}

func denseRouteFixture() []PoolTopology {
	var result []PoolTopology
	for i := 1; i <= 10; i++ {
		for j := i + 1; j <= 10; j++ {
			for range 2 {
				result = append(result, routePool(len(result), i, j))
			}
		}
	}
	return result
}

func latencyMetrics(b *testing.B, samples []time.Duration) {
	if len(samples) == 0 {
		return
	}
	slices.Sort(samples)
	for _, p := range []int{50, 95, 99} {
		index := (p*len(samples)+99)/100 - 1
		b.ReportMetric(float64(samples[index].Nanoseconds()), fmt.Sprintf("p%d_ns", p))
	}
	b.ReportMetric(float64(len(samples)), "samples")
}

func BenchmarkRouteTopology(b *testing.B) {
	ctx := context.Background()
	for _, f := range []struct {
		name   string
		input  []PoolTopology
		tokens int
	}{
		{"sparse35", sparseRouteFixture(), 20}, {"dense90", denseRouteFixture(), 10},
	} {
		b.Run(f.name, func(b *testing.B) {
			g, err := BuildTopology(ctx, 42161, f.input, routeGraphLimits)
			if err != nil {
				b.Fatal(err)
			}
			p := routePolicy(f.tokens)
			scan, err := g.Enumerate(ctx, p)
			if err != nil || !scan.Complete() {
				b.Fatal(scan.Stop, err)
			}
			vertices, edges, _ := g.Counts()
			metrics := func(b *testing.B) {
				b.ReportMetric(float64(vertices), "vertices")
				b.ReportMetric(float64(edges), "edges")
				b.ReportMetric(float64(len(p.Funding)), "funding")
				b.ReportMetric(float64(len(scan.Candidates)), "candidates")
			}
			duplicateInput := append(slices.Clone(f.input), f.input...)
			for _, work := range []struct {
				name string
				wave int
				run  func() error
			}{
				{"cold", 64, func() error { _, err := BuildTopology(ctx, 42161, f.input, routeGraphLimits); return err }},
				{"dedup", 64, func() error { _, err := BuildTopology(ctx, 42161, duplicateInput, routeGraphLimits); return err }},
				{"reuse", 2048, func() error {
					if !g.MatchesSorted(42161, f.input) {
						return ErrTopologyInput
					}
					return nil
				}},
				{"enumerate", 1, func() error {
					s, err := g.Enumerate(ctx, p)
					if !s.Complete() {
						return ErrTopologyLimit
					}
					return err
				}},
				{"cancelled", 2048, func() error {
					s, err := g.Enumerate(&stopAfterChecks{Context: ctx}, p)
					if s.Stop != ScanCancelled || err != context.Canceled {
						return ErrTopologyInput
					}
					return nil
				}},
			} {
				b.Run(work.name, func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						if err := work.run(); err != nil {
							b.Fatal(err)
						}
					}
					// Windows time.Now is coarse on the development host.
					// Sample wave averages separately from the benchmark.
					wave := work.wave
					if work.name == "enumerate" && f.tokens == 20 {
						wave = 512
					}
					samples := make([]time.Duration, 101)
					for i := range samples {
						start := time.Now()
						for range wave {
							if err := work.run(); err != nil {
								b.Fatal(err)
							}
						}
						samples[i] = time.Since(start) / time.Duration(wave)
					}
					latencyMetrics(b, samples)
					b.ReportMetric(float64(wave), "ops/wave")
					metrics(b)
					if work.name == "enumerate" {
						b.ReportMetric(float64(len(scan.Candidates))*float64(b.N)/b.Elapsed().Seconds(), "candidates/s")
					}
				})
			}
		})
	}
}

func TestRouteTopologyRetention(t *testing.T) {
	ctx := context.Background()
	for _, f := range []struct {
		name   string
		input  []PoolTopology
		tokens int
	}{
		{"sparse35", sparseRouteFixture(), 20}, {"dense90", denseRouteFixture(), 10},
	} {
		t.Run(f.name, func(t *testing.T) {
			const copies = 24
			graphs := make([]*Topology, copies)
			results := make([]Scan, copies)
			heap := func() uint64 { runtime.GC(); var m runtime.MemStats; runtime.ReadMemStats(&m); return m.HeapAlloc }
			before := heap()
			for i := range graphs {
				var err error
				graphs[i], err = BuildTopology(ctx, 42161, f.input, routeGraphLimits)
				if err != nil {
					t.Fatal(err)
				}
			}
			withGraphs := heap()
			for i, g := range graphs {
				var err error
				results[i], err = g.Enumerate(ctx, routePolicy(f.tokens))
				if err != nil || !results[i].Complete() {
					t.Fatal(err, results[i].Stop)
				}
			}
			withRoutes := heap()
			t.Logf("%d copies post-GC: graph %d B/view, routes %d B/scan", copies,
				(int64(withGraphs)-int64(before))/copies, (int64(withRoutes)-int64(withGraphs))/copies)
			runtime.KeepAlive(graphs)
			runtime.KeepAlive(results)
		})
	}
}
