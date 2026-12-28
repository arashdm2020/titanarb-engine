package orchestration

import (
	"context"
	"os"
	"runtime"
	"sort"
	"testing"
	"time"
)

// Opt-in measurement of the actual publication, allocation and scheduling
// boundaries. This fixture uses synthetic qualified evidence, not market data.
func TestOrchestrationStabilityMeasurement(t *testing.T) {
	if os.Getenv("TITANARB_M05_MEASURE") != "1" {
		t.Skip("set TITANARB_M05_MEASURE=1 for the bounded measurement")
	}
	for _, chains := range []int{1, 3} {
		t.Run(string(rune('0'+chains))+"-chains", func(t *testing.T) {
			c, err := New(DefaultPolicy())
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			epochs := make([]Epoch, chains)
			for i := 1; i <= chains; i++ {
				if err = c.Register(int64(i)); err != nil {
					t.Fatal(err)
				}
				if err = c.SetExposure(int64(i), nil); err != nil {
					t.Fatal(err)
				}
				epochs[i-1] = c.Observe(int64(i), hash(4), hash(5))
			}
			const iterations, records = 200, 300
			var publication, allocation, scheduling []time.Duration
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			peak := before.HeapAlloc
			goroutines := runtime.NumGoroutine()
			start := time.Now()
			for i := 0; i < iterations; i++ {
				for n, ep := range epochs {
					id := int64(n + 1)
					s := time.Now()
					release, e := c.Acquire(context.Background(), id)
					if e != nil {
						t.Fatal(e)
					}
					scheduling = append(scheduling, time.Since(s))
					s = time.Now()
					if !c.ClearPublication(ep) {
						t.Fatal("stale epoch")
					}
					for j := int64(0); j < records; j++ {
						item := evidence(id, now)
						item.ID, item.Route = hash(id*1000+j+100), hash(id*1000+j+200)
						if e = c.Publish(ep, item, now); e != nil {
							t.Fatal(e)
						}
					}
					publication = append(publication, time.Since(s))
					release()
				}
				s := time.Now()
				if len(c.Allocate(now)) != chains*records {
					t.Fatal("allocation count")
				}
				allocation = append(allocation, time.Since(s))
				if i%20 == 0 {
					var m runtime.MemStats
					runtime.ReadMemStats(&m)
					if m.HeapAlloc > peak {
						peak = m.HeapAlloc
					}
				}
			}
			elapsed := time.Since(start)
			runtime.ReadMemStats(&after)
			runtime.GC()
			var retained runtime.MemStats
			runtime.ReadMemStats(&retained)
			percentiles := func(v []time.Duration) []time.Duration {
				sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
				return []time.Duration{v[(len(v)-1)*50/100], v[(len(v)-1)*95/100], v[(len(v)-1)*99/100]}
			}
			t.Logf("cycles=%d chains=%d records/chain=%d elapsed=%v publications/s=%.0f publish-batch-p50/95/99=%v allocate-p50/95/99=%v acquire-p50/95/99=%v",
				iterations, chains, records, elapsed, float64(iterations*chains*records)/elapsed.Seconds(), percentiles(publication), percentiles(allocation), percentiles(scheduling))
			t.Logf("alloc_bytes=%d mallocs=%d gc_cycles=%d gc_pause_ns=%d heap_sample_peak=%d post_gc_heap=%d goroutines_before=%d after=%d",
				after.TotalAlloc-before.TotalAlloc, after.Mallocs-before.Mallocs, after.NumGC-before.NumGC, after.PauseTotalNs-before.PauseTotalNs,
				peak, retained.HeapAlloc, goroutines, runtime.NumGoroutine())
		})
	}
}
