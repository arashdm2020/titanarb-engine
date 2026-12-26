package market

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/titanarb/titanarb-go/internal/pools"
)

func BenchmarkP05State(b *testing.B) {
	for _, name := range []string{"apply_serial", "apply_coalesced8", "snapshot32", "restart32"} {
		b.Run(name, func(b *testing.B) {
			ctx := context.Background()
			f := newStateFixture()
			path := filepath.Join(b.TempDir(), "state.json")
			s := openFixtureState(b, path, f)
			universe := []pools.Pool{fixturePool}
			if name == "snapshot32" || name == "restart32" {
				for i := 100; i < 131; i++ {
					p := fixturePool
					p.Address = strings.ToLower(fixtureHash(uint64(i)).Hex()[26:])
					p.Address = "0x" + p.Address
					universe = append(universe, p)
				}
			}
			s.Observe(f.add(1, 1, 100, 20, false))
			if _, err := s.Advance(ctx, universe); err != nil {
				b.Fatal(err)
			}
			width := 1
			if name == "apply_coalesced8" {
				width = 8
			}
			height := uint64(1)
			samples := make([]time.Duration, b.N)
			publications := make([]time.Duration, b.N)
			readyLag := make([]time.Duration, b.N)
			b.ReportAllocs()
			b.ResetTimer()
			for i := range samples {
				var heads [8]HeadObservation
				if strings.HasPrefix(name, "apply") {
					for j := 0; j < width; j++ {
						height++
						heads[j] = f.add(height, height, height-1, 20, false)
					}
				}
				started := time.Now()
				switch name {
				case "snapshot32":
					for j := 0; j < 64; j++ {
						if len(s.Snapshot().Pools) != 32 {
							b.Fatal("invalid snapshot")
						}
					}
				case "restart32":
					if restored := openFixtureState(b, path, f); restored.Status().Applied.Number != 1 {
						b.Fatal("invalid recovery")
					}
				default:
					if width == 1 {
						s.Observe(heads[0])
					} else {
						var send sync.WaitGroup
						for j := 0; j < width; j++ {
							send.Add(1)
							go func() { defer send.Done(); s.Observe(heads[j]) }()
						}
						send.Wait()
					}
					if _, err := s.Advance(ctx, universe); err != nil {
						b.Fatal(err)
					}
					status := s.Status()
					if !status.Verified || status.Applied.Number != height {
						b.Fatal("expected applied head")
					}
					publications[i] = status.PublishDuration
					readyLag[i] = status.ObservedToApplied
				}
				samples[i] = time.Since(started)
			}
			b.StopTimer()
			reportLatency := func(series []time.Duration, label string) {
				slices.Sort(series)
				for _, q := range []int{50, 95, 99} {
					latency := series[(q*len(series)+99)/100-1]
					b.ReportMetric(float64(latency)/1000, fmt.Sprintf("p%d_%s_us", q, label))
				}
			}
			reportLatency(samples, "wave")
			if strings.HasPrefix(name, "apply") {
				reportLatency(publications, "publish")
				reportLatency(readyLag, "head_to_applied")
				b.ReportMetric(float64(b.N*width)/b.Elapsed().Seconds(), "blocks/s")
			}
			if file, err := os.Stat(path); err == nil {
				b.ReportMetric(float64(file.Size()), "journal_bytes")
			}
		})
	}
}
