package quotes

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/pools"
)

func algebraFixture() (LocalState, AlgebraFeeWitness) {
	s := localFixture()
	s.ProtocolVersion, s.ReferenceHash = AlgebraV19Directional, AlgebraV19ReferenceHash()
	s.Pool.DEX = pools.CamelotV3
	s.Pool.TickState.Spacing, s.Pool.TickState.FirstWord = 1, -3
	s.Pool.TickState.Words = make([]common.Hash, 6)
	for _, t := range s.Pool.TickState.Ticks {
		word, bit := t.Index>>8, t.Index&255
		s.Pool.TickState.Words[word+3][31-bit/8] |= byte(1 << (bit % 8))
	}
	w := AlgebraFeeWitness{ChainID: s.ChainID, Deployment: s.Deployment, Block: s.Block, Generation: s.Generation,
		Pool: common.HexToAddress(s.Pool.Address), Operator: common.HexToAddress("0x0123"), Timestamp: 100000, LastTimestamp: 100000,
		Verified: true, Unlocked: true, LastInitialized: true, FeeZto: 100, FeeOtz: 500, TickSpacing: 200}
	return s, w
}

func TestAlgebraMissingFeeStateAndIdentity(t *testing.T) {
	s, w := algebraFixture()
	w.Timestamp++
	if _, err := NewBoundedOfflineAlgebra(s, w); !errors.Is(err, ErrAlgebraFeeState) {
		t.Fatal(err)
	}
	w.Timestamp = w.LastTimestamp
	w.Generation++
	if _, err := NewBoundedOfflineAlgebra(s, w); !errors.Is(err, ErrAlgebraFeeState) {
		t.Fatal(err)
	}
	w.Generation = s.Generation
	w.ActiveIncentive = common.HexToAddress("0x20")
	if _, err := NewBoundedOfflineAlgebra(s, w); !errors.Is(err, ErrLocalUnsupported) {
		t.Fatal(err)
	}
	w.ActiveIncentive = common.Address{}
	w.Block = common.HexToHash("0x45")
	if _, err := NewBoundedOfflineAlgebra(s, w); !errors.Is(err, ErrAlgebraFeeState) {
		t.Fatal(err)
	}
}

func TestAlgebraProofBackedRejectsMissingProof(t *testing.T) {
	s, w := algebraFixture()
	trust := dex.AlgebraIVTrust{Token0: common.HexToAddress(s.Pool.Token0), Token1: common.HexToAddress(s.Pool.Token1)}
	if q, err := NewProofBackedOfflineAlgebra(s, w, dex.AlgebraSparseInput{}, trust, dex.AlgebraIVProof{}); err == nil || q != nil {
		t.Fatal("snapshot verification flag admitted a quote without independent evidence")
	}
}

func TestAlgebraObservationWrapAndDirection(t *testing.T) {
	s, w := algebraFixture()
	w.TimepointIndex, w.Timestamp, w.LastTimestamp = 65535, 3, ^uint32(0)
	w.Update = &AlgebraFeeUpdate{Block: w.Block, Pool: w.Pool, Operator: w.Operator, Verified: true, Index: 0,
		StartTimestamp: ^uint32(0), EndTimestamp: 3, StartIsOldest: true,
		StartVolatility: new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 88), big.NewInt(2)),
		EndVolatility:   big.NewInt(2), StartVolume: new(big.Int), EndVolume: new(big.Int),
		ConfigZto: dex.AlgebraV19FeeConfig{BaseFee: 120, Gamma1: 1, Gamma2: 1, VolumeGamma: 1},
		ConfigOtz: dex.AlgebraV19FeeConfig{BaseFee: 810, Gamma1: 1, Gamma2: 1, VolumeGamma: 1},
	}
	q, err := NewBoundedOfflineAlgebra(s, w)
	if err != nil {
		t.Fatal(err)
	}
	w.Update.EndVolatility.SetInt64(999)
	for _, left := range []bool{false, true} {
		in, out, want := s.Pool.Token1, s.Pool.Token0, uint16(810)
		if left {
			in, out, want = out, in, 120
		}
		got, err := q.QuoteDetailed(context.Background(), LocalRequest{TokenIn: in, TokenOut: out, AmountIn: big.NewInt(300)})
		if err != nil || got.AppliedFee != want || got.TimepointIndex != 0 {
			t.Fatal(got, err)
		}
	}
}

func algebraReplayFixture() (LocalState, AlgebraFeeWitness) {
	s, w := algebraFixture()
	w.Timestamp++
	w.History = &AlgebraObservationHistory{
		ChainID: w.ChainID, Deployment: w.Deployment, Block: w.Block, Generation: w.Generation,
		Pool: w.Pool, Operator: w.Operator, Verified: true,
		Ring: dex.AlgebraRing{Points: []dex.AlgebraTimepoint{{Initialized: true, Timestamp: w.LastTimestamp,
			SecondsPerLiquidity: new(big.Int), Volatility: new(big.Int), Volume: new(big.Int)}}},
		VolumeInBlock: big.NewInt(9),
		ConfigZto:     dex.AlgebraV19FeeConfig{BaseFee: 120, Gamma1: 1, Gamma2: 1, VolumeGamma: 1},
		ConfigOtz:     dex.AlgebraV19FeeConfig{BaseFee: 810, Gamma1: 1, Gamma2: 1, VolumeGamma: 1},
	}
	return s, w
}

func TestAlgebraReplayHistoryFeedsQuote(t *testing.T) {
	s, w := algebraReplayFixture()
	q, err := NewBoundedOfflineAlgebra(s, w)
	if err != nil {
		t.Fatal(err)
	}
	sparse := sparseQuoteFixture(t, s, w)
	for _, left := range []bool{false, true} {
		in, out, want := s.Pool.Token1, s.Pool.Token0, uint16(810)
		if left {
			in, out, want = out, in, 120
		}
		req := LocalRequest{TokenIn: in, TokenOut: out, AmountIn: big.NewInt(300)}
		got, err := q.QuoteDetailed(context.Background(), req)
		if err != nil || got.AppliedFee != want || got.TimepointIndex != 1 {
			t.Fatalf("quote %v %v", got, err)
		}
		other, err := sparse.QuoteDetailed(context.Background(), req)
		if err != nil || other.AmountOut.Cmp(got.AmountOut) != 0 || other.AppliedFee != got.AppliedFee {
			t.Fatalf("sparse quote %v %v", other, err)
		}
	}
	w.History.VolumeInBlock = nil
	if _, err := NewBoundedOfflineAlgebra(s, w); !errors.Is(err, ErrAlgebraFeeState) {
		t.Fatal("missing volume", err)
	}
}

func BenchmarkAlgebraSparseQuote(b *testing.B) {
	s, w := algebraReplayFixture()
	full, err := NewBoundedOfflineAlgebra(s, w)
	if err != nil {
		b.Fatal(err)
	}
	sparse := sparseQuoteFixture(b, s, w)
	req := LocalRequest{TokenIn: s.Pool.Token0, TokenOut: s.Pool.Token1, AmountIn: big.NewInt(300)}
	for _, workload := range []struct {
		name  string
		quote *LocalAlgebra
	}{{"full", full}, {"sparse", sparse}} {
		b.Run(workload.name, func(b *testing.B) {
			ctx := context.Background()
			if _, err := workload.quote.QuoteDetailed(ctx, req); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := workload.quote.QuoteDetailed(ctx, req); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func sparseQuoteFixture(t testing.TB, s LocalState, w AlgebraFeeWitness) *LocalAlgebra {
	t.Helper()
	h := w.History
	w.PoolRuntime, w.OperatorRuntime = common.Hash{1}, common.Hash{2}
	a := dex.AlgebraSparseAnchor{ChainID: w.ChainID, Deployment: w.Deployment, Block: w.Block,
		Generation: w.Generation, Pool: w.Pool, Operator: w.Operator, PoolRuntime: w.PoolRuntime,
		OperatorRuntime: w.OperatorRuntime, Timestamp: w.Timestamp, Tick: *s.Pool.CurrentTick, Index: w.TimepointIndex}
	s.Pool.Liquidity.FillBytes(a.Liquidity[:])
	in := dex.AlgebraSparseInput{Anchor: a, Evidence: common.Hash{3}, ConfigZto: h.ConfigZto, ConfigOtz: h.ConfigOtz,
		Slots: map[uint16]dex.AlgebraTimepoint{a.Index: h.Ring.Points[0], a.Index + 1: {}}}
	h.VolumeInBlock.FillBytes(in.VolumeInBlock[:])
	var err error
	w.Sparse, _, err = dex.PrepareAlgebraSparse(in, func(dex.AlgebraSparseInput) error { return nil }) // controlled fixture
	if err != nil {
		t.Fatal(err)
	}
	w.History = nil
	q, err := NewBoundedOfflineAlgebra(s, w)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func BenchmarkAlgebraV19Local(b *testing.B) {
	for _, workload := range []string{"uncached", "cache_hit", "concurrent_hit", "observation_fee"} {
		b.Run(workload, func(b *testing.B) {
			state, w := algebraFixture()
			q, err := NewBoundedOfflineAlgebra(state, w)
			if err != nil {
				b.Fatal(err)
			}
			ctx := context.Background()
			limit, _ := dex.SqrtRatioAtTick(500)
			req := LocalRequest{TokenIn: state.Pool.Token1, TokenOut: state.Pool.Token0, AmountIn: big.NewInt(10_000), PriceLimit: limit}
			initial, err := q.QuoteDetailed(ctx, req)
			if err != nil {
				b.Fatal(err)
			}
			w.Timestamp++
			w.Update = &AlgebraFeeUpdate{Block: w.Block, Pool: w.Pool, Operator: w.Operator, Verified: true, Index: 1,
				StartTimestamp: w.LastTimestamp, EndTimestamp: w.Timestamp, StartIsOldest: true,
				StartVolatility: big.NewInt(0), EndVolatility: big.NewInt(3450), StartVolume: big.NewInt(0),
				EndVolume: new(big.Int).Lsh(big.NewInt(100), 57),
				ConfigZto: dex.AlgebraV19FeeConfig{Alpha1: 2000, Alpha2: 10000, Beta1: 360, Beta2: 60000, Gamma1: 59, Gamma2: 8500, VolumeGamma: 10, BaseFee: 100},
				ConfigOtz: dex.AlgebraV19FeeConfig{Alpha1: 4000, Alpha2: 8000, Beta1: 280, Beta2: 36000, Gamma1: 90, Gamma2: 4000, VolumeGamma: 8, BaseFee: 500},
			}
			width := 512
			if workload == "cache_hit" || workload == "concurrent_hit" {
				width = 1024
			}
			series := make([]time.Duration, b.N)
			var cursor atomic.Uint64
			wave := func() {
				start := time.Now()
				for range width {
					if workload == "observation_fee" {
						if _, _, _, err := algebraFees(w); err != nil {
							b.Error(err)
						}
						continue
					}
					if workload == "uncached" {
						clear(q.engine.cache)
					}
					if _, err := q.QuoteDetailed(ctx, req); err != nil {
						b.Error(err)
					}
				}
				series[cursor.Add(1)-1] = time.Since(start) / time.Duration(width)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if workload == "concurrent_hit" {
				b.RunParallel(func(pb *testing.PB) {
					for pb.Next() {
						wave()
					}
				})
			} else {
				for range b.N {
					wave()
				}
			}
			b.StopTimer()
			slices.Sort(series)
			for _, p := range []int{50, 95, 99} {
				b.ReportMetric(float64(series[(p*len(series)+99)/100-1].Nanoseconds()), fmt.Sprintf("p%d_ns", p))
			}
			b.ReportMetric(float64(width), "items/wave")
			b.ReportMetric(float64(b.N*width)/b.Elapsed().Seconds(), "items/s")
			if workload != "observation_fee" {
				b.ReportMetric(float64(initial.TickCrossings), "crossings/quote")
			}
		})
	}
}

func BenchmarkAlgebraV19Retention(b *testing.B) {
	const actors = 32
	state, w := algebraFixture()
	ctx := context.Background()
	req := LocalRequest{TokenIn: state.Pool.Token1, TokenOut: state.Pool.Token0}
	var net int64
	for range b.N {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		live := make([]*LocalAlgebra, actors)
		for i := range live {
			q, err := NewBoundedOfflineAlgebra(state, w)
			if err != nil {
				b.Fatal(err)
			}
			for j := 1; j <= 256; j++ {
				req.AmountIn = big.NewInt(int64(j))
				if _, err := q.QuoteDetailed(ctx, req); err != nil {
					b.Fatal(err)
				}
			}
			live[i] = q
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		net += int64(after.HeapAlloc) - int64(before.HeapAlloc)
		runtime.KeepAlive(live)
	}
	b.ReportMetric(float64(net)/float64(b.N*actors), "retained_B/full_quoter")
}
